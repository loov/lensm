package analysis

import (
	"fmt"
	"strings"

	"loov.dev/lensm/internal/disasm"
)

// A Lane identifies a value across both rows, even when a shuffle
// duplicates it or reads both inputs from the same register.
type Lane struct {
	Stream, Index int
}

type LaneGroup struct {
	Name  string
	Lanes []Lane
}

// A LaneResult combines inputs to produce a new value in the output row.
type LaneResult struct {
	Label   string
	Sources []Lane
}

// LaneFlow describes the lanes shown in Inspect, in increasing lane order.
type LaneFlow struct {
	Title, Caption  string
	Inputs, Outputs []LaneGroup
	Example         map[Lane]string // illustrative values, never runtime data
	Results         []LaneResult    // empty for transfers of unchanged lanes
	BlockBytes      int             // consecutive register transfers, labeled by byte offset
	RGB             bool            // three interleaved streams
}

func laneGroup(name string, stream, n int) LaneGroup {
	g := LaneGroup{Name: name, Lanes: make([]Lane, n)}
	for i := range g.Lanes {
		g.Lanes[i] = Lane{stream, i}
	}
	return g
}

var addressSpacing = strings.NewReplacer(
	"[+", "[", "[-", "[-", "+", " + ", "-", " - ", "*", " * ",
	",#-", " - ", ",#", " + ", ",", ", ",
)

func laneName(a disasm.Operand) string {
	if a.Kind == disasm.OperandMemory || a.Kind == disasm.OperandOffset {
		// ARM64 writeback follows the closing bracket and is not part
		// of the address used by the transfer.
		addr, _, ok := strings.Cut(a.Text, "]")
		if ok {
			return addressSpacing.Replace(addr + "]")
		}
	}
	if a.LaneBits != 0 {
		return a.Register.String()
	}
	return a.Text
}

// LaneFlow draws only relationships determined by the encoding.
func (i Instruction) LaneFlow() LaneFlow {
	f := i.laneFlow()
	if len(f.Outputs) > 0 && len(f.Results) == 0 && !i.Inst.Effects.Zero && i.Inst.Mnemonic != "VZEROALL" {
		for _, a := range i.Inst.Effects.Operands {
			if a.RegisterCount > 0 || a.Bits >= 128 {
				f.transferExample()
				break
			}
		}
	}
	return f
}

func (i Instruction) laneFlow() LaneFlow {
	e := i.Inst.Effects
	if e == nil || e.Partial != "" {
		return LaneFlow{}
	}
	a, op := e.Operands, i.Inst.Mnemonic
	if op == "VZEROUPPER" || op == "VZEROALL" {
		return clearRegisters(op, e)
	}
	if len(a) < 2 {
		return LaneFlow{}
	}
	dst := a[0]
	switch op {
	case "LD1", "LD2", "LD3", "LD4", "ST1", "ST2", "ST3", "ST4", "LD1R", "LD2R", "LD3R", "LD4R":
		if dst.RegisterCount > 0 && dst.RegisterCount <= 4 && dst.Bits > 0 {
			return structureFlow(dst, a[1], op, e.Store)
		}
	case "LDP", "STP":
		if len(a) == 3 && dst.Register >= disasm.V0 {
			return blockFlow(a[2], e.Store, dst.Bits/8, laneName(dst), laneName(a[1]))
		}
	case "PSHUFB", "VPSHUFB", "VPERMB", "VPERMI2B", "VPERMT2B", "TBL":
		return byteLookup(op, a)
	case "ZIP1", "ZIP2", "UZP1", "UZP2", "TRN1", "TRN2":
		if len(a) == 3 && dst.LaneBits != 0 {
			return pairFlow(a, op, int(dst.LaneBits), dst.Bits)
		}
	case "REV16", "REV32", "REV64":
		if dst.LaneBits != 0 {
			bits := int(dst.LaneBits)
			block := map[string]int{"REV16": 16, "REV32": 32, "REV64": 64}[op] / bits
			n := min(dst.Bits/bits, 8)
			src, out := laneGroup(laneName(a[1]), 0, n), laneGroup(laneName(dst), 0, n)
			for j := range out.Lanes {
				out.Lanes[j].Index = j ^ (block - 1)
			}
			return LaneFlow{Title: "Reverse within blocks", Caption: laneCaption(bits, n, dst.Bits/bits), Inputs: []LaneGroup{src}, Outputs: []LaneGroup{out}}
		}
	case "DUP", "VBROADCASTSS", "VBROADCASTSD", "VBROADCASTI128", "VBROADCASTF128", "VPBROADCASTB", "VPBROADCASTW", "VPBROADCASTD", "VPBROADCASTQ":
		bits := int(dst.LaneBits)
		switch op {
		case "VPBROADCASTB":
			bits = 8
		case "VPBROADCASTW":
			bits = 16
		case "VPBROADCASTD", "VBROADCASTSS":
			bits = 32
		case "VPBROADCASTQ", "VBROADCASTSD":
			bits = 64
		case "VBROADCASTI128", "VBROADCASTF128":
			bits = 128
		}
		if bits > 0 && dst.Bits >= bits {
			n := min(dst.Bits/bits, 8)
			return LaneFlow{Title: "Broadcast", Caption: laneCaption(bits, n, dst.Bits/bits),
				Inputs:  []LaneGroup{laneGroup(laneName(a[1]), 0, 1)},
				Outputs: []LaneGroup{{laneName(dst), make([]Lane, n)}}}
		}
	case "MOV", "FMOV", "UMOV", "SMOV", "INS", "LDR", "LDUR", "STR", "STUR", "MOVSS", "MOVSD_XMM", "VMOVSS", "VMOVSD", "MOVD", "VMOVD", "MOVQ", "VMOVQ",
		"MOVUPS", "MOVAPS", "MOVDQU", "MOVDQA", "MOVUPD", "MOVAPD", "MOVNTDQ", "MOVNTDQA", "MOVNTPS", "MOVNTPD",
		"VMOVUPS", "VMOVAPS", "VMOVDQU", "VMOVDQA", "VMOVUPD", "VMOVAPD", "VMOVNTDQ", "VMOVNTDQA", "VMOVNTPS", "VMOVNTPD",
		"VMOVDQA32", "VMOVDQA64", "VMOVDQU8", "VMOVDQU16", "VMOVDQU32", "VMOVDQU64":
		if len(a) == 2 {
			return i.copyFlow(dst, a[1])
		}
		if (op == "VMOVSS" || op == "VMOVSD") && len(a) == 3 {
			bits := 32
			if op == "VMOVSD" {
				bits = 64
			}
			return insertFlow(a, bits, 0)
		}
	}
	last := a[len(a)-1]
	if last.Kind == disasm.OperandImmediate && len(a) >= 3 {
		if bits := disasm.IndexedLaneBits(op); bits > 0 {
			return indexedFlow(a, bits, int(last.Immediate))
		}
		switch op {
		case "EXT", "PALIGNR", "VPALIGNR":
			return alignFlow(a, op, int(uint8(last.Immediate)))
		case "VPERM2I128", "VPERM2F128", "PSHUFD", "VPSHUFD", "SHUFPS", "VSHUFPS", "VPERMILPS", "SHUFPD", "VSHUFPD", "VPERMILPD", "PSHUFLW", "PSHUFHW", "VPSHUFLW", "VPSHUFHW":
			if dst.Bits >= 128 && a[len(a)-2].Bits == dst.Bits {
				return shuffleFlow(a, op)
			}
		}
	}
	switch strings.TrimPrefix(op, "V") {
	case "UNPCKLPS", "UNPCKHPS", "PUNPCKLDQ", "PUNPCKHDQ",
		"UNPCKLPD", "UNPCKHPD", "PUNPCKLQDQ", "PUNPCKHQDQ",
		"PUNPCKLBW", "PUNPCKHBW", "PUNPCKLWD", "PUNPCKHWD":
		if dst.Bits < 128 || len(a) > 3 || a[len(a)-1].Bits != dst.Bits {
			return LaneFlow{}
		}
		bits := 32
		switch {
		case strings.HasSuffix(op, "BW"):
			bits = 8
		case strings.HasSuffix(op, "WD"):
			bits = 16
		case strings.HasSuffix(op, "PD"), strings.HasSuffix(op, "QDQ"):
			bits = 64
		}
		zip := "ZIP1"
		if strings.Contains(op, "CKH") {
			zip = "ZIP2"
		}
		return pairFlow(a, zip, bits, 128)
	}
	if dst.LaneBits != 0 || a[1].LaneBits != 0 || i.Arch != "arm64" && (dst.Bits >= 128 || a[1].Bits >= 128) {
		return calculationFlow(op, e)
	}
	return LaneFlow{}
}

func laneCaption(bits, shown, total int) string {
	caption := fmt.Sprintf("%d-bit lanes", bits)
	if shown < total {
		caption += fmt.Sprintf(" · first %d of %d", shown, total)
	}
	return caption
}

func (i Instruction) copyFlow(dst, src disasm.Operand) LaneFlow {
	if i.Inst.Effects.Store && i.Arch == "arm64" {
		dst, src = src, dst
	}
	if !dst.Write || !src.Read || src.Kind == disasm.OperandImmediate || dst.Kind == disasm.OperandRegister && dst.Register == disasm.NoRegister {
		return LaneFlow{}
	}
	width := min(dst.Bits, src.Bits)
	switch i.Inst.Mnemonic {
	case "MOVSS", "VMOVSS", "MOVD", "VMOVD":
		width = 32
	case "MOVSD_XMM", "VMOVSD", "MOVQ", "VMOVQ":
		width = 64
	default:
		if src.Bits != dst.Bits && dst.RegisterCount == 0 && src.RegisterCount == 0 {
			return LaneFlow{}
		}
	}
	if width <= 0 || width > 512 {
		return LaneFlow{}
	}
	bits := 8
	if width >= 128 {
		bits = max(32, width/8)
	}
	g := laneGroup(laneName(src), 0, width/bits)
	f := LaneFlow{Title: "Copy", Caption: fmt.Sprintf("%d-bit cells · low bits first", bits), Inputs: []LaneGroup{g}, Outputs: []LaneGroup{{laneName(dst), g.Lanes}}}
	if width < max(src.Bits, dst.Bits) {
		f.Caption = fmt.Sprintf("Low %d bits · low byte first", width)
		if i.Inst.Mnemonic == "SMOV" {
			f.Caption = fmt.Sprintf("Sign extend %d to %d bits", width, dst.Bits)
		}
	} else if dst.Bits == 32 && dst.Kind == disasm.OperandRegister && dst.Register < disasm.V0 && i.Arch != "386" {
		f.Caption = fmt.Sprintf("High 32 bits of %s cleared", dst.Register)
	}
	return f
}

func blockFlow(addr disasm.Operand, store bool, size int, names ...string) LaneFlow {
	mem := laneGroup(laneName(addr), 0, len(names))
	var regs []LaneGroup
	for s, name := range names {
		mem.Lanes[s] = Lane{s, 0}
		regs = append(regs, laneGroup(name, s, 1))
	}
	f := LaneFlow{Title: "Load consecutive registers", BlockBytes: size, Inputs: []LaneGroup{mem}, Outputs: regs,
		Caption: fmt.Sprintf("Byte offsets · %d bytes per register", size)}
	if store {
		f.Title = "Store consecutive registers"
		f.Inputs, f.Outputs = f.Outputs, f.Inputs
	}
	return f
}

func structureFlow(dst, addr disasm.Operand, op string, store bool) LaneFlow {
	count := int(dst.RegisterCount)
	names := make([]string, count)
	for s := range names {
		r := disasm.V0 + (dst.Register-disasm.V0+disasm.Register(s))%32
		names[s] = r.String()
	}
	if op[2] == '1' && count > 1 {
		return blockFlow(addr, store, dst.Bits/8, names...)
	}
	bits := int(dst.LaneBits)
	title := "Deinterleave"
	if store {
		title = "Interleave"
	}
	if count == 1 {
		title = "Copy"
	}
	if bits == 0 {
		bits = dst.Bits
		_, index, _ := strings.Cut(dst.Text, "[")
		for s := range names {
			names[s] += "[" + index
		}
		title = "Transfer selected lanes"
	}
	replicate := strings.HasSuffix(op, "R")
	if replicate {
		title = "Broadcast"
	}
	total := dst.Bits / bits
	n := min(total, 8/count)
	mem := LaneGroup{Name: laneName(addr)}
	var regs []LaneGroup
	for s, name := range names {
		g := laneGroup(name, s, n)
		if replicate {
			for j := range g.Lanes {
				g.Lanes[j].Index = 0
			}
		}
		regs = append(regs, g)
	}
	for j := range n {
		for _, g := range regs {
			mem.Lanes = append(mem.Lanes, g.Lanes[j])
		}
		if replicate {
			break
		}
	}
	f := LaneFlow{Title: title, Inputs: []LaneGroup{mem}, Outputs: regs, RGB: count == 3 && !replicate && dst.LaneBits != 0}
	if store {
		f.Inputs, f.Outputs = f.Outputs, f.Inputs
	}
	f.Caption = fmt.Sprintf("%d-bit lanes", bits)
	if n < total {
		f.Caption += fmt.Sprintf(" · first %d of %d per register", n, total)
	}
	return f
}

// ZIP and x86 unpack alternate values from the lower or upper half.
// UZP selects alternate lanes. TRN alternates both sources as well.
func pairFlow(a []disasm.Operand, op string, bits, width int) LaneFlow {
	half := width / (2 * bits)
	second := int(op[len(op)-1] - '1')
	zip, unzip := strings.HasPrefix(op, "ZIP"), strings.HasPrefix(op, "UZP")
	title := "Interleave"
	if unzip {
		title = "Deinterleave"
	} else if !zip {
		title = "Transpose"
	}
	f := LaneFlow{Title: title, Caption: fmt.Sprintf("%d-bit lanes", bits)}
	if a[0].Bits > width || half > 4 {
		f.Caption += " · subset shown"
	}
	out := LaneGroup{Name: laneName(a[0])}
	for s, src := range a[len(a)-2:] {
		g := laneGroup(laneName(src), s, min(half, 4))
		for j := range g.Lanes {
			if zip {
				g.Lanes[j].Index = second*half + j
			} else {
				g.Lanes[j].Index = 2*j + second
			}
		}
		f.Inputs = append(f.Inputs, g)
	}
	if unzip {
		for _, g := range f.Inputs {
			out.Lanes = append(out.Lanes, g.Lanes...)
		}
	} else {
		for j := range f.Inputs[0].Lanes {
			out.Lanes = append(out.Lanes, f.Inputs[0].Lanes[j], f.Inputs[1].Lanes[j])
		}
	}
	f.Outputs = []LaneGroup{out}
	return f
}

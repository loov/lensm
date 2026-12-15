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

// LaneFlow describes the lanes shown in Inspect, in increasing lane order.
type LaneFlow struct {
	Title, Caption  string
	Inputs, Outputs []LaneGroup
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

// LaneFlow only draws transfers determined by the encoding. In particular,
// a runtime shuffle mask or a predicated write cannot supply a fixed map.
func (i Instruction) LaneFlow() LaneFlow {
	e := i.Inst.Effects
	if e == nil || e.Partial != "" || len(e.Operands) < 2 {
		return LaneFlow{}
	}
	a, op := e.Operands, i.Inst.Mnemonic
	dst := a[0]
	switch op {
	case "LD2", "LD3", "LD4", "ST2", "ST3", "ST4":
		if dst.LaneBits == 0 { // single-lane form
			return LaneFlow{}
		}
		return structureFlow(dst, a[1], int(op[2]-'0'), e.Store)
	case "ZIP1", "ZIP2", "UZP1", "UZP2", "TRN1", "TRN2":
		if len(a) == 3 && dst.LaneBits != 0 {
			return pairFlow(a, op, int(dst.LaneBits), dst.Bits)
		}
	case "PSHUFD", "VPSHUFD", "SHUFPS", "VSHUFPS", "VPERMILPS":
		if len(a) >= 3 && a[len(a)-1].Kind == disasm.OperandImmediate && dst.Bits >= 128 && a[len(a)-2].Bits == dst.Bits {
			return shuffleFlow(a, op)
		}
	case "MOV", "MOVSS", "MOVSD_XMM", "LDR", "LDUR", "STR", "STUR", "MOVUPS", "MOVAPS", "MOVDQU", "MOVDQA", "MOVUPD", "MOVAPD":
		src := a[1]
		if e.Store && i.Arch == "arm64" {
			dst, src = src, dst
		}
		width := dst.Bits
		switch op {
		case "MOVSS":
			width = 32
		case "MOVSD_XMM":
			width = 64
		default:
			if src.Bits != dst.Bits {
				return LaneFlow{}
			}
		}
		if len(a) != 2 || !dst.Write || !src.Read || width == 0 || width > 128 ||
			src.Kind == disasm.OperandImmediate || dst.LaneBits != 0 || src.LaneBits != 0 ||
			dst.Kind == disasm.OperandRegister && dst.Register == disasm.NoRegister {
			return LaneFlow{}
		}
		bits := 8
		if width == 128 {
			bits = 32
		}
		g := laneGroup(laneName(src), 0, width/bits)
		f := LaneFlow{Title: "Copy", Caption: fmt.Sprintf("%d-bit cells · low bits first", bits),
			Inputs: []LaneGroup{g}, Outputs: []LaneGroup{{laneName(dst), g.Lanes}}}
		if width < dst.Bits {
			f.Caption = fmt.Sprintf("Low %d bits · low byte first", width)
		} else if dst.Bits == 32 && dst.Kind == disasm.OperandRegister && dst.Register < disasm.V0 && i.Arch != "386" {
			f.Caption = fmt.Sprintf("High 32 bits of %s cleared", dst.Register)
		}
		return f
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
	return LaneFlow{}
}

func structureFlow(dst, addr disasm.Operand, count int, store bool) LaneFlow {
	bits := int(dst.LaneBits)
	total := dst.Bits / bits
	n := min(total, 8/count)
	mem := LaneGroup{Name: laneName(addr)}
	var regs []LaneGroup
	for s := range count {
		r := disasm.V0 + (dst.Register-disasm.V0+disasm.Register(s))%32
		regs = append(regs, laneGroup(r.String(), s, n))
	}
	for i := range n {
		for _, g := range regs {
			mem.Lanes = append(mem.Lanes, g.Lanes[i])
		}
	}
	f := LaneFlow{Title: "Deinterleave", Inputs: []LaneGroup{mem}, Outputs: regs}
	if store {
		f.Title = "Interleave"
		f.Inputs, f.Outputs = f.Outputs, f.Inputs
	}
	f.Caption = fmt.Sprintf("%d-bit lanes · %d groups", bits, total)
	if n < total {
		f.Caption = fmt.Sprintf("%d-bit lanes · first %d of %d groups", bits, n, total)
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

func shuffleFlow(a []disasm.Operand, op string) LaneFlow {
	imm := uint8(a[len(a)-1].Immediate)
	f := LaneFlow{Title: "Shuffle", Caption: fmt.Sprintf("32-bit lanes · mask %#02x", imm)}
	if a[0].Bits > 128 {
		f.Caption += " · low 128 bits"
	}
	src := a[len(a)-2 : len(a)-1]
	if op == "SHUFPS" || op == "VSHUFPS" {
		src = a[len(a)-3 : len(a)-1]
	}
	for s, arg := range src {
		f.Inputs = append(f.Inputs, laneGroup(laneName(arg), s, 4))
	}
	out := LaneGroup{Name: laneName(a[0])}
	for j := range 4 {
		s := 0
		if len(src) == 2 {
			s = j / 2
		}
		out.Lanes = append(out.Lanes, Lane{s, int(imm >> (2 * j) & 3)})
	}
	f.Outputs = []LaneGroup{out}
	return f
}

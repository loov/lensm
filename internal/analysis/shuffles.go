package analysis

import (
	"fmt"
	"strings"

	"loov.dev/lensm/internal/disasm"
)

func indexedFlow(a []disasm.Operand, bits, imm int) LaneFlow {
	dst, src := a[0], a[1]
	if dst.Bits > bits && dst.Bits >= 128 {
		return insertFlow(a[:len(a)-1], bits, imm&(dst.Bits/bits-1))
	}
	if src.Bits < 128 || src.Bits <= bits {
		return LaneFlow{}
	}
	index := imm & (src.Bits/bits - 1)
	g := LaneGroup{laneName(src), []Lane{{0, index}}}
	return LaneFlow{Title: "Extract lane", Caption: fmt.Sprintf("%d-bit lane %d", bits, index), Inputs: []LaneGroup{g}, Outputs: []LaneGroup{{laneName(dst), g.Lanes}}}
}

func insertFlow(a []disasm.Operand, bits, index int) LaneFlow {
	n := a[0].Bits / bits
	start := index / 8 * 8
	base := laneGroup(laneName(a[len(a)-2]), 0, min(n, 8))
	for j := range base.Lanes {
		base.Lanes[j].Index += start
	}
	src := laneGroup(laneName(a[len(a)-1]), 1, 1)
	out := LaneGroup{laneName(a[0]), append([]Lane(nil), base.Lanes...)}
	out.Lanes[index-start] = src.Lanes[0]
	caption := fmt.Sprintf("Replace %d-bit lane %d", bits, index)
	if n > 8 {
		caption += " · subset shown"
	}
	return LaneFlow{Title: "Insert lane", Caption: caption, Inputs: []LaneGroup{base, src}, Outputs: []LaneGroup{out}}
}

// EXT starts with the first source. PALIGNR takes the second source first
// and repeats the operation independently in each 128-bit block.
func alignFlow(a []disasm.Operand, op string, offset int) LaneFlow {
	width := min(128, a[0].Bits) / 8
	if width < 8 || offset >= width {
		return LaneFlow{}
	}
	lo, hi := a[len(a)-3], a[len(a)-2]
	if op != "EXT" {
		lo, hi = hi, lo
	}
	size := 1
	for size < width/2 && offset%(2*size) == 0 {
		size *= 2
	}
	total := width / size
	n := min(total, 8)
	start := max(0, min(total-n, total-offset/size-n/2))
	out := LaneGroup{Name: laneName(a[0])}
	f := LaneFlow{Title: fmt.Sprintf("Extract at byte %d", offset), Caption: fmt.Sprintf("%d-bit cells · output %d–%d", size*8, start, start+n-1)}
	if a[0].Bits > 128 {
		f.Caption += " · low 128 bits"
	}
	for stream, arg := range []disasm.Operand{lo, hi} {
		g := LaneGroup{Name: laneName(arg)}
		for j := start; j < start+n; j++ {
			pos := offset/size + j
			if pos/total != stream {
				continue
			}
			lane := Lane{stream, pos % total}
			g.Lanes = append(g.Lanes, lane)
			out.Lanes = append(out.Lanes, lane)
		}
		if len(g.Lanes) > 0 {
			f.Inputs = append(f.Inputs, g)
		}
	}
	f.Outputs = []LaneGroup{out}
	return f
}

func shuffleFlow(a []disasm.Operand, op string) LaneFlow {
	imm := uint8(a[len(a)-1].Immediate)
	bits, n, shift, base := 32, 4, 2, 0
	sources := 1
	switch strings.TrimPrefix(op, "V") {
	case "PSHUFLW", "PSHUFHW":
		bits = 16
		if strings.HasSuffix(op, "HW") {
			base = 4
		}
	case "SHUFPS":
		sources = 2
	case "SHUFPD", "PERMILPD":
		bits, n, shift = 64, 2, 1
		if strings.HasSuffix(op, "SHUFPD") {
			sources = 2
		}
	case "PERM2I128", "PERM2F128":
		if imm&0x88 != 0 || len(a) != 4 {
			return LaneFlow{}
		}
		bits, n, shift, sources = 128, 2, 4, 2
	}
	f := LaneFlow{Title: "Shuffle", Caption: fmt.Sprintf("%d-bit lanes · mask %#02x", bits, imm)}
	if a[0].Bits > n*bits {
		f.Caption += fmt.Sprintf(" · lanes %d–%d", base, base+n-1)
	}
	for s, arg := range a[len(a)-1-sources : len(a)-1] {
		g := laneGroup(laneName(arg), s, n)
		for j := range g.Lanes {
			g.Lanes[j].Index += base
		}
		f.Inputs = append(f.Inputs, g)
	}
	out := LaneGroup{Name: laneName(a[0])}
	for j := range n {
		selector := int(imm) >> (shift * j)
		s := j * sources / n
		if bits == 128 {
			s = selector >> 1 & 1
		}
		out.Lanes = append(out.Lanes, f.Inputs[s].Lanes[selector&(n-1)])
	}
	f.Outputs = []LaneGroup{out}
	return f
}

// Runtime indices select from a table, so the data arrow represents the
// whole table. Only the index has a fixed one-to-one lane mapping.
func byteLookup(op string, a []disasm.Operand) LaneFlow {
	table, index := a[len(a)-2], a[len(a)-1]
	f := LaneFlow{Title: "Byte lookup · first three results", Outputs: []LaneGroup{{Name: laneName(a[0])}}}
	switch op {
	case "TBL":
		f.Caption = fmt.Sprintf("A0 is a %d-byte table. Out-of-range indices give zero.", 16*table.RegisterCount)
	case "VPERMI2B", "VPERMT2B":
		if len(a) != 3 {
			return LaneFlow{}
		}
		index, table = a[0], a[1]
		if op == "VPERMT2B" {
			index, table = table, index
		}
		f.Caption = fmt.Sprintf("AB joins tables A and B in order. Indices wrap at %d bytes.", table.Bits/4)
		f.Inputs = []LaneGroup{laneGroup(laneName(table), 0, 1), laneGroup(laneName(a[2]), 1, 1), laneGroup(laneName(index), 2, 3)}
		for j := range 3 {
			f.result(fmt.Sprintf("AB[C%d]", j), Lane{0, 0}, Lane{1, 0}, Lane{2, j})
		}
		return f
	case "VPERMB":
		table, index = index, table
		f.Caption = fmt.Sprintf("A0 is a %d-byte table. Indices wrap at its size.", table.Bits/8)
	default:
		if table.Bits < 128 {
			return LaneFlow{}
		}
		f.Caption = "A0 is the first 16-byte block. Low 4 bits select a byte. Bit 7 gives zero."
	}
	name := laneName(table)
	if table.RegisterCount > 1 {
		name = table.Text
	}
	f.Inputs = []LaneGroup{laneGroup(name, 0, 1), laneGroup(laneName(index), 1, 3)}
	for j := range 3 {
		f.result(fmt.Sprintf("A0[B%d]", j), Lane{0, 0}, Lane{1, j})
	}
	return f
}

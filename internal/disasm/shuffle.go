package disasm

import (
	"strings"

	x86 "golang.org/x/arch/x86/x86asm"
)

// Shuffle describes one repeated block of an immediate shuffle. Base
// skips the unchanged half for PSHUFHW.
type Shuffle struct {
	Bits, Count   int
	Base, Sources int
	blend         bool
}

func ImmediateShuffle(op string) Shuffle {
	switch strings.TrimPrefix(op, "V") {
	case "PSHUFD", "PERMILPS":
		return Shuffle{Bits: 32, Count: 4, Sources: 1}
	case "PSHUFLW":
		return Shuffle{Bits: 16, Count: 4, Sources: 1}
	case "PSHUFHW":
		return Shuffle{Bits: 16, Count: 4, Sources: 1, Base: 4}
	case "SHUFPS":
		return Shuffle{Bits: 32, Count: 4, Sources: 2}
	case "SHUFPD":
		return Shuffle{Bits: 64, Count: 2, Sources: 2}
	case "PERMILPD":
		return Shuffle{Bits: 64, Count: 2, Sources: 1}
	case "PERM2I128", "PERM2F128":
		return Shuffle{Bits: 128, Count: 2, Sources: 2}
	case "BLENDPD":
		return Shuffle{Bits: 64, Count: 2, Sources: 2, blend: true}
	case "BLENDPS", "PBLENDD":
		return Shuffle{Bits: 32, Count: 4, Sources: 2, blend: true}
	case "PBLENDW":
		return Shuffle{Bits: 16, Count: 8, Sources: 2, blend: true}
	}
	return Shuffle{}
}

// Select returns the source number and lane within the block. A
// negative source means the immediate selected a constant zero.
func (s Shuffle) Select(imm, block, lane int) (int, int) {
	switch {
	case s.blend:
		return imm >> ((block*s.Count + lane) % 8) & 1, lane
	case s.Bits == 128:
		sel := imm >> (4 * lane)
		if sel&8 != 0 {
			return -1, 0
		}
		return sel >> 1 & 1, sel & 1
	case s.Bits == 64:
		return lane * s.Sources / s.Count, imm >> (block*2 + lane) & 1
	default:
		return lane * s.Sources / s.Count, imm >> (2 * lane) & 3
	}
}

func (s Shuffle) reads(imm, source, bits int) ByteMask {
	if s.Sources == 1 {
		source = 0
	}
	var mask ByteMask
	stride := max(128, s.Count*s.Bits)
	for block := range bits / stride {
		var selected ByteMask
		if s.Count*s.Bits < stride {
			selected = lowBytes(stride) &^ (lowBytes(s.Count*s.Bits) << (s.Base * s.Bits / 8))
		}
		for lane := range s.Count {
			src, n := s.Select(imm, block, lane)
			if src == source {
				selected |= lowBytes(s.Bits) << ((n + s.Base) * s.Bits / 8)
			}
		}
		mask |= selected << (block * stride / 8)
	}
	return mask
}

// Unpack returns the lane width and which half of each block is interleaved.
func Unpack(op string) (bits int, high bool) {
	switch strings.TrimPrefix(op, "V") {
	case "UNPCKLPS", "UNPCKHPS", "PUNPCKLDQ", "PUNPCKHDQ":
		bits = 32
	case "UNPCKLPD", "UNPCKHPD", "PUNPCKLQDQ", "PUNPCKHQDQ":
		bits = 64
	case "PUNPCKLBW", "PUNPCKHBW":
		bits = 8
	case "PUNPCKLWD", "PUNPCKHWD":
		bits = 16
	default:
		return 0, false
	}
	return bits, strings.Contains(op, "CKH")
}

// CLMulLane selects the doubleword for each carry-less multiply input.
func CLMulLane(imm, source int) int { return imm >> (4 * source) & 1 }

func vectorSelection(in *x86.Inst, base string, source, bits int) ByteMask {
	all := lowBytes(bits)
	if source < 0 {
		return all
	}
	if width, high := Unpack(base); width != 0 {
		if high {
			return all & 0xff00ff00ff00ff00
		}
		return all & 0x00ff00ff00ff00ff
	}
	for _, arg := range in.Args {
		if arg == nil {
			break
		}
		if n, ok := arg.(x86.Imm); ok {
			imm := int(uint8(n))
			if s := ImmediateShuffle(base); s.Bits != 0 {
				return s.reads(imm, source, bits)
			}
			return immediateBytes(base, imm, source, bits)
		}
	}
	return all
}

// Each 128-bit block uses the same immediate.
func immediateBytes(op string, imm, source, bits int) ByteMask {
	var mask ByteMask
	switch op {
	case "PALIGNR":
		// Concatenation starts at the second operand. Bytes above
		// both operands are zero.
		start := imm
		if source == 0 {
			start -= 16
		}
		lo, hi := max(0, start), min(16, start+16)
		if lo < hi {
			mask = lowBytes(hi*8) &^ lowBytes(lo*8)
		}
	case "PCLMULQDQ":
		mask = lowBytes(64) << (CLMulLane(imm, source) * 8)
	case "INSERTPS":
		dst := imm >> 4 & 3
		if source == 1 {
			if imm&(1<<dst) == 0 {
				mask = lowBytes(32) << ((imm >> 6) * 4)
			}
		} else {
			for j := range 4 {
				if j != dst && imm&(1<<j) == 0 {
					mask |= lowBytes(32) << (j * 4)
				}
			}
		}
	case "DPPS", "DPPD":
		width := 32
		if op == "DPPD" {
			width = 64
		}
		for j := range 128 / width {
			if imm&(16<<j) != 0 {
				mask |= lowBytes(width) << (j * width / 8)
			}
		}
	default:
		return lowBytes(bits)
	}
	return (mask * 0x0001000100010001) & lowBytes(bits)
}

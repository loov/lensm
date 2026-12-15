package disasm

import (
	"slices"
	"strings"

	x86 "golang.org/x/arch/x86/x86asm"
)

// A bit represents one byte, enough for a full ZMM register. Keep
// whole-register accesses implicit, including flags and synthetic effects.
const allBytes = ^uint64(0)

func lowBytes(bits int) uint64 { return uint64(1)<<(bits/8) - 1 }

type registerPart struct {
	name        string
	read, write uint64
}

// ReadMask returns the bytes consumed from a name in Reads.
func (e *Effects) ReadMask(name string) uint64 {
	for _, p := range e.parts {
		if p.name == name {
			return p.read
		}
	}
	return allBytes
}

// WriteMask returns the bytes defined or cleared for a name in Writes.
func (e *Effects) WriteMask(name string) uint64 {
	for _, p := range e.parts {
		if p.name == name {
			return p.write
		}
	}
	return allBytes
}

func when(ok bool, mask uint64) uint64 {
	if ok {
		return mask
	}
	return 0
}

func (e *Effects) access(name string, read, write bool) {
	e.touch(name, when(read, allBytes), when(write, allBytes))
}

// Combine overlapping operands, including reads through an address.
func (e *Effects) touch(name string, read, write uint64) {
	if name == "" || name == "XZR" || name == "WZR" || read|write == 0 {
		return
	}
	hasRead, hasWrite := slices.Contains(e.Reads, name), slices.Contains(e.Writes, name)
	if read != 0 && !hasRead {
		e.Reads = append(e.Reads, name)
	}
	if write != 0 && !hasWrite {
		e.Writes = append(e.Writes, name)
	}
	for i := range e.parts {
		p := &e.parts[i]
		if p.name == name {
			p.read |= read
			p.write |= write
			return
		}
	}
	if hasRead {
		read = allBytes
	}
	if hasWrite {
		write = allBytes
	}
	if read != 0 && read != allBytes || write != 0 && write != allBytes {
		e.parts = append(e.parts, registerPart{name, read, write})
	}
}

func x86Masks(in x86.Inst, op string, reg x86.Reg, bits, i int, vectorPrefix bool) (read, write uint64) {
	if bits == 64 {
		return allBytes, allBytes
	}
	read = lowBytes(bits)
	if reg >= x86.AH && reg <= x86.BH {
		read <<= 1
	}
	if bits < 32 {
		return read, read
	}
	// A 32-bit integer write and VEX/EVEX destination writes clear
	// higher bytes. Legacy SSE leaves the bytes above XMM intact.
	if bits < 128 || vectorPrefix {
		write = allBytes
	} else {
		write = read
	}
	if bits < 128 {
		return read, write
	}
	// An immediate lane number wraps at the vector width.
	if width := laneBits[op]; width != 0 {
		lane := 0
		for _, arg := range in.Args {
			if imm, ok := arg.(x86.Imm); ok {
				lane = int(imm) & (bits/width - 1)
			}
		}
		mask := lowBytes(width) << (lane * width / 8)
		switch {
		case strings.Contains(op, "EXTR") && i > 0:
			return mask, write
		case !vectorPrefix && i == 0:
			return 0, mask
		case vectorPrefix && i == 1:
			return read &^ mask, write
		}
	}
	scalar := 0
	switch op {
	case "CVTSD2SS":
		return lowBytes(64), lowBytes(32)
	case "CVTSS2SD":
		return lowBytes(32), lowBytes(64)
	case "VMOVSS", "VMOVD", "VDIVSS", "VMINSS", "VMAXSS", "VCOMISS", "VUCOMISS", "MINSS", "MAXSS", "SQRTSS", "RCPSS", "RSQRTSS", "CVTTSS2SI", "CVTSS2SI", "CVTSI2SS", "MOVSS", "ADDSS", "SUBSS", "MULSS", "DIVSS", "UCOMISS", "COMISS", "VADDSS", "VSUBSS", "VMULSS", "MOVD":
		scalar = 32
	case "VMOVSD", "VMOVQ", "VDIVSD", "VMINSD", "VMAXSD", "VCOMISD", "VUCOMISD", "MINSD", "MAXSD", "SQRTSD", "CVTTSD2SI", "CVTSD2SI", "CVTSI2SD", "MOVSD_XMM", "ADDSD", "SUBSD", "MULSD", "DIVSD", "UCOMISD", "COMISD", "VADDSD", "VSUBSD", "VMULSD", "MOVQ":
		scalar = 64
	}
	if scalar != 0 {
		// VEX scalar arithmetic copies the upper XMM lanes from source 1.
		if !vectorPrefix || i != 1 || in.Args[2] == nil {
			read = lowBytes(scalar)
		}
		if !vectorPrefix && op != "MOVD" && op != "MOVQ" {
			_, load := in.Args[1].(x86.Mem)
			if !load || op != "MOVSS" && op != "MOVSD_XMM" {
				write = lowBytes(scalar)
			}
		}
	}
	return read, write
}

var laneBits = map[string]int{
	"PEXTRB": 8, "VPEXTRB": 8, "PINSRB": 8, "VPINSRB": 8,
	"PEXTRW": 16, "PEXTRW_SSE4": 16, "VPEXTRW": 16, "VPEXTRW_C5": 16, "PINSRW": 16, "VPINSRW": 16,
	"PEXTRD": 32, "VPEXTRD": 32, "EXTRACTPS": 32, "VEXTRACTPS": 32, "PINSRD": 32, "VPINSRD": 32,
	"PEXTRQ": 64, "VPEXTRQ": 64, "PINSRQ": 64, "VPINSRQ": 64,
	"VEXTRACTF128": 128, "VEXTRACTI128": 128, "VINSERTF128": 128, "VINSERTI128": 128,
}

package disasm

import (
	"strings"

	x86 "golang.org/x/arch/x86/x86asm"
)

// A bit represents one byte, enough for a full ZMM register. Keep
// whole-register accesses implicit, including flags and synthetic effects.
type ByteMask uint64

const AllBytes = ^ByteMask(0)

func lowBytes(bits int) ByteMask { return ByteMask(1)<<(bits/8) - 1 }

type registerPart struct {
	reg         Register
	read, write ByteMask
}

// ReadMask returns the bytes consumed from a register in Reads.
func (e *Effects) ReadMask(reg Register) ByteMask {
	if !e.Reads.Has(reg) {
		return 0
	}
	for _, p := range e.parts {
		if p.reg == reg {
			return p.read
		}
	}
	return AllBytes
}

// WriteMask returns the bytes defined or cleared for a register in Writes.
func (e *Effects) WriteMask(reg Register) ByteMask {
	if !e.Writes.Has(reg) {
		return 0
	}
	for _, p := range e.parts {
		if p.reg == reg {
			return p.write
		}
	}
	return AllBytes
}

func when(ok bool, mask ByteMask) ByteMask {
	if ok {
		return mask
	}
	return 0
}

func (e *Effects) access(reg Register, read, write bool) {
	e.touch(reg, when(read, AllBytes), when(write, AllBytes))
}

// Combine overlapping operands, including reads through an address.
func (e *Effects) touch(reg Register, read, write ByteMask) {
	if reg == NoRegister || read|write == 0 {
		return
	}
	hasRead, hasWrite := e.Reads.Has(reg), e.Writes.Has(reg)
	if read != 0 {
		e.Reads.Add(reg)
	}
	if write != 0 {
		e.Writes.Add(reg)
	}
	for i := range e.parts {
		p := &e.parts[i]
		if p.reg == reg {
			p.read |= read
			p.write |= write
			return
		}
	}
	if hasRead {
		read = AllBytes
	}
	if hasWrite {
		write = AllBytes
	}
	if read != 0 && read != AllBytes || write != 0 && write != AllBytes {
		e.parts = append(e.parts, registerPart{reg, read, write})
	}
}

// BroadcastBits is the size of the repeated input, even for an XMM source.
func BroadcastBits(op string) int {
	switch op {
	case "VPBROADCASTB":
		return 8
	case "VPBROADCASTW":
		return 16
	case "VPBROADCASTD", "VBROADCASTSS":
		return 32
	case "VPBROADCASTQ", "VBROADCASTSD", "VBROADCASTF32X2", "VBROADCASTI32X2":
		return 64
	case "VBROADCASTI128", "VBROADCASTF128", "VBROADCASTF32X4", "VBROADCASTI32X4", "VBROADCASTF64X2", "VBROADCASTI64X2":
		return 128
	case "VBROADCASTF32X8", "VBROADCASTI32X8", "VBROADCASTF64X4", "VBROADCASTI64X4":
		return 256
	}
	return 0
}

func ScalarMoveBits(op string) int {
	switch op {
	case "MOVSS", "VMOVSS", "MOVD", "VMOVD":
		return 32
	case "MOVSD_XMM", "VMOVSD", "MOVQ", "VMOVQ":
		return 64
	}
	return 0
}

func x86Masks(in x86.Inst, op string, reg x86.Reg, bits, i int, vectorPrefix bool) (read, write ByteMask) {
	if i > 0 {
		if width := BroadcastBits(op); width > 0 && width < bits && (reg < x86.K0 || reg > x86.K7) {
			return lowBytes(width), 0
		}
	}
	if bits == 64 {
		return AllBytes, AllBytes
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
		write = AllBytes
	} else {
		write = read
	}
	if bits < 128 {
		return read, write
	}
	first := 1
	if mask, ok := in.Args[1].(x86.Reg); ok && mask >= x86.K1 && mask <= x86.K7 {
		first++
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
		case vectorPrefix && i == first:
			return read &^ mask, write
		}
	}
	base := strings.TrimPrefix(op, "V")
	switch base {
	case "MOVHLPS", "MOVLHPS", "MOVLPS", "MOVHPS", "MOVLPD", "MOVHPD":
		lo, hi := lowBytes(64), read&^lowBytes(64)
		if base == "MOVLHPS" || base == "MOVHPS" || base == "MOVHPD" {
			lo, hi = hi, lo
		}
		if i == 0 && !vectorPrefix {
			return 0, lo
		}
		// Stores use the named half. Register moves and the merge
		// source of a load use the opposite half.
		if _, store := in.Args[0].(x86.Mem); store {
			return lo, write
		}
		return hi, write
	case "MOVDDUP":
		return read & 0x00ff00ff00ff00ff, write
	case "PSLLW", "PSLLD", "PSLLQ", "PSRLW", "PSRLD", "PSRLQ", "PSRAW", "PSRAD", "PSRAQ":
		if !vectorPrefix && i == 1 || vectorPrefix && i == first+1 {
			return lowBytes(64), write
		}
	}
	if i == first {
		if factor := wideningFactor(base); factor != 0 {
			dst, _ := in.Args[0].(x86.Reg)
			_, width := x86Reg(dst, in.Mode)
			return lowBytes(width / factor), write
		}
	}
	scalar := ScalarMoveBits(op)
	if scalar == 0 {
		scalar = ScalarFloatBits(base)
	}
	if scalar == 0 {
		source := i
		if vectorPrefix {
			source -= first
		}
		return vectorSelection(&in, base, source, bits), write
	}
	return scalarMasks(&in, base, i, first, scalar, vectorPrefix)
}

func wideningFactor(op string) int {
	switch op {
	case "PMOVZXBW", "PMOVZXWD", "PMOVZXDQ", "PMOVSXBW", "PMOVSXWD", "PMOVSXDQ",
		"CVTDQ2PD", "CVTUDQ2PD", "CVTPS2PD", "CVTPH2PS":
		return 2
	case "PMOVZXBD", "PMOVZXWQ", "PMOVSXBD", "PMOVSXWQ":
		return 4
	case "PMOVZXBQ", "PMOVSXBQ":
		return 8
	}
	return 0
}

func scalarMasks(in *x86.Inst, base string, i, first, scalar int, vectorPrefix bool) (ByteMask, ByteMask) {
	read, write := lowBytes(128), AllBytes
	input := scalar
	switch base {
	case "CVTSD2SS":
		input = 64
	case "CVTSS2SD":
		input = 32
	}
	if !vectorPrefix {
		_, load := in.Args[1].(x86.Mem)
		write = lowBytes(128)
		if base != "MOVD" && base != "MOVQ" && !(load && (base == "MOVSS" || base == "MOVSD_XMM")) {
			write = lowBytes(scalar)
		}
		return lowBytes(input), write
	}
	if strings.HasPrefix(base, "FM") || strings.HasPrefix(base, "FNM") {
		// Scalar FMA3 preserves the high lanes from its old destination.
		if i > 0 {
			read = lowBytes(input)
		}
		return read, write
	}
	dst, _ := in.Args[0].(x86.Reg)
	if i != first || in.Args[first+1] == nil || dst < x86.X0 || dst > x86.Z31 {
		return lowBytes(input), write
	}
	// Source one also supplies the low lane for binary arithmetic.
	switch base {
	case "MOVSS", "MOVSD", "SQRTSS", "SQRTSD", "RSQRTSS", "RCPSS", "ROUNDSS", "ROUNDSD",
		"CVTSD2SS", "CVTSS2SD", "CVTSI2SS", "CVTSI2SD", "CVTUSI2SS", "CVTUSI2SD":
		read &^= lowBytes(scalar)
	}
	return read, write
}

// ScalarFloatBits gives the scalar precision of a floating-point
// operation without its VEX prefix. Conversions use the result precision.
func ScalarFloatBits(op string) int {
	switch op {
	case "DIVSS", "MINSS", "MAXSS", "SQRTSS", "ROUNDSS", "RCPSS", "RSQRTSS",
		"CVTTSS2SI", "CVTSS2SI", "CVTTSS2USI", "CVTSS2USI", "CVTSI2SS", "CVTUSI2SS", "CVTSD2SS",
		"ADDSS", "SUBSS", "MULSS", "UCOMISS", "COMISS", "CMPSS":
		return 32
	case "DIVSD", "MINSD", "MAXSD", "SQRTSD", "ROUNDSD",
		"CVTTSD2SI", "CVTSD2SI", "CVTTSD2USI", "CVTSD2USI", "CVTSI2SD", "CVTUSI2SD", "CVTSS2SD",
		"ADDSD", "SUBSD", "MULSD", "UCOMISD", "COMISD", "CMPSD_XMM", "CMPSD":
		return 64
	}
	if strings.HasPrefix(op, "FM") || strings.HasPrefix(op, "FNM") {
		switch {
		case strings.HasSuffix(op, "SS"):
			return 32
		case strings.HasSuffix(op, "SD"):
			return 64
		}
	}
	return 0
}

// IndexedLaneBits returns the width selected by an insert or extract immediate.
func IndexedLaneBits(op string) int { return laneBits[op] }

var laneBits = map[string]int{
	"PEXTRB": 8, "VPEXTRB": 8, "PINSRB": 8, "VPINSRB": 8,
	"PEXTRW": 16, "PEXTRW_SSE4": 16, "VPEXTRW": 16, "VPEXTRW_C5": 16, "PINSRW": 16, "VPINSRW": 16,
	"PEXTRD": 32, "VPEXTRD": 32, "EXTRACTPS": 32, "VEXTRACTPS": 32, "PINSRD": 32, "VPINSRD": 32,
	"PEXTRQ": 64, "VPEXTRQ": 64, "PINSRQ": 64, "VPINSRQ": 64,
	"VEXTRACTF128": 128, "VEXTRACTI128": 128, "VINSERTF128": 128, "VINSERTI128": 128,
	"VEXTRACTF32X4": 128, "VEXTRACTI32X4": 128, "VINSERTF32X4": 128, "VINSERTI32X4": 128,
	"VEXTRACTF64X2": 128, "VEXTRACTI64X2": 128, "VINSERTF64X2": 128, "VINSERTI64X2": 128,
	"VEXTRACTF32X8": 256, "VEXTRACTI32X8": 256, "VINSERTF32X8": 256, "VINSERTI32X8": 256,
	"VEXTRACTF64X4": 256, "VEXTRACTI64X4": 256, "VINSERTF64X4": 256, "VINSERTI64X4": 256,
}

// ReadRegisters keeps operand order when several inputs supply equally
// long paths. Inspect uses the same order as the dependency arrows.
func (e *Effects) ReadRegisters(yield func(Register) bool) {
	e.ordered(e.Reads, false, yield)
}

func (e *Effects) WriteRegisters(yield func(Register) bool) {
	e.ordered(e.Writes, true, yield)
}

func (e *Effects) ordered(set RegisterSet, write bool, yield func(Register) bool) {
	emit := func(r Register) bool {
		if !set.Has(r) {
			return true
		}
		set.Remove(r)
		return yield(r)
	}
	// Arithmetic instructions list the result flags before carry.
	if write && set.Has(ZF) {
		for _, r := range [...]Register{e.implicit, ZF, SF, PF, OF, AF, CF} {
			if !emit(r) {
				return
			}
		}
	}
	for r := range set.All {
		if !r.IsFlag() {
			break
		}
		if !emit(r) {
			return
		}
	}
	if !emit(e.implicit) || !emit(e.implicitSecond) {
		return
	}
	for i := range e.Operands {
		op := &e.Operands[i]
		if op.Kind == OperandMemory && e.Address != nil {
			a := e.Address
			if a.PostIndex && !emit(a.Index) {
				return
			}
			if !emit(a.Base) || !emit(a.Index) || !emit(a.Segment) {
				return
			}
		}
		if write && !op.Write || !write && !op.Read {
			continue
		}
		if op.RegisterCount > 1 {
			for j := range op.RegisterCount {
				if !emit(V0 + (op.Register-V0+Register(j))%32) {
					return
				}
			}
		} else if !emit(op.Register) {
			return
		}
	}
	set.All(yield)
}

// ReadsImplicitly distinguishes the accumulator from an explicit
// operand even when they name the same register.
func (e *Effects) ReadsImplicitly(r Register, mask ByteMask) bool {
	if r == NoRegister {
		return false
	}
	if r == e.implicit {
		return e.implicitReadMask&mask != 0
	}
	return r == e.implicitSecond && !e.secondOutputOnly
}

// WritesOperand reports whether the supplied bytes have an explicit
// register destination, including members of ARM64 register lists.
func (e *Effects) WritesOperand(reg Register, mask ByteMask) bool {
	if a := e.Address; a != nil && a.Writeback && a.Base == reg {
		return true
	}
	for _, op := range e.Operands {
		if !op.Write || op.Kind != OperandRegister {
			continue
		}
		if op.Register == reg && mask&^RegisterByte(op.Text) == 0 {
			return true
		}
		if op.RegisterCount > 1 && reg >= V0 && (reg-op.Register)&31 < Register(op.RegisterCount) {
			return true
		}
	}
	return false
}

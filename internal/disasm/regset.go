package disasm

import (
	"math/bits"
	"strconv"
)

// Register identifies a containing register or a flag within a listing.
// X0..X31 denote vector registers on x86 and general registers on ARM64.
type Register uint8

const (
	NoRegister Register = iota
	CF
	ZF
	SF
	OF
	PF
	AF
	DF
	NZCV
	RAX
	RCX
	RDX
	RBX
	RSP
	RBP
	RSI
	RDI
	R8
	R9
	R10
	R11
	R12
	R13
	R14
	R15
	EAX
	ECX
	EDX
	EBX
	ESP
	EBP
	ESI
	EDI
	ES
	CS
	SS
	DS
	FS
	GS
	SP
	K0
	X0            = K0 + 8
	V0            = X0 + 32
	RegisterCount = V0 + 32
)

// Keep the register banks in decoder order.
var registerNames = func() [RegisterCount]string {
	names := [RegisterCount]string{
		"", "CF", "ZF", "SF", "OF", "PF", "AF", "DF", "NZCV",
		"RAX", "RCX", "RDX", "RBX", "RSP", "RBP", "RSI", "RDI",
		"R8", "R9", "R10", "R11", "R12", "R13", "R14", "R15",
		"EAX", "ECX", "EDX", "EBX", "ESP", "EBP", "ESI", "EDI",
		"ES", "CS", "SS", "DS", "FS", "GS", "SP",
	}
	for i := range 32 {
		if i < 8 {
			names[K0+Register(i)] = "K" + strconv.Itoa(i)
		}
		names[X0+Register(i)] = "X" + strconv.Itoa(i)
		names[V0+Register(i)] = "V" + strconv.Itoa(i)
	}
	return names
}()

func (r Register) String() string {
	if r >= RegisterCount {
		return "?"
	}
	return registerNames[r]
}

func (r Register) IsFlag() bool { return r >= CF && r <= NZCV }

// RegisterSet holds whole-register membership. Partial accesses use
// a separate byte mask for each affected register.
type RegisterSet struct{ lo, hi uint64 }

func Registers(regs ...Register) RegisterSet {
	var s RegisterSet
	for _, r := range regs {
		s.Add(r)
	}
	return s
}

func (s RegisterSet) Empty() bool { return s == RegisterSet{} }

func (s *RegisterSet) Add(r Register) {
	switch {
	case r == NoRegister || r >= RegisterCount:
		return
	case r < 64:
		s.lo |= 1 << r
	default:
		s.hi |= 1 << (r - 64)
	}
}

func (s RegisterSet) Has(r Register) bool {
	if r < 64 {
		return s.lo&(1<<r) != 0
	}
	return s.hi&(1<<(r-64)) != 0
}

// All visits each member once, in register ID order.
func (s RegisterSet) All(yield func(Register) bool) {
	for w := s.lo; w != 0; w &= w - 1 {
		if !yield(Register(bits.TrailingZeros64(w))) {
			return
		}
	}
	for w := s.hi; w != 0; w &= w - 1 {
		if !yield(64 + Register(bits.TrailingZeros64(w))) {
			return
		}
	}
}

func (s *RegisterSet) Remove(r Register) {
	if r < 64 {
		s.lo &^= 1 << r
	} else {
		s.hi &^= 1 << (r - 64)
	}
}

package disasm

import (
	"encoding/binary"
	"fmt"
	"strings"

	"github.com/loov/disasm/objfile"
	arm "golang.org/x/arch/arm64/arm64asm"
)

// Scalar Armv8.1 LSE operations missing from x/arch. The size field
// specifies the memory width. Byte and halfword forms use W registers.
type armAtomic struct {
	op, order string
	size      int
	s, t      arm.Reg
	base      arm.RegSP
}

func decodeAtomic(data []byte) (armAtomic, bool) {
	if len(data) < 4 {
		return armAtomic{}, false
	}
	word := binary.LittleEndian.Uint32(data)
	var a armAtomic
	switch {
	case word&0x3fa07c00 == 0x08a07c00: // CAS has acquire at bit 22 and release at bit 15.
		a.op = "CAS"
		a.order = [...]string{"", "L", "A", "AL"}[(word>>21)&2|(word>>15)&1]
	case word&0x3f200c00 == 0x38200000:
		switch (word >> 12) & 15 {
		case 0:
			a.op = "LDADD"
		case 1:
			a.op = "LDCLR"
		case 2:
			a.op = "LDEOR"
		case 3:
			a.op = "LDSET"
		case 8:
			a.op = "SWP"
		default:
			return armAtomic{}, false
		}
		a.order = [...]string{"", "L", "A", "AL"}[(word>>22)&3]
	default:
		return armAtomic{}, false
	}
	a.size = int(word >> 30)
	first := arm.W0
	if a.size == 3 {
		first = arm.X0
	}
	a.s = first + arm.Reg(word>>16&31)
	a.t = first + arm.Reg(word&31)
	a.base = arm.RegSP(arm.X0 + arm.Reg(word>>5&31))
	return a, true
}

func (a armAtomic) listing(pc uint64) objfile.Inst {
	reg := func(r arm.Reg) string {
		if r == arm.WZR || r == arm.XZR {
			return "ZR"
		}
		return fmt.Sprintf("R%d", r&31)
	}
	base := "RSP"
	if arm.Reg(a.base) != arm.SP {
		base = reg(arm.Reg(a.base))
	}
	op := a.op + a.order + [...]string{"B", "H", "", ""}[a.size]
	goOp := strings.Replace(a.op, "LDSET", "LDOR", 1) + a.order + [...]string{"B", "H", "W", "D"}[a.size]
	return objfile.Inst{Addr: pc, Len: 4, Op: op,
		Text: fmt.Sprintf("%s %s, (%s), %s", goOp, reg(a.s), base, reg(a.t)),
		GNU:  strings.ToLower(fmt.Sprintf("%s %s, %s, [%s]", op, a.s, a.t, a.base))}
}

// CAS returns the old memory value in the compare register.
func (a armAtomic) writesFirst() bool { return a.op == "CAS" }

func (a armAtomic) effects() *Effects {
	base := armBase(a.base)
	e := &Effects{Load: true, Store: true, Address: &Address{Base: base}}
	bits := 8 << a.size
	operand := func(r arm.Reg, read, write bool) Operand {
		reg, width := armRegister(r)
		e.touch(reg, when(read, lowBytes(bits)), when(write, AllBytes))
		return Operand{Kind: OperandRegister, Register: reg, Text: r.String(), Bits: width, Read: read, Write: write}
	}
	cas := a.writesFirst()
	if cas {
		e.Partial = "The store only occurs if the comparison succeeds."
	}
	e.Operands = []Operand{
		operand(a.s, true, cas), operand(a.t, cas, !cas),
		{Kind: OperandMemory, Text: "[" + a.base.String() + "]", Bits: bits, Read: true, Write: true},
	}
	e.access(base, true, false)
	return e
}

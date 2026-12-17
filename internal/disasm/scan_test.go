package disasm

import (
	"encoding/binary"
	"testing"

	arm "golang.org/x/arch/arm64/arm64asm"
	x86 "golang.org/x/arch/x86/x86asm"
)

func TestIndexTransfers(t *testing.T) {
	var stack armStackRegs
	for _, op := range []arm.Op{arm.BL, arm.BLR, arm.B, arm.CBZ, arm.CBNZ, arm.TBZ, arm.TBNZ, arm.ADR, arm.LDR} {
		if stack.keep(arm.Inst{Op: op}) != (op != arm.ADR && op != arm.LDR) {
			t.Errorf("unexpected transfer classification for %s", op)
		}
	}
	for _, op := range []x86.Op{x86.CALL, x86.JMP, x86.JE, x86.JNE, x86.LEA} {
		var aliases bool
		if x86IndexRow(x86.Inst{Op: op}, &aliases) != (op != x86.LEA) {
			t.Errorf("unexpected transfer classification for %s", op)
		}
	}
}

func TestIndexStackAliases(t *testing.T) {
	var regs armStackRegs
	for _, tc := range []struct {
		op   arm.Op
		args arm.Args
		keep bool
	}{
		{arm.ADD, arm.Args{arm.RegSP(arm.X27), arm.RegSP(arm.SP), arm.Imm{}}, true},
		{arm.MOV, arm.Args{arm.X29, arm.RegSP(arm.SP)}, true},
		{arm.LDR, arm.Args{arm.X1, arm.MemImmediate{Base: arm.RegSP(arm.X27)}}, true},
		{arm.STR, arm.Args{arm.X1, arm.MemImmediate{Base: arm.RegSP(arm.X29)}}, true},
		{arm.ADD, arm.Args{arm.W27, arm.W2, arm.W3}, true},
		{arm.ADD, arm.Args{arm.W4, arm.W2, arm.W3}, false},
		{arm.LDP, arm.Args{arm.X1, arm.X2, arm.MemImmediate{Base: arm.RegSP(arm.SP)}}, true},
		{arm.BL, arm.Args{arm.PCRel(4)}, true},
	} {
		if regs.keep(arm.Inst{Op: tc.op, Args: tc.args}) != tc.keep {
			t.Errorf("%s %v: want keep=%v", tc.op, tc.args, tc.keep)
		}
	}
}

func TestARMStackAliases(t *testing.T) {
	decode := func(word uint32) *Effects {
		t.Helper()
		e := DecodeEffects("arm64", binary.LittleEndian.AppendUint32(nil, word))
		if e == nil {
			t.Fatalf("cannot decode %08x", word)
		}
		return e
	}
	for _, tc := range []struct {
		op   string
		word uint32
		keep bool
	}{
		{"CASAL", 0xc8e5fcc7, false}, // returns old value in R5
		{"CASAL", 0xc8e7fcc5, true},  // R5 is the store value
		{"BL", 0x94000004, false},
		{"BLR", 0xd63f0040, false},
		{"LDP", 0xa94018e5, false},
		{"LDP", 0xa94014e6, false},
		{"LDXP", 0xc87f18e5, false},
		{"TST", 0xf24000bf, true},
		{"STR", 0xf90000e5, true},
	} {
		var stack StackScanner
		stack.Access(0, "MOV", decode(0x910003e5)) // MOVD RSP, R5
		stack.Access(0, tc.op, decode(tc.word))
		got := stack.Access(0, "LDR", decode(0xf94000a1)) // MOVD (R5), R1
		if (got.Regs > 0) != tc.keep {
			t.Errorf("%s %08x: %+v", tc.op, tc.word, got)
		}
	}
}

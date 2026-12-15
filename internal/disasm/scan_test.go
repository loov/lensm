package disasm

import (
	"testing"

	arm "golang.org/x/arch/arm64/arm64asm"
)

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

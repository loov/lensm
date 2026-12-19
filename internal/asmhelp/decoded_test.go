package asmhelp

import (
	"encoding/hex"
	"strings"
	"testing"

	"loov.dev/lensm/internal/disasm"
)

func TestDecodedHelpInBothSyntaxes(t *testing.T) {
	for _, tc := range []struct{ arch, encoding, op, goText, native, effect string }{
		{"amd64", "4811d8", "ADC", "ADCQ BX, AX", "adc %rbx,%rax", "RAX + RBX + CF"},
		{"amd64", "4819d8", "SBB", "SBBQ BX, AX", "sbb %rbx,%rax", "RAX - RBX - CF"},
		{"amd64", "480f44ca", "CMOVE", "CMOVE DX, CX", "cmove %rdx,%rcx", "if ZF == 1 then RCX := RDX"},
		{"amd64", "f20f10c1", "MOVSD_XMM", "MOVSD_XMM X1, X0", "movsd %xmm1,%xmm0", "low64(X0) := low64(X1)"},
		{"amd64", "f30f1003", "MOVSS", "MOVSS 0(BX), X0", "movss (%rbx),%xmm0", "zeroExtend([RBX])"},
		{"amd64", "c5f058c2", "VADDPS", "VADDPS X2, X1, X0", "vaddps %xmm2,%xmm1,%xmm0", ""},
		{"arm64", "5f000058", "LDR", "MOVD 2(PC), ZR", "ldr xzr, .+0x8", "discard the result"},
		{"arm64", "5f000018", "LDR", "MOVWU 2(PC), ZR", "ldr wzr, .+0x8", "discard the result"},
		{"arm64", "5f000098", "LDRSW", "MOVW 2(PC), ZR", "ldrsw xzr, .+0x8", "discard the result"},
		{"arm64", "40000058", "LDR", "MOVD 2(PC), R0", "ldr x0, .+0x8", "memory[PC + 8]"},
		{"arm64", "40000098", "LDRSW", "MOVW 2(PC), R0", "ldrsw x0, .+0x8", "signExtend32(memory[PC + 8])"},
		{"arm64", "c700e5f8", "LDADDAL", "LDADDALD R5, (R6), R7", "ldaddal x5, x7, [x6]", "memory[X6] := old + X5; X7 := old"},
		{"arm64", "c7fce588", "CASAL", "CASALW R5, (R6), R7", "casal w5, w7, [x6]", "if old == W5 then memory[X6] := W7; W5 := old"},
		{"arm64", "c710e538", "LDCLRALB", "LDCLRALB R5, (R6), R7", "ldclralb w5, w7, [x6]", "old &^ low8(W5); W7 := zeroExtend(old)"},
		{"arm64", "5f4103d5", "MSR", "MSR $1, DIT", "msr dit, #1", "DIT := 1"},
		{"arm64", "fd7bc1a8", "LDP", "LDP.P 16(RSP), (R29, R30)", "ldp x29, x30, [sp], #16", "X29, X30 := pair(memory[SP]); SP := SP + 16"},
		{"arm64", "fd7bbfa9", "STP", "STP.W (R29, R30), -16(RSP)", "stp x29, x30, [sp, #-16]!", "SP := SP - 16; memory[SP] := pair(X29, X30)"},
		{"arm64", "200c028b", "ADD", "ADD R2<<3, R1, R0", "add x0, x1, x2, lsl #3", "X1 + (X2 * 8)"},
	} {
		t.Run(tc.op, func(t *testing.T) {
			b, err := hex.DecodeString(tc.encoding)
			if err != nil {
				t.Fatal(err)
			}
			ix := disasm.Inst{Text: tc.goText, NativeText: tc.native, Mnemonic: tc.op, Effects: disasm.DecodeEffects(tc.arch, b)}
			for _, native := range []bool{false, true} {
				h, ok := ForDecoded(tc.arch, ix, native)
				if !ok || h.Description == "" || h.Note != "" || strings.Contains(h.Description, "String to String") || !strings.Contains(h.Explanation, tc.effect) {
					t.Errorf("native=%v got %+v, want %q", native, h, tc.effect)
				}
			}
		})
	}
}

func TestVectorAddHelp(t *testing.T) {
	ix := disasm.Inst{Text: "VADD V5.H8, V18.H8, V9.H8", NativeText: "add v9.8h, v18.8h, v5.8h", Mnemonic: "ADD", Effects: disasm.DecodeEffects("arm64", []byte{0x49, 0x86, 0x65, 0x4e})}
	for _, native := range []bool{false, true} {
		h, ok := ForDecoded("arm64", ix, native)
		if !ok || h.Description != "Add corresponding lanes." || h.Note != "" {
			t.Fatal(h)
		}
	}
}

func TestAddressAndBranchHelp(t *testing.T) {
	for _, tc := range []struct {
		arch, text, want string
		native           bool
	}{
		{"arm64", "ldr d0, [x0,x2,lsl #3]", "d0 := memory[x0 + x2 * 8]", true},
		{"arm64", "str x3, [x0,w2,sxtw #3]", "memory[x0 + int32(w2) * 8] := x3", true},
		{"arm64", "ldr w3, [sp,w2,uxtw #2]", "w3 := memory[sp + uint32(w2) * 4]", true},
		{"arm64", "ldr w3, [sp,w2,sxtw]", "w3 := memory[sp + int32(w2)]", true},
		{"arm64", "MOVD (R0)(R2<<3), R3", "R3 := memory[R0 + R2 * 8]", false},
		{"arm64", "add x0, x1, x2, lsl #20", "x0 := x1 + (x2 << 20)", true},
		{"arm64", "MOVD.P 48(RSP), R30", "R30 := memory[RSP]; RSP := RSP + 48", false},
		{"arm64", "MOVD.W R30, -48(RSP)", "RSP := RSP - 48; memory[RSP] := R30", false},
		{"arm64", "MOVD 48(RSP), R30", "R30 := memory[RSP + 48]", false},
		{"riscv64", "blt x12,x13,20 <f>", "if x12 < x13, PC := 20 <f>", true},
		{"riscv64", "jal x5,28328 <f>", "PC := 28328 <f>, x5 := return address", true},
		{"riscv64", "beqz x5,28", "if x5 == 0, PC := 28", true},
		{"riscv64", "addi x2,x2,-32", "x2 := x2 + -32", true},
		{"riscv64", "ADDI $-32, X2, X2", "X2 := X2 + -32", false},
	} {
		fn := ForInstruction
		if tc.native {
			fn = ForNative
		}
		h, ok := fn(tc.arch, "", tc.text)
		if !ok || h.Explanation != tc.want {
			t.Errorf("%s: %+v", tc.text, h)
		}
	}
}

func TestARMSignedMoves(t *testing.T) {
	for _, tc := range []struct{ text, width string }{
		{"MOVBS (R1), R11", "byte"},
		{"MOVHS 0x1a(R13), R0", "halfword"},
	} {
		h, ok := ForInstruction("arm", "", tc.text)
		if !ok || h.Note != "" || !strings.Contains(h.Description, "Sign-extend a "+tc.width) {
			t.Errorf("%s: %+v", tc.text, h)
		}
	}
}

func TestRISCVExtensions(t *testing.T) {
	for _, tc := range []struct{ op, goText, native, want string }{
		{"LR.D.AQ", "LRD (X10), X31", "lr.d.aq x31,(x10)", "reserve"},
		{"SC.W.RL", "SCW X13, (X10), X16", "sc.w.rl x16,x13,(x10)", "success"},
		{"ADDIW", "ADDIW $-1, X31, X31", "addiw x31,x31,-1", "sign-extend"},
		{"VSRL.VI", "VSRLVI $16, V12, V12", "vsrl.vi v12,v12,16", "zero fill"},
		{"VXOR.VV", "VXORVV V31, V4, V4", "vxor.vv v4,v4,v31", "exclusive OR"},
		{"VADD.VV", "VADDVV V27, V11, V11", "vadd.vv v11,v11,v27", "Add"},
		{"VSE8.V", "VSE8V V24, (X9)", "vse8.v v24,(x9)", "Store"},
		{"FCVT.D.L", "FCVTDL X10, F9", "fcvt.d.l f9,x10", "to double precision"},
		{"FCVT.L.D", "FCVTLD F9, X12", "fcvt.l.d x12,f9", "to a signed 64-bit integer"},
	} {
		ix := disasm.Inst{Text: tc.goText, NativeText: tc.native, Mnemonic: tc.op}
		for _, native := range []bool{false, true} {
			h, ok := ForDecoded("riscv64", ix, native)
			if !ok || !strings.Contains(h.Description, tc.want) || h.Note != "" {
				t.Fatal(tc, h)
			}
		}
	}
}

func TestUnarySource(t *testing.T) {
	for _, tc := range []struct {
		arch, encoding, op string
		goText, native     string
		wantGo, wantNative string
	}{
		{"arm64", "e00301cb", "NEG", "NEG R1, R0", "neg x0, x1", "R0 := -R1", "x0 := -x1"},
		{"arm64", "e97f6daa", "MVN", "MVN R13>>31, R9", "mvn x9, x13, lsr #31", "R9 := ^(R13>>31)", "x9 := ^(x13 >> 31)"},
		{"amd64", "48f7d8", "NEG", "NEGQ AX", "neg %rax", "AX := -AX", "%rax := -%rax"},
	} {
		b, err := hex.DecodeString(tc.encoding)
		if err != nil {
			t.Fatal(err)
		}
		ix := disasm.Inst{Text: tc.goText, NativeText: tc.native, Mnemonic: tc.op, Effects: disasm.DecodeEffects(tc.arch, b)}
		for native, want := range map[bool]string{false: tc.wantGo, true: tc.wantNative} {
			h, ok := ForDecoded(tc.arch, ix, native)
			if !ok || h.Explanation != want {
				t.Errorf("%s native=%v got %q want %q", tc.op, native, h.Explanation, want)
			}
		}
	}
}

func TestDecodedX86SharedMnemonic(t *testing.T) {
	for _, tc := range []struct{ op, goText, native, desc string }{
		{"PEXT", "PEXTQ DX, CX, AX", "pext %rdx,%rcx,%rax", "Parallel Bits Extract"},
		{"PTEST", "PTEST X0, X1", "ptest %xmm0,%xmm1", "Logical Compare"},
		{"SUBPS", "SUBPS X0, X1", "subps %xmm0,%xmm1", "Subtract Packed Single Precision"},
	} {
		ix := disasm.Inst{Mnemonic: tc.op, Text: tc.goText, NativeText: tc.native}
		for _, native := range []bool{false, true} {
			if h, ok := ForDecoded("amd64", ix, native); !ok || !strings.Contains(h.Description, tc.desc) {
				t.Errorf("%s native=%v: %q", tc.op, native, h.Description)
			}
		}
	}
}

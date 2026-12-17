package cpucost

import (
	"testing"

	"loov.dev/lensm/internal/asmhelp"
	"loov.dev/lensm/internal/disasm"
)

func TestMeasure(t *testing.T) {
	for _, tc := range []struct{ bytes, op, form string }{
		{"\xc5\xf0\x58\xc2", "VADDPS", "VADDPS (XMM, XMM, XMM)"},
		{"\xf0\x48\x01\x03", "ADD", "ADD_LOCK (M64, R64)"},
		{"\x48\x83\xc0\x01", "ADD", "ADD (R64, I8)"},
		{"\x48\x05\x01\x00\x00\x00", "ADD", "ADD (RAX, I32)"},
		{"\x48\x81\xc0\x01\x00\x00\x00", "ADD", "ADD (R64, I32)"},
		{"\x48\x81\xc0\x00\x00\x00\x00", "ADD", "ADD (R64, I32)"},
		{"\x48\xd1\xe0", "SHL", "SHL (R64, 1)"},
		{"\x48\xc1\xe0\x01", "SHL", "SHL (R64, I8)"},
		{"\x48\x0f\xba\xe0\x03", "BT", "BT (R64, I8)"},
		{"\x00\xd8", "ADD", "ADD_00 (R8l, R8l)"},
		{"\x02\xe3", "ADD", "ADD_02 (R8h, R8l)"},
		{"\x48\x8d\x03", "LEA", "LEA_B (R64)"},
		{"\x48\x8d\x44\x4b\x01", "LEA", "LEA_B_IS_D8 (R64)"},
		{"\x48\x8d\x4c\x24\x00", "LEA", "LEA_B_D8 (R64)"},
		{"\x48\x8d\x05\x00\x00\x00\x00", "LEA", "LEA_R_D32 (R64)"},
		{"\x48\x01\x03", "ADD", "ADD (M64, R64)"},
		{"\x48\x03\x03", "ADD", "ADD (R64, M64)"},
		{"\xf2\x0f\x58\xd0", "ADDSD", "ADDSD (XMM, XMM)"},
		{"\x48\x89\x44\x24\x10", "MOV", "MOV (M64, R64)"},
		{"\x48\xa3\x10\x00\x00\x00\x00\x00\x00\x00", "MOV", "MOV (Moffs64, RAX)"},
		{"\xe9\x01\x00\x00\x00", "JMP", "JMP (Rel32)"},
	} {
		ix := disasm.Inst{Mnemonic: tc.op, Effects: disasm.DecodeEffects("amd64", []byte(tc.bytes))}
		if p, ok := Measure("", "amd64", ix); !ok || p.Form != tc.form {
			t.Errorf("%x matched %q, want %q", tc.bytes, p.Form, tc.form)
		}
	}
}

func TestZeroing(t *testing.T) {
	for _, tc := range []struct {
		mask byte
		want int
	}{
		{0x49, 5},
		{0xc9, 4},
	} {
		e := disasm.DecodeEffects("amd64", []byte{0x62, 0xf1, 0x74, tc.mask, 0x58, 0xc2})
		p, ok := Measure("SKX", "amd64", disasm.Inst{Mnemonic: "VADDPS", Effects: e})
		if !ok || p.Latency != tc.want {
			t.Errorf("%x matched %q at %d cycles, want %d", tc.mask, p.Form, p.Latency, tc.want)
		}
	}
}

func TestPerfForNative(t *testing.T) {
	// ADD reg,reg and ADD reg,mem differ several-fold; the operand matcher
	// must pick the right form, not an aggregate.
	regReg, ok := PerfForNative("amd64", "ADD", "add %rax,%rbx")
	if !ok || regReg.Uops != 1 {
		t.Fatalf("add reg,reg = %+v ok=%v, want 1 uop", regReg, ok)
	}
	memDst, ok := PerfForNative("amd64", "ADD", "addq %rax,(%rbx)")
	if !ok || memDst.Uops <= regReg.Uops {
		t.Fatalf("add reg,mem = %+v ok=%v, want more uops than reg,reg", memDst, ok)
	}
	if memDst.Form != "ADD (M64, R64)" {
		t.Errorf("add reg,mem matched form %q, want ADD (M64, R64)", memDst.Form)
	}

	imm, ok := PerfForNative("amd64", "ADD", "addq $0x8,%rsp")
	if !ok || imm.Uops != 1 {
		t.Fatalf("add imm,reg = %+v ok=%v, want 1 uop", imm, ok)
	}

	// LEA forms encode the address mode in the variant name, not the operand
	// list; the count-mismatch penalty must still let them match.
	if _, ok := PerfForNative("amd64", "LEA", "leaq 0x8(%rsp),%rdi"); !ok {
		t.Error("lea did not match any form")
	}

	// Shift-by-CL is much slower than shift-by-immediate; the CL register
	// must be matched by name.
	byCL, ok1 := PerfForNative("amd64", "SHL", "shlq %cl,%rax")
	byImm, ok2 := PerfForNative("amd64", "SHL", "shlq $0x3,%rax")
	if !ok1 || !ok2 || byCL.TP <= byImm.TP {
		t.Errorf("shl cl = %+v (%v), shl imm = %+v (%v); want cl slower", byCL, ok1, byImm, ok2)
	}

	if _, ok := PerfForNative("arm64", "ADD", "add x0, x1, x2"); ok {
		t.Error("arm64 must report no perf data")
	}

	if p, ok := PerfForNative("amd64", "DIVSD", "divsd %xmm1,%xmm0"); !ok || p.SerialCycles() < 4 {
		t.Errorf("divsd = %+v ok=%v, want serial cycles >= throughput 4", p, ok)
	}
}

func TestCPUSelection(t *testing.T) {
	const add = "add %rax,%rbx"
	adl, ok := PerfForCPU("", "amd64", "ADD", add)
	skl, found := PerfForCPU("SKL", "amd64", "ADD", add)
	if !ok || !found || adl.Arch != "ADL-P" || skl.Arch != "SKL" || adl.Ports == skl.Ports || adl.TP == skl.TP {
		t.Fatalf("default %+v, Skylake %+v", adl, skl)
	}
	if _, ok := PerfForCPU("unknown", "amd64", "ADD", add); ok {
		t.Fatal("unknown CPU returned a measurement")
	}
	for _, help := range []func(string, string, string, string) (asmhelp.Help, bool){asmhelp.ForNativeCPU, asmhelp.ForInstructionCPU} {
		h, ok := help("ZEN4", "amd64", "ADD", add)
		if !ok || len(h.Ports) != 0 {
			t.Errorf("Zen 4 has no ADD port measurements, got %+v", h)
		}
	}
}

func TestOperandTiming(t *testing.T) {
	for _, tc := range []struct {
		op, code  string
		lat, uops int
	}{
		{"MOV", "\x48\x8b\x03", 5, 1},
		{"CMP", "\x48\x3b\x03", 6, 2},
		{"MOV", "\x48\x89\x03", 0, 2},
		{"MOV", "\x48\x89\x04\x0b", 12, 2},
		{"MOV", "\x48\x89\xd8", 0, 0},
		{"MOV", "\x48\x89\xc0", 1, 1},
		{"XOR", "\x31\xc0", 0, 0},
		{"XOR", "\x31\xd8", 2, 1},
	} {
		p, ok := Measure("ADL-P", "amd64", disasm.Inst{Mnemonic: tc.op, Effects: disasm.DecodeEffects("amd64", []byte(tc.code))})
		if !ok || !p.HasLatency || p.Latency != tc.lat || p.Uops != tc.uops {
			t.Errorf("%x: %+v", tc.code, p)
		}
	}
	if p, ok := PerfForNative("amd64", "XOR", "xor %eax,%eax"); !ok || p.TP != 0.17 || p.Ports != "" || p.SerialCycles() != 0 {
		t.Fatal(p)
	}
}

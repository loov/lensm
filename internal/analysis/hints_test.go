package analysis

import (
	"strings"
	"testing"

	"loov.dev/lensm/internal/disasm"
)

func TestOptimizationHints(t *testing.T) {
	for _, tc := range []struct {
		ops  []string
		enc  []string
		want string
	}{
		{[]string{"MOV"}, []string{"4889c0"}, "Self-copy"},
		{[]string{"MOV"}, []string{"89c0"}, ""},
		{[]string{"MOV"}, []string{"88c4"}, ""},
		{[]string{"MOV", "MOV"}, []string{"48890424", "488b0c24"}, "Stack round trip"},
		{[]string{"MOV", "MOV", "MOV"}, []string{"48890424", "488910", "488b0c24"}, ""},
		{[]string{"MULSD", "ADDSD"}, []string{"f20f59c1", "f20f58d0"}, "Multiply then add"},
		{[]string{"MULSD", "ADDSD"}, []string{"f20f59c1", "f20f58c0"}, ""},
		{[]string{"VMULSD", "VADDSD"}, []string{"c5f359c2", "c5fb58c0"}, ""},
		{[]string{"MULSD", "MOV", "ADDSD"}, []string{"f20f59c1", "f30f10c3", "f20f58d0"}, ""},
		{[]string{"VMULPS", "VADDPS"}, []string{"c5f059c2", "c5fc58dc"}, ""},
		{[]string{"MULSD", "ADDSS"}, []string{"f20f59c1", "f30f58d0"}, ""},
		{[]string{"MULSD", "ADDSD"}, []string{"f20f59c1", "f20f58d3"}, ""},
	} {
		rows := decodedRows(t, "amd64", tc.enc...)
		for i := range rows {
			rows[i].Mnemonic = tc.ops[i]
		}
		f := New(&disasm.Code{Arch: "amd64", Insts: rows})
		if h := f.OptimizationHint("SKL", len(rows)-1); h.Title != tc.want {
			t.Errorf("%v: %+v", tc.enc, h)
		}
		if got := f.Observations(nil, "SKL", PerformanceFilter{MarkedOnly: true}); len(got) != 0 {
			t.Fatal(got)
		}
	}
}

func TestLoopHintChangesCPU(t *testing.T) {
	rows := decodedRows(t, "amd64", "f20f58c1", "75fa")
	rows[0].Mnemonic, rows[0].NativeText = "ADDSD", "addsd %xmm1,%xmm0"
	rows[1].Mnemonic, rows[1].RefOffset = "JNE", -1
	f := New(&disasm.Code{Arch: "amd64", Insts: rows})
	for _, cpu := range []string{"SKL", "ADL-P"} {
		got := f.Observations(nil, cpu, PerformanceFilter{})
		if len(got) != 1 || got[0].Title != "Loop dependency" || !strings.Contains(got[0].Check, cpu) {
			t.Fatalf("%s: %+v", cpu, got)
		}
	}
}

func TestTiedLoopHints(t *testing.T) {
	r := decodedRows(t, "amd64", "f20f58c2", "f20f58cb", "75f6")
	for i := range r {
		r[i].Mnemonic = []string{"ADDSD", "ADDSD", "JNE"}[i]
		r[i].NativeText = []string{"addsd %xmm2,%xmm0", "addsd %xmm3,%xmm1", "jne 0x10"}[i]
	}
	r[2].RefOffset = -2
	f := New(&disasm.Code{Arch: "amd64", Insts: r})
	span, ok := f.LoopAt(0)
	if !ok {
		t.Fatal("missing loop")
	}
	f.LoopStats("", span)
	if n := testing.AllocsPerRun(30, func() { s, _ := f.LoopAt(1); f.LoopStats("", s) }); n != 0 {
		t.Fatalf("warm hover: %g allocations", n)
	}
	for i, reg := range []string{"X0", "X1"} {
		h := f.OptimizationHint("", i)
		if h.Title != "Loop dependency" || !strings.Contains(h.Check, reg) || strings.Count(h.Check, "independent accumulators") != 1 {
			t.Errorf("row %d: %+v", i, h)
		}
	}
}

func TestLoopHintInputs(t *testing.T) {
	for _, tc := range []struct {
		cpu, op, code, name string
		accumulator         bool
	}{
		{"SKL", "ADD", "480300", "RAX", false},
		{"SKL", "ADDSD", "f20f58c0", "X0", false},
		{"ICL", "ADD", "00e0", "AL", true},
	} {
		rows := decodedRows(t, "amd64", tc.code, "ebfa")
		rows[0].Mnemonic = tc.op
		rows[1].Mnemonic, rows[1].RefOffset = "JMP", -1
		f := New(&disasm.Code{Arch: "amd64", Insts: rows})
		h := f.OptimizationHint(tc.cpu, 0)
		if !strings.HasPrefix(h.Check, tc.name+" carries") || strings.Contains(h.Check, "independent accumulators") != tc.accumulator {
			t.Errorf("%s: %+v", tc.code, h)
		}
	}
}

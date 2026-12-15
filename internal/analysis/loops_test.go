package analysis

import (
	"slices"
	"testing"

	"loov.dev/lensm/internal/disasm"
)

func TestLoops(t *testing.T) {
	b := func(n int) disasm.Inst {
		return disasm.Inst{Text: "branch", Effects: &disasm.Effects{Flow: "branch"}, RefOffset: n}
	}
	j := func(n int) disasm.Inst {
		return disasm.Inst{Text: "jump", Effects: &disasm.Effects{Flow: "jump"}, RefOffset: n}
	}
	ret := disasm.Inst{Text: "return", Effects: &disasm.Effects{Flow: "return"}}
	op := disasm.Inst{Text: "op"}
	for _, test := range []struct {
		name string
		code []disasm.Inst
		want []disasm.LineRange
	}{
		{"enter at test", []disasm.Inst{j(3), op, {}, op, b(-3), ret}, []disasm.LineRange{{From: 1, To: 5}}},
		{"nested", []disasm.Inst{op, op, b(-1), op, b(-4), ret}, []disasm.LineRange{{From: 0, To: 5}, {From: 1, To: 3}}},
		{"inner after outer test", []disasm.Inst{op, op, b(-2), op, b(-3), ret}, []disasm.LineRange{{From: 0, To: 5}, {From: 1, To: 5}}},
		{"shared target", []disasm.Inst{op, b(-1), op, b(-3), ret}, []disasm.LineRange{{From: 0, To: 4}}},
		{"outer loop merge", []disasm.Inst{op, b(3), op, j(-3), op, b(-3), ret}, []disasm.LineRange{{From: 0, To: 4}}},
		{"shared exit", []disasm.Inst{b(2), ret, op, j(-2)}, nil},
		{"unreachable", []disasm.Inst{ret, op, j(-1)}, nil},
		{"stack restart", []disasm.Inst{b(2), ret, {Call: "runtime.morestack_noctxt"}, j(-3)}, nil},
		{"out of range", []disasm.Inst{op, b(-4), j(10)}, nil},
		{"self", []disasm.Inst{{PC: 8, RefPC: 8, Text: "JMP", Effects: &disasm.Effects{Flow: "jump"}}}, []disasm.LineRange{{From: 0, To: 1}}},
		{"data address", []disasm.Inst{op, {RefOffset: -1, Effects: &disasm.Effects{Load: true}}}, nil},
	} {
		f := New(&disasm.Code{Insts: test.code})
		for row := range test.code {
			var want disasm.LineRange
			for _, span := range test.want {
				if span.From <= row && row < span.To {
					want = span
				}
			}
			if got, ok := f.LoopAt(row); got != want || ok != (want.To != 0) {
				t.Errorf("%s row %d got %+v %v, want %+v", test.name, row, got, ok, want)
			}
		}
		if got := f.Loops(); !slices.Equal(got, test.want) {
			t.Errorf("%s: got %v, want %v", test.name, got, test.want)
		}
	}
}

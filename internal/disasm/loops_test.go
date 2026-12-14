package disasm

import (
	"slices"
	"testing"
)

func TestLoops(t *testing.T) {
	b := func(n int) Inst { return Inst{Text: "branch", Effects: &Effects{Flow: "branch"}, RefOffset: n} }
	j := func(n int) Inst { return Inst{Text: "jump", Effects: &Effects{Flow: "jump"}, RefOffset: n} }
	ret := Inst{Text: "return", Effects: &Effects{Flow: "return"}}
	op := Inst{Text: "op"}
	for _, test := range []struct {
		name string
		code []Inst
		want []LineRange
	}{
		{"enter at test", []Inst{j(3), op, {}, op, b(-3), ret}, []LineRange{{1, 5}}},
		{"nested", []Inst{op, op, b(-1), op, b(-4), ret}, []LineRange{{0, 5}, {1, 3}}},
		{"inner after outer test", []Inst{op, op, b(-2), op, b(-3), ret}, []LineRange{{0, 5}, {1, 5}}},
		{"shared target", []Inst{op, b(-1), op, b(-3), ret}, []LineRange{{0, 4}}},
		{"outer loop merge", []Inst{op, b(3), op, j(-3), op, b(-3), ret}, []LineRange{{0, 4}}},
		{"shared exit", []Inst{b(2), ret, op, j(-2)}, nil},
		{"unreachable", []Inst{ret, op, j(-1)}, nil},
		{"stack restart", []Inst{b(2), ret, {Call: "runtime.morestack_noctxt"}, j(-3)}, nil},
		{"out of range", []Inst{op, b(-4), j(10)}, nil},
		{"self", []Inst{{PC: 8, RefPC: 8, Text: "JMP", Effects: &Effects{Flow: "jump"}}}, []LineRange{{0, 1}}},
		{"data address", []Inst{op, {RefOffset: -1, Effects: &Effects{Load: true}}}, nil},
	} {
		if got := Loops(test.code); !slices.Equal(got, test.want) {
			t.Errorf("%s: got %v, want %v", test.name, got, test.want)
		}
	}
}

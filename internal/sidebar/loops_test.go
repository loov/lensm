package sidebar

import (
	"slices"
	"strings"
	"testing"

	"loov.dev/lensm/internal/analysis"
	"loov.dev/lensm/internal/disasm"
)

func TestInspectLoop(t *testing.T) {
	body := []disasm.Inst{
		{Text: "load", Size: 4, Effects: &disasm.Effects{Reads: disasm.Registers(disasm.X0+1, disasm.X0+2), Writes: disasm.Registers(disasm.X0 + 3), Load: true}},
		{},
		{Text: "add", Size: 4, Effects: &disasm.Effects{Reads: disasm.Registers(disasm.X0+3, disasm.X0+2), Writes: disasm.Registers(disasm.X0 + 2), Undefined: disasm.Registers(disasm.NZCV)}},
		{Text: "spill", Size: 4, Effects: &disasm.Effects{Store: true}, Marks: disasm.MarkSpill},
		{Text: "branch", Size: 4, RefOffset: -4, Effects: &disasm.Effects{Flow: "branch"}},
	}
	body[0].PC, body[2].PC = 0x40, 0x44
	got := analysis.LoopStatsFor(body, disasm.LineRange{From: 0, To: len(body)})
	if got.Instructions != 4 || got.Bytes != 16 || got.Loads != 1 || got.Stores != 1 || got.Branches != 1 || !strings.Contains(loopSummary(got), "Spills  1") {
		t.Fatalf("loop %+v", got)
	}
	if len(got.Carried) != 1 {
		t.Fatal(got.Carried)
	}
	v := got.Carried[0]
	want := []analysis.LoopRead{{Row: 0, Mask: disasm.AllBytes}, {Row: 2, Mask: disasm.AllBytes}}
	if v.Register != disasm.X0+2 || v.Writer != 2 || !slices.Equal(v.Reads, want) {
		t.Fatal(v)
	}
	for _, effects := range []*disasm.Effects{nil, {Flow: "call"}, {Flow: "branch"}} {
		body[3].Effects = effects
		if got := analysis.LoopStatsFor(body, disasm.LineRange{From: 0, To: len(body)}); got.Linear || len(got.Carried) > 0 {
			t.Errorf("inferred dependencies across %v", effects)
		}
	}
}

func TestThroughputText(t *testing.T) {
	stats := analysis.LoopStats{Linear: true, Throughput: analysis.LoopThroughput{CPU: "SKL", Pressure: 1.5, Group: "01", Recurrence: 3, Register: disasm.RAX, Incomplete: true}}
	text := throughputText(stats)
	for _, want := range []string{"3 cycles/iteration", "SKL", "partial", "Ports 01", "RAX"} {
		if !strings.Contains(text, want) {
			t.Fatal(text)
		}
	}
}

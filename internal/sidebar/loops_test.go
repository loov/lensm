package sidebar

import (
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
	got := analysis.LoopStatsFor(body, disasm.LineRange{From: 0, To: len(body)})
	if got.Instructions != 4 || got.Bytes != 16 || got.Loads != 1 || got.Stores != 1 || got.Branches != 1 || !strings.Contains(loopSummary(got), "Spills  1") || got.Carried != disasm.Registers(disasm.X0+2) {
		t.Fatalf("loop %+v", got)
	}
	for _, effects := range []*disasm.Effects{nil, {Flow: "call"}, {Flow: "branch"}} {
		body[3].Effects = effects
		if got := analysis.LoopStatsFor(body, disasm.LineRange{From: 0, To: len(body)}); got.Linear || !got.Carried.Empty() {
			t.Errorf("inferred dependencies across %v", effects)
		}
	}
}

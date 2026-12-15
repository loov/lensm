package main

import (
	"loov.dev/lensm/internal/analysis"

	"slices"
	"strings"
	"testing"

	"loov.dev/lensm/internal/codeview"
	"loov.dev/lensm/internal/disasm"
	"loov.dev/lensm/internal/pprof"
)

func TestInspectLoop(t *testing.T) {
	body := []disasm.Inst{
		{Text: "load", Size: 4, Effects: &disasm.Effects{Reads: []string{"X1", "X2"}, Writes: []string{"X3"}, Load: true}},
		{},
		{Text: "add", Size: 4, Effects: &disasm.Effects{Reads: []string{"X3", "X2"}, Writes: []string{"X2"}, Undefined: []string{"NZCV"}}},
		{Text: "spill", Size: 4, Effects: &disasm.Effects{Store: true}, Marks: disasm.MarkSpill},
		{Text: "branch", Size: 4, RefOffset: -4, Effects: &disasm.Effects{Flow: "branch"}},
	}
	got := analysis.LoopStatsFor(body, disasm.LineRange{From: 0, To: len(body)})
	if got.Instructions != 4 || got.Bytes != 16 || got.Loads != 1 || got.Stores != 1 || got.Branches != 1 || !strings.Contains(loopSummary(got), "Spills  1") || !slices.Equal(got.Carried, []string{"X2"}) {
		t.Fatalf("loop %+v", got)
	}
	for _, effects := range []*disasm.Effects{nil, {Flow: "call"}, {Flow: "branch"}} {
		body[3].Effects = effects
		if got := analysis.LoopStatsFor(body, disasm.LineRange{From: 0, To: len(body)}); got.Linear || len(got.Carried) > 0 {
			t.Errorf("inferred dependencies across %v", effects)
		}
	}
}

func TestLoopSelection(t *testing.T) {
	branch := &disasm.Effects{Flow: "branch"}
	code := &disasm.Code{Arch: "arm64", Insts: []disasm.Inst{
		{Text: "A", PC: 16, Effects: &disasm.Effects{}},
		{Text: "B", PC: 20, Effects: branch, RefOffset: -1},
		{},
		{Text: "C", PC: 24, Effects: &disasm.Effects{}},
		{Text: "D", PC: 28, Effects: branch, RefOffset: -1},
		{Text: "failure", PC: 32, Marks: disasm.MarkBoundsCheck},
	}}
	ui := FileUI{Navigation: Navigation{CodeTabs: []*CodeTab{newCodeTab(navigationTestFunc("f"), false)}}}
	ui.activeCode().Code = code
	ui.ShowNativeAsm.Value = true
	p := &ui.Loops
	ui.Profile = &pprof.Profile{Flat: map[uint64]int64{16: 3, 24: 2, 28: 5}, Total: 10}
	p.update(ui.activeCode().Analysis(), ui.Profile)
	if len(p.rows) != 2 || p.rows[0].flat != 7 || !strings.Contains(loopSummary(p.stats), "Bounds checks  1") {
		t.Fatalf("loops %+v", p)
	}
	ui.selectLoop(0)
	sel := ui.activeCode().Selection
	if from, to, ok := sel.Range(); !ok || from != 3 || to != 4 || sel.View != codeview.ViewNativeAsm {
		t.Fatal(sel)
	}
	if flat, tip := ui.loopInfo(0, 1, false); flat != 3 || tip != "" {
		t.Fatalf("label got %d, %q", flat, tip)
	}
	if _, tip := ui.loopInfo(0, 1, true); !strings.Contains(tip, "30.0% flat samples") || !strings.Contains(tip, "2 instructions") || strings.Contains(tip, "Bounds checks") {
		t.Fatalf("wrong loop on hover: %q", tip)
	}
	if p.current != 0 || !p.stats.BoundsExit || ui.activeCode().Selection != sel {
		t.Fatal("hover changed the sidebar or assembly selection")
	}
	if flat, tip := ui.loopInfo(0, 4, true); flat != 0 || tip != "" {
		t.Fatal("jump outside loop got a label or tooltip")
	}
	ui.Profile = nil
	if flat, tip := ui.loopInfo(0, 1, true); flat != 0 || strings.Contains(tip, "samples") || !strings.Contains(tip, "2 instructions") {
		t.Fatalf("hover after clearing profile got %d, %q", flat, tip)
	}
	if p.current != 1 {
		t.Fatal("profile change lost current loop")
	}
	ui.ShowGoAsm.Value = true
	ui.selectLoop(0)
	if got := ui.activeCode().Selection; got.View != codeview.ViewGoAsm || got.Anchor != 0 || got.Head != 1 {
		t.Fatal(got)
	}
}

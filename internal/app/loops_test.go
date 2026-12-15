package app

import (
	"loov.dev/lensm/internal/comments"

	"strings"
	"testing"

	"loov.dev/lensm/internal/codeview"
	"loov.dev/lensm/internal/disasm"
	"loov.dev/lensm/internal/pprof"
)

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
	ui.Profile = &pprof.Profile{Flat: []pprof.Sample{{PC: 16, Value: 3}, {PC: 24, Value: 2}, {PC: 28, Value: 5}}, Total: 10}
	p := ui.loopStyle()
	if p.Count() != 2 {
		t.Fatal("expected two loops")
	}
	if flat, tip := p.Info(3, 4, true); flat != 7 || !strings.Contains(tip, "Bounds checks  1") {
		t.Fatalf("flat %d, tip %s", flat, tip)
	}
	p.Select(0)
	sel := ui.activeCode().Selection
	if from, to, ok := sel.Range(); !ok || from != 3 || to != 4 || sel.View != codeview.ViewNativeAsm {
		t.Fatal(sel)
	}
	if flat, tip := p.Info(0, 1, false); flat != 3 || tip != "" {
		t.Fatalf("label got %d, %q", flat, tip)
	}
	if _, tip := p.Info(0, 1, true); !strings.Contains(tip, "30.0% flat samples") || !strings.Contains(tip, "2 instructions") || strings.Contains(tip, "Bounds checks") {
		t.Fatalf("wrong loop on hover: %q", tip)
	}
	if p.Current != 0 || ui.activeCode().Selection != sel {
		t.Fatal("hover changed the sidebar or assembly selection")
	}
	if flat, tip := p.Info(0, 4, true); flat != 0 || tip != "" {
		t.Fatal("jump outside loop got a label or tooltip")
	}
	ui.Profile = nil
	p = ui.loopStyle()
	if flat, tip := p.Info(0, 1, true); flat != 0 || strings.Contains(tip, "samples") || !strings.Contains(tip, "2 instructions") {
		t.Fatalf("hover after clearing profile got %d, %q", flat, tip)
	}
	if p.Current != 1 {
		t.Fatal("profile change lost current loop")
	}
	ui.ShowGoAsm.Value = true
	p.Select(0)
	if got := ui.activeCode().Selection; got.View != codeview.ViewGoAsm || got.Anchor != 0 || got.Head != 1 {
		t.Fatal(got)
	}
}

func TestRevealHiddenAssembly(t *testing.T) {
	ui := FileUI{}
	ui.ShowSource.Value = true
	var code codeview.UI
	ui.reveal(&code, comments.Coord{View: ui.assemblyView(), PC: 16})
	if !ui.ShowGoAsm.Value || !ui.ShowSource.Value {
		t.Fatal("address jump stayed hidden")
	}
	ui.ShowGoAsm.Value = false
	ui.reveal(&code, comments.Coord{View: comments.ViewNativeAsm, PC: 16})
	if !ui.ShowNativeAsm.Value || ui.ShowGoAsm.Value {
		t.Fatal("native comment stayed hidden")
	}
}

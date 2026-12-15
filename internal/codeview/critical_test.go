package codeview

import (
	"slices"
	"strings"
	"testing"

	"loov.dev/lensm/internal/asmhelp"
	"loov.dev/lensm/internal/disasm"
)

func TestSelectionStats(t *testing.T) {
	insts := []disasm.Inst{
		{Text: "first", Size: 3, Effects: &disasm.Effects{Writes: []string{"A"}}},
		{Text: "second", Size: 2, Effects: &disasm.Effects{Reads: []string{"A"}}},
	}
	ui := Style{UI: &UI{Code: &disasm.Code{Name: "main.f", Arch: "amd64", Insts: insts}}, CPU: "SKL"}
	ui.hl.perf = []instPerf{
		{asmhelp.Perf{Arch: "SKL", Uops: 1, Latency: 2, Ports: "1*p0"}, true},
		{asmhelp.Perf{Arch: "SKL", Uops: 1, Latency: 3, Ports: "1*p0"}, true},
	}
	ui.Selection.Begin(ViewNativeAsm, 1, false)
	ui.updateSelectionStats()
	if ui.inputs != nil {
		t.Fatal("single instruction triggered dependency analysis")
	}
	ui.Selection.Extend(ViewNativeAsm, 0)
	if !ui.updateSelectionStats() || ui.updateSelectionStats() {
		t.Fatal("expected to compute the selection once")
	}
	rows := ui.stats.rows
	if len(rows) != 3 || rows[0].value != "2 instructions · 5 B · 2 uops (SKL)" ||
		rows[1].label != "Critical path" || rows[1].value != "≈5 cycles · 2 instructions" ||
		rows[2].label != "Port demand" || !strings.Contains(rows[2].value, "2.00 cycles") {
		t.Fatalf("selection in Inspect: %+v", rows)
	}
	ui.ShowDependencies = true
	if ui.updateSelectionStats() || !slices.Equal(ui.stats.rows, rows) {
		t.Fatal("toggling arrows changed selection analysis")
	}
	ui.CPU = "ZEN4"
	ui.hl.perf = make([]instPerf, len(insts))
	ui.updateSelectionStats()
	if rows := ui.stats.rows; len(rows) != 2 || rows[1].label != "Longest chain" || strings.Contains(rows[0].value, "SKL") {
		t.Fatalf("stats after CPU change: %+v", rows)
	}
	ui.Selection.View = ViewSource
	if !ui.updateSelectionStats() || len(ui.stats.rows) != 0 {
		t.Fatal("source selection retained assembly stats")
	}
}

func TestSelectionWithoutEffects(t *testing.T) {
	code := &disasm.Code{Arch: "wasm", Insts: []disasm.Inst{{Text: "i32.add", Size: 1}, {Text: "return", Size: 1}}}
	ui := Style{UI: &UI{Code: code}}
	ui.hl.perf = make([]instPerf, len(code.Insts))
	ui.Selection.Begin(ViewGoAsm, 0, false)
	ui.Selection.Extend(ViewGoAsm, 1)
	ui.updateSelectionStats()
	if ui.inputs != nil || len(ui.stats.rows) != 1 || ui.stats.summary != "2 instructions · 2 B" {
		t.Fatalf("expected only the selection summary, got %+v", ui.stats.rows)
	}
}

func TestCriticalPath(t *testing.T) {
	insts := []disasm.Inst{
		{Effects: &disasm.Effects{Writes: []string{"A"}}},
		{Effects: &disasm.Effects{Writes: []string{"B"}}},
		{Effects: &disasm.Effects{Reads: []string{"A", "B"}}},
	}
	inputs := disasm.Dependencies(insts)
	perf := []instPerf{
		{asmhelp.Perf{Latency: 2, Ports: "1*p0"}, true},
		{asmhelp.Perf{Latency: 4, Ports: "2*p01"}, true},
		{asmhelp.Perf{Latency: 3, Ports: "1*p1"}, true},
	}
	p := estimate(insts, inputs, perf, 0, 2)
	if p.cycles != 7 || p.group != "01" || p.pressure != 2 || !slices.Equal(p.rows, []int{1, 2}) {
		t.Fatal(p)
	}
	perf[0].Latency = 0
	if p := estimate(insts, inputs, perf, 0, 2); p.cycles != 0 || p.timed != 2 || len(p.rows) != 2 {
		t.Fatal(p)
	}
	if p := estimate(insts, inputs, perf, 1, 2); p.cycles != 7 || len(p.rows) != 2 {
		t.Fatal(p)
	}
	insts[1].Effects.Flow = "branch"
	if p := estimate(insts, inputs, perf, 0, 2); p.count != 0 {
		t.Fatal(p)
	}
	g := map[string]int{}
	if addPorts(g, "1*p0+2*FP01") || len(g) > 0 {
		t.Fatal(g)
	}
}

func TestZeroIdiomBreaksCriticalPath(t *testing.T) {
	var insts []disasm.Inst
	for _, b := range [][]byte{{0xf3, 0x0f, 0x58, 0xc1}, {0xc5, 0xf8, 0x57, 0xc0}, {0xf3, 0x0f, 0x58, 0xc1}} {
		insts = append(insts, disasm.Inst{Effects: disasm.DecodeEffects("amd64", b)})
	}
	p := estimate(insts, disasm.Dependencies(insts), make([]instPerf, len(insts)), 0, 2)
	if !slices.Equal(p.rows, []int{1, 2}) {
		t.Fatal(p)
	}
}

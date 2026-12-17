package sidebar

import (
	"image"
	"strings"
	"testing"

	"gioui.org/font/gofont"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/text"
	"gioui.org/unit"
	"gioui.org/widget/material"

	"loov.dev/lensm/internal/analysis"
	"loov.dev/lensm/internal/codeview"
	"loov.dev/lensm/internal/disasm"
	"loov.dev/lensm/internal/gui"
	"loov.dev/lensm/internal/pprof"
)

func TestObservations(t *testing.T) {
	code := &disasm.Code{Arch: "arm64", Insts: []disasm.Inst{
		{Text: "STR", PC: 10, Size: 4, Marks: disasm.MarkSpill},
		{},
		{Text: "BL", PC: 14, Size: 4, Marks: disasm.MarkAlloc, File: "dir/main.go", Line: 61},
		{Text: "conditional branch", PC: 18, Size: 4, Marks: disasm.MarkBoundsCheck},
		{Text: "BLR", PC: 22, Size: 4, Effects: &disasm.Effects{Flow: "call", Operands: []disasm.Operand{{Kind: "reg"}}}},
		{Text: "BL", PC: 26, Size: 4, Effects: &disasm.Effects{Flow: "call", Operands: []disasm.Operand{{Kind: "rel"}}}},
		{Text: "load", PC: 30, Size: 4, Effects: &disasm.Effects{Load: true}},
	}}
	var p observationPanel
	p.update(analysis.New(code), nil, "", analysis.PerformanceFilter{})
	if len(p.rows) != 4 || p.rows[0].Title != "Spill" || p.rows[2].Title != "Bounds check" || p.rows[3].Title != "Indirect call" {
		t.Fatalf("static observations %+v", p.rows)
	}
	profile := &pprof.Profile{Total: 100, Flat: []pprof.Sample{{PC: 10, Value: 25}, {PC: 14, Value: 10}, {PC: 30, Value: 40}}, Calls: []pprof.Sample{{PC: 17, Value: 35}, {PC: 18, Value: 1}}}
	p.update(analysis.New(code), profile, "", analysis.PerformanceFilter{})
	if len(p.rows) != 5 || p.rows[0].Row != 6 || p.rows[1].Row != 2 || p.rows[1].Weight() != 35 || p.rows[2].Row != 0 {
		t.Fatalf("ranked observations %+v", p.rows)
	}
	if title, detail := p.label(1); title != "Allocation · 35% in callees" || !strings.Contains(detail, "BL") || !strings.Contains(detail, "main.go:61") {
		t.Errorf("title %s, detail %s", title, detail)
	}
	p.update(analysis.New(code), nil, "", analysis.PerformanceFilter{})
	if len(p.rows) != 4 || p.rows[0].Row != 0 {
		t.Fatal("closed profile still affects observations")
	}
}

func TestObservationReferenceCPU(t *testing.T) {
	code := &disasm.Code{Arch: "amd64", Insts: []disasm.Inst{{Mnemonic: "IDIV", NativeText: "idivw %bx", Text: "IDIVW BX"}}}
	var p observationPanel
	for _, cpu := range []string{"ADL-P", "SKL"} {
		p.update(analysis.New(code), nil, cpu, analysis.PerformanceFilter{})
		if len(p.rows) != 1 || !strings.Contains(p.rows[0].Check, cpu) {
			t.Fatalf("for %s got %+v", cpu, p.rows)
		}
	}
}

func TestStackAddressIsNotAReload(t *testing.T) {
	code := &disasm.Code{Arch: "amd64", Insts: []disasm.Inst{
		{Text: "LEAQ 8(SP), AX", Mnemonic: "LEA", Marks: disasm.MarkReload, Effects: disasm.DecodeEffects("amd64", []byte{0x48, 0x8d, 0x44, 0x24, 8})},
		{Text: "MOVQ 8(SP), AX", Mnemonic: "MOV", Marks: disasm.MarkReload, Effects: disasm.DecodeEffects("amd64", []byte{0x48, 0x8b, 0x44, 0x24, 8})},
	}}
	var p observationPanel
	p.update(analysis.New(code), nil, "", analysis.PerformanceFilter{})
	if len(p.rows) != 1 || p.rows[0].Row != 1 || p.rows[0].Title != "Reload" {
		t.Fatal(p.rows)
	}
}

func TestPerformanceFilters(t *testing.T) {
	code := &disasm.Code{Insts: []disasm.Inst{
		{Text: "call", PC: 1, Marks: disasm.MarkAlloc | disasm.MarkBoundsCheck},
		{Text: "store", PC: 2, Marks: disasm.MarkSpill},
		{Text: "div", PC: 3, Mnemonic: "DIV"},
	}}
	profile := &pprof.Profile{Total: 10, Flat: []pprof.Sample{{PC: 2, Value: 8}, {PC: 3, Value: 2}}}
	var p observationPanel
	filter := analysis.PerformanceFilter{Hidden: disasm.MarkAlloc | disasm.MarkSpill}
	p.update(analysis.New(code), profile, "", filter)
	if len(p.rows) != 2 || p.rows[0].Row != 2 || p.rows[1].Title != "Bounds check" {
		t.Fatal("hidden marks leaked into ranked results", p.rows)
	}
	filter.MarkedOnly = true
	p.update(analysis.New(code), profile, "", filter)
	if len(p.rows) != 1 || p.rows[0].Row != 0 {
		t.Fatal("unmarked results", p.rows)
	}
	filter.Hidden = 0
	p.update(analysis.New(code), profile, "", filter)
	if len(p.rows) != 2 || p.rows[0].Row != 1 || p.rows[1].Title != "Allocation" {
		t.Fatal("stale ranking", p.rows)
	}
}

func TestInspectObservation(t *testing.T) {
	th := material.NewTheme()
	th.Shaper = text.NewShaper(text.WithCollection(gofont.Collection()))
	code := &codeview.UI{SelectedAsm: 2, Code: &disasm.Code{Arch: "arm64", Insts: []disasm.Inst{
		{Text: "NOP"}, {}, {Text: "BL", PC: 8, Marks: disasm.MarkAlloc},
	}}}
	picked := -1
	ui := PerformanceStyle{Performance: new(Performance), Listing: Listing{Theme: gui.NewTheme(th, false), Code: code}, Inspect: func(row int) { picked = row }}
	draw := func() {
		ui.Layout(layout.Context{Ops: new(op.Ops), Metric: unit.Metric{PxPerSp: 1, PxPerDp: 1}, Constraints: layout.Exact(image.Pt(250, 500))})
	}
	draw()
	ui.observations.inspect.Click()
	draw()
	if picked != 2 {
		t.Fatalf("inspected listing row %d", picked)
	}
}

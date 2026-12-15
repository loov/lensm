package codeview

import (
	"image"
	"testing"

	"gioui.org/layout"
	"gioui.org/unit"

	"loov.dev/lensm/internal/disasm"
	"loov.dev/lensm/internal/pprof"
)

func TestCostColumn(t *testing.T) {
	code := &disasm.Code{Arch: "amd64", Insts: []disasm.Inst{
		{Text: "load", Mnemonic: "ADD", NativeText: "add (%rbx),%rax", PC: 10, Size: 3, Effects: disasm.DecodeEffects("amd64", []byte{0x48, 0x03, 0x03})},
		{},
		{Text: "other", PC: 13, Size: 2},
	}}
	state := &UI{Code: code}
	ui := Style{UI: state, CPU: "SKL", ShowNative: true, Profile: &pprof.Profile{Flat: []pprof.Sample{{PC: 10, Value: 5}}, Total: 5}, TextHeight: 12}
	gtx := layout.Context{Metric: unit.Metric{PxPerSp: 1, PxPerDp: 1}, Constraints: layout.Exact(image.Pt(1000, 700))}
	for cost, want := range map[string]float64{"": 0, "latency": 6, "throughput": 0.5, "uops": 2, "size": 3, "memory": 1} {
		ui.Cost = cost
		c := ui.columns(gtx)
		if c.maxCost != want || (c.cost.Width() > 0) != (want > 0) || c.profile.Width() == 0 || c.profile.Max > c.cost.Min {
			t.Errorf("%s: max %v, cost %v, profile %v", cost, c.maxCost, c.cost, c.profile)
		}
		if want > 0 && c.assemblyView(c.cost.Min) != ViewNativeAsm {
			t.Errorf("%s: cost column selected a hidden view", cost)
		}
		_, spacer := ui.cost(1)
		_, other := ui.cost(2)
		if spacer || other != (cost == "size") {
			t.Errorf("%s: missing data counted", cost)
		}
	}
	ui.Selection = TextSelection{View: ViewNativeAsm, Anchor: 0, Head: 2, Active: true}
	if got := selectionSummary(ui.Analysis().Selection(ui.CPU, 0, 2)); got != "2 instructions · 5 B · 2 uops (SKL, 1/2 measured)" {
		t.Errorf("summary = %q", got)
	}
	ui.Cost = "uops"
	ui.UI = &UI{Code: &disasm.Code{Arch: "amd64", Insts: []disasm.Inst{{Text: "NOP", Mnemonic: "NOP", NativeText: "nop"}}}}
	if c := ui.columns(gtx); c.maxCost != 0 || c.cost.Width() == 0 {
		t.Error("a measured zero disappeared")
	}
	ui.Cost = "latency"
	ui.CPU = "unknown"
	if ui.columns(gtx).cost.Width() > 0 {
		t.Fatal("empty lane used space")
	}
	ui.Cost = "size"
	ui.ShowNative = false
	ui.ShowSource = true
	if ui.columns(gtx).cost.Width() > 0 {
		t.Fatal("lane shown without assembly")
	}
}

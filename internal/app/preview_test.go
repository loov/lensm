package app

import (
	"image"
	"testing"
	"time"

	"gioui.org/io/input"
	"gioui.org/io/key"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/unit"
)

// Draw through the same window and input router as TestRender, without a GPU.
func TestPreviewPanels(t *testing.T) {
	const binary = "../../testdata/tinygo/esp32c3.elf"
	for _, tc := range []struct {
		name  string
		panel int
	}{
		{"functions", panelFunctions}, {"comments", panelComments}, {"inspector", panelInspector},
		{"loops", panelLoops}, {"performance", panelPerformance}, {"graph", panelCalls},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ui := NewPreview()
			defer ui.Close()
			opts := Preview{Path: binary, Func: "main.sumInts", Panel: tc.name, Cols: "gnsd", Settings: -1, Row: -1, Through: -1}
			if tc.panel == panelFunctions {
				opts.SortMenu = true
				opts.Compare = binary
			}
			if err := opts.Prepare(t.Context(), ui); err != nil {
				t.Fatal(err)
			}
			var router input.Router
			for i := range 3 {
				gtx := layout.Context{Ops: new(op.Ops), Source: router.Source(), Now: time.Now(), Metric: unit.Metric{PxPerDp: 1, PxPerSp: 1}, Constraints: layout.Exact(image.Pt(1100, 700))}
				if tc.panel == panelInspector {
					switch i {
					case 1:
						gtx.Execute(key.FocusCmd{Tag: ui.activeCode()})
					case 2:
						ui.runMenuItem(gtx, menuFilter)
					}
				}
				ui.Layout(gtx)
				router.Frame(gtx.Ops)
			}
			if ui.side.Panel != tc.panel || ui.activeTab() == nil || ui.activeTab().Name != opts.Func || !ui.activeCode().Loaded() {
				t.Fatalf("panel %d, tab %v", ui.side.Panel, ui.activeTab())
			}
			if tc.panel == panelInspector && !ui.Find.Open {
				t.Fatal("Find left the listing")
			}
			if tc.panel == panelFunctions && (!ui.side.Functions.Sort.Menu.Open || ui.Compare.File == nil) {
				t.Fatal("missing sort menu or comparison")
			}
		})
	}
}

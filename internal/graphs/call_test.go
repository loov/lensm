package graphs

import (
	"image"
	"strings"

	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/unit"
	"gioui.org/widget/material"

	"loov.dev/lensm/internal/gui"
	"loov.dev/lensm/internal/pprof"

	"testing"

	"gioui.org/f32"
)

func TestSegmentDistance(t *testing.T) {
	a, b := f32.Pt(0, 0), f32.Pt(10, 0)
	for _, tc := range []struct {
		p    f32.Point
		want float32
	}{
		{f32.Pt(5, 3), 3},   // beside the middle
		{f32.Pt(-4, 3), 5},  // past the start
		{f32.Pt(13, -4), 5}, // past the end
	} {
		if got := segmentDistance(tc.p, a, b); got != tc.want {
			t.Errorf("distance of %v = %v, want %v", tc.p, got, tc.want)
		}
	}
	if got := segmentDistance(f32.Pt(3, 4), a, a); got != 5 {
		t.Errorf("distance to a point = %v, want 5", got)
	}
}

func TestRebuildSearch(t *testing.T) {
	ui := Style{View: &View{}, Theme: gui.NewTheme(material.NewTheme(), false), Profile: &pprof.Profile{Total: 100, Funcs: map[string]pprof.FuncSamples{"small": {Cum: 2}, "big": {Cum: 98}}}}
	ui.Tools.Find.SetText("small")
	g := &ui.profileGraph
	g.full = true
	for _, share := range []float64{.01, .05, .01} {
		gtx := layout.Context{Ops: new(op.Ops), Metric: unit.Metric{PxPerDp: 1, PxPerSp: 1}, Constraints: layout.Exact(image.Pt(1000, 600))}
		g.minShare = share
		g.build(gtx, ui.Theme, ui.Profile, "")
		ui.layoutGraphTools(gtx, g)
		if g.matches["small"] != (share < .05) || (g.target == "small") != (share < .05) {
			t.Fatal(share, g.matches, g.target)
		}
	}
}

func TestUnchangedProfile(t *testing.T) {
	p := &pprof.Profile{Type: "alloc_space bytes", Total: 10, Stacks: []pprof.Stack{{Funcs: []string{"f"}, Value: 10}}}
	diff, err := p.Minus(p)
	if err != nil {
		t.Fatal(err)
	}
	if diff.CallIndex().Weight("f") != 0 || emptyCalls(diff, "f") == emptyCalls(diff, "absent") {
		t.Fatal("unchanged function reported as absent")
	}
	if got := diff.ValueLabel(diff.Tree().Children[0].Value); got != "10B (100%)" || diff.Label(10) != "+"+got {
		t.Fatal(got)
	}
}

func TestComparisonGraphLabels(t *testing.T) {
	p := &pprof.Profile{Type: "alloc_space bytes", Total: 10, Stacks: []pprof.Stack{{Funcs: []string{"f"}, Value: 10}}}
	diff, err := p.Minus(p)
	if err != nil {
		t.Fatal(err)
	}
	th := gui.NewTheme(material.NewTheme(), false)
	gtx := layout.Context{Ops: new(op.Ops), Metric: unit.Metric{PxPerDp: 1, PxPerSp: 1}, Constraints: layout.Exact(image.Pt(1000, 600))}
	g := callGraph{full: true}
	g.build(gtx, th, diff, "f")
	if g.layout != nil || g.empty != "No change in samples." {
		t.Fatal(g.empty)
	}
	recursive := *p
	recursive.Stacks = []pprof.Stack{{Funcs: []string{"f", "f"}, Value: 10}}
	diff, err = recursive.Minus(p)
	if err != nil {
		t.Fatal(err)
	}
	for _, full := range []bool{false, true} {
		g := callGraph{full: full}
		g.build(gtx, th, diff, "f")
		if g.calls.Weight("f") != 10 || g.graph == nil || !strings.Contains(g.graph.NodeByID["f"].Label, "Recursive +100%") {
			t.Fatal("missing recursive change", full)
		}
	}
	diff.Total = 0
	if diff.Share(-10) != "-10B" || diff.Label(-10) != "-10B" || pprof.Percent(0, 100) != "0%" {
		t.Fatal(diff.Label(-10), diff.Share(-10), pprof.Percent(0, 100))
	}
}

func TestResetProfile(t *testing.T) {
	p := &pprof.Profile{Total: 10, Stacks: []pprof.Stack{{Funcs: []string{"f"}, Value: 10}}}
	ui := Style{View: &View{}, Profile: p, BaseProfile: p}
	ui.Tools.HideRuntime.Value = true
	ui.Tools.Flame = true
	prof := ui.graphProfile()
	ui.flame.tree(prof)
	ui.profileGraph.index(prof)
	ui.calls.index(prof)
	ui.ResetProfile()
	if ui.flame.of != nil || ui.calls.callsOf != nil || ui.profileGraph.callsOf != nil || ui.Tools.diffBase != nil || ui.Tools.diffOf != nil || ui.Tools.viewOf != nil || ui.Tools.view != nil || ui.Tools.diff != nil {
		t.Fatal("retained profile")
	}
	if !ui.Tools.Flame || !ui.Tools.HideRuntime.Value {
		t.Fatal("lost graph preferences")
	}
}

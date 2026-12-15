package codeview

import (
	"testing"

	"gioui.org/f32"
	"gioui.org/layout"

	"loov.dev/lensm/internal/disasm"
)

func TestLoopTipPlacement(t *testing.T) {
	line := loopLine{top: f32.Pt(18, 30), bottom: f32.Pt(38, 350)}
	var gtx layout.Context
	gtx.Constraints.Max.X = 640
	for _, tc := range []struct {
		y             float32
		sidebar, edge int
		left          bool
	}{
		{35, 200, 10, true},  // top stub
		{345, 200, 30, true}, // bottom stub
		{345, 120, 30, true}, // wrap over the narrow sidebar
		{345, 0, 46, false},  // sidebar hidden
	} {
		tip := line.tooltip(tc.y, "loop")
		edge, width, left := tip.column(gtx, tc.sidebar)
		if edge != tc.edge || left != tc.left || width <= 0 ||
			left && edge-width < -tc.sidebar || !left && edge+width > gtx.Constraints.Max.X {
			t.Errorf("%+v: got edge %d width %d left %t", tc, edge, width, left)
		}
	}
}

func TestLoopLineHit(t *testing.T) {
	c := codeColumns{jump: bounds{16, 48}, lineHeight: 18, pad: 18, jumpStep: 10}
	line := loopLine{top: f32.Pt(18, 30), bottom: f32.Pt(18, 150)}
	for _, p := range []f32.Point{f32.Pt(18, 70), f32.Pt(34, 30), f32.Pt(45, 150), f32.Pt(22, 90)} {
		if !line.hit(p, c, false) {
			t.Errorf("missed line at %v", p)
		}
	}
	for _, p := range []f32.Point{f32.Pt(18, 20), f32.Pt(18, 156), f32.Pt(26, 90), f32.Pt(58, 150)} {
		if line.hit(p, c, false) {
			t.Errorf("hit outside line at %v", p)
		}
	}
	line.bottom.X = 38
	if !line.hit(f32.Pt(18, 40), c, true) || !line.hit(f32.Pt(38, 140), c, true) ||
		line.hit(f32.Pt(18, 80), c, true) || line.hit(f32.Pt(38, 100), c, true) {
		t.Fatal("far jump must hit only its two stubs")
	}
}

func TestLoopLabelGap(t *testing.T) {
	var loops loopLines
	line := loopLine{top: f32.Pt(20, 10), bottom: f32.Pt(20, 40)}
	loops.add(1, line, 5)
	line.bottom.Y = 120
	loops.add(1, line, 5)
	// The first arm joins this loop. The next stops short of it,
	// and the third crosses it from the left.
	ends := []f32.Point{f32.Pt(20, 40), f32.Pt(32, 60), f32.Pt(8, 100)}
	if len(loops.labels) != 1 || loops.labels[1].gap(ends) != (bounds{40, 100}) {
		t.Fatalf("shared loop line got labels %v", loops.labels)
	}
}

func TestSelectedLoopLimits(t *testing.T) {
	ui := Style{UI: &UI{Code: &disasm.Code{Insts: []disasm.Inst{{}, {}, {}, {RefOffset: -2}}}},
		LoopInfo: func(header, branch int, details bool) LoopInfo {
			if header != 1 || branch != 3 || !details {
				t.Fatalf("unexpected loop %d..%d", header, branch)
			}
			return LoopInfo{LimitingRows: []int{1}}
		}}
	ui.Selection.Begin(ViewNativeAsm, 3, false)
	ui.Selection.Extend(ViewNativeAsm, 1)
	if header, rows := ui.selectedLoop(); header != 1 || len(rows) != 1 || rows[0] != 1 {
		t.Fatal(header, rows)
	}
	ui.Selection.Extend(ViewNativeAsm, 2)
	if _, rows := ui.selectedLoop(); len(rows) != 0 {
		t.Fatal(rows)
	}
	ui.Selection.Begin(ViewGoAsm, 1, false)
	if _, rows := ui.selectedLoop(); len(rows) != 0 {
		t.Fatal(rows)
	}
}

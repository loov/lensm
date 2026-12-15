package codeview

import (
	"testing"

	"gioui.org/f32"
)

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

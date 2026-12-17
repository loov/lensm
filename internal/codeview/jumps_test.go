package codeview

import (
	"image"
	"testing"

	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/unit"
	"gioui.org/widget/material"

	"loov.dev/lensm/internal/gui"

	"loov.dev/lensm/internal/disasm"
)

func TestLayoutJumps(t *testing.T) {
	code := &disasm.Code{Insts: make([]disasm.Inst, 100)}
	jump := func(from, to int) { code.Insts[from].RefOffset = to - from }
	// Two near jumps to one loop header.
	jump(10, 2)
	jump(12, 2)
	// Two far jumps to one exit.
	jump(5, 90)
	jump(8, 90)
	var layout jumpLayout
	layout.update(code, 40)

	ix := layout.rows
	if ix[10].outgoing != ix[12].outgoing || ix[10].outgoing == 0 {
		t.Errorf("near jumps to one target got columns %d and %d, want one", ix[10].outgoing, ix[12].outgoing)
	}
	if ix[10].far || !ix[5].far || !ix[8].far {
		t.Errorf("far flags: near %v, far %v %v", ix[10].far, ix[5].far, ix[8].far)
	}
	if ix[90].incoming == 0 || ix[5].outgoing == 0 {
		t.Errorf("far stubs got columns %d and %d", ix[5].outgoing, ix[90].incoming)
	}
	// The stubs fit next to the code beside the loop line.
	if layout.columns != 2 {
		t.Errorf("MaxJump = %d, want 2", layout.columns)
	}
	if ix[5].outgoing != 1 {
		t.Errorf("stub at row 5 in column %d, want the innermost", ix[5].outgoing)
	}

	// A taller view draws the long jumps whole.
	layout.update(code, 100)
	ix = layout.rows
	if ix[5].far || ix[90].incoming != 0 {
		t.Errorf("with far 100: RefFar %v, InStack %d", ix[5].far, ix[90].incoming)
	}
	if ix[5].outgoing != ix[8].outgoing {
		t.Errorf("jumps to one exit got columns %d and %d, want one", ix[5].outgoing, ix[8].outgoing)
	}
}

func TestLayoutJumpsTrimmedTarget(t *testing.T) {
	code := &disasm.Code{Insts: make([]disasm.Inst, 10)}
	code.Insts[2].RefOffset = 20
	code.Insts[3].RefOffset = -5
	var layout jumpLayout
	layout.update(code, 40)
	if layout.rows[2].outgoing != 0 || layout.rows[3].outgoing != 0 {
		t.Error("out of range arrows")
	}
	if code.Insts[2].RefOffset != 20 || code.Insts[3].RefOffset != -5 {
		t.Error("layout changed the instructions")
	}
}

func sharedJumpExit() *disasm.Code {
	code := &disasm.Code{Insts: make([]disasm.Inst, 64000)}
	for i := 0; i < len(code.Insts); i += 4 {
		code.Insts[i].RefOffset = len(code.Insts) - 1 - i
	}
	return code
}

func BenchmarkSharedJumpExit(b *testing.B) {
	code := sharedJumpExit()
	for b.Loop() {
		var j jumpLayout
		j.update(code, 40)
	}
}

func BenchmarkDrawSharedJumpExit(b *testing.B) {
	code := sharedJumpExit()
	ui := Style{UI: &UI{Code: code}, Theme: gui.NewTheme(material.NewTheme(), false), ShowGo: true, TextHeight: 12}
	ui.jumps.update(code, 40)
	gtx := layout.Context{Ops: new(op.Ops), Metric: unit.Metric{PxPerDp: 1, PxPerSp: 1}, Constraints: layout.Exact(image.Pt(1200, 600))}
	c := ui.columns(gtx)
	for _, tc := range []struct {
		name string
		row  int
	}{{"top", 0}, {"exit", len(code.Insts) - 10}} {
		b.Run(tc.name, func(b *testing.B) {
			ui.asm.Offset = -float32(tc.row * c.lineHeight)
			for b.Loop() {
				gtx.Ops.Reset()
				ui.layoutAssembly(gtx, c, codeHover{asmIndex: -1}, nil)
			}
		})
	}
}

func TestSharedJumpStubs(t *testing.T) {
	code := &disasm.Code{Insts: make([]disasm.Inst, 100)}
	for _, i := range []int{1, 2, 82, 85} {
		code.Insts[i].RefOffset = 50 - i
	}
	code.Insts[43].RefOffset = 9 // crosses the viewport
	var l jumpLayout
	l.update(code, 10)
	near, arrivals := 0, 0
	for i, sources := range l.visible(49, 51) {
		if sources == nil {
			near++
			if i != 43 {
				t.Errorf("unexpected outgoing jump %d", i)
			}
			continue
		}
		arrivals++
		if len(sources) != 2 || i != sources[1] || i != 2 && i != 85 {
			t.Fatalf("group %d: %v", i, sources)
		}
		if active, _ := jumpHighlight(i, 50, sources, sources[0], nil); !active {
			t.Errorf("hover on %d missed", sources[0])
		}
		if _, related := jumpHighlight(i, 50, sources, -1, []disasm.LineRange{{From: sources[0], To: sources[0] + 1}}); !related {
			t.Errorf("source line on %d missed", sources[0])
		}
	}
	if near != 1 || arrivals != 2 {
		t.Fatalf("near jumps %d, arrivals %d", near, arrivals)
	}
}

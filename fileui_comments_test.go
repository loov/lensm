package main

import (
	"image"
	"testing"
	"time"

	"gioui.org/io/input"
	"gioui.org/io/key"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/text"
	"gioui.org/unit"
	"gioui.org/widget/material"

	"loov.dev/lensm/internal/disasm"
	"loov.dev/lensm/internal/gui"
)

func TestCommentShortcutsStayInEditor(t *testing.T) {
	base := material.NewTheme()
	base.Shaper = text.NewShaper(text.WithCollection(gui.LoadFonts("")))
	base.TextSize = 12
	var r input.Router
	var ops op.Ops
	ui := &FileUI{Theme: gui.NewTheme(base, false), Funcs: gui.NewFilterList[disasm.Func]()}
	ui.Comment.SingleLine = true
	ui.Comment.SetText("some text")
	frame := func(focus bool) {
		ops.Reset()
		gtx := layout.Context{Ops: &ops, Source: r.Source(), Metric: unit.Metric{PxPerSp: 1, PxPerDp: 1}, Now: time.Now(), Constraints: layout.Exact(image.Pt(1000, 700))}
		ui.handleActions(gtx)
		material.Editor(base, &ui.Comment.Editor, "comment").Layout(gtx)
		if focus {
			gtx.Execute(key.FocusCmd{Tag: &ui.Comment.Editor})
		}
		r.Frame(&ops)
	}
	frame(true)
	frame(false)
	s := r.Source()
	if !s.Focused(&ui.Comment.Editor) {
		t.Fatal("setup failed")
	}
	r.Queue(key.Event{Name: key.Name("/"), Modifiers: key.ModShift, State: key.Press})
	frame(false)
	if ui.Shortcuts.Open {
		t.Error("shortcuts sheet opened while typing ?")
	}
}

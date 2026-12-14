package codeview

import (
	"image"
	"testing"
	"time"

	"gioui.org/f32"
	"gioui.org/io/input"
	"gioui.org/io/key"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/text"
	"gioui.org/unit"
	"gioui.org/widget/material"

	"loov.dev/lensm/internal/comments"
	"loov.dev/lensm/internal/disasm"
	"loov.dev/lensm/internal/gui"
	"loov.dev/lensm/internal/syntax"
)

func TestCodeUIStyleLayoutWithHelpAndSelection(t *testing.T) {
	base := material.NewTheme()
	base.Shaper = text.NewShaper(text.WithCollection(gui.LoadFonts("")))
	base.TextSize = unit.Sp(12)
	theme := gui.NewTheme(base, false)
	state := &UI{Code: &disasm.Code{
		Name:    "main.example",
		File:    "main.go",
		MaxJump: 1,
		Insts: []disasm.Inst{
			{Text: "MOV (R2), R1", NativeText: "mov (%r2), %r1"},
			{Text: "ADDQ $1, R1", NativeText: "addq $1, %r1"},
		},
		Source: []disasm.Source{{
			File: "main.go",
			Blocks: []disasm.SourceBlock{{
				From: 1, To: 2,
				Lines: []string{"func example() {", "}"},
			}},
		}},
	}}
	state.mousePosition = f32.Pt(100, 22)

	var router input.Router
	var operations op.Ops
	newContext := func() layout.Context {
		operations.Reset()
		return layout.Context{
			Ops:         &operations,
			Source:      router.Source(),
			Metric:      unit.Metric{PxPerDp: 1, PxPerSp: 1},
			Now:         time.Now(),
			Constraints: layout.Exact(image.Pt(1200, 600)),
		}
	}
	copied := ""
	style := Style{
		UI:         state,
		Theme:      theme,
		Syntax:     syntax.PaletteFor(syntax.StyleGoLand, SyntaxColors(theme.Colors)),
		ShowGo:     true,
		ShowNative: true,
		ShowSource: true,
		TextHeight: theme.TextSize,
		CopyText: func(_ layout.Context, text string) {
			copied = text
		},
	}
	gtx := newContext()
	if got := style.Layout(gtx).Size; got != gtx.Constraints.Max {
		t.Fatalf("Layout size = %v, want %v", got, gtx.Constraints.Max)
	}
	router.Frame(gtx.Ops)

	router.Queue(
		pointer.Event{Source: pointer.Mouse, PointerID: 1, Buttons: pointer.ButtonPrimary, Kind: pointer.Press, Position: f32.Pt(100, 20)},
		pointer.Event{Source: pointer.Mouse, PointerID: 1, Buttons: pointer.ButtonPrimary, Kind: pointer.Move, Position: f32.Pt(100, 40)},
		pointer.Event{Source: pointer.Mouse, PointerID: 1, Buttons: pointer.ButtonPrimary, Kind: pointer.Release, Position: f32.Pt(100, 40)},
	)
	gtx = newContext()
	style.Layout(gtx)
	router.Frame(gtx.Ops)
	if from, to, ok := state.Selection.Range(); !ok || from != 0 || to != 1 || state.Selection.View != ViewGoAsm {
		t.Fatalf("drag selection = %#v, range %d..%d", state.Selection, from, to)
	}
	if !gtx.Focused(state) {
		t.Fatal("code view did not retain keyboard focus after drag selection")
	}

	router.Queue(key.Event{Name: key.Name("C"), Modifiers: key.ModShortcut, State: key.Press})
	gtx = newContext()
	style.Layout(gtx)
	router.Frame(gtx.Ops)
	if want := "MOV (R2), R1\nADDQ $1, R1\n"; copied != want {
		t.Fatalf("copied text = %q, want %q", copied, want)
	}

	// A fast drag past the bottom edge must clamp to the last line, not
	// stop at the last in-range drag sample.
	router.Queue(
		pointer.Event{Source: pointer.Mouse, PointerID: 2, Buttons: pointer.ButtonPrimary, Kind: pointer.Press, Position: f32.Pt(100, 20)},
		pointer.Event{Source: pointer.Mouse, PointerID: 2, Buttons: pointer.ButtonPrimary, Kind: pointer.Move, Position: f32.Pt(100, 5000)},
		pointer.Event{Source: pointer.Mouse, PointerID: 2, Buttons: pointer.ButtonPrimary, Kind: pointer.Release, Position: f32.Pt(100, 5000)},
	)
	gtx = newContext()
	style.Layout(gtx)
	router.Frame(gtx.Ops)
	if from, to, ok := state.Selection.Range(); !ok || from != 0 || to != len(state.Code.Insts)-1 {
		t.Fatalf("overshoot drag selection = %#v, range %d..%d", state.Selection, from, to)
	}
}

func TestAlignCounterpart(t *testing.T) {
	// Line 2 compiles to two runs, instructions 1 and 3.
	state := &UI{Code: &disasm.Code{
		Insts: []disasm.Inst{
			{Text: "A", File: "a.go", Line: 1},
			{Text: "B", File: "a.go", Line: 2},
			{Text: "C", File: "a.go", Line: 3},
			{Text: "D", File: "a.go", Line: 2},
		},
		Source: []disasm.Source{{
			File:   "a.go",
			Blocks: []disasm.SourceBlock{{From: 1, To: 3, Lines: []string{"a", "b", "c"}}},
		}},
	}}
	gtx := layout.Context{
		Ops:         new(op.Ops),
		Metric:      unit.Metric{PxPerDp: 1, PxPerSp: 1},
		Now:         time.Now(),
		Constraints: layout.Exact(image.Pt(1200, 600)),
	}
	style := Style{UI: state, ShowGo: true, ShowSource: true, TextHeight: 12}
	c := style.columns(gtx)
	lh := float32(c.lineHeight)
	finish := func(region *scrollRegion) float32 {
		gtx.Now = gtx.Now.Add(time.Second)
		if scroll, ok := region.Anim.Update(gtx); ok {
			region.Offset = scroll
		}
		return region.Offset
	}

	// The header is source row 0, so line 3 is row 3; instruction C
	// is row 2 in the assembly.
	style.alignCounterpart(gtx, c, f32.Pt(c.asm.Min+1, 2*lh+1))
	if got := finish(&state.src); got != -lh {
		t.Errorf("source offset = %v, want line 3 beside instruction C at %v", got, -lh)
	}

	// Pressing line 2 steps through its runs: B, then D, then B again.
	state.src.Offset = 0
	at := f32.Pt(c.source.Min+1, 2*lh+1)
	for _, want := range []int{1, 3, 1} {
		style.alignCounterpart(gtx, c, at)
		if got := finish(&state.asm); got != 2*lh-float32(want)*lh {
			t.Errorf("assembly offset = %v, want instruction %d beside line 2", got, want)
		}
	}
}

func TestSelectingCommentDoesNotEdit(t *testing.T) {
	base := material.NewTheme()
	base.Shaper = text.NewShaper(text.WithCollection(gui.LoadFonts("")))
	store := comments.NewMemory("bin")
	c := comments.Coord{Function: "f", View: ViewGoAsm, PC: 1}
	if err := store.Set(c, "one\ntwo"); err != nil {
		t.Fatal(err)
	}
	var edits []string
	style := Style{
		Theme: gui.NewTheme(base, false), TextHeight: 12,
		Comments: store, CommentEditor: new(CommentEditor),
		SetComment: func(_ comments.Coord, s string) { edits = append(edits, s) },
	}
	var router input.Router
	draw := func() {
		gtx := layout.Context{Ops: new(op.Ops), Source: router.Source(), Now: time.Now(), Constraints: layout.Exact(image.Pt(500, 60))}
		style.layoutInlineCommentEditor(gtx, c, ";", 0, 0, 350, 18)
		router.Frame(gtx.Ops)
	}
	draw()
	c.PC++
	draw()
	if len(edits) != 0 {
		t.Fatalf("selection wrote %q", edits)
	}
	style.CommentEditor.Insert("new")
	draw()
	if len(edits) != 1 || edits[0] != "new" {
		t.Fatalf("edits = %q", edits)
	}
}

func TestCommentUndoStopsAtSavedText(t *testing.T) {
	base := material.NewTheme()
	base.Shaper = text.NewShaper(text.WithCollection(gui.LoadFonts("")))
	store := comments.NewMemory("bin")
	c := comments.Coord{Function: "f", View: ViewGoAsm, PC: 1}
	if err := store.Set(c, "saved"); err != nil {
		t.Fatal(err)
	}
	style := Style{
		Theme: gui.NewTheme(base, false), TextHeight: 12,
		Comments: store, CommentEditor: new(CommentEditor),
		SetComment: func(cc comments.Coord, s string) {
			if err := store.SetBuffered(cc, s); err != nil {
				t.Fatal(err)
			}
		},
	}
	var router input.Router
	draw := func() {
		gtx := layout.Context{Ops: new(op.Ops), Source: router.Source(), Now: time.Now(), Constraints: layout.Exact(image.Pt(500, 60))}
		style.layoutInlineCommentEditor(gtx, c, ";", 0, 0, 350, 18)
		gtx.Execute(key.FocusCmd{Tag: &style.CommentEditor.Editor})
		router.Frame(gtx.Ops)
	}
	draw()
	draw()
	undo := key.Event{Name: "Z", Modifiers: key.ModShortcut, State: key.Press}
	router.Queue(undo)
	draw()
	if got := store.Get(c); got != "saved" {
		t.Fatalf("undo before editing: %q", got)
	}
	style.CommentEditor.Insert("new")
	draw()
	if got := store.Get(c); got != "newsaved" {
		t.Fatalf("after typing: %q", got)
	}
	router.Queue(undo)
	draw()
	if got := store.Get(c); got != "saved" {
		t.Fatalf("undo after editing: %q", got)
	}
	router.Queue(key.Event{Name: "Z", Modifiers: key.ModShortcut | key.ModShift, State: key.Press})
	draw()
	if got := store.Get(c); got != "newsaved" {
		t.Fatalf("redo after editing: %q", got)
	}
	// Manually returning to the initial text is itself an undoable edit.
	router.Queue(key.EditEvent{Range: key.Range{Start: 0, End: 3}})
	draw()
	router.Queue(undo)
	draw()
	if got := store.Get(c); got != "newsaved" {
		t.Fatalf("undo deletion: %q", got)
	}

	if err := store.Set(c, "one\ntwo"); err != nil {
		t.Fatal(err)
	}
	draw()
	style.CommentEditor.Insert("new")
	draw()
	router.Queue(undo)
	draw()
	if got := store.Get(c); got != "one\ntwo" {
		t.Fatalf("undo changed line breaks: %q", got)
	}
	router.Queue(key.EditEvent{Range: key.Range{Start: 0, End: 7}, Text: "one two"})
	draw()
	if got := store.Get(c); got != "one two" {
		t.Fatalf("explicit single-line replacement: %q", got)
	}

	// Clearing the panel and setting a comment over HTTP both change
	// the store without moving the selection.
	if err := store.SetBuffered(c, ""); err != nil {
		t.Fatal(err)
	}
	draw()
	if got := style.CommentEditor.Text(); got != "" {
		t.Fatalf("after clear: %q", got)
	}
	if err := store.Set(c, "other"); err != nil {
		t.Fatal(err)
	}
	draw()
	style.CommentEditor.Insert("new")
	draw()
	if got := store.Get(c); got != "newother" {
		t.Fatalf("after external update: %q", got)
	}
}

func TestThumbMoveHelpUsesNativeOperandOrder(t *testing.T) {
	inst := disasm.Inst{Text: "mov r1, r2", NativeText: "mov r1, r2", Mnemonic: "mov"}
	for _, native := range []bool{false, true} {
		h, ok := instructionHelp("arm", inst, native)
		if !ok || h.Explanation != "r1 := r2" {
			t.Errorf("native %v: got %q", native, h.Explanation)
		}
	}
}

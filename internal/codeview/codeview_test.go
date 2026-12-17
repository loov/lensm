package codeview

import (
	"image"
	"io"
	"strings"
	"testing"
	"time"

	"gioui.org/f32"
	"gioui.org/font/gofont"
	"gioui.org/io/input"
	"gioui.org/io/key"
	"gioui.org/io/pointer"
	"gioui.org/io/transfer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/text"
	"gioui.org/unit"
	"gioui.org/widget/material"

	"loov.dev/lensm/internal/asmhelp"
	"loov.dev/lensm/internal/comments"
	"loov.dev/lensm/internal/disasm"
	"loov.dev/lensm/internal/gui"
	"loov.dev/lensm/internal/syntax"
)

func TestCodeUIStyleLayoutWithHelpAndSelection(t *testing.T) {
	base := material.NewTheme()
	base.Shaper = text.NewShaper(text.WithCollection(gofont.Collection()))
	base.TextSize = unit.Sp(12)
	theme := gui.NewTheme(base, false)
	state := &UI{Code: &disasm.Code{
		Name: "main.example",
		File: "main.go",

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
	base.Shaper = text.NewShaper(text.WithCollection(gofont.Collection()))
	store := comments.NewMemory("bin")
	c := comments.Coord{Function: "f", View: ViewGoAsm, PC: 1}
	if err := store.Set(c, "one\ntwo"); err != nil {
		t.Fatal(err)
	}
	var edits []string
	style := Style{
		Theme: gui.NewTheme(base, false), TextHeight: 12,
		Comments: store, CommentEditor: new(CommentEditor),
		OnComment: func(err error) {
			if err != nil {
				t.Fatal(err)
			}
			edits = append(edits, store.Get(c))
		},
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

func newCommentTest(t *testing.T) (Style, comments.Coord, *input.Router, func()) {
	base := material.NewTheme()
	base.Shaper = text.NewShaper(text.WithCollection(gofont.Collection()))
	store := comments.NewMemory("bin")
	c := comments.Coord{Function: "f", View: ViewGoAsm, PC: 1}
	if err := store.Set(c, "saved"); err != nil {
		t.Fatal(err)
	}
	style := Style{
		Theme: gui.NewTheme(base, false), TextHeight: 12,
		Comments: store, CommentEditor: new(CommentEditor),
		OnComment: func(err error) {
			if err != nil {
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
	return style, c, &router, draw
}

func TestCommentUndoStopsAtSavedText(t *testing.T) {
	style, c, router, draw := newCommentTest(t)
	store := style.Comments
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

func TestCommentUndoInputOrder(t *testing.T) {
	style, c, router, draw := newCommentTest(t)
	store := style.Comments
	undo := key.Event{Name: "Z", Modifiers: key.ModShortcut}
	style.CommentEditor.Insert("new")
	draw()
	insert := key.EditEvent{Text: "x"}
	router.Queue(undo, insert)
	draw()
	if got := store.Get(c); got != "xsaved" {
		t.Errorf("undo then type: %q", got)
	}
	router.Queue(insert, undo)
	draw()
	if got := store.Get(c); got != "xsaved" {
		t.Errorf("type then undo: %q", got)
	}
	redo := key.Event{Name: "Z", Modifiers: key.ModShortcut | key.ModShift, State: key.Press}
	router.Queue(redo, key.EditEvent{Text: "y"})
	draw()
	if got := store.Get(c); got != "yxxsaved" {
		t.Errorf("redo then type: %q", got)
	}

	end := style.CommentEditor.Len()
	style.CommentEditor.SetCaret(end, end)
	style.CommentEditor.Insert("!")
	draw()
	router.Queue(undo)
	draw()
	if start, stop := style.CommentEditor.Selection(); start != end || stop != end {
		t.Errorf("caret after undo: (%d, %d), want (%d, %d)", start, stop, end, end)
	}
}

func TestCommentUndoCommands(t *testing.T) {
	style, c, router, draw := newCommentTest(t)
	store := style.Comments
	undo := key.Event{Name: "Z", Modifiers: key.ModShortcut}
	router.Queue(key.SelectionEvent{Start: 5, End: 5}, key.Event{Name: key.NameDeleteBackward}, undo)
	draw()
	if got := store.Get(c); got != "saved" {
		t.Errorf("undo backspace: %q", got)
	}
	router.Queue(key.Event{Name: "A", Modifiers: key.ModShortcut}, key.Event{Name: "X", Modifiers: key.ModShortcut}, undo)
	draw()
	if _, data, ok := router.WriteClipboard(); !ok || string(data) != "saved" || store.Get(c) != "saved" {
		t.Errorf("cut then undo: clipboard %q, comment %q", data, store.Get(c))
	}
	router.Queue(key.Event{Name: "V", Modifiers: key.ModShortcut})
	draw()
	if !router.ClipboardRequested() {
		t.Fatal("paste did not request clipboard")
	}
	router.Queue(transfer.DataEvent{Type: "application/text", Open: func() io.ReadCloser {
		return io.NopCloser(strings.NewReader("pasted"))
	}}, undo)
	draw()
	if got := store.Get(c); got != "saved" {
		t.Errorf("undo paste: %q", got)
	}
	router.Queue(key.Event{Name: "Z", Modifiers: key.ModShortcut | key.ModShift})
	draw()
	if got := store.Get(c); got != "pasted" {
		t.Errorf("redo paste: %q", got)
	}
}

func TestCommentInputMethod(t *testing.T) {
	_, _, router, draw := newCommentTest(t)
	router.Queue(key.SnippetEvent{End: 5}, key.SelectionEvent{Start: 5, End: 5})
	draw()
	state := router.EditorState()
	if state.Snippet.Text != "saved" || state.Selection.Start != 5 {
		t.Fatalf("input method got %q at %d", state.Snippet.Text, state.Selection.Start)
	}
	router.Queue(key.EditEvent{Range: key.Range{End: 5}}, key.SelectionEvent{})
	draw()
	state = router.EditorState()
	if state.Snippet.Text != "" || state.Selection.Start != 0 {
		t.Fatalf("after clearing got %q at %d", state.Snippet.Text, state.Selection.Start)
	}
}

func TestThumbMoveHelpUsesNativeOperandOrder(t *testing.T) {
	inst := disasm.Inst{Text: "mov r1, r2", NativeText: "mov r1, r2", Mnemonic: "mov"}
	for _, native := range []bool{false, true} {
		h, ok := asmhelp.ForDecoded("", "arm", inst, native)
		if !ok || h.Explanation != "r1 := r2" {
			t.Errorf("native %v: got %q", native, h.Explanation)
		}
	}
}

func TestNativeSymbolCase(t *testing.T) {
	code := &disasm.Code{Arch: "amd64", Insts: []disasm.Inst{
		{Text: "JBE 45(PC)", NativeText: "jbe 0x40c935 <internal/runtime/cgroup.parseV1Number+0xb5>"},
		{Text: "CALL runtime.morestack_noctxt(SB)", NativeText: "callq 0x475ca0 <runtime.morestack_noctxt>"},
	}}
	want := []string{
		"JBE 0X40C935 <internal/runtime/cgroup.parseV1Number+0xb5>",
		"CALLQ 0X475CA0 <runtime.morestack_noctxt>",
	}
	var hl highlightCache
	hl.update(code, syntax.Palette{})
	for i, line := range want {
		if got := hl.nativeText[i]; got != line {
			t.Errorf("displayed %q, want %q", got, line)
		}
	}
	sel := TextSelection{View: ViewNativeAsm, Head: 1, Active: true}
	if got, want := sel.Text(code, noteLayout{}), strings.Join(want, "\n")+"\n"; got != want {
		t.Errorf("copied %q, want %q", got, want)
	}
}

func TestChangeCPUInOpenTab(t *testing.T) {
	code := &disasm.Code{Arch: "amd64", Insts: []disasm.Inst{{Mnemonic: "ADD", NativeText: "add %rax,%rbx"}}}
	ui := UI{Code: code}
	for _, cpu := range []string{"ADL-P", "SKL", "ZEN4", "ADL-P"} {
		if p := ui.Analysis().Costs(cpu)[0]; !p.Known || p.Arch != cpu {
			t.Errorf("selected %s, got %+v", cpu, p)
		}
	}
}

func TestLongInstructionUsesEmptyCommentSpace(t *testing.T) {
	base := material.NewTheme()
	base.Shaper = text.NewShaper(text.WithCollection(gofont.Collection()))
	inst := disasm.Inst{Text: "CALL internal/chacha8rand.block", Call: "internal/chacha8rand.block", PC: 1}
	ui := Style{UI: &UI{Code: &disasm.Code{Name: "main.f", Insts: []disasm.Inst{inst}}, SelectedAsm: -1},
		Theme: gui.NewTheme(base, false), Comments: comments.NewMemory("bin"), CommentEditor: new(CommentEditor),
		OnComment: func(err error) {
			if err != nil {
				t.Fatal(err)
			}
		}, TextHeight: 12}
	col := splitColumn(0, 240, 16, 64, 62)
	line := sourceLine{Text: inst.Text, TextHeight: 12}
	var router input.Router
	draw := func(focus bool) int {
		gtx := layout.Context{Ops: new(op.Ops), Source: router.Source(), Now: time.Now(), Constraints: layout.Exact(image.Pt(240, 60))}
		if focus {
			ui.editComment(gtx)
		}
		w := ui.layoutAsmComment(gtx, ViewGoAsm, 0, col, line, 16)
		router.Frame(gtx.Ops)
		return w
	}
	if w := draw(false); w != col.textWidth {
		t.Fatalf("empty row width %d", w)
	}
	ui.SelectedAsm, ui.SelectedView = 0, ViewGoAsm
	if w := draw(false); w != col.textWidth {
		t.Fatalf("empty hint clipped the instruction to %d", w)
	}
	draw(true)
	if w := draw(false); w != col.codeWidth {
		t.Errorf("editor did not open, width %d", w)
	}
	ui.SelectedAsm = -1
	if err := ui.Comments.Set(ui.asmCoord(ViewGoAsm, inst), "saved"); err != nil {
		t.Fatal(err)
	}
	if w := draw(false); w != col.codeWidth {
		t.Errorf("stored comment has no room, width %d", w)
	}
}

func TestScrollbarRedraw(t *testing.T) {
	var router input.Router
	gtx := layout.Context{
		Ops:         new(op.Ops),
		Source:      router.Source(),
		Metric:      unit.Metric{PxPerDp: 1, PxPerSp: 1},
		Constraints: layout.Exact(image.Pt(20, 100)),
	}
	th := gui.NewTheme(material.NewTheme(), false)
	var region scrollRegion
	frame := func(bottom float32) (bool, bool) {
		gtx.Ops.Reset()
		moved := region.LayoutBar(gtx, th, 0, 20, 0, bottom)
		router.Frame(gtx.Ops)
		_, redraw := router.WakeupTime()
		return moved, redraw
	}
	frame(1000)
	router.Queue(
		pointer.Event{Source: pointer.Mouse, PointerID: 1, Buttons: pointer.ButtonPrimary, Kind: pointer.Press, Position: f32.Pt(5, 60)},
		pointer.Event{Source: pointer.Mouse, PointerID: 1, Kind: pointer.Release, Position: f32.Pt(5, 60)},
	)
	if moved, redraw := frame(1000); !moved || !redraw || region.Offset >= 0 {
		t.Fatalf("click: offset %v, moved %v, redraw %v", region.Offset, moved, redraw)
	}
	if moved, redraw := frame(80); moved || !redraw || region.Offset != 0 {
		t.Fatalf("shrink: offset %v, moved %v, redraw %v", region.Offset, moved, redraw)
	}
	if moved, redraw := frame(80); moved || redraw {
		t.Fatalf("stable: moved %v, redraw %v", moved, redraw)
	}
}

func TestLinkedJumpScroll(t *testing.T) {
	gtx := layout.Context{Ops: new(op.Ops), Now: time.Now(), Metric: unit.Metric{PxPerDp: 1, PxPerSp: 1}, Constraints: layout.Exact(image.Pt(1000, 200))}
	base := material.NewTheme()
	base.Shaper = text.NewShaper(text.WithCollection(gofont.Collection()))
	code := &disasm.Code{
		Insts:  make([]disasm.Inst, 100),
		Source: []disasm.Source{{File: "a.go", Blocks: []disasm.SourceBlock{{From: 1, To: 100, Lines: make([]string, 100)}}}},
	}
	for i := range code.Insts {
		code.Insts[i] = disasm.Inst{Text: "NOP", File: "a.go", Line: i + 1}
	}
	code.Insts[0].RefOffset = 50
	style := Style{Theme: gui.NewTheme(base, false), ShowGo: true, ShowSource: true, SyncScroll: true, TextHeight: 12}
	for _, action := range []string{"key", "click", "unlinked"} {
		style.UI = &UI{Code: code, SelectedView: ViewGoAsm, SelectedAsm: 0}
		style.SyncScroll = action != "unlinked"
		style.Layout(gtx)
		c := style.columns(gtx)
		if action == "click" {
			style.mousePosition = f32.Pt(c.asm.Min+1, style.asm.Offset+1)
			style.resolveHover(gtx, c, true)
		} else {
			style.navigate(gtx, c, key.NameRightArrow, 0)
		}
		gtx.Now = gtx.Now.Add(time.Second)
		style.Layout(gtx)
		if style.asm.Offset != -50*float32(c.lineHeight) || (style.src.Offset < 0) != style.SyncScroll {
			t.Errorf("%s offsets %v/%v", action, style.asm.Offset, style.src.Offset)
		}
		// Right-click alignment keeps the source at its current position.
		style.src.Offset = 0
		style.alignCounterpart(gtx, c, f32.Pt(c.source.Min+1, float32(c.lineHeight)+1))
		gtx.Now = gtx.Now.Add(time.Second)
		style.Layout(gtx)
		if style.src.Offset != 0 || style.asm.Offset != float32(c.lineHeight) {
			t.Errorf("%s alignment offsets %v/%v", action, style.asm.Offset, style.src.Offset)
		}
	}
}

package codeview

import (
	"bytes"
	"image"
	"io"
	"strings"

	"gioui.org/io/clipboard"
	"gioui.org/io/event"
	"gioui.org/io/input"
	"gioui.org/io/key"
	"gioui.org/io/transfer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/widget"
	"gioui.org/widget/material"

	"loov.dev/lensm/internal/comments"
	"loov.dev/lensm/internal/disasm"
	"loov.dev/lensm/internal/gui"
)

func (ui Style) asmCoord(view View, inst disasm.Inst) comments.Coord {
	name := ""
	if ui.Code != nil {
		name = ui.Code.Name
	}
	return comments.Coord{Function: name, View: view, PC: inst.PC}
}

func (ui Style) sourceCoord(file string, line int) comments.Coord {
	name := ""
	if ui.Code != nil {
		name = ui.Code.Name
	}
	return comments.Coord{Function: name, Entry: ui.Entry, View: comments.ViewSource, File: file, Line: line}
}

// CommentEditor is the inline comment editor, shared by every row and
// tab. It remembers which comment it holds, so moving to another row
// reloads its text.
type CommentEditor struct {
	widget.Editor
	*commentSession
	filters []event.Filter
	reset   bool
}

// The row, undo history and destination store live and die together.
type commentSession struct {
	coord   comments.Coord
	store   *comments.Store
	stored  string
	history []commentEdit
	at      int
}

type commentEdit struct {
	text       string
	start, end int
}

// Reset unbinds the editor, so the next row it is drawn on loads its
// comment even if it is the same row in another function's code.
func (e *CommentEditor) Reset() { e.reset = true }

// Both assembly columns can use the full row until a comment or its
// editor needs space. Keep an empty hint clear of long instructions.
func (ui Style) layoutAsmComment(gtx layout.Context, view View, i int, col columnSplit, line sourceLine, height int) int {
	coord := ui.asmCoord(view, ui.Insts[i])
	selected := ui.SelectedAsm == i && ui.SelectedView == view
	if selected && col.commentWidth > 0 && ui.Comments.Get(coord) == "" && (ui.CommentEditor == nil || !gtx.Focused(&ui.CommentEditor.Editor)) {
		col.codeWidth = col.textWidth
		if ui.CommentEditor != nil && ui.OnComment != nil {
			end := line.TopLeft.X + glyphWidth(gtx, ui.Theme.Theme, line) + height/2
			if end > col.commentLeft {
				col.commentWidth -= end - col.commentLeft
				col.commentLeft = end
			}
			if col.commentWidth < height*4 {
				// Enter and double-click still need a focus target on this row.
				event.Op(gtx.Ops, &ui.CommentEditor.Editor)
				col.commentWidth = 0
			}
		}
	}
	width := ui.layoutRowComment(gtx, coord, ";", col, line.TopLeft.Y, height, selected)
	return col.textLeft + width - line.TopLeft.X
}

// layoutRowComment draws the comment region of one row: the inline editor
// when the row is selected, otherwise the stored comment if there is one.
// It returns the width left for the row's text: the narrower codeWidth
// when a comment shares the row, the full textWidth otherwise.
func (ui Style) layoutRowComment(gtx layout.Context, coord comments.Coord, prefix string, col columnSplit, top, lineHeight int, selected bool) int {
	if col.commentWidth <= 0 {
		return col.textWidth
	}
	if selected {
		ui.layoutInlineCommentEditor(gtx, coord, prefix, top, col.commentLeft, col.commentWidth, lineHeight)
		return col.codeWidth
	}
	comment := ui.Comments.Get(coord)
	if comment == "" {
		return col.textWidth
	}
	sourceLine{
		TopLeft:    image.Pt(col.commentLeft, top),
		Width:      col.commentWidth,
		Text:       prefix + " " + comment,
		TextHeight: ui.TextHeight,
		Italic:     true,
		Color:      ui.Theme.Colors.MutedText,
	}.Layout(ui.Theme.Theme, gtx)
	return col.codeWidth
}

func (ui Style) layoutInlineCommentEditor(gtx layout.Context, coord comments.Coord, prefix string, top, left, width, lineHeight int) {
	if ui.CommentEditor == nil || ui.OnComment == nil {
		comment := ui.Comments.Get(coord)
		if comment == "" {
			return
		}
		sourceLine{
			TopLeft:    image.Pt(left, top),
			Width:      width,
			Text:       prefix + " " + comment,
			TextHeight: ui.TextHeight,
			Italic:     true,
			Color:      ui.Theme.Colors.MutedText,
		}.Layout(ui.Theme.Theme, gtx)
		return
	}

	e := ui.CommentEditor
	stored := ui.Comments.Get(coord)
	if e.commentSession == nil || e.reset || e.coord != coord || e.store != ui.Comments || stored != e.stored {
		e.CommitInput(gtx, ui.Comments, ui.OnComment)
		if e.reset && gtx.Focused(&e.Editor) {
			gtx.Execute(key.FocusCmd{Tag: ui.UI})
		}
		stored = ui.Comments.Get(coord)
		e.commentSession = &commentSession{coord: coord, store: ui.Comments, stored: stored, history: []commentEdit{{text: stored}}}
		e.reset = false
		e.restore(gtx)
	}
	e.update(gtx, ui.Comments, ui.OnComment)

	prefixWidth := lineHeight
	sourceLine{
		TopLeft:    image.Pt(left, top),
		Width:      prefixWidth,
		Text:       prefix,
		TextHeight: ui.TextHeight,
		Color:      ui.Theme.Colors.MutedText,
	}.Layout(ui.Theme.Theme, gtx)

	editorLeft := left + prefixWidth
	editorWidth := max(width-prefixWidth, 0)
	stack := op.Offset(image.Pt(editorLeft, top)).Push(gtx.Ops)
	gtx.Constraints = layout.Exact(image.Pt(editorWidth, lineHeight))
	editor := material.Editor(ui.Theme.Theme, &ui.CommentEditor.Editor, "comment")
	editor.TextSize = ui.TextHeight
	editor.Font.Typeface = gui.Monospace
	editor.Color = ui.Theme.Colors.Text
	editor.Layout(gtx)
	stack.Pop()
}

// CommitInput applies queued edits to the row that owned focus when
// they arrived, before a shortcut can switch tabs or close the row.
func (e *CommentEditor) CommitInput(gtx layout.Context, store *comments.Store, notify func(error)) {
	if e.commentSession != nil && e.store != nil && gtx.Focused(&e.Editor) {
		e.update(gtx, store, notify)
	}
}

// Gio includes SetText in its undo history and flattens newlines.
// Keep the original text at position zero, separate from user edits.
func (e *CommentEditor) restore(gtx layout.Context) {
	edit := e.history[e.at]
	e.Editor = widget.Editor{SingleLine: true}
	e.SetText(edit.text)
	e.SetCaret(edit.start, edit.end)
	if edit.text != "" {
		e.Update(gtx) // consume only the change event from SetText
	}
}

// Save the selection before programmatic edits, just as for typed edits.
func (e *CommentEditor) Insert(text string) int {
	if e.commentSession != nil {
		e.history[e.at].start, e.history[e.at].end = e.Selection()
	}
	return e.Editor.Insert(text)
}

// A single keystroke (for example Backspace) can emit two ChangeEvents.
func (e *CommentEditor) readChanges(gtx layout.Context) bool {
	changed := false
	for {
		ev, ok := e.Update(gtx)
		if !ok {
			break
		}
		if _, ok := ev.(widget.ChangeEvent); ok {
			changed = true
		}
	}
	if changed {
		start, end := e.Selection()
		e.history = append(e.history[:e.at+1], commentEdit{e.Text(), start, end})
		// Limit the number of full comment versions retained while typing.
		if len(e.history) > 100 {
			e.history = e.history[1:]
		}
		e.at = len(e.history) - 1
	}
	return changed
}

// Gio handles text input, selection and clipboard commands. Feed it one
// event at a time so an undo cannot overtake an edit in the same frame.
func (e *CommentEditor) input(gtx layout.Context, ev event.Event) bool {
	tag := &e.Editor
	var r input.Router
	focus := key.FocusFilter{Target: tag}
	r.Event(focus)
	src := r.Source()
	src.Execute(key.FocusCmd{Tag: tag})
	r.Event(focus)
	// Distinguish a cleared selection or snippet from no command.
	unset := key.Range{Start: -1, End: -1}
	src.Execute(key.SelectionCmd{Tag: tag, Range: unset})
	src.Execute(key.SnippetCmd{Tag: tag, Snippet: key.Snippet{Range: unset}})
	switch k := ev.(type) {
	case key.Event:
		r.Event(key.Filter{Focus: tag, Name: k.Name, Optional: k.Modifiers})
	case transfer.DataEvent:
		src.Execute(clipboard.ReadCmd{Tag: tag})
	}
	r.Queue(ev)
	local := gtx
	local.Source = src
	changed := e.readChanges(local)
	state := r.EditorState()
	if sel := state.Selection; sel.Range != unset {
		gtx.Execute(key.SelectionCmd{Tag: tag, Range: sel.Range, Caret: sel.Caret, CompositionBounds: sel.CompositionBounds})
	}
	if state.Snippet.Range != unset {
		gtx.Execute(key.SnippetCmd{Tag: tag, Snippet: state.Snippet})
	}
	if r.TextInputState() == input.TextInputOpen {
		gtx.Execute(key.SoftKeyboardCmd{Show: true})
	}
	if mime, data, ok := r.WriteClipboard(); ok {
		gtx.Execute(clipboard.WriteCmd{Type: mime, Data: io.NopCloser(bytes.NewReader(data))})
	}
	if r.ClipboardRequested() {
		gtx.Execute(clipboard.ReadCmd{Tag: tag})
	}
	return changed
}

// Poll editing keys and text together. Leave window shortcuts and Tab
// for the window's action handler.
func (e *CommentEditor) inputFilters() []event.Filter {
	tag := &e.Editor
	filters := []event.Filter{
		key.FocusFilter{Target: tag},
		transfer.TargetFilter{Target: tag, Type: "application/text"},
		key.Filter{Focus: tag, Name: "Z", Required: key.ModShortcut, Optional: key.ModShift},
		key.Filter{Focus: tag, Name: "A", Required: key.ModShortcut},
		key.Filter{Focus: tag, Name: "C", Required: key.ModShortcut},
		key.Filter{Focus: tag, Name: "V", Required: key.ModShortcut},
		key.Filter{Focus: tag, Name: "X", Required: key.ModShortcut},
	}
	add := func(mods key.Modifiers, names ...key.Name) {
		for _, name := range names {
			filters = append(filters, key.Filter{Focus: tag, Name: name, Optional: mods | key.ModShift})
		}
	}
	add(0, key.NamePageUp, key.NamePageDown, key.NameEnter, key.NameReturn)
	add(key.ModShortcutAlt, key.NameDeleteBackward, key.NameDeleteForward)
	add(key.ModShortcut, key.NameHome, key.NameEnd)
	add(key.ModShortcutAlt, key.NameUpArrow, key.NameDownArrow, key.NameLeftArrow, key.NameRightArrow)
	return filters
}

func (e *CommentEditor) update(gtx layout.Context, store *comments.Store, notify func(error)) {
	if e.filters == nil {
		e.filters = e.inputFilters()
	}
	changed := e.readChanges(gtx.Disabled())
	for {
		ev, ok := gtx.Event(e.filters...)
		if !ok {
			break
		}
		if k, ok := ev.(key.Event); ok && k.Name == "Z" {
			if k.State == key.Release {
				continue
			}
			before := e.at
			if k.Modifiers.Contain(key.ModShift) {
				e.at = min(e.at+1, len(e.history)-1)
			} else {
				e.at = max(e.at-1, 0)
			}
			if e.at != before {
				e.restore(gtx)
				changed = true
			}
			continue
		}
		start, end := e.Selection()
		if k, ok := ev.(key.EditEvent); ok {
			start, end = k.Range.End, k.Range.Start
		}
		if e.input(gtx, ev) {
			prev := &e.history[e.at-1]
			prev.start, prev.end = start, end
			changed = true
		}
	}
	if e.readChanges(gtx) {
		changed = true
	}
	if changed && e.store == store {
		text := e.history[e.at].text
		err := e.store.ReplaceBuffered(e.coord, e.stored, text)
		notify(err)
		if err != nil {
			e.reset = true
			return
		}
		// The store trims spaces. Keep them in the editor while typing.
		e.stored = strings.TrimSpace(text)
	}
}

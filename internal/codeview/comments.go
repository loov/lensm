package codeview

import (
	"image"
	"strings"

	"gioui.org/io/key"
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
	return comments.Coord{Function: name, View: comments.ViewSource, File: file, Line: line}
}

// CommentEditor is the inline comment editor, shared by every row and
// tab. It remembers which comment it holds, so moving to another row
// reloads its text.
type CommentEditor struct {
	widget.Editor
	*commentSession
	reset bool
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
	e.Update(gtx) // consume the change event from SetText
}

func (e *CommentEditor) update(gtx layout.Context, store *comments.Store, notify func(error)) {
	var shortcuts []key.Modifiers
	for {
		ev, ok := gtx.Event(key.Filter{Focus: &e.Editor, Name: "Z", Required: key.ModShortcut, Optional: key.ModShift})
		if !ok {
			break
		}
		if k, ok := ev.(key.Event); ok && k.State == key.Press {
			shortcuts = append(shortcuts, k.Modifiers)
		}
	}
	changed := false
	for {
		ev, ok := e.Update(gtx)
		if !ok {
			break
		}
		if _, ok := ev.(widget.ChangeEvent); ok {
			start, end := e.Selection()
			e.history = append(e.history[:e.at+1], commentEdit{e.Text(), start, end})
			// Limit the number of full comment versions retained while typing.
			if len(e.history) > 100 {
				e.history = e.history[1:]
			}
			e.at = len(e.history) - 1
			changed = true
		}
	}
	before := e.at
	for _, mods := range shortcuts {
		if mods.Contain(key.ModShift) {
			e.at = min(e.at+1, len(e.history)-1)
		} else {
			e.at = max(e.at-1, 0)
		}
	}
	if e.at != before {
		e.restore(gtx)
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

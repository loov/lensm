package codeview

import (
	"image"
	"strconv"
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
	key     string
	initial string // original text, including line breaks
	display string // initial text as shown by the single-line editor
	stored  string
}

// Reset unbinds the editor, so the next row it is drawn on loads its
// comment even if it is the same row in another function's code.
func (e *CommentEditor) Reset() { e.key = "" }

// commentEditKey identifies which comment the shared inline editor is
// bound to, so moving to a different line reloads the editor text.
func commentEditKey(coord comments.Coord) string {
	if coord.View == comments.ViewSource {
		return string(coord.View) + ":" + coord.Function + ":" + coord.File + ":" + strconv.Itoa(coord.Line)
	}
	return string(coord.View) + ":" + coord.Function + ":" + comments.FormatPC(coord.PC)
}

// layoutInlineCommentEditor draws the comment for coord, either as an
// editable field (when the line is selected and editing is wired up) or
// read-only. prefix is the leading marker: ";" for assembly, "//" for
// source.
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
	if ui.CommentEditor == nil || ui.SetComment == nil {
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
	row := commentEditKey(coord)
	stored := ui.Comments.Get(coord)
	binding := row != e.key || stored != e.stored
	if binding {
		// Undo and redo belong to just this row.
		e.Editor = widget.Editor{SingleLine: true}
		e.key = row
		e.stored = stored
		e.SetText(stored)
		e.initial, e.display = stored, e.Text()
	}

	changed := false
	for {
		// Gio records SetText as an edit. Stop undo at the loaded text
		// while leaving redo and ordinary edits to the editor.
		if e.display != "" && e.Text() == e.display {
			for {
				if _, ok := gtx.Event(key.Filter{Focus: &e.Editor, Name: "Z", Required: key.ModShortcut}); !ok {
					break
				}
			}
		}
		ev, ok := e.Update(gtx)
		if !ok {
			break
		}
		switch ev.(type) {
		case widget.ChangeEvent, widget.SubmitEvent:
			changed = true
		}
	}
	if changed {
		// SetText itself sends a change event, even without user input.
		if text := e.Text(); !binding || text != e.display {
			if text == e.display {
				text = e.initial
			}
			ui.SetComment(coord, text)
			// The store trims spaces. Keep them in the editor while typing.
			e.stored = strings.TrimSpace(text)
		}
	}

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

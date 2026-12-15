package main

import (
	"fmt"
	"os"

	"gioui.org/layout"
	"gioui.org/op"

	"loov.dev/lensm/internal/comments"
	"loov.dev/lensm/internal/disasm"
)

func (ui *FileUI) flushComments(store *comments.Store) bool {
	if err := store.Flush(); err != nil {
		ui.saveError = "comments not saved: " + err.Error()
		fmt.Fprintln(os.Stderr, ui.saveError)
		return false
	}
	return true
}

func (ui *FileUI) loadCommentsForPath(exePath string) {
	// Keep failed writes for the next flush, even across a file switch.
	if !ui.flushComments(ui.Comments) {
		if ui.unsavedComments == nil {
			ui.unsavedComments = make(map[string]*comments.Store)
		}
		ui.unsavedComments[ui.Comments.Path()] = ui.Comments
	}
	path := ui.Config.CommentsPath
	if path == "" {
		path = comments.DefaultPath(exePath)
	}
	if pending := ui.unsavedComments[path]; pending != nil {
		ui.Comments = pending
		delete(ui.unsavedComments, path)
		return
	}
	// On error the store still works in memory and refuses to overwrite
	// the unreadable file; say so, since edits won't reach disk.
	store, err := ui.Comments.Reopen(path, exePath)
	if err != nil {
		ui.saveError = "comments not loaded, edits won't be saved: " + err.Error()
		fmt.Fprintln(os.Stderr, ui.saveError)
	}
	ui.Comments = store
}

func (ui *FileUI) commentChanged(err error) {
	if err != nil {
		ui.saveError = "comment not saved: " + err.Error()
		fmt.Fprintln(os.Stderr, err)
		return
	}
	ui.scheduleFlush()
}

func (ui *FileUI) layoutCommentsPanel(gtx layout.Context) layout.Dimensions {
	return ui.side.Comments.Layout(gtx, ui.Theme, ui.Comments, func(c comments.Coord) {
		var fn disasm.Func
		if c.View == comments.ViewSource {
			fn = ui.findFunc(c.Function)
		} else {
			fn = disasm.FindFuncAt(ui.File, c.Function, c.PC)
		}
		if tab := ui.openTab(fn, false); tab != nil {
			if c.View == comments.ViewSource {
				ui.ShowSource.Value = true
			}
			tab.Code.Reveal(c)
			gtx.Execute(op.InvalidateCmd{})
		}
	}, ui.commentChanged)
}

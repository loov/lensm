package app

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

type commentFile struct{ path, binary string }

func (ui *FileUI) loadCommentsForPath(exePath string) {
	// Keep failed writes for the next flush, even across a file switch.
	if !ui.flushComments(ui.Comments) {
		if ui.unsavedComments == nil {
			ui.unsavedComments = make(map[commentFile]*comments.Store)
		}
		key := commentFile{ui.Comments.Path(), ui.Comments.Binary()}
		ui.unsavedComments[key] = ui.Comments
	}
	path := ui.Config.CommentsPath
	if path == "" {
		path = comments.DefaultPath(exePath)
	}
	key := commentFile{path, comments.CleanPath(exePath)}
	if pending := ui.unsavedComments[key]; pending != nil {
		ui.Comments = pending
		delete(ui.unsavedComments, key)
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
		ui.openComment(c)
		gtx.Execute(op.InvalidateCmd{})
	}, ui.commentChanged)
}

func (ui *FileUI) openComment(c comments.Coord) {
	ui.pendingComment = nil
	if c.View != comments.ViewSource {
		ui.showComment(disasm.FindFuncAt(ui.File, c.Function, c.PC), c)
		return
	}
	file, opts := ui.File, ui.loadOptions()
	fn := disasm.Resolve(file, disasm.FuncRef{Name: c.Function, Entry: c.Entry})
	if fn == nil || c.Entry != 0 && disasm.Ref(fn).Entry == c.Entry {
		ui.showComment(fn, c)
		return
	}
	// A moved or missing entry can require disassembling every namesake.
	c.Entry = 0
	ui.pendingComment = &c
	ui.runDocumentTask(func() func() {
		match, err := comments.SourceBody(file, c, opts)
		return func() {
			if ui.pendingComment != &c {
				return
			}
			ui.pendingComment = nil
			if err != nil {
				ui.LoadError = err
				return
			}
			if match == nil {
				match = fn
			}
			ui.showComment(match, c)
		}
	})
}

func (ui *FileUI) showComment(fn disasm.Func, c comments.Coord) {
	if tab := ui.openTab(fn, false); tab != nil {
		ui.reveal(&tab.Code, c)
	}
}

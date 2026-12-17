package app

import (
	"context"
	"os"

	"loov.dev/lensm/internal/comments"
	"loov.dev/lensm/internal/disasm"
)

// Document owns the successfully opened file and everything derived
// from it. The window and MCP each hold a reference to File.
type Document struct {
	ctx            context.Context
	cancel         context.CancelFunc
	loadedPath     string
	loadedInfo     os.FileInfo
	loadedInputs   map[string]os.FileInfo
	File           *disasm.Shared
	Comments       *comments.Store
	Index          *disasm.Index
	IndexError     error
	loadingCode    bool
	pendingComment *comments.Coord
	Navigation
	openCall disasm.FuncRef
	profileSelection
	profileState
}

func (d *Document) close() {
	if d.cancel != nil {
		d.cancel()
	}
	if d.File != nil {
		_ = d.File.Close()
		d.File = nil
	}
}

func (ui *FileUI) finishLoad(result fileLoadResult) {
	if result.generation != ui.requested.generation || result.err != nil {
		if result.file != nil {
			_ = result.file.Close()
		}
		if result.generation == ui.requested.generation {
			ui.LoadError = result.err
			if ui.File != nil && ui.loader != nil && comments.CleanPath(ui.requested.path) != ui.loadedPath {
				// Invalidate queued results from the failed open, including watch retries.
				ui.requested = fileLoadRequest{generation: ui.requested.generation + 1, path: ui.loadedPath, resume: ui.loadedInputs}
				if ui.requested.resume == nil {
					ui.requested.resume = map[string]os.FileInfo{}
				}
				ui.loader.Request(ui.requested)
			}
		}
		return
	}
	ui.Config.Path = ui.requested.path
	ui.replaceDocument(result.file, result.inputs)
}

func (ui *FileUI) SetFile(file disasm.File) {
	ui.replaceDocument(file, nil)
}

// replaceDocument installs one build and retires its predecessor. Keep
// window preferences, but invalidate every view tied to the old listing.
func (ui *FileUI) replaceDocument(file disasm.File, inputs map[string]os.FileInfo) {
	path := comments.CleanPath(ui.Config.Path)
	previous := ui.Document
	reload := previous.File != nil && previous.loadedPath == path
	session, _ := ui.Settings.session(path)
	if !reload {
		ui.saveSessionState()
	}
	ui.loadCommentsForPath(path)
	ctx, cancel := context.WithCancel(context.Background())
	next := Document{
		ctx: ctx, cancel: cancel, loadedPath: path, loadedInputs: inputs,
		File: disasm.Share(file), Comments: ui.Comments, Navigation: previous.Navigation,
	}
	switch {
	case reload:
		next.profileSelection = previous.profileSelection
	case previous.File == nil && ui.Config.ProfilePath != "":
		next.profileSelection = profileSelection{ui.Config.ProfilePath, ui.Config.BaseProfilePath, ui.Config.ProfileSample}
	default:
		next.profileSelection = profileSelection{session.Profile, session.BaseProfile, session.ProfileSample}
	}
	if disk, ok := file.(diskFile); ok {
		next.loadedInfo = disk.info
	}
	ui.Document = next
	ui.Graphs.ResetProfile()
	ui.side.resetDocument()
	ui.Compare.ResetListing()
	ui.Find.code, ui.Find.matches, ui.Find.at = nil, nil, -1
	ui.LoadError = nil
	ui.Funcs.SetItems(file.Funcs())
	ui.QuickOpen.SetItems(file.Funcs())
	ui.Navigation.restore(ui.File, session, reload, ui.Funcs.SelectedItem)
	previous.close()
	for _, tab := range ui.CodeTabs {
		ui.loadTabCode(tab)
	}
	ui.syncNavigation()
	ui.startIndex()
	ui.loadProfile()

	if ui.MCP != nil {
		ui.MCP.SetFile(ui.currentPath(), ui.File.Acquire(), ui.Comments)
	}
}

func (ui *FileUI) loadOptions() disasm.Options {
	return disasm.Options{Context: ui.Config.Context}
}

func (ui *FileUI) findFunc(name string) disasm.Func {
	if ui.File == nil {
		return nil
	}
	return disasm.FindFunc(ui.File, name)
}

func (ui *FileUI) findPC(pc uint64) disasm.Func {
	if ui.File == nil {
		return nil
	}
	return disasm.FindPC(ui.File, pc)
}

func (ui *FileUI) requestLoad(path string) {
	if ui.loader == nil {
		return
	}
	ui.requested = fileLoadRequest{generation: ui.requested.generation + 1, path: path}
	ui.loader.Request(ui.requested)
}

// currentPath identifies the code on screen while the next file is
// loading or after that load fails.
func (ui *FileUI) currentPath() string {
	if ui.File != nil {
		return ui.loadedPath
	}
	if ui.requested.path != "" {
		return ui.requested.path
	}
	return ui.Config.Path
}

// runDocumentTask holds the file while work runs and applies its result
// on the event loop only while the same document is open.
func (ui *FileUI) runDocumentTask(work func() func()) {
	if ui.completed == nil {
		work()()
		return
	}
	file, ctx, completed := ui.File.Acquire(), ui.ctx, ui.completed
	ui.workers.Go(func() {
		defer file.Close()
		apply := work()
		select {
		case completed <- func() {
			if ctx.Err() == nil {
				apply()
			}
		}:
		case <-ctx.Done():
		}
	})
}

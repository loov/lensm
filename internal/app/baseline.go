package app

import (
	"gioui.org/layout"

	"loov.dev/lensm/internal/comparison"
	"loov.dev/lensm/internal/disasm"
	"loov.dev/lensm/internal/goobj"
)

type compareView struct {
	comparison.View
	pinning bool
}

func (c *compareView) canStop() bool {
	return c.File != nil || c.pinning
}

// setCompare compares with file, the binary at path, or stops for nil.
func (ui *FileUI) setCompare(path string, file disasm.File) {
	if ui.Compare.File != nil {
		_ = ui.Compare.File.Close()
	}
	ui.Compare = compareView{}
	if file != nil {
		ui.Compare.View = comparison.View{Path: path, File: disasm.Share(file), Run: ui.runDocumentTask}
	}
}

// A package build lives in its own temporary directory until the last
// reference closes. A user-supplied executable may be overwritten in place.
func (ui *FileUI) pinBaseline() {
	if ui.File == nil || ui.pickerOpen {
		return
	}
	info := ui.loadedInfo
	if info == nil {
		ui.setCompare("Pinned baseline", ui.File.Acquire())
		return
	}
	ui.pickerOpen = true
	ui.Compare.pinning = true
	path, results, exited := ui.loadedPath, ui.pickerResults, ui.exited
	ui.workers.Go(func() {
		file, err := goobj.Snapshot(path, info)
		res := pickerResult{kind: pickBaseline, path: path, err: err, ok: err == nil}
		if err == nil {
			res.file = file
		}
		select {
		case results <- res:
		case <-exited:
			if res.file != nil {
				_ = res.file.Close()
			}
		}
	})
}

func (ui *FileUI) finishBaseline(res pickerResult) {
	active := ui.Compare.pinning
	ui.Compare.pinning = false
	if !active || ui.loadedPath != res.path {
		if res.file != nil {
			_ = res.file.Close()
		}
		return
	}
	if res.err != nil {
		ui.LoadError = res.err
		return
	}
	ui.setCompare("Pinned baseline", res.file)
}

func (ui *FileUI) layoutCompare(gtx layout.Context, tab *CodeTab) layout.Dimensions {
	c := &ui.Compare
	if c.Stop.Clicked(gtx) {
		ui.setCompare("", nil)
		return layout.Dimensions{}
	}
	return c.Layout(gtx, ui.Theme, tab.Func, tab.Code.Analysis(), ui.loadOptions(), func(before bool) {
		if before {
			ui.pick(pickBefore)
		} else {
			ui.pick(pickAfter)
		}
	})
}

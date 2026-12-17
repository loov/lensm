package app

import (
	"loov.dev/lensm/internal/disasm"
)

type indexResult struct {
	file  *disasm.Shared
	index *disasm.Index
}

// startIndex scans the loaded file for callers and stats on its own
// goroutine, as it disassembles every function.
func (ui *FileUI) startIndex() {
	ui.Index = nil
	file := ui.File
	if ui.indexResults == nil {
		ui.Index = file.Index()
		return
	}
	held := file.Acquire()
	results, exited := ui.indexResults, ui.exited
	ui.workers.Go(func() {
		defer held.Close()
		index := held.Index()
		select {
		case results <- indexResult{file, index}:
		case <-exited:
		}
	})
}

// setIndex installs a scan unless another file loaded since.
func (ui *FileUI) setIndex(res indexResult) {
	if res.file == ui.File {
		ui.Index = res.index
	}
}

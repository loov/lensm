package app

import (
	"context"
	"errors"
	"os"

	"gioui.org/x/explorer"

	"loov.dev/lensm/internal/comparison"
	"loov.dev/lensm/internal/disasm"
)

// What a file pick is for.
type pickKind uint8

const (
	pickBinary pickKind = iota
	pickProfile
	// pickCompare loads a binary to compare the open one with.
	pickCompare
	pickBaseline
	pickBefore
	pickAfter
	// pickBaseProfile loads a profile to compare the profile with.
	pickBaseProfile
)

type pickerResult struct {
	kind pickKind
	path string

	bench  comparison.BenchmarkSet
	origin *disasm.Shared
	// file holds a comparison build or a pinned snapshot.
	file disasm.File
	ok   bool
	err  error
}

func (ui *FileUI) chooseFile() { ui.pick(pickBinary) }

// chooseProfile picks a pprof profile of the open binary.
func (ui *FileUI) chooseProfile() {
	if ui.File != nil {
		ui.pick(pickProfile)
	}
}

func (ui *FileUI) pick(kind pickKind) {
	if ui.pickerOpen || ui.picker == nil || ui.pickerResults == nil {
		return
	}
	// The native picker blocks until dismissed; running it here would
	// stall the frame in progress and freeze the window.
	ui.pickerOpen = true
	picker, results, exited := ui.picker, ui.pickerResults, ui.exited
	origin := ui.File
	go func() {
		res := pickerResult{kind: kind, origin: origin}
		// No extension filter: Go executables usually have none.
		file, err := picker.ChooseFile()
		switch {
		case err == nil:
			// The disassembler needs a path, not a reader; on desktop
			// platforms the explorer hands back an *os.File.
			if f, ok := file.(*os.File); ok {
				res.path, res.ok = f.Name(), true
			} else {
				res.err = errors.New("file picker did not return a local file path")
			}
			if res.ok && (kind == pickBefore || kind == pickAfter) {
				res.bench, res.err = comparison.ReadBenchmarks(file, res.path)
				res.ok = res.err == nil
			}
			_ = file.Close()
		case errors.Is(err, explorer.ErrUserDecline):
		default:
			res.err = err
		}
		// Load a binary to compare with here, off the UI goroutine.
		if res.ok && kind == pickCompare {
			res.file, res.err = loadFile(context.Background(), res.path)
			res.ok = res.err == nil
		}
		select {
		case results <- res:
		case <-exited:
			if res.file != nil {
				_ = res.file.Close()
			}
		}
	}()
}

func (ui *FileUI) finishPick(res pickerResult) {
	ui.pickerOpen = false
	switch {
	case res.kind == pickBefore || res.kind == pickAfter:
		if ui.Compare.File != nil && (res.kind == pickBefore || ui.File == res.origin) {
			ui.Compare.Benchmarks.Set(res.kind == pickBefore, res.bench, res.err)
		}
	case res.kind == pickBaseline:
		ui.finishBaseline(res)
	case (res.kind == pickProfile || res.kind == pickBaseProfile || res.kind == pickCompare) && res.origin != nil && res.origin != ui.File:
		if res.file != nil {
			_ = res.file.Close()
		}
		return
	case res.err != nil:
		ui.LoadError = res.err
	case !res.ok:
		return
	case res.kind == pickProfile:
		ui.setProfile(res.path, "")
	case res.kind == pickBaseProfile:
		ui.setBaseProfile(res.path)
		ui.saveSessionState()
	case res.kind == pickCompare:
		ui.setCompare(res.path, res.file)
	case res.kind == pickBinary:
		ui.LoadError = nil
		ui.copyStatus = ""
		ui.requestLoad(res.path)
	}
}

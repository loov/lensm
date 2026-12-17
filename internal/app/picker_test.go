package app

import (
	"path/filepath"
	"testing"

	"loov.dev/lensm/internal/disasm"
)

func TestIgnoreProfilePickedForOldBinary(t *testing.T) {
	ui := NewPreview()
	defer ui.Close()
	dir := t.TempDir()
	ui.Config.Path = filepath.Join(dir, "a")
	ui.SetFile(navigationTestFile{[]disasm.Func{sameNameFunc(16)}})
	res := pickerResult{kind: pickProfile, origin: ui.File, ok: true, path: filepath.Join(dir, "old.pprof")}
	ui.Config.Path = filepath.Join(dir, "b")
	ui.SetFile(navigationTestFile{[]disasm.Func{sameNameFunc(32)}})
	ui.finishPick(res)
	if ui.Settings.Sessions[0].Profile != "" {
		t.Errorf("saved stale profile in %s", ui.Settings.LastPath)
	}
}

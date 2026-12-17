package app

import (
	"loov.dev/lensm/internal/disasm"
	"testing"
)

func TestDiscardDocumentTaskAfterReload(t *testing.T) {
	ui := NewPreview()
	defer ui.Close()
	file := navigationTestFile{[]disasm.Func{navigationTestFunc("f")}}
	ui.SetFile(file)
	ui.completed = make(chan func())
	ui.runDocumentTask(func() func() { return func() { t.Error("applied stale result") } })
	apply := <-ui.completed
	ui.SetFile(file)
	apply()
}

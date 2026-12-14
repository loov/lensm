package codeview

import (
	"slices"
	"testing"

	"loov.dev/lensm/internal/disasm"
)

func TestDependencyHighlights(t *testing.T) {
	ui := UI{Code: &disasm.Code{Insts: []disasm.Inst{
		{Effects: &disasm.Effects{Writes: []string{"X1", "X2"}}},
		{Effects: &disasm.Effects{Reads: []string{"X2"}, Writes: []string{"X1"}}},
		{Effects: &disasm.Effects{Reads: []string{"X2", "X1"}}},
	}}}
	ui.traceDependencies()
	if !slices.Equal(ui.outputs[0], []string{"X2"}) || !slices.Equal(ui.outputs[1], []string{"X1"}) || len(ui.outputs[2]) != 0 {
		t.Fatalf("outputs %v", ui.outputs)
	}
}

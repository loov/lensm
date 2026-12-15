package main

import (
	"slices"
	"testing"

	"loov.dev/lensm/internal/disasm"
	"loov.dev/lensm/internal/gui"
	"loov.dev/lensm/internal/pprof"
	"loov.dev/lensm/internal/sidebar"
)

func TestSortFunctions(t *testing.T) {
	a, b := sameNameFunc(16), sameNameFunc(32)
	other := navigationTestFunc("other")
	ui := FileUI{Funcs: gui.NewFilterList[disasm.Func]()}
	ui.Funcs.SetItems([]disasm.Func{a, b, other})
	ui.Funcs.SetFilter("^f")
	ui.side.Functions.SortKey = sidebar.SortSize
	ui.functionsStyle().SortFunctions()
	ui.Index = &disasm.Index{Stats: []disasm.FuncStats{{Size: 1}, {Size: 3}, {Size: 3}}}
	ui.Index.Stats[0].Marks[0] = 2
	ui.functionsStyle().SortFunctions()
	if !slices.Equal(ui.Funcs.Filtered, []disasm.Func{b, a}) || ui.Funcs.SelectedItem != a || ui.Funcs.SelectedIndex() != 0 || ui.Funcs.List.Selected != 1 {
		t.Fatalf("size order %v, selection %v", ui.Funcs.Filtered, ui.Funcs.SelectedItem)
	}
	ui.Funcs.SetFilter("")
	if !slices.Equal(ui.Funcs.Filtered, []disasm.Func{b, other, a}) {
		t.Fatal("filter lost the stable order", ui.Funcs.Filtered)
	}
	ui.Funcs.SetFilter("[")
	ui.side.Functions.SortKey = sidebar.SortFirstMark
	ui.functionsStyle().SortFunctions()
	if ui.Funcs.Value(0) != "2" || !slices.Equal(ui.Funcs.Filtered, []disasm.Func{a, b, other}) {
		t.Fatal("invalid filter lost results or zero counts", ui.Funcs.Filtered)
	}

	ui.side.Functions.SortKey = sidebar.SortProfile
	ui.Index = nil
	ui.Profile = &pprof.Profile{Total: 10}
	ui.ProfileFlat = []int64{0, 0, 10}
	ui.functionsStyle().SortFunctions()
	if ui.Funcs.Filtered[0] != other || ui.Funcs.Value(2) != "100%" {
		t.Fatal("profile order", ui.Funcs.Filtered)
	}
	ui.Profile = &pprof.Profile{Total: 10}
	ui.ProfileFlat = []int64{0, 10, 0}
	ui.functionsStyle().SortFunctions()
	if ui.Funcs.Filtered[0] != b {
		t.Fatal("stale profile order", ui.Funcs.Filtered)
	}
	ui.Profile = nil
	ui.functionsStyle().SortFunctions()
	if ui.Funcs.Value != nil || !slices.Equal(ui.Funcs.Filtered, []disasm.Func{a, b, other}) {
		t.Fatal("failed to restore file order")
	}
}

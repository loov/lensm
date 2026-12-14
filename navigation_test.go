package main

import (
	"testing"

	"loov.dev/lensm/internal/disasm"
	"loov.dev/lensm/internal/gui"
)

func TestNavigationHistory(t *testing.T) {
	funcs := []disasm.Func{navigationTestFunc("A"), navigationTestFunc("B"), navigationTestFunc("C"), navigationTestFunc("D"), navigationTestFunc("E"), navigationTestFunc("F")}
	ui := FileUI{Funcs: gui.NewFilterList[disasm.Func]()}
	ui.SetFile(navigationTestFile{funcs})
	defer ui.File.Close()

	ui.openTab(funcs[0], false)
	if ui.CanBack() {
		t.Fatal("duplicate visit created a history entry")
	}
	for _, fn := range funcs[1:4] {
		ui.previewTab(fn)
	}
	ui.openTab(funcs[4], false)
	ui.previewTab(funcs[5])

	check := func(want string) {
		t.Helper()
		if ui.Current() != want || ui.activeTab().Name != want || ui.Funcs.SelectedItem.Name() != want {
			t.Fatalf("history %q, tab %q, sidebar %q, want %q", ui.Current(), ui.activeTab().Name, ui.Funcs.SelectedItem.Name(), want)
		}
	}
	for _, want := range []string{"E", "D", "A"} {
		ui.navigateBack()
		check(want)
	}
	if ui.CanBack() {
		t.Fatal("intermediate previews left extra entries")
	}
	ui.navigateBack()
	check("A")
	ui.navigateForward()
	check("D")
	ui.openTab(funcs[1], false)
	if ui.CanForward() {
		t.Fatal("new visit kept forward history")
	}
	ui.navigateBack()
	check("D")
}

func TestBrowseThroughPinnedTab(t *testing.T) {
	for _, keep := range []bool{false, true} {
		funcs := []disasm.Func{navigationTestFunc("A"), navigationTestFunc("B"), navigationTestFunc("C")}
		ui := FileUI{Funcs: gui.NewFilterList[disasm.Func]()}
		ui.SetFile(navigationTestFile{funcs})
		defer ui.File.Close()
		ui.openTab(funcs[1], false)
		ui.previewTab(funcs[0])
		want := "B"
		if keep {
			ui.keepActiveTab()
			want = "A"
		}
		ui.previewTab(funcs[2])
		ui.navigateBack()
		if got := ui.activeTab(); got.Name != want || got.Preview {
			t.Errorf("keep=%t: Back reached %q (preview=%t), want pinned %q", keep, got.Name, got.Preview, want)
		}
		ui.navigateForward()
		if got := ui.activeTab(); got.Name != "C" || !got.Preview {
			t.Errorf("keep=%t: Forward lost preview C", keep)
		}
	}
}

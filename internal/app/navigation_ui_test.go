package app

import (
	"image"
	"path/filepath"
	"testing"

	"gioui.org/f32"
	"gioui.org/layout"
	"gioui.org/widget/material"

	"loov.dev/lensm/internal/disasm"
	"loov.dev/lensm/internal/gui"
)

type navigationTestFunc string

func (fn navigationTestFunc) Name() string { return string(fn) }
func (fn navigationTestFunc) Load(disasm.Options) (*disasm.Code, error) {
	return &disasm.Code{Name: string(fn)}, nil
}

type navigationTestFile struct{ funcs []disasm.Func }

func (file navigationTestFile) Close() error         { return nil }
func (file navigationTestFile) Funcs() []disasm.Func { return file.funcs }

type sameNameFunc uint64

func (fn sameNameFunc) Name() string            { return "f" }
func (fn sameNameFunc) Range() (uint64, uint64) { return uint64(fn), 4 }
func (fn sameNameFunc) Load(disasm.Options) (*disasm.Code, error) {
	return &disasm.Code{Name: fn.Name(), Insts: []disasm.Inst{{PC: uint64(fn), Text: "RET"}}}, nil
}

func TestOpenAddressWithSameFunctionName(t *testing.T) {
	funcs := []disasm.Func{sameNameFunc(16), sameNameFunc(32)}
	ui := &FileUI{Document: Document{File: disasm.Share(navigationTestFile{funcs})}, Funcs: gui.NewFilterList[disasm.Func](), Navigation: Navigation{ActiveTab: -1}}
	ui.Funcs.SetItems(funcs)
	first := ui.openTab(ui.findPC(16), false)
	tab := ui.openTab(ui.findPC(32), false)
	ui.Funcs.SetFilter("hidden")
	ui.Funcs.SetFilter("f")
	if ui.Funcs.SelectedItem != tab.Func || ui.Funcs.List.Selected != 1 {
		t.Errorf("sidebar selected %v at row %d, want the second f", ui.Funcs.SelectedItem, ui.Funcs.List.Selected)
	}
	// A call can open the namesake while the original is still drawing.
	if first.Code.Code == nil || first.Code.Insts[0].PC != 16 {
		t.Fatal("opening the target replaced the listing during layout")
	}
	if got := tab.Code.Insts[0].PC; got != 32 {
		t.Fatalf("opened address 32, showing %d", got)
	}
}

func TestNamesakeHistoryAndReload(t *testing.T) {
	file := navigationTestFile{[]disasm.Func{sameNameFunc(16), sameNameFunc(32), navigationTestFunc("other")}}
	ui := &FileUI{Funcs: gui.NewFilterList[disasm.Func](), Navigation: Navigation{ActiveTab: -1}}
	ui.Config.Path = t.TempDir() + "/bin"
	ui.SetFile(file)
	check := func(want uint64) {
		t.Helper()
		if got := ui.activeTab().Code.Insts[0].PC; got != want {
			t.Fatalf("showing %d, want %d", got, want)
		}
	}
	ui.openTab(ui.findPC(16), false)
	ui.openTab(ui.findPC(32), false)
	ui.openTab(ui.findFunc("other"), false)
	ui.navigateBack()
	check(32)
	ui.navigateBack()
	check(16)
	ui.navigateForward()
	check(32)
	ui.SetFile(file)
	check(32)
	original := ui.Config.Path
	ui.Config.Path += ".new"
	ui.SetFile(file)
	ui.Config.Path = original
	ui.SetFile(file)
	check(32)
}

func TestFileUINavigationBackAndForward(t *testing.T) {
	functions := []disasm.Func{
		navigationTestFunc("main.A"),
		navigationTestFunc("main.B"),
		navigationTestFunc("main.C"),
	}
	theme := gui.NewTheme(material.NewTheme(), false)
	ui := &FileUI{
		Theme:      theme,
		Document:   Document{File: disasm.Share(navigationTestFile{funcs: functions})},
		Funcs:      gui.NewFilterList[disasm.Func](),
		Navigation: Navigation{ActiveTab: -1},
	}
	ui.Funcs.SetItems(functions)

	ui.openTab(functions[0], false)
	ui.openTab(functions[1], true)
	ui.openTab(functions[2], true)
	if got := ui.Navigation.Current(); got != "main.C" {
		t.Fatalf("current history entry = %q", got)
	}

	ui.navigateBack()
	if got := ui.activeTab().Name; got != "main.B" {
		t.Fatalf("active tab after Back = %q", got)
	}
	ui.navigateForward()
	if got := ui.activeTab().Name; got != "main.C" {
		t.Fatalf("active tab after Forward = %q", got)
	}
}

func TestFileUIPreviewTab(t *testing.T) {
	functions := []disasm.Func{
		navigationTestFunc("main.A"),
		navigationTestFunc("main.B"),
		navigationTestFunc("main.C"),
	}
	theme := gui.NewTheme(material.NewTheme(), false)
	ui := &FileUI{
		Theme:      theme,
		Document:   Document{File: disasm.Share(navigationTestFile{funcs: functions})},
		Funcs:      gui.NewFilterList[disasm.Func](),
		Navigation: Navigation{ActiveTab: -1},
	}
	ui.Funcs.SetItems(functions)

	// Browsing the list only ever keeps a single preview tab.
	ui.previewTab(functions[0])
	ui.previewTab(functions[1])
	ui.previewTab(functions[2])
	if len(ui.CodeTabs) != 1 {
		t.Fatalf("preview browsing tabs = %d, want 1", len(ui.CodeTabs))
	}
	if got := ui.activeTab().Name; got != "main.C" {
		t.Fatalf("preview tab name = %q", got)
	}

	// Clicking the tab keeps it; the next preview opens a second tab.
	ui.selectTab(0)
	if ui.CodeTabs[0].Preview {
		t.Fatalf("tab still preview after selectTab")
	}
	ui.previewTab(functions[0])
	if len(ui.CodeTabs) != 2 {
		t.Fatalf("tabs after keeping = %d, want 2", len(ui.CodeTabs))
	}

	// Acting on the preview content keeps it too.
	if !ui.activeTab().Preview {
		t.Fatalf("expected active tab to be preview")
	}
	ui.keepActiveTab()
	if ui.activeTab().Preview {
		t.Fatalf("keepActiveTab did not clear Preview")
	}
}

// TestFileUIReloadKeepsView checks that reloading the same binary, as
// watch mode does, keeps each tab's selection and preview state.
func TestFileUIReloadKeepsView(t *testing.T) {
	functions := []disasm.Func{navigationTestFunc("main.A"), sameNameFunc(16)}
	theme := gui.NewTheme(material.NewTheme(), false)
	ui := &FileUI{
		Theme:      theme,
		Funcs:      gui.NewFilterList[disasm.Func](),
		Navigation: Navigation{ActiveTab: -1},
	}
	ui.SetFile(navigationTestFile{funcs: functions})
	ui.openTab(functions[0], false)
	ui.previewTab(functions[1])
	ui.activeTab().Code.SelectedAsm = 0

	ui.SetFile(navigationTestFile{funcs: functions})
	if len(ui.CodeTabs) != 2 {
		t.Fatalf("%d tabs after reload, want 2", len(ui.CodeTabs))
	}
	tab := ui.activeTab()
	if tab.Name != "f" || !tab.Preview || tab.Code.SelectedAsm != 0 {
		t.Fatalf("active tab after reload = %s preview=%v selected=%d", tab.Name, tab.Preview, tab.Code.SelectedAsm)
	}
}

func TestTabSharesCachedCode(t *testing.T) {
	cached := &disasm.Code{Insts: []disasm.Inst{{RefOffset: 1}, {}}}
	tab := &CodeTab{Func: navigationTestFunc("f")}
	ui := FileUI{Navigation: Navigation{CodeTabs: []*CodeTab{tab}}}
	ui.setTabCode(codeResult{tab: tab, fn: tab.Func, code: cached})
	if tab.Code.Code != cached {
		t.Fatal("tab should share the cached disassembly")
	}
}

func TestKeepPreviewThenBack(t *testing.T) {
	funcs := []disasm.Func{navigationTestFunc("a"), navigationTestFunc("b"), navigationTestFunc("c")}
	ui := &FileUI{Funcs: gui.NewFilterList[disasm.Func]()}
	ui.SetFile(navigationTestFile{funcs})
	defer ui.File.Close()
	ui.previewTab(funcs[1])
	ui.keepActiveTab()
	ui.previewTab(funcs[2])
	ui.navigateBack()
	if got := ui.activeTab().Name; got != "b" {
		t.Fatalf("back skipped kept preview, showing %q", got)
	}
}

// Exercise sequences against the window's navigation without a renderer.
func FuzzNavigation(f *testing.F) {
	f.Add([]byte{0, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12})
	f.Add([]byte{2, 5, 7, 6, 8, 8, 9, 10, 10, 10, 8})
	f.Fuzz(func(t *testing.T, actions []byte) {
		funcs := []disasm.Func{sameNameFunc(16), sameNameFunc(32), navigationTestFunc("other"), navigationTestFunc("empty")}
		ui := FileUI{Funcs: gui.NewFilterList[disasm.Func]()}
		ui.SetFile(navigationTestFile{funcs})
		defer func() { ui.File.Close() }()
		for _, a := range actions[:min(len(actions), 256)] {
			switch a % 14 {
			case 0, 1, 2, 3:
				ui.openTab(funcs[a%14], a&16 != 0)
			case 4, 5, 6, 7:
				ui.previewTab(funcs[a%14-4])
			case 8:
				ui.navigateBack()
			case 9:
				ui.navigateForward()
			case 10:
				ui.closeTab(ui.ActiveTab)
			case 11:
				ui.keepActiveTab()
			case 12:
				ui.activateTab(int(a>>4) % max(len(ui.CodeTabs), 1))
			case 13:
				ui.SetFile(navigationTestFile{funcs})
			}
			previews := 0
			for _, tab := range ui.CodeTabs {
				if tab.Preview {
					previews++
				}
			}
			if previews > 1 {
				t.Fatal("multiple previews")
			}
			tab := ui.activeTab()
			if tab == nil {
				if len(ui.CodeTabs) != 0 || ui.Funcs.SelectedItem != nil {
					t.Fatal("lost active tab")
				}
				continue
			}
			if ui.Funcs.SelectedItem != tab.Func {
				t.Fatal("sidebar disagrees with tab")
			}
			visits, i := ui.Navigation.Entries()
			if i < 0 || i >= len(visits) || visits[i] != disasm.Ref(tab.Func) {
				t.Fatalf("history %v at %d disagrees with %v", visits, i, tab.Func)
			}
		}
	})
}

func TestLateTabLoadAfterClose(t *testing.T) {
	tab := &CodeTab{Func: navigationTestFunc("f"), loading: true}
	ui := FileUI{Funcs: gui.NewFilterList[disasm.Func](), Navigation: Navigation{CodeTabs: []*CodeTab{tab}}}
	ui.closeTab(0)
	ui.setTabCode(codeResult{tab: tab, fn: tab.Func, code: &disasm.Code{Name: "f"}})
	if tab.Code.Loaded() || ui.activeTab() != nil {
		t.Fatal("installed a result for a closed tab")
	}
}

func TestPreviewAcrossWatchReload(t *testing.T) {
	funcs := []disasm.Func{navigationTestFunc("a"), navigationTestFunc("b"), navigationTestFunc("c")}
	ui := FileUI{Funcs: gui.NewFilterList[disasm.Func]()}
	ui.SetFile(navigationTestFile{funcs})
	ui.previewTab(funcs[1])
	ui.SetFile(navigationTestFile{funcs})
	defer ui.File.Close()
	ui.previewTab(funcs[2])
	ui.navigateBack()
	if got := ui.activeTab().Name; got != "a" {
		t.Fatalf("watch reload pinned an intermediate preview: %q", got)
	}
}

func TestReloadMovesEntryWithoutVisit(t *testing.T) {
	ui := FileUI{Funcs: gui.NewFilterList[disasm.Func]()}
	file := func(body sameNameFunc) navigationTestFile {
		return navigationTestFile{[]disasm.Func{navigationTestFunc("start"), body, navigationTestFunc("end")}}
	}
	ui.SetFile(file(16))
	ui.openTab(ui.findPC(16), false)
	ui.openTab(ui.findFunc("end"), false)
	ui.navigateBack()
	ui.SetFile(file(32))
	defer ui.File.Close()
	if ui.activeTab().Func != sameNameFunc(32) || !ui.CanForward() {
		t.Fatal("reload lost the current function or its forward history")
	}
	ui.navigateBack()
	if got := ui.activeTab().Name; got != "start" {
		t.Fatalf("Back after relocation reopened %q", got)
	}
	ui.navigateForward()
	if ui.activeTab().Func != sameNameFunc(32) {
		t.Fatal("Forward lost the relocated function")
	}
	ui.navigateForward()
	if got := ui.activeTab().Name; got != "end" {
		t.Fatalf("Forward after relocation reached %q", got)
	}
}

func TestHistoryMenu(t *testing.T) {
	funcs := []disasm.Func{navigationTestFunc("pkg.A"), sameNameFunc(16), sameNameFunc(32)}
	ui := FileUI{Theme: gui.NewTheme(material.NewTheme(), false), Funcs: gui.NewFilterList[disasm.Func](), side: sidebarState{Panel: panelLoops}}
	ui.SetFile(navigationTestFile{funcs})
	defer ui.File.Close()
	ui.openTab(funcs[1], false)
	ui.openTab(funcs[2], false)
	click := drawForClicks(image.Pt(440, 320), func(gtx layout.Context) layout.Dimensions {
		ui.updateHistoryMenu(gtx)
		return ui.layoutHistoryMenu(gtx)
	})
	click(f32.Pt(10, 12))
	if !ui.HistoryMenu.Open {
		t.Fatal("history did not open")
	}
	// The second newest visit is the first of two identically named bodies.
	click(f32.Pt(65, 68))
	if ui.HistoryMenu.Open || ui.activeTab().Func != funcs[1] || !ui.CanForward() || ui.side.Panel != panelLoops {
		t.Fatalf("after choosing history: open %v, tab %v, index %d, panel %d", ui.HistoryMenu.Open, ui.activeTab().Func, ui.index, ui.side.Panel)
	}
	ui.navigateForward()
	if ui.activeTab().Func != funcs[2] {
		t.Fatal("history lost the next visit")
	}
}

func TestReloadDropsMissingBodySelection(t *testing.T) {
	ui := NewPreview()
	defer ui.Close()
	ui.Config.Path = filepath.Join(t.TempDir(), "a")
	ui.SetFile(navigationTestFile{[]disasm.Func{sameNameFunc(16), sameNameFunc(32)}})
	ui.openTab(sameNameFunc(32), false).Code.SelectedAsm = 0
	ui.SetFile(navigationTestFile{[]disasm.Func{sameNameFunc(16)}})
	if got := ui.Settings.Sessions[0].Tabs[0]; got.View != "" {
		t.Errorf("previous body removed, now selected %#v", got)
	}
}

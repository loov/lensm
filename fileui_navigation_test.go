package main

import (
	"image"
	"testing"
	"time"

	"gioui.org/f32"
	"gioui.org/io/input"
	"gioui.org/io/key"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/text"
	"gioui.org/unit"

	"gioui.org/widget/material"

	"loov.dev/lensm/internal/disasm"
	"loov.dev/lensm/internal/gui"
	"loov.dev/lensm/internal/pprof"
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
	functions := []disasm.Func{navigationTestFunc("main.A"), navigationTestFunc("main.B")}
	theme := gui.NewTheme(material.NewTheme(), false)
	ui := &FileUI{
		Theme:      theme,
		Funcs:      gui.NewFilterList[disasm.Func](),
		Navigation: Navigation{ActiveTab: -1},
	}
	ui.SetFile(navigationTestFile{funcs: functions})
	ui.openTab(functions[0], false)
	ui.previewTab(functions[1])
	ui.activeTab().Code.SelectedAsm = 5

	ui.SetFile(navigationTestFile{funcs: functions})
	if len(ui.CodeTabs) != 2 {
		t.Fatalf("%d tabs after reload, want 2", len(ui.CodeTabs))
	}
	tab := ui.activeTab()
	if tab.Name != "main.B" || !tab.Preview || tab.Code.SelectedAsm != 5 {
		t.Fatalf("active tab after reload = %s preview=%v selected=%d", tab.Name, tab.Preview, tab.Code.SelectedAsm)
	}
}

func TestTabLayoutLeavesCachedInstructionsAlone(t *testing.T) {
	cached := &disasm.Code{Insts: []disasm.Inst{{RefOffset: 1}, {}}}
	tab := &CodeTab{Func: navigationTestFunc("f")}
	ui := FileUI{Navigation: Navigation{CodeTabs: []*CodeTab{tab}}}
	ui.setTabCode(codeResult{tab: tab, fn: tab.Func, code: cached})
	tab.Code.LayoutJumps(10)
	if cached.MaxJump != 0 || cached.Insts[0].RefStack != 0 {
		t.Fatal("tab changed jump layout in the shared code")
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

func TestShortSidebar(t *testing.T) {
	ui := FileUI{Theme: gui.NewTheme(material.NewTheme(), false), Funcs: gui.NewFilterList[disasm.Func]()}
	var router input.Router
	const height = 180
	draw := func(focusFilter bool) {
		gtx := layout.Context{
			Source: router.Source(), Ops: new(op.Ops), Now: time.Now(),
			Constraints: layout.Exact(image.Pt(40, height)),
		}
		if focusFilter {
			ui.focusFilter(gtx)
		}
		ui.layoutStrip(gtx)
		router.Frame(gtx.Ops)
	}
	click := func(y float32) {
		p := f32.Pt(20, y)
		router.Queue(pointer.Event{Source: pointer.Mouse, Kind: pointer.Press, Buttons: pointer.ButtonPrimary, Position: p},
			pointer.Event{Source: pointer.Mouse, Kind: pointer.Release, Position: p})
		draw(false)
	}
	draw(false)
	router.Queue(pointer.Event{Source: pointer.Mouse, Kind: pointer.Scroll, Position: f32.Pt(20, 100), Scroll: f32.Pt(0, 1000)})
	draw(false)
	draw(false)
	// At the end of the list, Calls sits just above Watch.
	const button = 34 // 30 dp button with 2 dp padding above and below
	const watchY = height - 6 - button/2
	click(watchY - button)
	if ui.Panel != panelCalls || ui.Settings.HideSidebar {
		t.Fatal("could not reach Calls in a short window")
	}
	click(watchY)
	if !ui.Config.Watch || ui.Panel != panelCalls {
		t.Fatal("Watch should stay at the bottom and leave the panel alone")
	}
	draw(true)
	if ui.Panel != panelFunctions || ui.panelStrip.Position.First != 0 || ui.panelStrip.Position.Offset != 0 {
		t.Fatal("focusing the filter should reveal Functions")
	}
}

// sidebarKeys sends keyboard input through Gio, including the frame
// that registers the key filters and the one that applies focus changes.
func sidebarKeys(t *testing.T) (*FileUI, func(...key.Event)) {
	t.Helper()
	base := material.NewTheme()
	base.Shaper = text.NewShaper(text.WithCollection(gui.LoadFonts("")))
	ui := NewFileUI(&gui.Windows{}, base)
	ui.settingsPath = ""
	ui.Settings = DefaultAppSettings()
	ui.ShowGoAsm.Value = true
	ui.SetFile(navigationTestFile{[]disasm.Func{navigationTestFunc("a"), navigationTestFunc("b")}})
	t.Cleanup(func() { ui.File.Close() })
	var router input.Router
	press := func(keys ...key.Event) {
		for _, k := range keys {
			router.Queue(k)
		}
		for range 2 {
			gtx := layout.Context{Ops: new(op.Ops), Source: router.Source(), Now: time.Now(), Metric: unit.Metric{PxPerDp: 1, PxPerSp: 1}, Constraints: layout.Exact(image.Pt(1200, 700))}
			ui.Layout(gtx)
			router.Frame(gtx.Ops)
		}
	}
	press()
	return ui, press
}

func TestPanelShortcuts(t *testing.T) {
	ui, press := sidebarKeys(t)
	ui.Settings.HideSidebar, ui.GraphFull = true, true
	for i, panel := range []int{panelFunctions, panelComments, panelInspector, panelLoops, panelPerformance, panelCalls} {
		press(key.Event{Name: key.Name(string('1' + rune(i))), Modifiers: key.ModShortcut, State: key.Press})
		if ui.Panel != panel || ui.Settings.HideSidebar || ui.GraphFull {
			t.Fatalf("shortcut %d: panel %d, hidden %v, full graph %v", i+1, ui.Panel, ui.Settings.HideSidebar, ui.GraphFull)
		}
	}
	press(key.Event{Name: "6", Modifiers: key.ModShortcut, State: key.Press})
	if ui.Settings.HideSidebar {
		t.Fatal("repeating the shortcut hid the panel")
	}
	press(key.Event{Name: "1", State: key.Press}, key.Event{Name: "2", Modifiers: key.ModShortcut, State: key.Release})
	if ui.Panel != panelCalls {
		t.Fatal("unmodified digit or key release changed panels")
	}
	press(key.Event{Name: "B", Modifiers: key.ModShortcut, State: key.Press})
	if !ui.Settings.HideSidebar {
		t.Fatal("sidebar toggle stopped working")
	}
	ui.Shortcuts.Open = true
	press(key.Event{Name: "1", Modifiers: key.ModShortcut, State: key.Press})
	if ui.Panel != panelCalls || !ui.Settings.HideSidebar {
		t.Fatal("panel opened behind the shortcuts dialog")
	}
}

func TestHeldShortcutHints(t *testing.T) {
	ui, press := sidebarKeys(t)
	mod := shortcutModifier()
	press(key.Event{Name: mod, State: key.Press})
	if !ui.showShortcutHints() || ui.funcSort.KeyHint != "S" {
		t.Fatal("modifier press did not show shortcuts")
	}
	press(key.Event{Name: "4", Modifiers: key.ModShortcut, State: key.Press})
	if !ui.showShortcutHints() || ui.Panel != panelLoops {
		t.Fatal("using the shortcut hid the hints early")
	}
	press(key.Event{Name: mod, Modifiers: key.ModShift | key.ModShortcut, State: key.Release})
	if ui.showShortcutHints() {
		t.Fatal("release with another modifier held left the hints visible")
	}

	press(key.Event{Name: mod, Modifiers: key.ModShortcut, State: key.Press})
	ui.Shortcuts.Open = true
	if ui.showShortcutHints() {
		t.Fatal("hints visible behind dialog")
	}
	press(key.Event{Name: mod, State: key.Release})
	ui.Shortcuts.Open = false
	if ui.showShortcutHints() {
		t.Fatal("release while dialog was open left hints visible")
	}
}

func TestSortShortcuts(t *testing.T) {
	ui, press := sidebarKeys(t)
	ui.Index = &disasm.Index{Stats: []disasm.FuncStats{{Size: 10}, {Size: 20}}}
	open := key.Event{Name: "S", Modifiers: key.ModShortcut, State: key.Press}
	down := key.Event{Name: key.NameDownArrow, State: key.Press}
	ui.Panel = panelLoops
	ui.Settings.HideSidebar = true
	press(open)
	if ui.Panel != panelFunctions || ui.Settings.HideSidebar || !ui.funcSort.Menu.Open {
		t.Fatal("Sort by did not open from the hidden Loops panel")
	}
	press(down)
	if ui.funcSortKey != sortName || !ui.funcSort.Menu.Open {
		t.Fatal("moved the sort before confirmation")
	}
	press(key.Event{Name: key.NameReturn, State: key.Press})
	if ui.funcSortKey != sortSize || ui.funcSort.Menu.Open || ui.Funcs.Filtered[0].Name() != "b" || ui.activeTab().Name != "a" {
		t.Fatalf("sort %d, open %v, order %v, tab %v", ui.funcSortKey, ui.funcSort.Menu.Open, ui.Funcs.Filtered, ui.activeTab().Name)
	}
	press(open)
	press(down)
	press(key.Event{Name: key.NameEscape, State: key.Press})
	if ui.funcSortKey != sortSize || ui.funcSort.Menu.Open {
		t.Fatal("Escape changed the order")
	}
	ui.Funcs.SetFilter("a")
	press(key.Event{Name: "F", Modifiers: key.ModShortcut, State: key.Press})
	press(open)
	press(key.Event{Name: "8", State: key.Press})
	if !ui.funcSort.Menu.Open {
		t.Fatal("profile sorting was available without a profile")
	}
	press(key.Event{Name: "3", State: key.Press})
	if ui.funcSortKey != sortFirstMark || ui.funcSort.Menu.Open || ui.Funcs.Filter.Text() != "a" {
		t.Fatal("digit did not select Spills or changed the filter")
	}
	ui.Profile = &pprof.Profile{Total: 100}
	ui.ProfileFlat = []int64{0, 100}
	press(open)
	press(key.Event{Name: "8", State: key.Press})
	if ui.funcSortKey != sortProfile || ui.funcSort.Menu.Open {
		t.Fatal("could not select profile by number")
	}
	press(open)
	press(key.Event{Name: "4", Modifiers: key.ModShortcut, State: key.Press})
	press(key.Event{Name: "1", Modifiers: key.ModShortcut, State: key.Press})
	if ui.funcSort.Menu.Open || ui.funcSortKey != sortProfile {
		t.Fatal("changing panels left the menu open or changed sort order")
	}
}

func TestSidebarMoveAndEnter(t *testing.T) {
	base := material.NewTheme()
	base.Shaper = text.NewShaper(text.WithCollection(gui.LoadFonts("")))
	ui := NewFileUI(&gui.Windows{}, base)
	ui.settingsPath = ""
	ui.Settings = DefaultAppSettings()
	ui.ShowGoAsm.Value = true
	ui.SetFile(navigationTestFile{[]disasm.Func{navigationTestFunc("a"), navigationTestFunc("b"), navigationTestFunc("c")}})
	defer ui.File.Close()
	ui.previewTab(ui.File.Funcs()[1])
	var router input.Router
	draw := func(focus bool) {
		gtx := layout.Context{Ops: new(op.Ops), Source: router.Source(), Now: time.Now(), Metric: unit.Metric{PxPerDp: 1, PxPerSp: 1}, Constraints: layout.Exact(image.Pt(1200, 700))}
		ui.Layout(gtx)
		if focus {
			gtx.Execute(key.FocusCmd{Tag: &ui.Funcs.List})
		}
		router.Frame(gtx.Ops)
	}
	draw(true)
	draw(false)
	router.Queue(key.Event{Name: key.NameDownArrow, State: key.Press}, key.Event{Name: key.NameReturn, State: key.Press})
	draw(false)
	draw(false)
	if tab := ui.activeTab(); tab.Name != "c" || tab.Preview || len(ui.CodeTabs) != 2 {
		t.Fatalf("after Down+Enter showing %s, preview=%v, tabs=%d", tab.Name, tab.Preview, len(ui.CodeTabs))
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

// drawForClicks draws a widget once, then sends a mouse click and
// redraws it each time the returned function is called.
func drawForClicks(size image.Point, w layout.Widget) func(f32.Point) {
	var router input.Router
	draw := func() {
		gtx := layout.Context{Source: router.Source(), Ops: new(op.Ops), Now: time.Now(), Constraints: layout.Constraints{Max: size}}
		w(gtx)
		router.Frame(gtx.Ops)
	}
	draw()
	return func(p f32.Point) {
		router.Queue(pointer.Event{Source: pointer.Mouse, Kind: pointer.Press, Buttons: pointer.ButtonPrimary, Position: p},
			pointer.Event{Source: pointer.Mouse, Kind: pointer.Release, Position: p})
		draw()
	}
}

func TestCallsViews(t *testing.T) {
	ui := FileUI{Theme: gui.NewTheme(material.NewTheme(), false), Panel: panelCalls}
	click := drawForClicks(image.Pt(240, 400), ui.layoutPanel)
	for _, step := range []struct {
		x     float32
		graph bool
	}{{210, true}, {210, true}, {145, false}} {
		p := f32.Pt(step.x, 22)
		click(p)
		if ui.graphView.Value != step.graph || ui.callersView.Value == step.graph || ui.ShowGraph {
			t.Fatalf("clicked at %v, callers %v, graph %v, whole profile %v", p, ui.callersView.Value, ui.graphView.Value, ui.ShowGraph)
		}
	}
}

func TestHistoryMenu(t *testing.T) {
	funcs := []disasm.Func{navigationTestFunc("pkg.A"), sameNameFunc(16), sameNameFunc(32)}
	ui := FileUI{Theme: gui.NewTheme(material.NewTheme(), false), Funcs: gui.NewFilterList[disasm.Func](), Panel: panelLoops}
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
	if ui.HistoryMenu.Open || ui.activeTab().Func != funcs[1] || !ui.CanForward() || ui.Panel != panelLoops {
		t.Fatalf("after choosing history: open %v, tab %v, index %d, panel %d", ui.HistoryMenu.Open, ui.activeTab().Func, ui.index, ui.Panel)
	}
	ui.navigateForward()
	if ui.activeTab().Func != funcs[2] {
		t.Fatal("history lost the next visit")
	}
}

func TestFunctionSortMenu(t *testing.T) {
	funcs := []disasm.Func{navigationTestFunc("pkg.A"), navigationTestFunc("pkg.B")}
	ui := FileUI{Theme: gui.NewTheme(material.NewTheme(), false), Funcs: gui.NewFilterList[disasm.Func]()}
	ui.SetFile(navigationTestFile{funcs})
	defer ui.File.Close()
	ui.Index = &disasm.Index{Stats: []disasm.FuncStats{{Size: 10}, {Size: 20}}}
	click := drawForClicks(image.Pt(220, 400), ui.layoutPanel)
	click(f32.Pt(110, 22)) // Sort by
	click(f32.Pt(110, 75)) // Size
	if ui.funcSortKey != sortSize || ui.Funcs.Filtered[0] != funcs[1] || ui.Funcs.SelectedItem != funcs[0] {
		t.Fatalf("sort %d, order %v, selection %v", ui.funcSortKey, ui.Funcs.Filtered, ui.Funcs.SelectedItem)
	}
}

func TestPerformanceFilterControls(t *testing.T) {
	ui := FileUI{Theme: gui.NewTheme(material.NewTheme(), false), Panel: panelPerformance}
	click := drawForClicks(image.Pt(220, 500), ui.layoutPanel)
	click(f32.Pt(185, 22)) // Filters
	click(f32.Pt(24, 56))  // Marked instructions only
	click(f32.Pt(185, 22))
	if ui.showFilters || !ui.markedOnly.Value {
		t.Fatal("collapsing filters lost the marked-only selection")
	}
}

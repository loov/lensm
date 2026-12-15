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
	"loov.dev/lensm/internal/sidebar"
)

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
	if ui.side.Panel != panelCalls || ui.Settings.HideSidebar {
		t.Fatal("could not reach Calls in a short window")
	}
	click(watchY)
	if !ui.Config.Watch || ui.side.Panel != panelCalls {
		t.Fatal("Watch should stay at the bottom and leave the panel alone")
	}
	draw(true)
	if ui.side.Panel != panelFunctions || ui.side.panelStrip.Position.First != 0 || ui.side.panelStrip.Position.Offset != 0 {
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
	ui.Settings.HideSidebar, ui.Graphs.Full = true, true
	for i, panel := range []int{panelFunctions, panelComments, panelInspector, panelLoops, panelPerformance, panelCalls} {
		press(key.Event{Name: key.Name(string('1' + rune(i))), Modifiers: key.ModShortcut, State: key.Press})
		if ui.side.Panel != panel || ui.Settings.HideSidebar || ui.Graphs.Full {
			t.Fatalf("shortcut %d: panel %d, hidden %v, full graph %v", i+1, ui.side.Panel, ui.Settings.HideSidebar, ui.Graphs.Full)
		}
	}
	press(key.Event{Name: "6", Modifiers: key.ModShortcut, State: key.Press})
	if ui.Settings.HideSidebar {
		t.Fatal("repeating the shortcut hid the panel")
	}
	press(key.Event{Name: "1", State: key.Press}, key.Event{Name: "2", Modifiers: key.ModShortcut, State: key.Release})
	if ui.side.Panel != panelCalls {
		t.Fatal("unmodified digit or key release changed panels")
	}
	press(key.Event{Name: "B", Modifiers: key.ModShortcut, State: key.Press})
	if !ui.Settings.HideSidebar {
		t.Fatal("sidebar toggle stopped working")
	}
	ui.Shortcuts.Open = true
	press(key.Event{Name: "1", Modifiers: key.ModShortcut, State: key.Press})
	if ui.side.Panel != panelCalls || !ui.Settings.HideSidebar {
		t.Fatal("panel opened behind the shortcuts dialog")
	}
}

func TestHeldShortcutHints(t *testing.T) {
	ui, press := sidebarKeys(t)
	mod := shortcutModifier()
	press(key.Event{Name: mod, State: key.Press})
	if !ui.showShortcutHints() || ui.side.Functions.Sort.KeyHint != "S" {
		t.Fatal("modifier press did not show shortcuts")
	}
	press(key.Event{Name: "4", Modifiers: key.ModShortcut, State: key.Press})
	if !ui.showShortcutHints() || ui.side.Panel != panelLoops {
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
	ui.side.Panel = panelLoops
	ui.Settings.HideSidebar = true
	press(open)
	if ui.side.Panel != panelFunctions || ui.Settings.HideSidebar || !ui.side.Functions.Sort.Menu.Open {
		t.Fatal("Sort by did not open from the hidden Loops panel")
	}
	press(down)
	if ui.side.Functions.SortKey != sidebar.SortName || !ui.side.Functions.Sort.Menu.Open {
		t.Fatal("moved the sort before confirmation")
	}
	press(key.Event{Name: key.NameReturn, State: key.Press})
	if ui.side.Functions.SortKey != sidebar.SortSize || ui.side.Functions.Sort.Menu.Open || ui.Funcs.Filtered[0].Name() != "b" || ui.activeTab().Name != "a" {
		t.Fatalf("sort %d, open %v, order %v, tab %v", ui.side.Functions.SortKey, ui.side.Functions.Sort.Menu.Open, ui.Funcs.Filtered, ui.activeTab().Name)
	}
	press(open)
	press(down)
	press(key.Event{Name: key.NameEscape, State: key.Press})
	if ui.side.Functions.SortKey != sidebar.SortSize || ui.side.Functions.Sort.Menu.Open {
		t.Fatal("Escape changed the order")
	}
	ui.Funcs.SetFilter("a")
	press(key.Event{Name: "F", Modifiers: key.ModShortcut, State: key.Press})
	press(open)
	press(key.Event{Name: "8", State: key.Press})
	if !ui.side.Functions.Sort.Menu.Open {
		t.Fatal("profile sorting was available without a profile")
	}
	press(key.Event{Name: "3", State: key.Press})
	if ui.side.Functions.SortKey != sidebar.SortFirstMark || ui.side.Functions.Sort.Menu.Open || ui.Funcs.Filter.Text() != "a" {
		t.Fatal("digit did not select Spills or changed the filter")
	}
	ui.Profile = &pprof.Profile{Total: 100}
	ui.ProfileFlat = []int64{0, 100}
	press(open)
	press(key.Event{Name: "8", State: key.Press})
	if ui.side.Functions.SortKey != sidebar.SortProfile || ui.side.Functions.Sort.Menu.Open {
		t.Fatal("could not select profile by number")
	}
	press(open)
	press(key.Event{Name: "4", Modifiers: key.ModShortcut, State: key.Press})
	press(key.Event{Name: "1", Modifiers: key.ModShortcut, State: key.Press})
	if ui.side.Functions.Sort.Menu.Open || ui.side.Functions.SortKey != sidebar.SortProfile {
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
	base := material.NewTheme()
	base.Shaper = text.NewShaper(text.WithCollection(gui.LoadFonts("")))
	ui := FileUI{Theme: gui.NewTheme(base, false), side: sidebarState{Panel: panelCalls}}
	click := drawForClicks(image.Pt(240, 400), ui.layoutPanel)
	for _, step := range []struct {
		x     float32
		graph bool
	}{{210, true}, {210, true}, {145, false}} {
		p := f32.Pt(step.x, 22)
		click(p)
		if ui.side.Calls.Graph.Value != step.graph || ui.side.Calls.Callers.Value == step.graph || ui.ShowGraph {
			t.Fatalf("clicked at %v, callers %v, graph %v, whole profile %v", p, ui.side.Calls.Callers.Value, ui.side.Calls.Graph.Value, ui.ShowGraph)
		}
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
	if ui.side.Functions.SortKey != sidebar.SortSize || ui.Funcs.Filtered[0] != funcs[1] || ui.Funcs.SelectedItem != funcs[0] {
		t.Fatalf("sort %d, order %v, selection %v", ui.side.Functions.SortKey, ui.Funcs.Filtered, ui.Funcs.SelectedItem)
	}
}

func TestPerformanceFilterControls(t *testing.T) {
	ui := FileUI{Theme: gui.NewTheme(material.NewTheme(), false), side: sidebarState{Panel: panelPerformance}}
	click := drawForClicks(image.Pt(220, 500), ui.layoutPanel)
	click(f32.Pt(185, 22)) // Filters
	click(f32.Pt(24, 56))  // Marked instructions only
	click(f32.Pt(185, 22))
	if ui.side.Performance.ShowFilters || !ui.side.Performance.MarkedOnly.Value {
		t.Fatal("collapsing filters lost the marked-only selection")
	}
}

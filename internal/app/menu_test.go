package app

import (
	"image"
	"path/filepath"
	"testing"
	"time"

	"gioui.org/f32"
	"gioui.org/font/gofont"
	"gioui.org/io/input"
	"gioui.org/io/key"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/text"
	"gioui.org/unit"
	"gioui.org/widget/material"

	"loov.dev/lensm/internal/codeview"
	"loov.dev/lensm/internal/cpucost"
	"loov.dev/lensm/internal/disasm"
	"loov.dev/lensm/internal/gui"
)

func viewChoices(t *testing.T, label string) []nativeMenuItem {
	t.Helper()
	for _, menu := range menuBar {
		if menu.Title != "View" {
			continue
		}
		for _, item := range menu.Items {
			if item.Label == label && item.Submenu != nil {
				return item.Submenu()
			}
		}
	}
	t.Fatalf("no View submenu for %s", label)
	return nil
}

func TestCPUMenu(t *testing.T) {
	choices := viewChoices(t, "x86 CPU")
	ui := FileUI{Settings: DefaultAppSettings(), settingsPath: filepath.Join(t.TempDir(), "settings.json"), submenu: menuCPUBase}
	ui.Theme = gui.NewTheme(material.NewTheme(), false)
	if len(choices) == 0 || len(choices) != len(cpuIDs()) || len(ui.appMenuItems()) != len(choices)+2 {
		t.Fatalf("incomplete CPU menu: %d choices", len(choices))
	}
	ui.openSettings()
	for i, id := range cpuIDs() {
		ui.runMenuItem(layout.Context{}, choices[i].Tag)
		ui.cpuPage(false)
		if ui.SettingsDialog.CPU.Selected != i {
			t.Fatalf("settings did not follow %s", id)
		}
		saved, err := LoadAppSettings(ui.settingsPath)
		if err != nil {
			t.Fatal(err)
		}
		if saved.CPU != id || ui.Settings.CPU != id || saved.Cost != "" {
			t.Fatalf("chose %s, got %s and saved %s", id, ui.Settings.CPU, saved.CPU)
		}
		for j, item := range ui.appMenuItems()[2:] {
			if item.Label != choices[j].Label || item.Checked != (i == j) || item.Disabled {
				t.Errorf("after %s, item %d = %+v", id, j, item)
			}
		}
	}
}

func TestARM64CPUMenu(t *testing.T) {
	choices := viewChoices(t, "ARM64 CPU")
	ui := FileUI{Settings: DefaultAppSettings(), settingsPath: filepath.Join(t.TempDir(), "settings.json"), submenu: menuARMCPUBase}
	ui.Settings.CPU = "ZEN4"
	ui.Theme = gui.NewTheme(material.NewTheme(), false)
	ui.openSettings()
	arm := &codeview.UI{Code: &disasm.Code{Arch: "arm64"}}
	x86 := &codeview.UI{Code: &disasm.Code{Arch: "amd64"}}
	if len(choices) != len(armCPUIDs) || len(ui.appMenuItems()) != len(choices)+2 {
		t.Fatal("incomplete ARM64 menu")
	}
	for i, id := range armCPUIDs {
		ui.runMenuItem(layout.Context{}, choices[i].Tag)
		ui.cpuPage(true)
		saved, err := LoadAppSettings(ui.settingsPath)
		if err != nil || saved.cpuFor(arm) != id || saved.cpuFor(x86) != "ZEN4" || ui.SettingsDialog.ARM64CPU.Selected != i {
			t.Fatalf("chose %s, got %s and %s, error %v", id, saved.ARM64CPU, saved.CPU, err)
		}
		for j, item := range ui.appMenuItems()[2:] {
			if item.Label != choices[j].Label || item.Checked != (i == j) || item.Disabled {
				t.Errorf("%s item %d = %+v", id, j, item)
			}
		}
	}
	ui.closeSettings(false)
	if ui.Settings.ARM64CPU != cpucost.Firestorm {
		t.Fatal("Cancel kept the ARM64 CPU change")
	}
	for _, invalid := range []string{"", "unknown", "SKL"} {
		ui.Settings.ARM64CPU = invalid
		if ui.Settings.normalized().ARM64CPU != cpucost.Firestorm {
			t.Errorf("accepted ARM64 CPU %q", invalid)
		}
	}
}

func TestInstructionCostMenu(t *testing.T) {
	choices := viewChoices(t, "Instruction Cost")
	if len(choices) != len(codeview.Costs) {
		t.Fatalf("View menu has %d cost options", len(choices))
	}
	ui := FileUI{Settings: DefaultAppSettings(), settingsPath: filepath.Join(t.TempDir(), "settings.json"), submenu: menuCostBase}
	ui.Settings.Cost = "latency"
	for i, cost := range codeview.Costs {
		ui.runMenuItem(layout.Context{}, choices[i].Tag)
		saved, err := LoadAppSettings(ui.settingsPath)
		if err != nil {
			t.Fatal(err)
		}
		if saved.Cost != cost.Key || ui.Settings.Cost != cost.Key {
			t.Fatalf("chose %q, got %q and saved %q", cost.Key, ui.Settings.Cost, saved.Cost)
		}
		items := ui.appMenuItems()[2:]
		for j, item := range items {
			if item.Label != choices[j].Label || item.Checked != (i == j) || item.Disabled {
				t.Errorf("after %q, item %d = %+v", cost.Key, j, item)
			}
		}
	}
}

// Exercise the in-window menu even on systems that use a native menu.
func TestWindowSubmenus(t *testing.T) {
	base := material.NewTheme()
	base.Shaper = text.NewShaper(text.WithCollection(gofont.Collection()))
	ui := FileUI{Settings: DefaultAppSettings(), Theme: gui.NewTheme(base, false)}
	ui.AppMenu.Open = true
	ui.AppMenu.MaxHeight = 600
	var router input.Router
	draw := func() {
		gtx := layout.Context{Source: router.Source(), Ops: new(op.Ops), Metric: unit.Metric{PxPerDp: 1, PxPerSp: 1}, Now: time.Now(), Constraints: layout.Exact(image.Pt(800, 800))}
		ui.handleAppMenu(gtx)
		ui.AppMenu.Layout(gtx, ui.Theme, ui.appMenuItems(), func(layout.Context, bool) layout.Dimensions { return layout.Dimensions{Size: image.Pt(40, 20)} })
		router.Frame(gtx.Ops)
	}
	click := func(label string) {
		t.Helper()
		y := 20 + 4 + 5 // anchor, gap, popup padding
		for _, it := range ui.appMenuItems() {
			height := unit.Metric{PxPerSp: 1}.Sp(ui.Theme.TextSize) + 10
			if it.Separator {
				height = 11
			}
			if it.Label == label {
				pos := f32.Pt(60, float32(y+height/2))
				router.Queue(pointer.Event{Source: pointer.Mouse, Kind: pointer.Press, Buttons: pointer.ButtonPrimary, Position: pos}, pointer.Event{Source: pointer.Mouse, Kind: pointer.Release, Position: pos})
				draw()
				return
			}
			y += height
		}
		t.Fatalf("no item %q", label)
	}
	draw()
	click("ARM64 CPU")
	click("‹  ARM64 CPU")
	click("ARM64 CPU")
	click("AWS Graviton3")
	if ui.AppMenu.Open || ui.Settings.ARM64CPU != "AWS Graviton3" || ui.submenu != 0 {
		t.Fatal("selecting ARM64 CPU failed")
	}
	ui.AppMenu.Open = true
	draw()
	click("x86 CPU")
	click("‹  x86 CPU")
	click("x86 CPU")
	click(cpuLabel("ADL-E"))
	if ui.AppMenu.Open || ui.Settings.CPU != "ADL-E" || ui.submenu != 0 {
		t.Fatal("selecting a CPU did not apply and close the menu")
	}
	ui.AppMenu.Open = true
	draw()
	click("Instruction Cost")
	click("‹  Instruction Cost")
	if !ui.AppMenu.Open || ui.submenu != 0 {
		t.Fatal("back did not return to the app menu")
	}
	click("x86 CPU")
	router.Queue(pointer.Event{Source: pointer.Mouse, Kind: pointer.Scroll, Position: f32.Pt(60, 120), Scroll: f32.Pt(0, 2000)})
	draw()
	draw()
	last := f32.Pt(60, 20+4+600-5-10)
	router.Queue(pointer.Event{Source: pointer.Mouse, Kind: pointer.Press, Buttons: pointer.ButtonPrimary, Position: last},
		pointer.Event{Source: pointer.Mouse, Kind: pointer.Release, Position: last})
	draw()
	if ui.AppMenu.Open || ui.Settings.CPU != cpuIDs()[len(cpuIDs())-1] {
		t.Fatalf("could not scroll to the last CPU, got %s", ui.Settings.CPU)
	}
	ui.AppMenu.Open = true
	draw()
	click("Instruction Cost")
	click("Latency (cycles)")
	if ui.AppMenu.Open || ui.Settings.Cost != "latency" {
		t.Fatal("selecting latency did not apply and close the menu")
	}
	ui.AppMenu.Open = true
	draw()
	click("Instruction Cost")
	router.Queue(key.Event{Name: key.NameEscape, State: key.Press})
	draw()
	if ui.AppMenu.Open || ui.submenu != 0 || ui.Settings.Cost != "latency" {
		t.Fatal("Escape should dismiss the menu without changing the cost")
	}
}

func TestDependenciesMenu(t *testing.T) {
	var ui FileUI
	for _, want := range []bool{true, false} {
		ui.runMenuItem(layout.Context{}, menuDependencies)
		if ui.ShowDependencies != want || ui.appMenuItems()[menuDependencies].Checked != want {
			t.Fatalf("Dependencies toggle and checkmark should be %t", want)
		}
	}
}

func TestCommandKeys(t *testing.T) {
	seen := map[string]int{}
	for tag, c := range commands {
		if c.key == "" {
			continue
		}
		if other, ok := seen[c.key]; ok {
			t.Errorf("%q bound to %d and %d", c.key, other, tag)
		}
		seen[c.key] = tag
	}
	ui := FileUI{}
	for i, it := range ui.appMenuItems() {
		if it.Separator != (i == sepApp || i == sepGo || i == sepFile) {
			t.Errorf("item %d: %+v", i, it)
		}
	}
}

func TestGraphSearchOwnsQuestionMark(t *testing.T) {
	ui := NewPreview()
	defer ui.Close()
	var r input.Router
	var ops op.Ops
	editor := &ui.Graphs.Tools.Find
	frame := func(focus bool) {
		ops.Reset()
		gtx := layout.Context{Ops: &ops, Source: r.Source(), Constraints: layout.Exact(image.Pt(600, 180))}
		ui.handleActions(gtx)
		material.Editor(ui.Theme.Theme, editor, "find").Layout(gtx)
		if focus {
			gtx.Execute(key.FocusCmd{Tag: editor})
		}
		r.Frame(&ops)
	}
	frame(true)
	frame(false)
	if !r.Source().Focused(editor) {
		t.Fatal("not focused")
	}
	r.Queue(key.Event{Name: "/", Modifiers: key.ModShift, State: key.Press})
	frame(false)
	if ui.Shortcuts.Open {
		t.Errorf("opened shortcuts while typing in graph search")
	}
}

func TestTimelineMenu(t *testing.T) {
	ui := NewPreview()
	defer ui.Close()
	for _, want := range []bool{true, false, true} {
		if (ui.timelineColumn() != nil) != want || ui.appMenuItems()[menuTimeline].Checked != want || ui.ShowDependencies {
			t.Fatalf("timeline toggle should be %t and leave arrows off", want)
		}
		ui.runMenuItem(layout.Context{}, menuTimeline)
	}
}

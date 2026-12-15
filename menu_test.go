package main

import (
	"image"
	"path/filepath"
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

	"loov.dev/lensm/internal/codeview"
	"loov.dev/lensm/internal/gui"
)

func TestInstructionCostMenu(t *testing.T) {
	var choices []nativeMenuItem
	for _, menu := range menuBar {
		if menu.Title != "View" {
			continue
		}
		for _, item := range menu.Items {
			if item.Label == "Instruction Cost" {
				choices = item.Submenu
			}
		}
	}
	if len(choices) != len(codeview.Costs) {
		t.Fatalf("View menu has %d cost options", len(choices))
	}
	ui := FileUI{Settings: DefaultAppSettings(), settingsPath: filepath.Join(t.TempDir(), "settings.json"), costMenu: true}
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
func TestWindowCostMenu(t *testing.T) {
	base := material.NewTheme()
	base.Shaper = text.NewShaper(text.WithCollection(gui.LoadFonts("")))
	ui := FileUI{Settings: DefaultAppSettings(), Theme: gui.NewTheme(base, false)}
	ui.AppMenu.Open = true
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
	click("Instruction Cost")
	click("‹  Instruction Cost")
	if !ui.AppMenu.Open || ui.costMenu {
		t.Fatal("back did not return to the app menu")
	}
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
	if ui.AppMenu.Open || ui.costMenu || ui.Settings.Cost != "latency" {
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

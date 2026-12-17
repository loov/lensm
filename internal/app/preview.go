package app

import (
	"context"
	"fmt"
	"strings"

	"gioui.org/font/gofont"
	"gioui.org/layout"
	"gioui.org/text"
	"gioui.org/unit"
	"gioui.org/widget/material"

	"loov.dev/lensm/internal/disasm"
	"loov.dev/lensm/internal/gui"
	"loov.dev/lensm/internal/sidebar"
)

// Preview configures an offscreen window without reading or writing user settings.
type Preview struct {
	Path, Func, Filter, Compare                   string
	Profile, BaseProfile                          string
	Cols, Syntax, Cost, Panel                     string
	Example, GraphFind                            string
	Deps, Dark, Keys, Menu, SortMenu, ProfileMenu bool
	Graph, GraphFull, GraphBelow, HideRuntime     bool
	Flame, FlameRight, FlameUp                    bool
	Through, Row, Loop, Settings                  int
}

func NewPreview() *FileUI {
	theme := material.NewTheme()
	theme.Shaper = text.NewShaper(text.WithCollection(gofont.Collection()))
	theme.TextSize = unit.Sp(12)
	return newFileUI(&gui.Windows{}, theme, DefaultAppSettings())
}

func (o Preview) Prepare(ctx context.Context, ui *FileUI) error {
	st := DefaultAppSettings()
	st.Dark = o.Dark
	st.Cost = o.Cost
	st.ShowGoAsm = strings.Contains(o.Cols, "g")
	st.ShowNativeAsm = strings.Contains(o.Cols, "n")
	st.ShowSource = strings.Contains(o.Cols, "s")
	st.HideDiagnostics = !strings.Contains(o.Cols, "d")
	st.SyntaxStyle = o.Syntax
	ui.applySettings(st)
	ui.ShowDependencies = o.Deps

	switch o.Panel {
	case "functions":
	case "inspector":
		ui.side.Panel = panelInspector
	case "loops":
		ui.side.Panel = panelLoops
	case "comments":
		ui.side.Panel = panelComments
	case "calls", "callers", "graph":
		ui.side.Panel = panelCalls
		ui.side.Calls.Graph.Value = o.Panel == "graph"
	case "performance", "observations", "diagnostics":
		ui.side.Panel = panelPerformance
		ui.side.Performance.ShowFilters = o.Panel == "diagnostics"
	case "summary":
		ui.side.Functions.SortKey = sidebar.SortSize
	case "history":
		ui.HistoryMenu.Open = true
	default:
		return fmt.Errorf("unknown -render.panel %q", o.Panel)
	}

	ui.Config = FileUIConfig{Path: o.Path, Context: 3, ProfilePath: o.Profile, BaseProfilePath: o.BaseProfile}
	if o.Path != "" {
		file, err := loadFile(context.Background(), o.Path)
		if err != nil {
			return err
		}
		ui.SetFile(file)
	}
	ui.ShowGraph = o.Graph || o.GraphFull
	ui.Graphs.Full = o.GraphFull
	ui.ProfileMenu.Open = o.ProfileMenu
	if o.SortMenu {
		ui.side.Functions.Sort.OpenNumbered()
	}
	ui.Graphs.Tools.Find.SetText(o.GraphFind)
	ui.Graphs.Tools.HideRuntime.Value = o.HideRuntime
	ui.Graphs.Tools.Flame = o.Flame
	ui.Settings.FlameRight = o.FlameRight
	ui.Settings.CallGraphBelow = o.GraphBelow
	ui.Settings.FlameUp = o.FlameUp
	if o.Compare != "" {
		other, err := loadFile(context.Background(), o.Compare)
		if err != nil {
			return err
		}
		ui.setCompare(o.Compare, other)
	}
	ui.Funcs.SetFilter(o.Filter)
	if o.Func != "" {
		if ui.File == nil {
			return fmt.Errorf("-render.func needs -render.path")
		}
		fn := disasm.FindFunc(ui.File, o.Func)
		if fn == nil {
			return fmt.Errorf("no function %q", o.Func)
		}
		ui.openTab(fn, false)
	}
	if o.Row >= 0 {
		code := ui.activeCode()
		if code == nil || code.Code == nil || o.Row >= len(code.Code.Insts) || code.Code.Insts[o.Row].Text == "" {
			return fmt.Errorf("no instruction on row %d", o.Row)
		}
		code.SelectedAsm, code.SelectedView = o.Row, ui.assemblyView()
		if o.Through >= 0 {
			if o.Through >= len(code.Insts) {
				return fmt.Errorf("selection outside code")
			}
			code.Selection.Begin(code.SelectedView, o.Row, false)
			code.Selection.Extend(code.SelectedView, o.Through)
		}
	}
	if o.Loop > 0 {
		code := ui.activeCode()
		if code == nil || code.Code == nil {
			return fmt.Errorf("-render.loop needs a function")
		}
		loops := ui.loopStyle()
		if n := loops.Count(); o.Loop > n {
			return fmt.Errorf("found %d loops", n)
		}
		loops.Select(o.Loop - 1)
	}
	if o.Settings >= 0 {
		ui.openSettings()
		ui.SettingsDialog.Nav.Selected = o.Settings
	}
	if o.Example != "" {
		codes, err := buildExamples(ctx, exampleTargets[0])
		if err != nil {
			return err
		}
		ui.examples.listings[0] = codes
		for i, ex := range examples {
			if ex.name == o.Example {
				ui.examples.show(layout.Context{})
				ui.examples.list.Selected = i
			}
		}
		if !ui.examples.open {
			return fmt.Errorf("unknown example %q", o.Example)
		}
	}
	ui.AppMenu.Open = o.Menu
	ui.Shortcuts.Open = o.Keys

	return nil
}

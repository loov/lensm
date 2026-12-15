package main

import (
	"flag"
	"fmt"
	"image"
	"image/png"
	"os"
	"strings"
	"testing"
	"time"

	"gioui.org/f32"
	"gioui.org/gpu/headless"
	"gioui.org/io/input"
	"gioui.org/io/key"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/text"
	"gioui.org/unit"
	"gioui.org/widget/material"

	"loov.dev/lensm/internal/codeview"
	"loov.dev/lensm/internal/disasm"
	"loov.dev/lensm/internal/gui"
	"loov.dev/lensm/internal/sidebar"
)

// The render flags draw the window offscreen into a PNG, for checking a
// UI change without opening the app, e.g.
//
//	go test -run TestRender . -render /tmp/out.png -render.path ./testdata/testprog -render.func main.dot
var (
	renderDeps        = flag.Bool("render.dependencies", false, "show dependencies of the hovered instruction")
	renderThrough     = flag.Int("render.through", -1, "extend the assembly selection through this row")
	renderRow         = flag.Int("render.row", -1, "select this zero-based assembly row, including spacers")
	renderExample     = flag.String("render.example", "", "show the named assembly example, e.g. dot")
	renderOut         = flag.String("render", "", "render the window to this PNG file")
	renderCompare     = flag.String("render.compare", "", "binary to compare the open one with")
	renderGraph       = flag.Bool("render.graph", false, "show the whole profile's graph")
	renderGraphFull   = flag.Bool("render.graphfull", false, "show the profile's graph filling the window")
	renderSortMenu    = flag.Bool("render.sortmenu", false, "open the function sort menu")
	renderProfileMenu = flag.Bool("render.profilemenu", false, "open the menu of the profile's values")
	renderGraphFind   = flag.String("render.graphfind", "", "search the profile graph for this")
	renderHideRuntime = flag.Bool("render.hideruntime", false, "hide the runtime in the profile graph")
	renderFlame       = flag.Bool("render.flame", false, "draw the profile as a flame graph")
	renderFlameRight  = flag.Bool("render.flameright", false, "put the flame graph right of the code")
	renderGraphBelow  = flag.Bool("render.graphbelow", false, "put the call graph below the code")
	renderFlameUp     = flag.Bool("render.flameup", false, "draw the flame graph's root at the bottom")
	renderProfile     = flag.String("render.profile", "", "pprof profile to show")
	renderBaseProfile = flag.String("render.baseprofile", "", "pprof profile to compare the profile with")
	renderPath        = flag.String("render.path", "", "binary or package directory to open")
	renderFunc        = flag.String("render.func", "", "function to open in a tab")
	renderFilter      = flag.String("render.filter", "", "function list filter")
	renderDark        = flag.Bool("render.dark", false, "use the dark theme")
	renderLoop        = flag.Int("render.loop", 0, "select this loop in the Loops panel, starting at 1")
	renderPanel       = flag.String("render.panel", "functions", "sidebar panel: functions, inspector, comments, history, calls, callers, performance, diagnostics, loops, summary, observations or graph")
	renderCols        = flag.String("render.cols", "gnsd", "columns to show: g for Go asm, n for native asm, s for source, d for diagnostics")
	renderSyntax      = flag.String("render.syntax", "xcode", "syntax style")
	renderSize        = flag.String("render.size", "1400x900", "window size in dp")
	renderScale       = flag.Float64("render.scale", 2, "pixels per dp")
	renderHover       = flag.String("render.hover", "", "pointer position in dp, as x,y")
	renderFind        = flag.String("render.find", "", "open the find bar with this query")
	renderQuick       = flag.String("render.quick", "", "open the go-to-function popup with this query")
	renderHints       = flag.Bool("render.hints", false, "hold the shortcut modifier")
	renderKeys        = flag.Bool("render.shortcuts", false, "open the keyboard shortcut sheet")
	renderMenu        = flag.Bool("render.menu", false, "open the app menu, drawn in the window except on macOS")
	renderCost        = flag.String("render.cost", "", "show latency, throughput, uops, size or memory next to assembly")
	renderSettings    = flag.Int("render.settings", -1, "open the settings on this page")
)

// TestRender is skipped unless -render names an output file. It starts
// from the default settings, so the user's settings don't change it.
func TestRender(t *testing.T) {
	if *renderOut == "" {
		t.Skip("set -render to draw the window")
	}
	var w, h int
	if _, err := fmt.Sscanf(*renderSize, "%dx%d", &w, &h); err != nil {
		t.Fatalf("-render.size %q: %v", *renderSize, err)
	}
	scale := float32(*renderScale)
	size := image.Pt(int(float32(w)*scale), int(float32(h)*scale))

	theme := material.NewTheme()
	theme.Shaper = text.NewShaper(text.WithCollection(gui.LoadFonts("")))
	theme.TextSize = unit.Sp(12)
	ui := NewFileUI(&gui.Windows{}, theme)
	ui.settingsPath = "" // never write the real settings

	st := DefaultAppSettings()
	st.Dark = *renderDark
	st.Cost = *renderCost
	st.ShowGoAsm = strings.Contains(*renderCols, "g")
	st.ShowNativeAsm = strings.Contains(*renderCols, "n")
	st.ShowSource = strings.Contains(*renderCols, "s")
	st.HideDiagnostics = !strings.Contains(*renderCols, "d")
	st.SyntaxStyle = *renderSyntax
	ui.split.Ratio = st.SidebarRatio
	ui.graphSplit.Axis = layout.Horizontal
	ui.graphSplit.Ratio = st.GraphRatio
	ui.applySettings(st)
	ui.ShowDependencies = *renderDeps

	switch *renderPanel {
	case "functions":
	case "inspector":
		ui.side.Panel = panelInspector
	case "loops":
		ui.side.Panel = panelLoops
	case "comments":
		ui.side.Panel = panelComments
	case "calls", "callers", "graph":
		ui.side.Panel = panelCalls
		ui.side.Calls.Graph.Value = *renderPanel == "graph"
	case "performance", "observations", "diagnostics":
		ui.side.Panel = panelPerformance
		ui.side.Performance.ShowFilters = *renderPanel == "diagnostics"
	case "summary":
		ui.side.Functions.SortKey = sidebar.SortSize
	case "history":
		ui.HistoryMenu.Open = true
	default:
		t.Fatalf("unknown -render.panel %q", *renderPanel)
	}

	ui.Config = FileUIConfig{Path: *renderPath, Context: 3, ProfilePath: *renderProfile, BaseProfilePath: *renderBaseProfile}
	if *renderPath != "" {
		file, err := loadFile(*renderPath)
		if err != nil {
			t.Fatal(err)
		}
		ui.SetFile(file)
		defer ui.File.Close()
	}
	ui.ShowGraph = *renderGraph || *renderGraphFull
	ui.Graphs.Full = *renderGraphFull
	ui.ProfileMenu.Open = *renderProfileMenu
	if *renderSortMenu {
		ui.side.Functions.Sort.OpenNumbered()
	}
	ui.Graphs.Tools.Find.SetText(*renderGraphFind)
	ui.Graphs.Tools.HideRuntime.Value = *renderHideRuntime
	ui.Graphs.Tools.Flame = *renderFlame
	ui.Settings.FlameRight = *renderFlameRight
	ui.Settings.CallGraphBelow = *renderGraphBelow
	ui.Settings.FlameUp = *renderFlameUp
	if *renderCompare != "" {
		other, err := loadFile(*renderCompare)
		if err != nil {
			t.Fatal(err)
		}
		ui.setCompare(*renderCompare, other)
		defer ui.setCompare("", nil)
	}
	ui.Funcs.SetFilter(*renderFilter)
	if *renderFunc != "" {
		if ui.File == nil {
			t.Fatal("-render.func needs -render.path")
		}
		fn := disasm.FindFunc(ui.File, *renderFunc)
		if fn == nil {
			t.Fatalf("no function %q", *renderFunc)
		}
		ui.openTab(fn, false)
	}
	if *renderRow >= 0 {
		code := ui.activeCode()
		if code == nil || code.Code == nil || *renderRow >= len(code.Code.Insts) || code.Code.Insts[*renderRow].Text == "" {
			t.Fatalf("no instruction on row %d", *renderRow)
		}
		code.SelectedAsm = *renderRow
		if *renderThrough >= 0 {
			if *renderThrough >= len(code.Insts) {
				t.Fatal("selection outside code")
			}
			code.Selection.Begin(codeview.ViewGoAsm, *renderRow, false)
			code.Selection.Extend(codeview.ViewGoAsm, *renderThrough)
		}
	}
	if *renderLoop > 0 {
		code := ui.activeCode()
		if code == nil || code.Code == nil {
			t.Fatal("-render.loop needs a function")
		}
		loops := ui.loopStyle()
		if n := loops.Count(); *renderLoop > n {
			t.Fatalf("found %d loops", n)
		}
		loops.Select(*renderLoop - 1)
	}
	if *renderSettings >= 0 {
		ui.openSettings()
		ui.SettingsDialog.Nav.Selected = *renderSettings
	}
	if *renderExample != "" {
		codes, err := buildExamples(t.Context(), exampleTargets[0])
		if err != nil {
			t.Fatal(err)
		}
		ui.examples.listings[0] = codes
		for i, ex := range examples {
			if ex.name == *renderExample {
				ui.examples.show(layout.Context{})
				ui.examples.list.Selected = i
			}
		}
		if !ui.examples.open {
			t.Fatalf("unknown example %q", *renderExample)
		}
	}
	ui.AppMenu.Open = *renderMenu
	ui.Shortcuts.Open = *renderKeys

	var hover f32.Point
	if *renderHover != "" {
		if _, err := fmt.Sscanf(*renderHover, "%f,%f", &hover.X, &hover.Y); err != nil {
			t.Fatalf("-render.hover %q: %v", *renderHover, err)
		}
	}

	win, err := headless.NewWindow(size.X, size.Y)
	if err != nil {
		t.Fatal(err)
	}
	defer win.Release()
	var router input.Router
	var ops op.Ops
	// Code loads on its own goroutine, and hover and the popups need a
	// frame to settle, so draw a few frames and keep the last. The clock
	// steps a second a frame, past the tooltip delay.
	start := time.Now()
	for i := range 4 {
		ops.Reset()
		gtx := layout.Context{
			Ops:         &ops,
			Now:         start.Add(time.Duration(i) * time.Second),
			Metric:      unit.Metric{PxPerDp: scale, PxPerSp: scale},
			Constraints: layout.Exact(size),
			Source:      router.Source(),
		}
		if i == 0 && *renderFind != "" {
			ui.Find.Editor.SetText(*renderFind)
			ui.openFind(gtx)
		}
		if i == 0 && *renderQuick != "" {
			ui.QuickOpen.Editor.SetText(*renderQuick)
			ui.QuickOpen.Show(gtx)
		}
		ui.Layout(gtx)
		router.Frame(gtx.Ops)
		if i == 1 && *renderHints {
			router.Queue(key.Event{Name: shortcutModifier(), State: key.Press})
		}
		if i == 1 && *renderHover != "" {
			router.Queue(pointer.Event{Kind: pointer.Move, Source: pointer.Mouse, Position: hover.Mul(scale)})
		}
		if err := win.Frame(gtx.Ops); err != nil {
			t.Fatal(err)
		}
	}

	img := image.NewRGBA(image.Rectangle{Max: size})
	if err := win.Screenshot(img); err != nil {
		t.Fatal(err)
	}
	f, err := os.Create(*renderOut)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := png.Encode(f, img); err != nil {
		t.Fatal(err)
	}
}

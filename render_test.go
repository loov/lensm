package main

import (
	"flag"
	"fmt"
	"image"
	"image/png"
	"os"
	"testing"
	"time"

	"gioui.org/f32"
	"gioui.org/gpu/headless"
	"gioui.org/io/input"
	"gioui.org/io/key"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/unit"

	"loov.dev/lensm/internal/app"
)

// The render flags draw the window offscreen into a PNG, for checking a
// UI change without opening the app, e.g.
//
//	go test -run TestRender . -render /tmp/out.png -render.path ./testdata/testprog -render.func main.dot
var (
	preview     app.Preview
	renderOut   = flag.String("render", "", "render the window to this PNG file")
	renderSize  = flag.String("render.size", "1400x900", "window size in dp")
	renderScale = flag.Float64("render.scale", 2, "pixels per dp")
	renderHover = flag.String("render.hover", "", "pointer position in dp, as x,y")
	renderFind  = flag.String("render.find", "", "open the find bar with this query")
	renderQuick = flag.String("render.quick", "", "open the go-to-function popup with this query")
	renderHints = flag.Bool("render.hints", false, "hold the shortcut modifier")
)

func init() {
	flag.BoolVar(&preview.Deps, "render.dependencies", false, "show dependencies of the hovered instruction")
	flag.IntVar(&preview.Through, "render.through", -1, "extend the assembly selection through this row")
	flag.IntVar(&preview.Row, "render.row", -1, "select this zero-based assembly row, including spacers")
	flag.StringVar(&preview.Example, "render.example", "", "show the named assembly example, e.g. dot")
	flag.StringVar(&preview.Compare, "render.compare", "", "binary to compare the open one with")
	flag.BoolVar(&preview.Graph, "render.graph", false, "show the whole profile's graph")
	flag.BoolVar(&preview.GraphFull, "render.graphfull", false, "show the profile's graph filling the window")
	flag.BoolVar(&preview.SortMenu, "render.sortmenu", false, "open the function sort menu")
	flag.BoolVar(&preview.ProfileMenu, "render.profilemenu", false, "open the menu of the profile's values")
	flag.StringVar(&preview.GraphFind, "render.graphfind", "", "search the profile graph for this")
	flag.BoolVar(&preview.HideRuntime, "render.hideruntime", false, "hide the runtime in the profile graph")
	flag.BoolVar(&preview.Flame, "render.flame", false, "draw the profile as a flame graph")
	flag.BoolVar(&preview.FlameRight, "render.flameright", false, "put the flame graph right of the code")
	flag.BoolVar(&preview.GraphBelow, "render.graphbelow", false, "put the call graph below the code")
	flag.BoolVar(&preview.FlameUp, "render.flameup", false, "draw the flame graph's root at the bottom")
	flag.StringVar(&preview.Profile, "render.profile", "", "pprof profile to show")
	flag.StringVar(&preview.BaseProfile, "render.baseprofile", "", "pprof profile to compare the profile with")
	flag.StringVar(&preview.Path, "render.path", "", "binary or package directory to open")
	flag.StringVar(&preview.Func, "render.func", "", "function to open in a tab")
	flag.StringVar(&preview.Filter, "render.filter", "", "function list filter")
	flag.BoolVar(&preview.Dark, "render.dark", false, "use the dark theme")
	flag.IntVar(&preview.Loop, "render.loop", 0, "select this loop in the Loops panel, starting at 1")
	flag.StringVar(&preview.Panel, "render.panel", "functions", "sidebar panel: functions, inspector, comments, history, calls, callers, performance, diagnostics, loops, summary, observations or graph")
	flag.StringVar(&preview.Cols, "render.cols", "gnsd", "columns to show: g for Go asm, n for native asm, s for source, d for diagnostics")
	flag.StringVar(&preview.Syntax, "render.syntax", "xcode", "syntax style")
	flag.BoolVar(&preview.Keys, "render.shortcuts", false, "open the keyboard shortcut sheet")
	flag.BoolVar(&preview.Menu, "render.menu", false, "open the app menu, drawn in the window except on macOS")
	flag.StringVar(&preview.Cost, "render.cost", "", "show latency, throughput, uops, size or memory next to assembly")
	flag.IntVar(&preview.Settings, "render.settings", -1, "open the settings on this page")
}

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

	ui := app.NewPreview()
	defer ui.Close()
	if err := preview.Prepare(t.Context(), ui); err != nil {
		t.Fatal(err)
	}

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
			ui.OpenFind(gtx)
		}
		if i == 0 && *renderQuick != "" {
			ui.QuickOpen.Editor.SetText(*renderQuick)
			ui.QuickOpen.Show(gtx)
		}
		ui.Layout(gtx)
		router.Frame(gtx.Ops)
		if i == 1 && *renderHints {
			router.Queue(key.Event{Name: app.ShortcutModifier(), State: key.Press})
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

package app

import (
	"context"
	"image"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"gioui.org/f32"
	"gioui.org/io/input"
	"gioui.org/io/key"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/unit"

	"loov.dev/lensm/internal/analysis"
	"loov.dev/lensm/internal/codeview"
	"loov.dev/lensm/internal/disasm"
	"loov.dev/lensm/internal/sidebar"
)

func TestBuildExamples(t *testing.T) {
	if testing.Short() {
		t.Skip("builds examples")
	}
	config := filepath.Join(t.TempDir(), "goenv")
	if err := os.WriteFile(config, []byte("GOFLAGS=-race\n"), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GOENV", config)
	for _, arch := range exampleTargets {
		t.Run(arch, func(t *testing.T) {
			codes, err := buildExamples(t.Context(), arch)
			if err != nil {
				t.Fatal(err)
			}
			for i, ex := range examples {
				code := codes[i]
				if code.Arch != arch || code.Name != "main."+ex.name || len(code.Insts) == 0 || len(code.Source) == 0 {
					t.Fatalf("incomplete listing for %s", ex.name)
				}
				if want := map[string]int{"sumInts": 1, "sumPairs": 2, "sumQuads": 4}[ex.name]; want > 0 {
					f := analysis.New(code)
					if len(f.Loops()) == 0 {
						t.Fatalf("%s: no loop", ex.name)
					}
					stats := f.LoopStats("", f.Loops()[0])
					n := 0
					for _, v := range stats.Carried {
						if v.Role == analysis.LoopAccumulator && v.Cycles > 0 {
							n++
						}
					}
					testSumHover(t, code, sumVariables[ex.name])
					if n != want {
						t.Errorf("%s: expected %d accumulators, got %+v", ex.name, want, stats.Carried)
					}
				}
				var source []string
				for _, block := range code.Source[0].Blocks {
					source = append(source, block.Lines...)
				}
				if !strings.Contains(strings.Join(source, "\n"), "func "+ex.name+"(") {
					t.Errorf("missing %s declaration in %v", ex.name, source)
				}
			}
		})
	}
}

func TestExampleSheet(t *testing.T) {
	ui := NewPreview()
	ui.SetFile(navigationTestFile{[]disasm.Func{navigationTestFunc("original")}})
	defer ui.File.Close()
	original := ui.activeTab()
	for i, arch := range exampleTargets {
		for _, ex := range examples {
			ui.examples.listings[i] = append(ui.examples.listings[i], &disasm.Code{Arch: arch, Name: ex.name, Insts: []disasm.Inst{{Text: "ADDQ $1, AX", NativeText: "add $1,%rax"}}})
		}
	}
	var router input.Router
	draw := func(open bool) {
		gtx := layout.Context{Source: router.Source(), Ops: new(op.Ops), Now: time.Now(), Metric: unit.Metric{PxPerDp: 1, PxPerSp: 1}, Constraints: layout.Exact(image.Pt(1000, 600))}
		if open {
			ui.runMenuItem(gtx, menuExamples)
		}
		ui.Layout(gtx)
		router.Frame(gtx.Ops)
	}
	draw(true)
	draw(false)
	router.Queue(key.Event{Name: key.NameDownArrow})
	draw(false)
	if ui.examples.code.Code.Name != examples[1].name {
		t.Errorf("Down selected %q", ui.examples.code.Code.Name)
	}
	code := &ui.examples.code
	code.Selection.Begin(codeview.ViewGoAsm, 0, false)
	code.SelectedView = codeview.ViewGoAsm
	ui.examples.native.Value = true
	draw(false)
	if text := code.SelectedText(); text != "ADD $1,%RAX\n" || code.SelectedView != codeview.ViewNativeAsm {
		t.Errorf("copied %q in %s", text, code.SelectedView)
	}
	// Click the two architecture chips in the heading, including the
	// active one, which must leave the instruction selection intact.
	clickChip := func(x float32, arch string) {
		t.Helper()
		p := f32.Pt(x, 54)
		router.Queue(pointer.Event{Source: pointer.Mouse, Kind: pointer.Press, Buttons: pointer.ButtonPrimary, Position: p},
			pointer.Event{Source: pointer.Mouse, Kind: pointer.Release, Position: p})
		draw(false)
		if code.Code.Arch != arch || code.Code.Name != examples[1].name || !ui.examples.native.Value {
			t.Fatalf("click at %v selected %s %s, native %v", p, code.Code.Arch, code.Code.Name, ui.examples.native.Value)
		}
	}
	clickChip(860, "amd64")
	if code.SelectedText() != "ADD $1,%RAX\n" {
		t.Error("clicking the active chip cleared the selection")
	}
	clickChip(924, "arm64")
	clickChip(860, "amd64")
	code.Selection.Begin(codeview.ViewNativeAsm, 0, false)
	code.SelectedView = codeview.ViewNativeAsm
	ui.examples.native.Value = false
	draw(false)
	if text := code.SelectedText(); text != "ADDQ $1, AX\n" || code.SelectedView != codeview.ViewGoAsm {
		t.Errorf("copied %q in %s", text, code.SelectedView)
	}
	router.Queue(key.Event{Name: key.NameEscape})
	draw(false)
	if ui.examples.open || ui.activeTab() != original {
		t.Fatal("Escape should return to the original tab")
	}
}

func testSumHover(t *testing.T, code *disasm.Code, names []string) {
	t.Helper()
	loops := sidebar.LoopStyle{Loops: new(sidebar.Loops), Listing: sidebar.Listing{Code: &codeview.UI{Code: code}, Theme: NewPreview().Theme}}
	sums := exampleSums(loops.Code.Analysis(), "", names)
	if len(sums) != len(names) {
		t.Fatalf("missing sums for %v", names)
	}
	want := map[int]string{1: "0 → 1 → 3 → 6 → 10 → 15 → 21 → 28 → 36", 2: "0 → 1 → 4 → 9 → 16", 4: "0 → 1 → 6"}
	if sums[0].Flow != want[len(names)] {
		t.Fatal(sums)
	}
	var router input.Router
	draw := func() {
		gtx := layout.Context{Source: router.Source(), Ops: new(op.Ops), Metric: unit.Metric{PxPerDp: 1, PxPerSp: 1}, Constraints: layout.Constraints{Max: image.Pt(800, 320)}}
		loops.LayoutAccumulators(gtx, sums)
		router.Frame(gtx.Ops)
	}
	move := func(x float32) {
		router.Queue(pointer.Event{Source: pointer.Mouse, Kind: pointer.Move, Position: f32.Pt(x, 35)})
		draw()
	}
	for _, native := range []bool{false, true} {
		loops.Native = native
		draw()
		writers := map[int]bool{}
		for i, name := range names {
			move(float32(800*i+400) / float32(len(names)))
			trace := loops.Trace
			if trace == nil || trace.Value.Role != analysis.LoopAccumulator || writers[trace.Value.Writer] {
				t.Fatalf("%s %s native=%v: hovering %s gave %v", code.Name, code.Arch, native, name, trace)
			}
			writers[trace.Value.Writer] = true
		}
		move(0)
		if loops.Trace != nil {
			t.Fatal("sum still traced after pointer left")
		}
	}
}

func TestExampleBenchmarkResult(t *testing.T) {
	var s exampleSheet
	ctx, cancel := context.WithCancel(t.Context())
	s.cancel = cancel
	s.measuring = make(chan string, 1)
	s.measuring <- "timings"
	gtx := layout.Context{Ops: new(op.Ops), Metric: unit.Metric{PxPerSp: 1, PxPerDp: 1}, Constraints: layout.Constraints{Max: image.Pt(720, 300)}}
	s.layoutBenchmark(gtx, NewPreview(), "")
	if s.report != "timings" || s.measuring != nil || ctx.Err() == nil {
		t.Fatal("did not consume result")
	}
	s.stop()
	if s.report != "" {
		t.Fatal("kept timings when switching architecture")
	}
}

func TestCloseWaitsForExampleCleanup(t *testing.T) {
	ui := NewPreview()
	ctx, cancel := context.WithCancel(t.Context())
	ui.examples.cancel = cancel
	done := make(chan struct{})
	ui.workers.Go(func() { <-ctx.Done(); close(done) })
	ui.Close()
	select {
	case <-done:
	default:
		t.Fatal("close returned before worker finished")
	}
}

func TestCancelExampleBuild(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses a shell wrapper")
	}
	dir := t.TempDir()
	t.Chdir(dir)
	t.Setenv("TMPDIR", ".")
	t.Setenv("GOTMPDIR", dir)
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	// The wrapper holds the output pipe open after cancellation.
	const script = `#!/bin/sh
set -e
mkdir "$GOTMPDIR/go-build-test"
sleep 5 &
echo ready > ../ready
wait
`
	if err := os.WriteFile(filepath.Join(dir, "go"), []byte(script), 0755); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := make(chan error, 1)
	go func() { _, err := benchmarkLoops(ctx, "", "5ms"); done <- err }()
	deadline := time.After(5 * time.Second)
	for {
		if _, err := os.Stat("ready"); err == nil {
			break
		}
		select {
		case err := <-done:
			t.Fatal("wrapper failed", err)
		case <-deadline:
			t.Fatal("wrapper never started")
		case <-time.After(10 * time.Millisecond):
		}
	}
	cancel()
	select {
	case err := <-done:
		if err == nil {
			t.Fatal("canceled build succeeded")
		}
	case <-time.After(3 * time.Second):
		t.Fatal("still waiting on inherited pipes")
	}
	files, err := os.ReadDir(dir)
	if err != nil || len(files) != 2 {
		t.Fatal("temporary build outputs remain", files, err)
	}
}

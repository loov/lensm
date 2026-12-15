package app

import (
	"image"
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
)

func TestBuildExamples(t *testing.T) {
	if testing.Short() {
		t.Skip("builds examples")
	}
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
						if v.Role == "Accumulator" && v.Cycles > 0 {
							n++
						}
					}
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

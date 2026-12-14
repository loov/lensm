package main

import (
	"gioui.org/io/input"
	"gioui.org/io/key"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/text"
	"gioui.org/unit"
	"gioui.org/widget/material"
	"image"
	"strings"
	"testing"
	"time"

	"loov.dev/lensm/internal/codeview"
	"loov.dev/lensm/internal/disasm"
	"loov.dev/lensm/internal/gui"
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
	base := material.NewTheme()
	base.Shaper = text.NewShaper(text.WithCollection(gui.LoadFonts("")))
	ui := NewFileUI(&gui.Windows{}, base)
	ui.settingsPath = ""
	ui.applySettings(DefaultAppSettings())
	ui.SetFile(navigationTestFile{[]disasm.Func{navigationTestFunc("original")}})
	defer ui.File.Close()
	original := ui.activeTab()
	for _, ex := range examples {
		ui.examples.listings[0] = append(ui.examples.listings[0], &disasm.Code{Name: ex.name, Insts: []disasm.Inst{{Text: "ADDQ $1, AX", NativeText: "add $1,%rax"}}})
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

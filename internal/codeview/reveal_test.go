package codeview

import (
	"image"
	"testing"

	"gioui.org/font/gofont"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/text"
	"gioui.org/widget/material"

	"loov.dev/lensm/internal/comments"
	"loov.dev/lensm/internal/disasm"
	"loov.dev/lensm/internal/gui"
)

func TestRevealOutsideContext(t *testing.T) {
	lines := []string{"// note", "", "func f() {}"}
	code := &disasm.Code{Source: []disasm.Source{{File: "main.go", Lines: lines, Blocks: []disasm.SourceBlock{
		{LineRange: disasm.LineRange{From: 3, To: 4}, Lines: lines[2:]},
	}}}}
	ui := &UI{Code: code}
	ui.Reveal(comments.Coord{View: comments.ViewSource, File: "./main.go", Line: 1})
	base := material.NewTheme()
	base.Shaper = text.NewShaper(text.WithCollection(gofont.Collection()))
	style := Style{UI: ui, Theme: gui.NewTheme(base, false), ShowSource: true, TextHeight: 12}
	style.Layout(layout.Context{Ops: new(op.Ops), Constraints: layout.Exact(image.Pt(800, 200))})
	if ui.SelectedFile != "main.go" || ui.SelectedLine != 1 || ui.Source[0].Blocks[0].Lines[0] != "// note" {
		t.Fatalf("selection %s:%d", ui.SelectedFile, ui.SelectedLine)
	}
	if len(code.Source[0].Blocks) != 1 {
		t.Error("changed cached code")
	}
}

func TestReveal(t *testing.T) {
	insts := make([]disasm.Inst, 100)
	for i := range insts {
		insts[i].PC = uint64(0x1000 + 4*i)
		insts[i].Text = "NOP"
	}
	lines := make([]string, 100)
	ui := &UI{Code: &disasm.Code{
		Insts:  insts,
		Source: []disasm.Source{{File: "main.go", Blocks: []disasm.SourceBlock{{From: 10, Lines: lines}}}},
	}}
	gtx := layout.Context{Constraints: layout.Exact(image.Pt(800, 200))}

	ui.Reveal(comments.Coord{View: comments.ViewNativeAsm, PC: 0x1000 + 4*50, File: "main.go", Line: 70})
	ui.applyReveal(gtx, 10)
	if ui.SelectedAsm != 50 || ui.SelectedView != ViewNativeAsm || ui.asm.Offset != 100-500-5 {
		t.Errorf("asm reveal: selected %d %q, offset %v", ui.SelectedAsm, ui.SelectedView, ui.asm.Offset)
	}

	if ui.src.Offset != 100-610-5 {
		t.Errorf("related source reveal at %v", ui.src.Offset)
	}

	// A PC inside an instruction, as a return address can be, selects it.
	ui.Reveal(comments.Coord{View: comments.ViewNativeAsm, PC: 0x1000 + 4*60 + 2})
	ui.applyReveal(gtx, 10)
	if ui.SelectedAsm != 60 {
		t.Errorf("reveal inside an instruction: selected %d, want 60", ui.SelectedAsm)
	}

	// Row 0 is the file header, so line 10 is row 1. Near the top the
	// offset clamps to 0.
	ui.Reveal(comments.Coord{View: comments.ViewSource, File: "main.go", Line: 10})
	ui.applyReveal(gtx, 10)
	if ui.SelectedView != ViewSource || ui.SelectedLine != 10 || ui.src.Offset != 0 {
		t.Errorf("source reveal: %q line %d, offset %v", ui.SelectedView, ui.SelectedLine, ui.src.Offset)
	}
	ui.Reveal(comments.Coord{View: comments.ViewSource, File: "main.go", Line: 70})
	ui.applyReveal(gtx, 10)
	if ui.src.Offset != 100-610-5 {
		t.Errorf("source reveal line 70: offset %v", ui.src.Offset)
	}
}

func TestClippedCallTargets(t *testing.T) {
	theme := material.NewTheme()
	theme.Shaper = text.NewShaper(text.WithCollection(gofont.Collection()))
	ix := disasm.Inst{Text: "JMP cmpbody(SB)", NativeText: "jmp 0x401000 <cmpbody>", Call: "internal/bytealg.cmpbody", PC: 16}
	ui := Style{UI: &UI{Code: &disasm.Code{Name: "compare", Arch: "amd64", Insts: []disasm.Inst{ix}}}, Theme: gui.NewTheme(theme, false), ShowGo: true, ShowNative: true, TextHeight: 12, Comments: comments.NewMemory("")}
	ui.hl.update(ui.Code, ui.Syntax)
	gtx := layout.Context{Ops: new(op.Ops), Constraints: layout.Exact(image.Pt(1000, 200))}
	col := columnSplit{textWidth: 400, codeWidth: 10, commentWidth: 390, commentLeft: 10}
	c := codeColumns{goCol: col, nativeCol: col}
	for _, view := range []View{ViewGoAsm, ViewNativeAsm} {
		hit := func() bool {
			for x := 11; x < 260; x += 3 {
				if ui.callTargetHit(gtx, c, view, 0, float32(x)) {
					return true
				}
			}
			return false
		}
		if !hit() || ui.callTargetHit(gtx, c, view, 0, 1) {
			t.Fatalf("missing target or linked opcode in %s", view)
		}
		if err := ui.Comments.SetAsm("compare", view, 16, "clip"); err != nil {
			t.Fatal(err)
		}
		if hit() {
			t.Fatalf("linked clipped text in %s", view)
		}
	}
}

func TestKeepPendingWasmSelection(t *testing.T) {
	code := &disasm.Code{Arch: "wasm", Insts: []disasm.Inst{{Text: "local.get"}, {PC: 1, Text: "local.set"}}}
	for _, view := range []comments.View{ViewGoAsm, ViewNativeAsm} {
		var old UI
		old.Reveal(comments.Coord{View: view, PC: 1})
		ui := UI{Code: code, SelectedAsm: -1}
		ui.KeepView(&old, true)
		ui.applyReveal(layout.Context{}, 12)
		if ui.SelectedAsm != 1 || ui.SelectedView != view {
			t.Fatalf("lost %s selection", view)
		}
		ui.SelectedAsm = -1
		ui.Reveal(comments.Coord{View: view, PC: 2})
		ui.applyReveal(layout.Context{}, 12)
		if ui.SelectedAsm != -1 {
			t.Fatal("selected stale index")
		}
	}
}

func TestReloadSelectionFollowsExactPC(t *testing.T) {
	old := UI{Code: &disasm.Code{Insts: []disasm.Inst{{PC: 12, Text: "RET"}}}, SelectedView: ViewGoAsm, SelectedAsm: 0}
	for _, want := range []int{1, -1} {
		var next UI
		next.KeepView(&old, true)
		code := &disasm.Code{Insts: []disasm.Inst{{PC: 10, Text: "NOP", Size: 2}, {PC: 12, Text: "RET"}}}
		if want < 0 {
			code.Insts = code.Insts[:1]
			code.Insts[0].Size = 4
		}
		next.SetCode(code)
		if next.SelectedAsm != want {
			t.Errorf("selected %d, want %d", next.SelectedAsm, want)
		}
	}
}

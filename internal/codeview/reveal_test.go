package codeview

import (
	"image"
	"testing"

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
	base.Shaper = text.NewShaper(text.WithCollection(gui.LoadFonts("")))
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

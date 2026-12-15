package codeview

import (
	"image"
	"testing"

	"gioui.org/f32"
	"gioui.org/layout"
	"gioui.org/op"

	"loov.dev/lensm/internal/disasm"
)

func TestDependenciesFollowHover(t *testing.T) {
	insts := []disasm.Inst{
		{Text: "MOVQ $1, CX", Effects: &disasm.Effects{Writes: []string{"RCX"}}},
		{Text: "ADDQ CX, AX", Effects: &disasm.Effects{Reads: []string{"RCX"}, Writes: []string{"RAX"}}},
		{Text: "MOVQ AX, BX", Effects: &disasm.Effects{Reads: []string{"RAX"}}},
	}
	ui := Style{UI: &UI{Code: &disasm.Code{Arch: "amd64", Insts: insts}, inputs: disasm.Dependencies(insts), SelectedAsm: 2}, ShowDependencies: true}
	c := codeColumns{asm: bounds{0, 120}, native: bounds{120, 240}, lineHeight: 16}
	trace := func(x, y float32) dependencyTrace {
		ui.mousePosition = f32.Pt(x, y)
		hover := ui.resolveHover(layout.Context{Ops: new(op.Ops)}, c, false)
		return ui.dependencies(c, hover, 0, len(insts))
	}
	got := trace(50, 21)
	if got.view != ViewGoAsm || len(got.edges) != 2 || got.edges[0].name != "RCX" || got.edges[1].name != "RAX" || ui.SelectedAsm != 2 {
		t.Fatalf("hover changed selection or missed an edge: %+v", got)
	}
	if got := trace(140, 5); got.view != ViewNativeAsm || len(got.edges) != 1 || got.edges[0].to != 1 {
		t.Fatal(got)
	}
	if got := trace(-1, -1); len(got.edges) != 0 {
		t.Fatal("trace remained after leaving")
	}
	ui.keyboardRow = true
	ui.SelectedView = ViewNativeAsm
	if got := trace(-1, -1); got.row != 2 || got.view != ViewNativeAsm || len(got.edges) != 1 {
		t.Fatal(got)
	}
	ui.ShowDependencies = false
	if got := trace(100, 10); len(got.edges) != 0 {
		t.Fatal("trace remained after disabling")
	}
}

func TestDependencyAnchors(t *testing.T) {
	for _, tc := range []struct {
		arch          string
		view          View
		name, operand string
		first         bool
	}{
		{"amd64", ViewGoAsm, "RCX", "CX", false},
		{"386", ViewGoAsm, "ECX", "CL", false},
		{"amd64", ViewNativeAsm, "RCX", "%ECX", false},
		{"amd64", ViewNativeAsm, "R9", "%R9D", false},
		{"amd64", ViewNativeAsm, "X2", "%YMM2", false},
		{"arm64", ViewGoAsm, "X1", "R1", false},
		{"arm64", ViewNativeAsm, "X1", "W1", true},
		{"arm64", ViewNativeAsm, "V1", "D1", true},
	} {
		t.Run(tc.operand, func(t *testing.T) {
			trace := dependencyTrace{view: tc.view, edges: []dependencyEdge{{from: 0, to: 1, name: tc.name}, {from: 0, to: 1, name: "ZF"}}}
			op, a, b := image.Rect(0, 0, 40, 16), image.Rect(50, 0, 70, 16), image.Rect(90, 0, 110, 16)
			for i := range 2 {
				capture := trace.capture(tc.arch, tc.view, i)
				capture("MOV", op)
				capture(tc.operand, a)
				capture(tc.operand, b)
			}
			if tc.first {
				a, b = b, a
			}
			if e := trace.edges[0]; e.writer != b || e.reader != a {
				t.Errorf("wrong register positions: %+v", e)
			}
			if e := trace.edges[1]; e.writer != op || e.reader != op {
				t.Errorf("flags missed mnemonic: %+v", e)
			}
		})
	}
}

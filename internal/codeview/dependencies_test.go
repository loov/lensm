package codeview

import (
	"encoding/hex"
	"image"
	"testing"

	"gioui.org/f32"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/text"
	"gioui.org/unit"
	"gioui.org/widget/material"
	x86 "golang.org/x/arch/x86/x86asm"

	"loov.dev/lensm/internal/disasm"
	"loov.dev/lensm/internal/gui"
	"loov.dev/lensm/internal/syntax"
)

func TestDependenciesFollowHover(t *testing.T) {
	insts := []disasm.Inst{
		{Text: "MOVQ $1, CX", Effects: &disasm.Effects{Writes: disasm.Registers(disasm.RCX)}},
		{Text: "ADDQ CX, AX", Effects: &disasm.Effects{Reads: disasm.Registers(disasm.RCX), Writes: disasm.Registers(disasm.RAX)}},
		{Text: "MOVQ AX, BX", Effects: &disasm.Effects{Reads: disasm.Registers(disasm.RAX)}},
	}
	ui := Style{UI: &UI{Code: &disasm.Code{Arch: "amd64", Insts: insts}, SelectedAsm: 2}, ShowDependencies: true}
	c := codeColumns{asm: bounds{0, 120}, native: bounds{120, 240}, lineHeight: 16}
	trace := func(x, y float32) dependencyTrace {
		ui.mousePosition = f32.Pt(x, y)
		hover := ui.resolveHover(layout.Context{Ops: new(op.Ops)}, c, false)
		return ui.dependencies(c, hover, 0, len(insts))
	}
	got := trace(50, 21)
	if got.view != ViewGoAsm || len(got.edges) != 2 || got.edges[0].reg != disasm.RCX || got.edges[1].reg != disasm.RAX || ui.SelectedAsm != 2 {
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
		arch    string
		view    View
		reg     disasm.Register
		operand string
		first   bool
	}{
		{"amd64", ViewGoAsm, disasm.RCX, "CX", false},
		{"386", ViewGoAsm, disasm.ECX, "CL", false},
		{"amd64", ViewNativeAsm, disasm.RCX, "%ECX", false},
		{"amd64", ViewNativeAsm, disasm.R9, "%R9D", false},
		{"amd64", ViewNativeAsm, disasm.X0 + 2, "%YMM2", false},
		{"arm64", ViewGoAsm, disasm.X0 + 1, "R1", false},
		{"arm64", ViewNativeAsm, disasm.X0 + 1, "W1", true},
		{"arm64", ViewNativeAsm, disasm.V0 + 1, "D1", true},
	} {
		t.Run(tc.operand, func(t *testing.T) {
			trace := dependencyTrace{view: tc.view, edges: []dependencyEdge{{from: 0, to: 1, reg: tc.reg, mask: disasm.AllBytes}, {from: 0, to: 1, reg: disasm.ZF}}}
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

func TestDecodedDependencyAnchors(t *testing.T) {
	th := material.NewTheme()
	th.Shaper = text.NewShaper(text.WithCollection(gui.LoadFonts("")))
	for _, seq := range [][2]string{{"4889d8", "0fb6c8"}, {"0f1000", "0f57c1"}, {"c5fc1000", "c5fc58c1"}, {"62f1fe486f00", "62f17c4858c1"}} {
		code := &disasm.Code{Arch: "amd64"}
		for _, inst := range seq {
			b, err := hex.DecodeString(inst)
			if err != nil {
				t.Fatal(err)
			}
			in, err := x86.Decode(b, 64)
			if err != nil {
				t.Fatal(err)
			}
			code.Insts = append(code.Insts, disasm.Inst{Text: x86.GoSyntax(in, 0, nil), NativeText: x86.GNUSyntax(in, 0, nil), Effects: disasm.DecodeEffects("amd64", b)})
		}
		ui := Style{UI: &UI{Code: code}, ShowDependencies: true}
		ui.hl.update(code, syntax.PaletteFor("xcode", syntax.Colors{}))
		for _, view := range []View{ViewGoAsm, ViewNativeAsm} {
			ui.keyboardRow = true
			ui.SelectedView = view
			trace := ui.dependencies(codeColumns{}, codeHover{asmIndex: 1}, 0, 2)
			if len(trace.edges) != 1 {
				t.Fatalf("%v: missing edge %v", seq, trace)
			}
			for i := range code.Insts {
				spans := ui.hl.asm[i]
				if view == ViewNativeAsm {
					spans = ui.hl.native[i]
				}
				line := sourceLine{Width: 900, TopLeft: image.Pt(0, 20*i), TextHeight: 13, Spans: spans, onSpan: trace.capture("amd64", view, i)}
				line.Layout(th, layout.Context{Ops: new(op.Ops), Metric: unit.Metric{PxPerSp: 1, PxPerDp: 1}})
			}
			e := trace.edges[0]
			if e.writer.Min.X == 0 || e.reader.Min.X == 0 {
				t.Errorf("%v view %v: arrow attached to mnemonic: %+v", seq, view, e)
			}
		}
	}
}

func TestByteDependencyAnchors(t *testing.T) {
	// MOVQ BX, AX; MOVB CL, AL; CMPB AH, AL
	code := &disasm.Code{Arch: "amd64"}
	for _, b := range [][]byte{{0x48, 0x89, 0xd8}, {0x88, 0xc8}, {0x38, 0xe0}} {
		code.Insts = append(code.Insts, disasm.Inst{Effects: disasm.DecodeEffects(code.Arch, b)})
	}
	ui := Style{UI: &UI{Code: code, keyboardRow: true, SelectedView: ViewGoAsm}, ShowDependencies: true}
	trace := ui.dependencies(codeColumns{}, codeHover{asmIndex: 2}, 0, 3)
	if len(trace.edges) != 2 {
		t.Fatal(trace)
	}
	capture := trace.capture(code.Arch, ViewGoAsm, 2)
	high, low := image.Rect(50, 0, 70, 16), image.Rect(90, 0, 110, 16)
	capture("CMPB", image.Rect(0, 0, 40, 16))
	capture("AH", high)
	capture("AL", low)
	if trace.edges[0].reader != high || trace.edges[1].reader != low {
		t.Fatal(trace)
	}
}

package codeview

import (
	"encoding/hex"
	"image"
	"slices"
	"testing"

	"gioui.org/f32"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/text"
	"gioui.org/unit"
	"gioui.org/widget/material"
	x86 "golang.org/x/arch/x86/x86asm"

	"loov.dev/lensm/internal/analysis"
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
		trace := ui.dependencies(c, hover, 0, len(insts))
		trace.edges = trace.links()
		return trace
	}
	got := trace(50, 21)
	if got.view != ViewGoAsm || len(got.edges) != 2 || got.edges[0].Register != disasm.RCX || got.edges[1].Register != disasm.RAX || ui.SelectedAsm != 2 {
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
			trace := dependencyTrace{view: tc.view, edges: []dependencyEdge{
				{Dependency: analysis.Dependency{From: 0, Register: tc.reg, Mask: disasm.AllBytes}, to: 1},
				{Dependency: analysis.Dependency{Register: disasm.ZF}, to: 1},
			}}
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

func TestRegisterHoverChain(t *testing.T) {
	// AX -> CX -> DX -> BX -> SI. DI is an unrelated input to the ADD.
	code := &disasm.Code{Arch: "amd64"}
	for _, encoding := range []string{"4889c1", "4889ca", "4889f8", "4801c2", "4889d3", "4889de", "4889c7"} {
		data, err := hex.DecodeString(encoding)
		if err != nil {
			t.Fatal(err)
		}
		code.Insts = append(code.Insts, disasm.Inst{Text: "instruction", Effects: disasm.DecodeEffects(code.Arch, data)})
	}
	ui := Style{UI: &UI{Code: code}, ShowDependencies: true}
	c := codeColumns{asm: bounds{0, 180}}
	for _, tc := range []struct {
		x    int
		want [][2]int
	}{
		{10, [][2]int{{1, 3}, {2, 3}, {3, 4}}},
		{55, [][2]int{{2, 3}, {3, 4}, {4, 5}}},
		{95, [][2]int{{0, 1}, {1, 3}, {3, 4}, {4, 5}}},
	} {
		tr := ui.dependencies(c, codeHover{asmIndex: 3, position: f32.Pt(float32(tc.x), 54)}, 0, len(code.Insts))
		capture := tr.capture("amd64", ViewGoAsm, 3)
		capture("ADDQ", image.Rect(0, 48, 40, 64))
		capture("AX", image.Rect(50, 48, 70, 64))
		capture("DX", image.Rect(90, 48, 110, 64))
		var got [][2]int
		for _, e := range tr.links() {
			got = append(got, [2]int{e.From, e.to})
		}
		if !slices.Equal(got, tc.want) {
			t.Errorf("hover at %d: %v, want %v", tc.x, got, tc.want)
		}
	}
}

func TestRegisterHoverAliases(t *testing.T) {
	for _, tc := range []struct {
		arch          string
		view          View
		first, second string
		reg, other    disasm.Register
		mask, rest    disasm.ByteMask
	}{
		{"amd64", ViewNativeAsm, "%AH", "%AL", disasm.RAX, disasm.RAX, 2, 1},
		{"arm64", ViewGoAsm, "V1.B8", "V8.B8", disasm.V0 + 1, disasm.V0 + 8, 255, 255},
		{"arm64", ViewNativeAsm, "V1.8B", "V8.8B", disasm.V0 + 1, disasm.V0 + 8, 255, 255},
	} {
		tr := dependencyTrace{view: tc.view, row: 2, pointer: image.Pt(84, 4), effects: &disasm.Effects{Reads: disasm.Registers(tc.reg, tc.other)}, edges: []dependencyEdge{
			{Dependency: analysis.Dependency{From: 0, Register: tc.reg, Mask: tc.mask}, to: 2},
			{Dependency: analysis.Dependency{From: 1, Register: tc.other, Mask: tc.rest}, to: 2},
		}}
		capture := tr.capture(tc.arch, tc.view, 2)
		capture("OP", image.Rect(0, 0, 20, 16))
		capture(tc.first, image.Rect(40, 0, 90, 16))
		capture(tc.second, image.Rect(100, 0, 150, 16))
		if got := tr.links(); len(got) != 1 || got[0].From != 0 {
			t.Errorf("%s matched %+v", tc.first, got)
		}
	}
}

func TestLoopTraceAnchors(t *testing.T) {
	for _, tc := range []struct {
		arch   string
		reg    disasm.Register
		native bool
		token  string
	}{
		{"amd64", disasm.RDX, false, "DX"},
		{"arm64", disasm.X0 + 3, false, "R3"},
		{"arm64", disasm.X0 + 3, true, "X3"},
	} {
		value := analysis.LoopValue{Register: tc.reg, Writer: 2, Reads: []analysis.LoopRead{{Row: 0, Mask: disasm.AllBytes}, {Row: 2, Mask: disasm.AllBytes}}}
		code := &disasm.Code{Arch: tc.arch, Insts: make([]disasm.Inst, 8)}
		code.Insts[7].Effects = &disasm.Effects{Operands: []disasm.Operand{{Register: tc.reg, Kind: disasm.OperandRegister, Write: true}}}
		ui := Style{UI: &UI{Code: code}, ShowGo: !tc.native, ShowNative: tc.native, LoopTrace: &LoopTrace{Header: 5, Value: value}}
		trace := ui.dependencies(codeColumns{}, codeHover{asmIndex: -1}, 4, 10)
		if trace.back != 2 || len(trace.links()) != 0 {
			t.Fatal(trace)
		}
		use := image.Rect(50, 0, 70, 16)
		a, b := image.Rect(40, 32, 60, 48), image.Rect(100, 32, 120, 48)
		capture := trace.capture(tc.arch, trace.view, 5)
		capture("MOV", image.Rect(0, 0, 30, 16))
		capture(tc.token, use)
		capture = trace.capture(tc.arch, trace.view, 7)
		capture("ADD", image.Rect(0, 32, 30, 48))
		capture(tc.token, a)
		if tc.arch == "amd64" {
			b = a
		} else {
			capture(tc.token, b)
		}
		if tc.native {
			a, b = b, a
		}
		if x, y := trace.edges[0], trace.edges[1]; x.writer != b || x.reader != use || y.writer != b || y.reader != a {
			t.Fatal(trace.edges)
		}
	}
}

func TestImplicitWriteAnchor(t *testing.T) {
	code := &disasm.Code{Arch: "amd64", Insts: []disasm.Inst{
		{Effects: disasm.DecodeEffects("amd64", []byte{0xf6, 0xe4})},
		{Effects: disasm.DecodeEffects("amd64", []byte{0x0f, 0xb6, 0xdc})},
	}}
	ui := Style{UI: &UI{Code: code, keyboardRow: true, SelectedView: ViewGoAsm}, ShowDependencies: true}
	trace := ui.dependencies(codeColumns{}, codeHover{asmIndex: 1}, 0, 2)
	capture := trace.capture(code.Arch, ViewGoAsm, 0)
	op := image.Rect(0, 0, 40, 16)
	capture("MULB", op)
	capture("AH", image.Rect(50, 0, 70, 16))
	if trace.edges[0].writer != op {
		t.Fatal("implicit product attached to source operand")
	}
}

func TestOperandHoverRoles(t *testing.T) {
	for _, tc := range []struct {
		arch                string
		seq                 []string
		text                string
		token               string
		x                   int
		wantRead, wantWrite bool
		wantLinks           int
	}{
		{"amd64", []string{"4889d8", "38e0"}, "CMPB AH, AL", "AL", 95, true, false, 1},
		{"amd64", []string{"4889d8", "f6e4", "0fb6dc"}, "MULB AH", "AH", 55, true, false, 2},
		{"amd64", []string{"4889d8", "488b00", "4889c1"}, "MOVQ (AX), AX", "AX", 55, true, false, 2},
		{"amd64", []string{"4889d8", "488b00", "4889c1"}, "MOVQ (AX), AX", "AX", 95, false, true, 2},
		{"arm64", []string{"1f2003d5", "208440f8", "220040f9"}, "MOVD.P 8(R1), R0", "R1", 55, true, true, 1},
	} {
		code := &disasm.Code{Arch: tc.arch}
		for _, enc := range tc.seq {
			b, err := hex.DecodeString(enc)
			if err != nil {
				t.Fatal(err)
			}
			code.Insts = append(code.Insts, disasm.Inst{Text: "instruction", Effects: disasm.DecodeEffects(tc.arch, b)})
		}
		code.Insts[1].Text = tc.text
		ui := Style{UI: &UI{Code: code}, ShowDependencies: true}
		tr := ui.dependencies(codeColumns{asm: bounds{0, 180}}, codeHover{asmIndex: 1, position: f32.Pt(float32(tc.x), 10)}, 0, len(tc.seq))
		capture := tr.capture(tc.arch, ViewGoAsm, 1)
		capture("OP", image.Rect(0, 0, 40, 16))
		first := tc.token
		if tc.token == "AL" {
			first = "AH"
		}
		capture(first, image.Rect(50, 0, 70, 16))
		if tc.x > 90 || tc.token == "AX" {
			capture(tc.token, image.Rect(90, 0, 110, 16))
		}
		got := tr.links()
		if tr.read != tc.wantRead || tr.write != tc.wantWrite || len(got) != tc.wantLinks {
			t.Errorf("%s x=%d: read %v write %v links %v", tc.text, tc.x, tr.read, tr.write, got)
		}
		if tc.arch == "arm64" && len(got) > 0 && DependencyName(code, got[0].Dependency, false) != "R1" {
			t.Error("wrong Go writeback name")
		}
	}
}

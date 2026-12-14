package codeview

import (
	"image"
	"strings"
	"testing"
	"time"

	"gioui.org/io/input"
	"gioui.org/io/key"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/text"
	"gioui.org/unit"
	"gioui.org/widget/material"

	"loov.dev/lensm/internal/disasm"
	"loov.dev/lensm/internal/gui"
	"loov.dev/lensm/internal/syntax"
)

func TestInspectEffects(t *testing.T) {
	for _, tc := range []struct {
		arch                  string
		bytes                 []byte
		instruction, mnemonic string
		want                  []string
	}{
		{"amd64", []byte{0x48, 0x8d, 0x04, 0xcb}, "LEAQ 0(BX)(CX*8), AX", "LEA", []string{"AX := BX + CX * 8", "RBX, RCX", "RAX", "64 bits", "No data access"}},
		{"amd64", []byte{0xe8, 0, 0, 0, 0}, "CALL f", "CALL", []string{"RSP", "Write", "call"}},
		{"amd64", []byte{0x31, 0xc0}, "XORL AX, AX", "XOR", []string{"RAX", "Writes ZF", "Undefined AF", "0000"}},
		{"arm64", []byte{0x3f, 0, 2, 0xeb}, "CMP R2, R1", "CMP", []string{"X1, X2", "Writes NZCV", "compare(R1, R2)"}},
		{"arm64", nil, "UNKNOWN", "", []string{"unavailable"}},
	} {
		sel := inspected{arch: tc.arch, inst: &disasm.Inst{Text: tc.instruction, Mnemonic: tc.mnemonic, Effects: disasm.DecodeEffects(tc.arch, tc.bytes)}}
		var lines []string
		for _, row := range sel.details("") {
			lines = append(lines, row.value)
		}
		for _, want := range tc.want {
			if !strings.Contains(strings.Join(lines, "\n"), want) {
				t.Errorf("%s missing %q in %v", tc.instruction, want, lines)
			}
		}
	}
}

func TestInspectorFollowsSelection(t *testing.T) {
	base := material.NewTheme()
	base.Shaper = text.NewShaper(text.WithCollection(gui.LoadFonts("")))
	th := gui.NewTheme(base, false)
	view := Style{UI: &UI{Code: &disasm.Code{Arch: "amd64", Insts: []disasm.Inst{
		{Text: "ADDQ AX, BX", NativeText: "add %rax,%rbx", Mnemonic: "ADD"}, {}, {Text: "RET", NativeText: "ret", Mnemonic: "RET"},
	}}, SelectedView: ViewNativeAsm}, Theme: th, ShowNative: true, ShowGo: true, TextHeight: 12, Syntax: syntax.PaletteFor(syntax.StyleGoLand, SyntaxColors(th.Colors))}
	var s Inspector
	var router input.Router
	draw := func() {
		gtx := layout.Context{Source: router.Source(), Ops: new(op.Ops), Now: time.Now(), Metric: unit.Metric{PxPerDp: 1, PxPerSp: 1}, Constraints: layout.Exact(image.Pt(500, 350))}
		s.Layout(gtx, view)
		view.Layout(gtx)
		gtx.Execute(key.FocusCmd{Tag: view.UI})
		router.Frame(gtx.Ops)
	}
	draw()
	draw()
	if s.rows[0].value != "add %rax,%rbx" {
		t.Fatal(s.rows)
	}
	s.pin.Value = true
	view.CPU = "SKL"
	router.Queue(key.Event{Name: key.NameDownArrow})
	draw()
	draw()
	if view.SelectedAsm != 2 || s.shown.inst != &view.Code.Insts[0] || s.cpu != "SKL" {
		t.Fatal("pin failed to keep the instruction while changing rows and CPU")
	}
	s.pin.Value = false
	draw()
	if s.rows[0].value != "ret" {
		t.Fatal(s.rows)
	}
	view.SelectedAsm = 30
	draw()
	if len(s.rows) != 0 {
		t.Fatal("stale instruction after reload")
	}
}

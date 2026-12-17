package codeview

import (
	"slices"
	"strings"
	"testing"

	"loov.dev/lensm/internal/analysis"
	"loov.dev/lensm/internal/disasm"
)

func TestSelectionStats(t *testing.T) {
	add := disasm.Inst{Text: "ADDQ AX, BX", NativeText: "add %rax,%rbx", Mnemonic: "ADD", Size: 3, Effects: disasm.DecodeEffects("amd64", []byte{0x48, 0x01, 0xc3})}
	ui := Style{UI: &UI{Code: &disasm.Code{Name: "main.f", Arch: "amd64", Insts: []disasm.Inst{{}, add, add, {}}}}, CPU: "SKL"}
	// Drag upwards across the blank lines surrounding the block.
	ui.Selection.Begin(ViewNativeAsm, 3, false)
	ui.updateSelectionStats()
	ui.Selection.Extend(ViewNativeAsm, 0)
	if !ui.updateSelectionStats() || ui.updateSelectionStats() {
		t.Fatal("expected to compute the selection once")
	}
	if p := ui.stats.path; p.First != 1 || p.Count != 2 || p.Truncated {
		t.Fatalf("outer spacers changed the block: %+v", p)
	}
	rows := ui.stats.rows
	if len(rows) != 4 || rows[0].value != "2 instructions · 6 B · 2 uops (SKL)" ||
		rows[1].label != "Critical path" || rows[1].value != "≈2 cycles · 2 instructions" ||
		rows[3].label != "Dependency timeline" || !strings.Contains(rows[3].value, "1 → 2") || rows[2].label != "Port demand" || !strings.Contains(rows[2].value, "0.50 cycles") {
		t.Fatalf("selection in Inspect: %+v", rows)
	}
	if name, span, needs := ui.timingLabels(1); name != "2  ADD %RAX,%RBX" || span != "1–2" || needs != "Needs RBX from row 1" {
		t.Fatal(name, span, needs)
	}
	ui.ShowDependencies = true
	if ui.updateSelectionStats() || !slices.Equal(ui.stats.rows, rows) {
		t.Fatal("toggling arrows changed selection analysis")
	}
	ui.CPU = "unknown"
	ui.updateSelectionStats()
	if rows := ui.stats.rows; len(rows) != 3 || rows[2].label != "Dependency steps · untimed" || rows[1].label != "Longest chain" || strings.Contains(rows[0].value, "SKL") {
		t.Fatalf("stats after CPU change: %+v", rows)
	}
	ui.Selection.View = ViewSource
	if !ui.updateSelectionStats() || len(ui.stats.rows) != 0 {
		t.Fatal("source selection retained assembly stats")
	}
}

func TestSelectionWithoutEffects(t *testing.T) {
	code := &disasm.Code{Arch: "wasm", Insts: []disasm.Inst{{Text: "i32.add", Size: 1}, {Text: "return", Size: 1}}}
	ui := Style{UI: &UI{Code: code}}
	ui.Selection.Begin(ViewGoAsm, 0, false)
	ui.Selection.Extend(ViewGoAsm, 1)
	ui.updateSelectionStats()
	if len(ui.stats.rows) != 1 || ui.stats.summary != "2 instructions · 2 B" {
		t.Fatalf("expected only the selection summary, got %+v", ui.stats.rows)
	}
}

func TestIncompleteSelection(t *testing.T) {
	for _, effects := range []*disasm.Effects{nil, disasm.DecodeEffects("amd64", []byte{0x48, 0xd3, 0xea})} {
		code := &disasm.Code{Arch: "amd64", Insts: []disasm.Inst{
			{Text: "MOVQ AX, DX", Effects: &disasm.Effects{Writes: disasm.Registers(disasm.RDX)}},
			{Text: "SHRQ CL, DX", Effects: effects},
		}}
		ui := Style{UI: &UI{Code: code}}
		ui.Selection.Begin(ViewGoAsm, 0, false)
		ui.Selection.Extend(ViewGoAsm, 1)
		ui.updateSelectionStats()
		p := ui.stats.path
		if p == nil || len(p.Rows) > 0 || p.Cycles != 0 || !strings.Contains(pathLabel(*p), "Incomplete dependency information for SHRQ CL, DX") {
			t.Errorf("unexpected estimate: %+v", p)
		}
	}
}

func TestImplicitMultiply(t *testing.T) {
	mul := disasm.Inst{Text: "MULQ AX", NativeText: "mul %rax", Mnemonic: "MUL", Effects: disasm.DecodeEffects("amd64", []byte{0x48, 0xf7, 0xe0})}
	ui := Style{UI: &UI{Code: &disasm.Code{Arch: "amd64", Insts: []disasm.Inst{mul, mul}}}, CPU: "BNL"}
	ui.Selection.Begin(ViewNativeAsm, 0, false)
	ui.Selection.Extend(ViewNativeAsm, 1)
	ui.updateSelectionStats()
	if p := ui.stats.path; p.Cycles != 34 || !p.Fallback {
		t.Fatal(p)
	}
	for _, tc := range []struct {
		op     string
		bytes  []byte
		source byte
		want   string
	}{
		{"mul %ah", []byte{0xf6, 0xe4}, 0xd8, "AL"},
		{"mul %ah", []byte{0xf6, 0xe4}, 0xdc, "AH"},
		{"inc %ah", []byte{0xfe, 0xc4}, 0xdc, "AH"},
	} {
		rows := []disasm.Inst{
			{NativeText: tc.op, Effects: disasm.DecodeEffects("amd64", tc.bytes)},
			{Effects: disasm.DecodeEffects("amd64", []byte{0x0f, 0xb6, tc.source})},
		}
		code := &disasm.Code{Arch: "amd64", Insts: rows}
		in := analysis.Dependencies(rows)[1][0]
		if got := DependencyName(code, in, true); got != tc.want {
			t.Errorf("%s input %s", tc.op, got)
		}
	}
}

func TestTimelineShowsOtherInputs(t *testing.T) {
	inc := disasm.Inst{Text: "INCQ AX", NativeText: "inc %rax", Mnemonic: "INC", Effects: disasm.DecodeEffects("amd64", []byte{0x48, 0xff, 0xc0})}
	add := disasm.Inst{Text: "ADDQ (BX), AX", NativeText: "add (%rbx),%rax", Mnemonic: "ADD", Effects: disasm.DecodeEffects("amd64", []byte{0x48, 0x03, 0x03})}
	ui := Style{UI: &UI{Code: &disasm.Code{Arch: "amd64", Insts: []disasm.Inst{inc, add}}}, CPU: "SKL"}
	ui.Selection.Begin(ViewNativeAsm, 0, false)
	ui.Selection.Extend(ViewNativeAsm, 1)
	ui.updateSelectionStats()
	if _, span, needs := ui.timingLabels(1); span != "0–6" || needs != "Uses RAX from row 1" {
		t.Fatal(span, needs)
	}
}

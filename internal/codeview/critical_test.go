package codeview

import (
	"slices"
	"strings"
	"testing"

	"loov.dev/lensm/internal/disasm"
)

func TestSelectionStats(t *testing.T) {
	add := disasm.Inst{Text: "ADDQ AX, BX", NativeText: "add %rax,%rbx", Mnemonic: "ADD", Size: 3, Effects: disasm.DecodeEffects("amd64", []byte{0x48, 0x01, 0xc3})}
	ui := Style{UI: &UI{Code: &disasm.Code{Name: "main.f", Arch: "amd64", Insts: []disasm.Inst{add, add}}}, CPU: "SKL"}
	ui.Selection.Begin(ViewNativeAsm, 1, false)
	ui.updateSelectionStats()
	ui.Selection.Extend(ViewNativeAsm, 0)
	if !ui.updateSelectionStats() || ui.updateSelectionStats() {
		t.Fatal("expected to compute the selection once")
	}
	rows := ui.stats.rows
	if len(rows) != 3 || rows[0].value != "2 instructions · 6 B · 2 uops (SKL)" ||
		rows[1].label != "Critical path" || rows[1].value != "≈2 cycles · 2 instructions" ||
		rows[2].label != "Port demand" || !strings.Contains(rows[2].value, "0.50 cycles") {
		t.Fatalf("selection in Inspect: %+v", rows)
	}
	ui.ShowDependencies = true
	if ui.updateSelectionStats() || !slices.Equal(ui.stats.rows, rows) {
		t.Fatal("toggling arrows changed selection analysis")
	}
	ui.CPU = "unknown"
	ui.updateSelectionStats()
	if rows := ui.stats.rows; len(rows) != 2 || rows[1].label != "Longest chain" || strings.Contains(rows[0].value, "SKL") {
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

package sidebar

import (
	"slices"
	"strings"
	"testing"

	"loov.dev/lensm/internal/analysis"
	"loov.dev/lensm/internal/codeview"
	"loov.dev/lensm/internal/disasm"
)

func TestInspectLoop(t *testing.T) {
	body := []disasm.Inst{
		{Text: "load", Size: 4, Effects: &disasm.Effects{Reads: disasm.Registers(disasm.X0+1, disasm.X0+2), Writes: disasm.Registers(disasm.X0 + 3), Load: true}},
		{},
		{Text: "add", Size: 4, Effects: &disasm.Effects{Reads: disasm.Registers(disasm.X0+3, disasm.X0+2), Writes: disasm.Registers(disasm.X0 + 2), Undefined: disasm.Registers(disasm.NZCV)}},
		{Text: "spill", Size: 4, Effects: &disasm.Effects{Store: true}, Marks: disasm.MarkSpill},
		{Text: "branch", Size: 4, RefOffset: -4, Effects: &disasm.Effects{Flow: "branch"}},
	}
	body[0].PC, body[2].PC = 0x40, 0x44
	got := analysis.LoopStatsFor(body, disasm.LineRange{From: 0, To: len(body)})
	if got.Instructions != 4 || got.Bytes != 16 || got.Loads != 1 || got.Stores != 1 || got.Branches != 1 || !strings.Contains(loopSummary(got), "Spills  1") {
		t.Fatalf("loop %+v", got)
	}
	if len(got.Carried) != 1 {
		t.Fatal(got.Carried)
	}
	v := got.Carried[0]
	want := []analysis.LoopRead{{Row: 0, Mask: disasm.AllBytes}, {Row: 2, Mask: disasm.AllBytes}}
	if v.Register != disasm.X0+2 || v.Writer != 2 || !slices.Equal(v.Reads, want) {
		t.Fatal(v)
	}
	for _, effects := range []*disasm.Effects{nil, {Flow: "call"}, {Flow: "branch"}} {
		body[3].Effects = effects
		if got := analysis.LoopStatsFor(body, disasm.LineRange{From: 0, To: len(body)}); got.Linear || len(got.Carried) > 0 {
			t.Errorf("inferred dependencies across %v", effects)
		}
	}
}

func TestThroughputText(t *testing.T) {
	stats := analysis.LoopStats{Linear: true, Throughput: analysis.LoopThroughput{CPU: "SKL", Pressure: 1.5, Group: "01", Recurrence: 3, Register: disasm.RAX, Incomplete: true}}
	text := throughputText(stats, nil)
	for _, want := range []string{"3 cycles/iteration", "SKL", "partial", "Ports 01", "RAX"} {
		if !strings.Contains(text, want) {
			t.Fatal(text)
		}
	}
}

func TestCarriedLabelsFollowSyntax(t *testing.T) {
	reg := disasm.X0 + 3
	effect := &disasm.Effects{Reads: disasm.Registers(reg), Writes: disasm.Registers(reg)}
	listing := &disasm.Code{Arch: "arm64", Insts: []disasm.Inst{
		{Text: "ADD R4, R3, R3", NativeText: "add x3, x3, x4", Mnemonic: "ADD", Effects: effect},
		{Text: "B", Effects: &disasm.Effects{Flow: disasm.FlowBranch}, RefOffset: -1},
	}}
	style := LoopStyle{Loops: new(Loops), Listing: Listing{Code: &codeview.UI{Code: listing}}}
	for _, native := range []bool{false, true, false} {
		style.Native = native
		name := "R3"
		if native {
			name = "X3"
		}
		if style.Count() != 1 || style.Info(0, 1, false).Tip != "" || style.values != nil {
			t.Fatal("computed details before hover")
		}
		info := style.Info(0, 1, true)
		if len(style.values) != 1 || !strings.Contains(info.Tip, name+"  ADD → ADD") {
			t.Fatal(info)
		}
	}
}

func TestLimitingByte(t *testing.T) {
	listing := &disasm.Code{Arch: "amd64"}
	for i, enc := range [][]byte{{0xfe, 0xc0}, {0xfe, 0xc0}, {0xfe, 0xc4}, {0x75, 0xf8}} {
		listing.Insts = append(listing.Insts, disasm.Inst{Text: []string{"INCB AL", "INCB AL", "INCB AH", "JNE 0"}[i], Mnemonic: []string{"INC", "INC", "INC", "JNE"}[i], Effects: disasm.DecodeEffects("amd64", enc)})
	}
	listing.Insts[3].RefOffset = -3
	style := LoopStyle{CPU: "SKL", Loops: new(Loops), Listing: Listing{Code: &codeview.UI{Code: listing}}}
	if tip := style.Info(0, 3, true).Tip; !strings.Contains(tip, "Chain 2c · AL") {
		t.Fatal(tip)
	}
}

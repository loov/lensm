package codeview

import (
	"slices"
	"testing"

	"loov.dev/lensm/internal/asmhelp"
	"loov.dev/lensm/internal/disasm"
)

func TestCriticalPath(t *testing.T) {
	insts := []disasm.Inst{
		{Effects: &disasm.Effects{Writes: []string{"A"}}},
		{Effects: &disasm.Effects{Writes: []string{"B"}}},
		{Effects: &disasm.Effects{Reads: []string{"A", "B"}}},
	}
	inputs := disasm.Dependencies(insts)
	perf := []instPerf{
		{asmhelp.Perf{Latency: 2, Ports: "1*p0"}, true},
		{asmhelp.Perf{Latency: 4, Ports: "2*p01"}, true},
		{asmhelp.Perf{Latency: 3, Ports: "1*p1"}, true},
	}
	p := estimate(insts, inputs, perf, 0, 2)
	if p.cycles != 7 || p.group != "01" || p.pressure != 2 || !slices.Equal(p.rows, []int{1, 2}) {
		t.Fatal(p)
	}
	perf[0].Latency = 0
	if p := estimate(insts, inputs, perf, 0, 2); p.cycles != 0 || p.timed != 2 || len(p.rows) != 2 {
		t.Fatal(p)
	}
	if p := estimate(insts, inputs, perf, 1, 2); p.cycles != 7 || len(p.rows) != 2 {
		t.Fatal(p)
	}
	insts[1].Effects.Flow = "branch"
	if p := estimate(insts, inputs, perf, 0, 2); p.count != 0 {
		t.Fatal(p)
	}
	g := map[string]int{}
	if addPorts(g, "1*p0+2*FP01") || len(g) > 0 {
		t.Fatal(g)
	}
}

func TestZeroIdiomBreaksCriticalPath(t *testing.T) {
	var insts []disasm.Inst
	for _, b := range [][]byte{{0xf3, 0x0f, 0x58, 0xc1}, {0xc5, 0xf8, 0x57, 0xc0}, {0xf3, 0x0f, 0x58, 0xc1}} {
		insts = append(insts, disasm.Inst{Effects: disasm.DecodeEffects("amd64", b)})
	}
	p := estimate(insts, disasm.Dependencies(insts), make([]instPerf, len(insts)), 0, 2)
	if !slices.Equal(p.rows, []int{1, 2}) {
		t.Fatal(p)
	}
}

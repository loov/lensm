package analysis

import (
	"slices"
	"testing"

	"loov.dev/lensm/internal/cpucost"
	"loov.dev/lensm/internal/disasm"
)

func TestCriticalPath(t *testing.T) {
	insts := []disasm.Inst{
		{Effects: &disasm.Effects{Writes: disasm.Registers(disasm.RAX)}},
		{Effects: &disasm.Effects{Writes: disasm.Registers(disasm.RBX)}},
		{Effects: &disasm.Effects{Reads: disasm.Registers(disasm.RAX, disasm.RBX)}},
	}
	graph := buildGraph(insts)
	perf := []Measurement{
		{cpucost.Perf{HasLatency: true, Latency: 2, Ports: "1*p0"}, true},
		{cpucost.Perf{HasLatency: true, Latency: 4, Ports: "2*p01"}, true},
		{cpucost.Perf{HasLatency: true, Latency: 3, Ports: "1*p1"}, true},
	}
	p := estimate(insts, graph, perf, 0, 2)
	if p.Cycles != 7 || p.Group != "01" || p.Pressure != 2 || !slices.Equal(p.Rows, []int{1, 2}) {
		t.Fatal(p)
	}
	if want := []Timing{
		{Dependency: Dependency{From: -1}, Ready: 2},
		{Dependency: Dependency{From: -1}, Ready: 4, Critical: true},
		{Start: 4, Ready: 7, fallback: true, Dependency: Dependency{1, disasm.RBX, disasm.AllBytes}, Critical: true},
	}; !slices.Equal(p.Timeline, want) {
		t.Fatalf("parallel producers: %+v", p.Timeline)
	}
	perf[0].HasLatency = false
	if p := estimate(insts, graph, perf, 0, 2); p.Cycles != 0 || p.Timed != 2 || len(p.Rows) != 2 || p.Timeline[2].Ready != 2 {
		t.Fatal(p)
	}
	if p := estimate(insts, graph, perf, 1, 2); p.Cycles != 7 || len(p.Rows) != 2 || p.Timeline[1].From != 1 || p.Timeline[0].Start != 0 {
		t.Fatal(p)
	}
	insts[1].Effects.Flow = "branch"
	if p := estimate(insts, graph, perf, 0, 2); p.Count != 2 || !p.Truncated || p.Ports != 2 || len(p.Timeline) != 2 {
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
	p := estimate(insts, buildGraph(insts), make([]Measurement, len(insts)), 0, 2)
	if !slices.Equal(p.Rows, []int{1, 2}) {
		t.Fatal(p)
	}
}

func TestZeroLatencyPath(t *testing.T) {
	insts := []disasm.Inst{{Effects: &disasm.Effects{Writes: disasm.Registers(disasm.RAX)}}, {Effects: &disasm.Effects{Reads: disasm.Registers(disasm.RAX)}}}
	perf := []Measurement{{cpucost.Perf{HasLatency: true}, true}, {cpucost.Perf{HasLatency: true}, true}}
	for _, cycles := range []int{0, 1} {
		perf[1].Latency = cycles
		if got := estimate(insts, buildGraph(insts), perf, 0, 1); got.Timed != 2 || got.Cycles != cycles || !slices.Equal(got.Rows, []int{0, 1}) {
			t.Fatal(got)
		}
	}
}

func TestCriticalPathInputTiming(t *testing.T) {
	// The address can start before the accumulator is ready.
	rows := decodedRows(t, "amd64", "480303", "480303")
	for i := range rows {
		rows[i].Mnemonic = "ADD"
		rows[i].NativeText = "add (%rbx),%rax"
	}
	costs := New(&disasm.Code{Arch: "amd64", Insts: rows}).Costs("SKL")
	p := estimate(rows, buildGraph(rows), costs, 0, 1)
	if p.Cycles != 7 || p.Timeline[1].Start != 6 || p.Timeline[1].Ready != 7 || p.Timeline[1].Register != disasm.RAX || p.Fallback || !slices.Equal(p.Rows, []int{0, 1}) {
		t.Fatal(p, costs)
	}
	rows[0].Effects.Writes = disasm.Registers(disasm.RBX)
	if p := estimate(rows, buildGraph(rows), costs, 0, 1); p.Cycles != 12 {
		t.Fatal(p)
	}
}

func TestRepeatedMoveHasVariableCost(t *testing.T) {
	rows := decodedRows(t, "amd64", "fc", "f3a4")
	rows[1].Mnemonic = "MOVSB"
	costs := New(&disasm.Code{Arch: "amd64", Insts: rows}).Costs("SKL")
	graph := buildGraph(rows)
	p := estimate(rows, graph, costs, 0, 1)
	if costs[1].Known || p.Incomplete != rows[1].Text || !slices.Contains(graph.inputs[1], Dependency{0, disasm.DF, all}) {
		t.Fatal(p, costs, graph.inputs)
	}
}

func TestInputByteTiming(t *testing.T) {
	for _, tc := range []struct {
		cpu, first, second string
		op1, op2           string
		cycles             int
		fallback           bool
	}{
		{"ICL", "fec0", "00e0", "INC", "ADD", 4, false},     // AL ready at 1, AH available at entry
		{"SKL", "fec4", "f6e4", "INC", "MUL", 4, false},     // AH is explicit, AL implicit
		{"SKL", "48f723", "48f723", "MUL", "MUL", 13, true}, // address latency only on the first input
	} {
		rows := decodedRows(t, "amd64", tc.first, tc.second)
		rows[0].Mnemonic, rows[1].Mnemonic = tc.op1, tc.op2
		f := New(&disasm.Code{Arch: "amd64", Insts: rows})
		if p := f.Selection(tc.cpu, 0, 1).Path; p.Cycles != tc.cycles || p.Fallback != tc.fallback {
			t.Errorf("%s %s: %+v", tc.first, tc.second, p)
		}
	}
}

func TestLoopInputTiming(t *testing.T) {
	for _, tc := range []struct {
		cpu, op, code string
		want          float64
	}{
		{"ICL", "ADD", "00e0", 2},
		{"SKL", "MUL", "48f723", 4},
		{"SKL", "MUL", "48f720", 9}, // AX supplies the address too
	} {
		rows := decodedRows(t, "amd64", tc.code)
		rows[0].Mnemonic = tc.op
		f := New(&disasm.Code{Arch: "amd64", Insts: rows})
		if p := inspectLoop(rows, f.Costs(tc.cpu)).Throughput; p.Recurrence != tc.want {
			t.Errorf("%s: %+v", tc.code, p)
		}
	}
}

func TestCriticalPathAtJoin(t *testing.T) {
	rows := decodedRows(t, "amd64", "48ffc0", "48ffc0", "75fb")
	rows[2].RefOffset = -1
	f := New(&disasm.Code{Arch: "amd64", Insts: rows})
	if p := f.Selection("SKL", 0, 1).Path; p.Count != 1 || !p.Truncated || !slices.Equal(p.Rows, []int{0}) {
		t.Fatalf("crossed an incoming edge: %+v", p)
	}
	if p := f.Selection("SKL", 1, 2).Path; p.Count != 2 || p.Truncated {
		t.Fatalf("rejected a block starting at the target: %+v", p)
	}
}

func TestCriticalPathConfidence(t *testing.T) {
	rows := decodedRows(t, "amd64", "f20f58c1", "f20f58c1", "f20f1019", "48ffc3", "480f45d9")
	for i, op := range []string{"ADDSD", "ADDSD", "MOVSD_XMM", "INC", "CMOVNE"} {
		rows[i].Mnemonic = op
	}
	f := New(&disasm.Code{Arch: "amd64", Insts: rows})
	if p := f.Selection("SKL", 0, 4).Path; p.Cycles != 8 || p.Upper || p.Fallback {
		t.Fatalf("unrelated inputs affected the path: %+v", p)
	}
	if p := f.Selection("SKL", 2, 4).Path; !p.Upper || p.Fallback {
		t.Fatalf("load bound missing: %+v", p)
	}
	if p := f.Selection("SKL", 3, 4).Path; !p.Fallback {
		t.Fatalf("fallback missing: %+v", p)
	}
}

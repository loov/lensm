package analysis

import (
	"slices"
	"testing"

	"loov.dev/lensm/internal/cpucost"
	"loov.dev/lensm/internal/disasm"
)

func TestLoopZeroDoesNotCarryOldValue(t *testing.T) {
	for _, tc := range []struct {
		arch string
		code []byte
	}{
		{"amd64", []byte{0xc5, 0xf8, 0x57, 0xc0}},
		{"arm64", []byte{0, 0, 0, 0xca}},
	} {
		body := []disasm.Inst{
			{Text: "clear", Effects: disasm.DecodeEffects(tc.arch, tc.code)},
			{Text: "branch", Effects: &disasm.Effects{Flow: disasm.FlowBranch}, RefOffset: -1},
		}
		if stats := inspectLoop(body, nil); !stats.Linear || len(stats.Carried) != 0 {
			t.Errorf("%s: %+v", tc.arch, stats)
		}
	}
}

func TestLoopPartialRegister(t *testing.T) {
	// Read AL, then write AH. Only a read of the whole AX carries AH.
	for _, tc := range []struct {
		read    string
		carried bool
	}{{"0fb6c8", false}, {"0fb7c8", true}} {
		rows := decodedRows(t, "amd64", tc.read, "b401")
		if got := inspectLoop(rows, nil).Carried; slices.ContainsFunc(got, func(link LoopValue) bool { return link.Register == disasm.RAX }) != tc.carried {
			t.Errorf("%s carried %v", tc.read, got)
		}
	}
}

func TestLoopWithUnknownShift(t *testing.T) {
	rows := decodedRows(t, "amd64", "48d3ea", "4889d0")
	if st := inspectLoop(rows, nil); st.Linear || st.Known != 1 || len(st.Carried) != 0 {
		t.Fatal(st)
	}
}

func TestLoopThroughput(t *testing.T) {
	rows := decodedRows(t, "amd64", "4801c8", "4801d0", "48ffc3")
	costs := make([]Measurement, 4)
	for i := range rows {
		costs[i] = Measurement{Known: true, Perf: cpucost.Perf{Arch: "example", Form: "ADD", Latency: 2, HasLatency: true, TP: 0.5, Ports: "1*p01"}}
	}
	rows = append(rows, disasm.Inst{})
	got := inspectLoop(rows, costs).Throughput
	if got.Cycles() != 4 || got.Register != disasm.RAX || got.Pressure != 1.5 || got.Issue != 1.5 || got.Incomplete || !slices.Equal(got.LimitingRows, []int{0, 1}) {
		t.Fatal(got)
	}
	costs[0].Known = false
	got = inspectLoop(rows, costs).Throughput
	if !got.Incomplete || got.Recurrence != 2 || got.Register != disasm.RBX {
		t.Fatal(got)
	}
	rows[1].Effects = nil
	if got := inspectLoop(rows, costs).Throughput; got.Cycles() != 0 {
		t.Fatal(got)
	}
}

func TestLoopRecurrence(t *testing.T) {
	// A takes the previous B and B takes the previous A. A long unrelated
	// dependency going only one way must not set the steady-state rate.
	var got LoopThroughput
	got.recurrence(4, []loopEdge{{-3, 0, 2, disasm.RBX, false}, {-4, 1, 3, disasm.RAX, false}, {-1, 2, 20, disasm.RDX, false}})
	if got.Recurrence != 2.5 || !slices.Equal(got.LimitingRows, []int{0, 1}) {
		t.Fatal(got)
	}
}

func TestLoopLimitingRows(t *testing.T) {
	rows := decodedRows(t, "amd64", "4889d8", "4889d1", "4889f7")
	costs := make([]Measurement, len(rows))
	for i, ports := range []string{"1*p0", "1*p01", "1*p015"} {
		costs[i] = Measurement{Known: true, Perf: cpucost.Perf{Form: "MOV reg", TP: 0.1, Ports: ports}}
	}
	costs[1].Ports = "2*p01"
	got := inspectLoop(rows, costs).Throughput
	if got.Group != "01" || !slices.Equal(got.LimitingRows, []int{0, 1}) {
		t.Fatal(got)
	}
	costs[1].Form = "MOV other"
	costs[0].TP, costs[2].TP = 1, 1
	got = inspectLoop(rows, costs).Throughput
	if got.Issue != 2 || !slices.Equal(got.LimitingRows, []int{0, 2}) {
		t.Fatal(got)
	}
}

func TestLoopCycleExcludesDownstreamWriter(t *testing.T) {
	// Row 0 has a long path from row 1 and feeds row 2 on the next pass.
	// Only row 1 carries a dependency back to itself.
	var got LoopThroughput
	got.recurrence(3, []loopEdge{{-2, 0, 9, disasm.RBX, false}, {-2, 1, 2, disasm.RBX, false}, {-3, 2, 1, disasm.RAX, false}})
	if got.Writer != 1 || got.Register != disasm.RBX || got.Recurrence != 2 || !slices.Equal(got.LimitingRows, []int{1}) {
		t.Fatal(got)
	}
}

func TestCarriedValues(t *testing.T) {
	// ADDQ (AX)(CX*8), DX; ADDQ 8(AX)(CX*8), SI; ADDQ $2, CX.
	rows := decodedRows(t, "amd64", "480314c8", "480374c808", "4883c102")
	for i := range rows {
		rows[i].Mnemonic = "ADD"
	}
	costs := make([]Measurement, len(rows))
	for i := range costs {
		costs[i] = Measurement{Known: true, Perf: cpucost.Perf{Latency: 1, HasLatency: true, NoTP: true}}
	}
	s := inspectLoop(rows, costs)
	if len(s.Carried) != 3 || !slices.Equal(s.Throughput.LimitingRows, []int{0, 1, 2}) {
		t.Fatal(s)
	}
	for _, v := range s.Carried {
		if !v.Limiting(s.Throughput) || v.Cycles != 1 || !v.Approximate {
			t.Fatal(v)
		}
		if v.Register == disasm.RCX {
			if v.Role != "Index" || len(v.Reads) != 3 {
				t.Fatal(v)
			}
		} else if v.Role != "Accumulator" || len(v.Reads) != 1 {
			t.Fatal(v)
		}
	}
	// A two-instruction feedback path and a load carried into a different register.
	rows = decodedRows(t, "amd64", "4889c1", "4889c8", "4889da", "488b1f")
	for i := range rows {
		rows[i].Mnemonic = "MOV"
	}
	costs = append(costs, costs[0])
	s = inspectLoop(rows, costs)
	if len(s.Carried) != 2 {
		t.Fatal(s)
	}
	a, b := s.Carried[0], s.Carried[1]
	if a.Cycles != 2 || !slices.Equal(a.Path, []int{0, 1}) || b.Role != "Loaded value" || len(b.Path) != 0 {
		t.Fatal(s.Carried)
	}
	costs[1].Known = false
	if v := inspectLoop(rows, costs).Carried[0]; len(v.Path) > 0 {
		t.Fatal(v)
	}
}

func TestLoopTimingConfidence(t *testing.T) {
	rows := decodedRows(t, "amd64", "f20f58c1", "48ffc3", "480f45d9", "75f3")
	for i, op := range []string{"ADDSD", "INC", "CMOVNE", "JNE"} {
		rows[i].Mnemonic = op
	}
	rows[3].RefOffset = -3
	s := New(&disasm.Code{Arch: "amd64", Insts: rows}).LoopStats("SKL", disasm.LineRange{From: 0, To: len(rows)})
	if s.Throughput.Recurrence != 4 || s.Throughput.Approximate {
		t.Fatal(s.Throughput)
	}
	for _, v := range s.Carried {
		if v.Register == disasm.RBX && !v.Approximate || v.Register == disasm.X0 && v.Approximate {
			t.Fatal(v)
		}
	}
}

func TestTiedLoopPathsSharingWriter(t *testing.T) {
	// MUL writes AX and DX, each fed by a different path.
	rows := decodedRows(t, "amd64", "4889c1", "4889d0", "48f7e1")
	costs := make([]Measurement, len(rows))
	for i := range rows {
		costs[i] = Measurement{Known: true, Perf: cpucost.Perf{Latency: 1, HasLatency: true, NoTP: true}}
	}
	s := inspectLoop(rows, costs)
	if len(s.Carried) != 2 || s.Throughput.Recurrence != 2 || !slices.Equal(s.Throughput.LimitingRows, []int{0, 1, 2}) {
		t.Fatal(s)
	}
}

func TestLoopStackFeedback(t *testing.T) {
	// Load, increment, store. On the next pass the load reads the result.
	rows := decodedRows(t, "amd64", "488b0424", "48ffc0", "48890424")
	costs := make([]Measurement, len(rows))
	for i := range rows {
		costs[i] = Measurement{Known: true, Perf: cpucost.Perf{Latency: 1, HasLatency: true, NoTP: true}}
	}
	s := inspectLoop(rows, costs)
	if len(s.Carried) != 1 || s.Carried[0].Register != disasm.NoRegister || s.Throughput.Recurrence != 3 || !slices.Equal(s.Throughput.LimitingRows, []int{0, 1, 2}) {
		t.Fatal(s)
	}
	costs[2].HasLatency = false
	if s := inspectLoop(rows, costs); !s.Throughput.Incomplete {
		t.Fatal("ignored missing store latency", s)
	}
	// A possible alias or a stack pointer change breaks the link.
	for _, code := range []string{"488903", "4883c408"} {
		body := append(rows, decodedRows(t, "amd64", code)...)
		if s := inspectLoop(body, nil); slices.ContainsFunc(s.Carried, func(v LoopValue) bool { return v.Register == disasm.NoRegister }) {
			t.Fatalf("%s: %+v", code, s)
		}
	}
}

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
		if got := inspectLoop(rows, nil).Carried; slices.ContainsFunc(got, func(link LoopLink) bool { return link.Register == disasm.RAX }) != tc.carried {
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
	if got.Cycles() != 4 || got.Register != disasm.RAX || got.Pressure != 1.5 || got.Issue != 1.5 || got.Incomplete {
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
	got.recurrence(4, []loopEdge{{-3, 0, 2, disasm.RBX}, {-4, 1, 3, disasm.RAX}, {-1, 2, 20, disasm.RDX}})
	if got.Recurrence != 2.5 {
		t.Fatal(got)
	}
}

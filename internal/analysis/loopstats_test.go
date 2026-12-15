package analysis

import (
	"slices"
	"testing"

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
		if stats := inspectLoop(body); !stats.Linear || len(stats.Carried) != 0 {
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
		if got := inspectLoop(rows).Carried; slices.ContainsFunc(got, func(link LoopLink) bool { return link.Register == disasm.RAX }) != tc.carried {
			t.Errorf("%s carried %v", tc.read, got)
		}
	}
}

func TestLoopWithUnknownShift(t *testing.T) {
	rows := decodedRows(t, "amd64", "48d3ea", "4889d0")
	if st := inspectLoop(rows); st.Linear || st.Known != 1 || len(st.Carried) != 0 {
		t.Fatal(st)
	}
}

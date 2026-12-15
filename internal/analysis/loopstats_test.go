package analysis

import (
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

package goobj

import (
	"testing"

	"github.com/loov/disasm/analysis"
	"github.com/loov/disasm/objfile"

	"loov.dev/lensm/internal/disasm"
)

func TestStackMarks(t *testing.T) {
	for _, tc := range []struct {
		code string
		want disasm.Mark
	}{
		{"\x48\x8d\x04\x24", 0}, {"\x48\x8b\x04\x24", disasm.MarkReload},
		{"\x48\x89\x04\x24", disasm.MarkSpill}, {"\xf7\x34\x24", disasm.MarkReload},
	} {
		e := disasm.DecodeEffects("amd64", []byte(tc.code))
		if got := instMarks(analysis.StackAccess{Regs: 1, Store: true}, objfile.Inst{}, "", e); got != tc.want {
			t.Errorf("%x: %v", tc.code, got)
		}
	}
}

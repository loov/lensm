package analysis

import (
	"testing"

	"loov.dev/lensm/internal/disasm"
)

func TestSelection(t *testing.T) {
	ix := disasm.Inst{Text: "ADDQ BX, AX", Mnemonic: "ADD", Size: 3, Effects: disasm.DecodeEffects("amd64", []byte{0x48, 0x01, 0xd8})}
	f := New(&disasm.Code{Arch: "amd64", Insts: []disasm.Inst{ix, ix}})
	if s := f.Selection("SKL", 0, 0); s.Path != nil || f.graph.inputs != nil || s.Measured != 1 {
		t.Fatalf("single row %+v", s)
	}
	if s := f.Selection("SKL", 0, 1); s.Path == nil || s.Path.Timed != 2 || s.Bytes != 6 {
		t.Fatalf("pair %+v", s)
	}
	if s := f.Selection("unknown", 0, 1); s.Measured != 0 || s.Path.Timed != 0 {
		t.Fatalf("stale costs %+v", s)
	}
}

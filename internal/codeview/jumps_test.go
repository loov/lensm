package codeview

import (
	"testing"

	"loov.dev/lensm/internal/disasm"
)

func TestLayoutJumps(t *testing.T) {
	code := &disasm.Code{Insts: make([]disasm.Inst, 100)}
	jump := func(from, to int) { code.Insts[from].RefOffset = to - from }
	// Two near jumps to one loop header.
	jump(10, 2)
	jump(12, 2)
	// Two far jumps to one exit.
	jump(5, 90)
	jump(8, 90)
	var layout jumpLayout
	layout.update(code, 40)

	ix := layout.rows
	if ix[10].outgoing != ix[12].outgoing || ix[10].outgoing == 0 {
		t.Errorf("near jumps to one target got columns %d and %d, want one", ix[10].outgoing, ix[12].outgoing)
	}
	if ix[10].far || !ix[5].far || !ix[8].far {
		t.Errorf("far flags: near %v, far %v %v", ix[10].far, ix[5].far, ix[8].far)
	}
	if ix[90].incoming == 0 || ix[5].outgoing == 0 {
		t.Errorf("far stubs got columns %d and %d", ix[5].outgoing, ix[90].incoming)
	}
	// The stubs fit next to the code beside the loop line.
	if layout.columns != 2 {
		t.Errorf("MaxJump = %d, want 2", layout.columns)
	}
	if ix[5].outgoing != 1 {
		t.Errorf("stub at row 5 in column %d, want the innermost", ix[5].outgoing)
	}

	// A taller view draws the long jumps whole.
	layout.update(code, 100)
	ix = layout.rows
	if ix[5].far || ix[90].incoming != 0 {
		t.Errorf("with far 100: RefFar %v, InStack %d", ix[5].far, ix[90].incoming)
	}
	if ix[5].outgoing != ix[8].outgoing {
		t.Errorf("jumps to one exit got columns %d and %d, want one", ix[5].outgoing, ix[8].outgoing)
	}
}

func TestLayoutJumpsTrimmedTarget(t *testing.T) {
	code := &disasm.Code{Insts: make([]disasm.Inst, 10)}
	code.Insts[2].RefOffset = 20
	code.Insts[3].RefOffset = -5
	var layout jumpLayout
	layout.update(code, 40)
	if layout.rows[2].outgoing != 0 || layout.rows[3].outgoing != 0 {
		t.Error("out of range arrows")
	}
	if code.Insts[2].RefOffset != 20 || code.Insts[3].RefOffset != -5 {
		t.Error("layout changed the instructions")
	}
}

func BenchmarkSharedJumpExit(b *testing.B) {
	code := &disasm.Code{Insts: make([]disasm.Inst, 64000)}
	for i := 0; i < len(code.Insts); i += 4 {
		code.Insts[i].RefOffset = len(code.Insts) - 1 - i
	}
	for b.Loop() {
		var j jumpLayout
		j.update(code, 40)
	}
}

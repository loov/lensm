package app

import (
	"image"
	"path/filepath"
	"testing"

	"gioui.org/layout"
	"gioui.org/op"

	"loov.dev/lensm/internal/comments"
	"loov.dev/lensm/internal/disasm"
)

func TestFindMatches(t *testing.T) {
	code := &disasm.Code{
		Insts: []disasm.Inst{
			{PC: 1, Text: "MOVQ AX, BX", NativeText: "mov rbx, rax"},
			{PC: 2, Text: "CALL runtime.panicIndex", NativeText: "call runtime.panicIndex"},
			{PC: 3, Text: "RET", NativeText: "ret"},
		},
		Source: []disasm.Source{{File: "a.go", Blocks: []disasm.SourceBlock{{
			LineRange: disasm.LineRange{From: 10, To: 11},
			Lines:     []string{"x := a[i]", "panic(1)"},
		}}}},
	}
	got := findMatches(code, "PANIC", true, true, true)
	want := []comments.Coord{
		{View: comments.ViewGoAsm, PC: 2},
		{View: comments.ViewSource, File: "a.go", Line: 11},
	}
	if len(got) != len(want) || got[0] != want[0] || got[1] != want[1] {
		t.Errorf("matches = %+v, want %+v", got, want)
	}
	// Only the native syntax spells rbx in lower case with the r.
	if got := findMatches(code, "rbx", false, true, false); len(got) != 1 || got[0].View != comments.ViewNativeAsm {
		t.Errorf("native matches = %+v", got)
	}
	if got := findMatches(code, "rbx", true, false, false); len(got) != 0 {
		t.Errorf("hidden native column matched: %+v", got)
	}
}

func TestStepFindAfterTabChange(t *testing.T) {
	ui := NewPreview()
	defer ui.Close()
	ui.Config.Path = filepath.Join(t.TempDir(), "a")
	ui.SetFile(navigationTestFile{[]disasm.Func{sameNameFunc(16), sameNameFunc(32)}})
	ui.Find.Open = true
	ui.Find.Editor.SetText("RET")
	ui.layoutFind(layout.Context{Ops: new(op.Ops), Constraints: layout.Exact(image.Pt(800, 200))})
	ui.openTab(sameNameFunc(32), false)
	ui.stepFind(1)
	if c, ok := ui.activeCode().PendingReveal(); !ok || c.PC != 32 {
		t.Errorf("navigated in second body to %x", c.PC)
	}
}

package mcp

import (
	"testing"

	"loov.dev/lensm/internal/comments"
	"loov.dev/lensm/internal/disasm"
)

// TestBuildFunctionCodeDTOStatements checks that statements come in
// their own field, not as native assembly.
func TestBuildFunctionCodeDTOStatements(t *testing.T) {
	code := &disasm.Code{Name: "f", Arch: "wasm", Statements: true, Insts: []disasm.Inst{
		{PC: 1, Text: "local.get 0"},
		{PC: 2, Text: "local.set 1", NativeText: "l1 = p0"},
	}}
	code.Insts = append(code.Insts, disasm.Inst{})
	store := comments.NewMemory("m.wasm")
	if err := store.SetAsm("f", comments.ViewNativeAsm, 1, "note"); err != nil {
		t.Fatal(err)
	}
	dto := BuildFunctionCodeDTO("m.wasm", code, store, ExportOptions{GoAsm: true, NativeAsm: true})
	if len(dto.Asm) != 2 {
		t.Fatalf("got %d rows", len(dto.Asm))
	}
	if dto.Asm[0].NativeComment != "note" || !asmPCExists(code, comments.ViewNativeAsm, 1) || asmPCExists(code, comments.ViewNativeAsm, 0) {
		t.Fatal("statement row eligibility differs from export")
	}
	if got := dto.Asm[1]; got.Statement != "l1 = p0" || got.Native != "" {
		t.Errorf("got statement %q, native %q", got.Statement, got.Native)
	}
}

func TestCommentAtInstructionStart(t *testing.T) {
	code := &disasm.Code{Arch: "amd64", Insts: []disasm.Inst{{PC: 16, Size: 4, Text: "NOP"}}}
	if comments.ViewGoAsm.AssemblyRow(code, 18) != 0 || asmPCExists(code, comments.ViewGoAsm, 18) {
		t.Fatal("only navigation accepts an interior PC")
	}
	if comments.ViewGoAsm.AssemblyRow(code, 20) != -1 {
		t.Fatal("selected past end of function")
	}
}

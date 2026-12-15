package analysis

import (
	"encoding/hex"
	"testing"

	"loov.dev/lensm/internal/disasm"
)

func idiomInst(t *testing.T, arch, op, bytes string) disasm.Inst {
	b, err := hex.DecodeString(bytes)
	if err != nil {
		t.Fatal(err)
	}
	e := disasm.DecodeEffects(arch, b)
	if e == nil {
		t.Fatalf("no effects for %s", op)
	}
	return disasm.Inst{Mnemonic: op, Effects: e, TargetPC: 0x100}
}

func TestIdioms(t *testing.T) {
	for _, tc := range []struct{ arch, op, bytes, branch, jump, statement string }{
		{"amd64", "XOR", "31c0", "", "", "EAX = 0"},
		{"amd64", "XOR", "31d0", "", "", ""},
		{"amd64", "LEA", "488d0480", "", "", "RAX = RAX * 5"},
		{"amd64", "LEA", "488d0488", "", "", ""},
		{"amd64", "LEA", "488d448008", "", "", ""},
		{"amd64", "TEST", "4885c0", "JE", "7403", "if RAX == 0 goto 0x100"},
		{"amd64", "TEST", "4885c0", "JG", "7f03", ""},
		{"amd64", "CMP", "803980", "JL", "7c03", "if int8([RCX]) < -128 goto 0x100"},
		{"amd64", "CMP", "803980", "JB", "7203", "if uint8([RCX]) < 128 goto 0x100"},
		{"amd64", "CMP", "807c241000", "JE", "7403", "if uint8([RSP+0x10]) == 0 goto 0x100"},
		{"amd64", "CMP", "4883f8ff", "JL", "7c03", "if RAX < -1 goto 0x100"},
		{"amd64", "CMP", "4839d8", "JG", "7f03", "if RAX > RBX goto 0x100"},
		{"arm64", "CMP", "3f0002eb", "B", "41000054", "if X1 != X2 goto 0x100"},
		{"arm64", "CBZ", "400000b4", "", "", "if X0 == 0 goto 0x100"},
		{"arm64", "EOR", "200001ca", "", "", "X0 = 0"},
	} {
		insts := []disasm.Inst{idiomInst(t, tc.arch, tc.op, tc.bytes)}
		if tc.branch != "" {
			insts = append(insts, idiomInst(t, tc.arch, tc.branch, tc.jump))
		}
		got := Idioms(insts)
		if tc.statement == "" && len(got) == 0 {
			continue
		}
		if len(got) != 1 || got[0].First != 0 || got[0].Last != len(insts)-1 || got[0].Statement != tc.statement {
			t.Errorf("%s %s: got %+v, want %q", tc.op, tc.bytes, got, tc.statement)
		}
	}
}

func TestBoundsIdiom(t *testing.T) {
	cmp := idiomInst(t, "amd64", "CMP", "4839d8")
	jump := idiomInst(t, "amd64", "JAE", "7302")
	jump.Marks = disasm.MarkBoundsCheck
	matches := Idioms([]disasm.Inst{cmp, jump})
	if len(matches) != 1 || matches[0].Statement != "if RAX >= RBX panic(bounds)" {
		t.Fatal(matches)
	}
	for _, insts := range [][]disasm.Inst{{cmp, {}, jump}, {{RefOffset: 2}, cmp, jump}} {
		if got := Idioms(insts); len(got) > 0 {
			t.Errorf("matched across a control flow boundary: %v", got)
		}
	}
}

package analysis

import (
	"encoding/hex"
	"reflect"
	"slices"
	"testing"

	"loov.dev/lensm/internal/disasm"
)

func TestDependencies(t *testing.T) {
	var insts []disasm.Inst
	for _, b := range []string{
		"\x31\xc0",     // XOR EAX,EAX
		"\x48\x8b\x08", // MOV RCX,[RAX]
		"\x48\x01\xc1", // ADD RCX,RAX
		"\x48\xff\xc0", // INC RAX preserves carry
		"\x72\x04",     // JB
		"\x48\x01\xc1",
		"\x31\xc0",
		"\x48\x8b\x08", // target of JB
		"\x00",         // unknown
		"\x48\x01\xc1",
		"\xe8\x00\x00\x00\x00",
		"\x48\x01\xc1",
	} {
		insts = append(insts, disasm.Inst{Effects: disasm.DecodeEffects("amd64", []byte(b))})
	}
	insts[4].RefOffset = 3
	want := [][]Dependency{nil, {{0, "RAX"}}, {{1, "RCX"}, {0, "RAX"}}, {{0, "RAX"}}, {{2, "CF"}}, nil, nil, nil, nil, nil, nil, nil}
	if got := Dependencies(insts); !reflect.DeepEqual(got, want) {
		t.Fatalf("inputs %v, want %v", got, want)
	}
}

func TestDataSymbolAndWideShift(t *testing.T) {
	rows := decodedRows(t, "amd64", "488b3500000000", "48c1ee20", "0f92c0", "4889f1")
	rows[0].Call = "pkg.data"
	inputs := Dependencies(rows)
	for i, want := range []Dependency{{0, "RSI"}, {1, "CF"}, {1, "RSI"}} {
		if !slices.Contains(inputs[i+1], want) {
			t.Fatalf("missing %v in %v", want, inputs)
		}
	}
}

func decodedRows(t *testing.T, arch string, instructions ...string) []disasm.Inst {
	t.Helper()
	var rows []disasm.Inst
	for _, str := range instructions {
		b, err := hex.DecodeString(str)
		if err != nil {
			t.Fatal(err)
		}
		e := disasm.DecodeEffects(arch, b)
		if e == nil {
			t.Fatalf("missing effects for %s", str)
		}
		rows = append(rows, disasm.Inst{Text: str, Effects: e})
	}
	return rows
}

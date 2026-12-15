package analysis

import (
	"reflect"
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

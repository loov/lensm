package disasm

import (
	"slices"
	"testing"
	"unsafe"
)

func TestRegisterSet(t *testing.T) {
	var s RegisterSet
	if unsafe.Sizeof(s) != 16 {
		t.Fatalf("register set occupies %d bytes", unsafe.Sizeof(s))
	}
	names := map[string]bool{}
	for r := Register(1); r < RegisterCount; r++ {
		if name := r.String(); name == "" || names[name] {
			t.Fatalf("invalid register %d: %q", r, name)
		} else {
			names[name] = true
		}
		if s.Has(r) {
			t.Fatalf("unexpected alias for %s", r)
		}
		s.Add(r)
		s.Add(r)
		if !s.Has(r) {
			t.Fatalf("lost %s", r)
		}
	}
	if got := slices.Collect(s.All); len(got) != int(RegisterCount)-1 || !slices.IsSorted(got) {
		t.Fatal(got)
	}
	subset := Registers(NoRegister, RegisterCount, Register(255), 63, 64, V0+31, 63)
	if got := slices.Collect(subset.All); !slices.Equal(got, []Register{63, 64, V0 + 31}) {
		t.Fatal(got)
	}
	for r := range subset.All {
		if r != 63 {
			t.Fatal(r)
		}
		break
	}
}

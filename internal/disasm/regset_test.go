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
		name := r.String()
		if name == "" || names[name] {
			t.Fatalf("invalid register %d: %q", r, name)
		}
		names[name] = true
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

func TestRegisterAliases(t *testing.T) {
	for _, tc := range []struct {
		arch  string
		reg   Register
		names []string
	}{
		{"amd64", RAX, []string{"AL", "AH", "AX", "%EAX", "RAX"}},
		{"386", EAX, []string{"AL", "AH", "AX", "%EAX"}},
		{"amd64", X0 + 31, []string{"X31", "Y31", "Z31", "%XMM31", "%YMM31", "%ZMM31"}},
		{"arm64", SP, []string{"RSP", "SP", "WSP"}},
		{"arm64", X0 + 30, []string{"W30", "R30", "X30", "LR"}},
		{"arm64", V0 + 31, []string{"V31.8H", "Q31", "B31", "F31", "D31"}},
		{"arm64", NoRegister, []string{"V32", "WZR", "XZR", "X-1"}},
	} {
		for _, name := range tc.names {
			if got := ParseRegister(tc.arch, name); got != tc.reg {
				t.Errorf("%s %s: got %s want %s", tc.arch, name, got, tc.reg)
			}
		}
	}
}

func TestRegisterMaskMembership(t *testing.T) {
	var e Effects
	e.touch(V0+31, 1, 2)
	e.touch(V0+31, 4, 0)
	e.access(RAX, true, false)
	if e.ReadMask(V0+31) != 5 || e.WriteMask(V0+31) != 2 || e.ReadMask(RAX) != AllBytes || e.WriteMask(RAX) != 0 || e.ReadMask(RBX) != 0 {
		t.Fatal(e)
	}
	e.Reads.Remove(V0 + 31)
	if e.Reads.Has(V0+31) || !e.Reads.Has(RAX) {
		t.Fatal(e.Reads)
	}
}

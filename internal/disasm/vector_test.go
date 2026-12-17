package disasm

import (
	"encoding/hex"
	"testing"
)

func TestVectorReads(t *testing.T) {
	for _, tc := range []struct {
		op, encoding string
		x0, x1, x2   ByteMask
	}{
		{"VROUNDSS", "c4e3710ac203", 0, 0xfff0, 0xf},
		{"VROUNDSD", "c4e3710bc203", 0, 0xff00, 0xff},
		{"VSQRTSS", "c5f251c2", 0, 0xfff0, 0xf},
		{"VSQRTSD", "c5f351c2", 0, 0xff00, 0xff},
		{"VRSQRTSS", "c5f252c2", 0, 0xfff0, 0xf},
		{"VRCPSS", "c5f253c2", 0, 0xfff0, 0xf},
		{"VCVTSS2SD", "c5f25ac2", 0, 0xff00, 0xf},
		{"VCVTSD2SS", "c5f35ac2", 0, 0xfff0, 0xff},
		{"VCVTTSS2SI", "c5fa2cc1", 0, 0xf, 0},
		{"CMPSS", "f30fc2c101", 0xf, 0xf, 0},
		{"CMPSD", "f20fc2c100", 0xff, 0xff, 0},
		{"VCMPSS", "c5f2c2c200", 0, 0xffff, 0xf},
		{"VFMADD231SS", "c4e271b9c2", 0xffff, 0xf, 0xf},
	} {
		t.Run(tc.op, func(t *testing.T) {
			b, err := hex.DecodeString(tc.encoding)
			if err != nil {
				t.Fatal(err)
			}
			e := DecodeEffects("amd64", b)
			if e == nil {
				t.Fatal("missing effects")
			}
			for i, want := range []ByteMask{tc.x0, tc.x1, tc.x2} {
				if got := e.ReadMask(X0 + Register(i)); got != want {
					t.Errorf("X%d read %#x, want %#x", i, got, want)
				}
			}
		})
	}
}

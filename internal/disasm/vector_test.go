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
		{"MOVHLPS", "0f12c1", 0, 0xff00, 0},
		{"MOVLHPS", "0f16c1", 0, 0xff, 0},
		{"VMOVLPS load", "c5f81201", 0xff00, 0, 0},
		{"VMOVHPS load", "c5f81601", 0xff, 0, 0},
		{"VMOVLPS store", "c5f81301", 0xff, 0, 0},
		{"VMOVHPS store", "c5f81701", 0xff00, 0, 0},
		{"MOVLPS store", "0f1301", 0xff, 0, 0},
		{"MOVHPS store", "0f1701", 0xff00, 0, 0},
		{"PMOVZXBW", "660f3830c1", 0, 0xff, 0},
		{"PMOVZXBD", "660f3831c1", 0, 0xf, 0},
		{"PMOVZXBQ", "660f3832c1", 0, 3, 0},
		{"CVTDQ2PD", "f30fe6c1", 0, 0xff, 0},
		{"VCVTPS2PD", "c5f85ac1", 0, 0xff, 0},
		{"VCVTPS2PD YMM", "c5fc5ac1", 0, 0xffff, 0},
		{"VEXTRACTF32X4", "62f37d4819c101", 0xffff0000, 0, 0},
		{"VEXTRACTF32X8", "62f37d481bc101", 0xffffffff00000000, 0, 0},
		{"VINSERTF32X4", "62f3754818c201", 0, AllBytes &^ 0xffff0000, 0xffff},
		{"MOVDDUP", "f20f12c1", 0, 0xff, 0},
		{"VMOVDDUP", "c5fb12c1", 0, 0xff, 0},
		{"PSLLW", "660ff1c1", 0xffff, 0xff, 0},
		{"VPSRLW", "c5f5d1c2", 0, 0xffffffff, 0xff},
		{"PSHUFD", "660f70c100", 0, 0xf, 0},
		{"VPSHUFD", "c5fd70c100", 0, 0x000f000f, 0},
		{"SHUFPD", "660fc6c100", 0xff, 0xff, 0},
		{"VSHUFPD", "c5f5c6c20c", 0, 0xff0000ff, 0xff0000ff},
		{"SHUFPS", "0fc6c11b", 0xff00, 0xff, 0},
		{"PSHUFHW", "f30f70c100", 0, 0x3ff, 0},
		{"UNPCKLPS", "0f14c1", 0xff, 0xff, 0},
		{"UNPCKHPS", "0f15c1", 0xff00, 0xff00, 0},
		{"PALIGNR", "660f3a0fc100", 0, 0xffff, 0},
		{"PALIGNR", "660f3a0fc108", 0xff, 0xff00, 0},
		{"PALIGNR", "660f3a0fc118", 0xff00, 0, 0},
		{"PALIGNR", "660f3a0fc120", 0, 0, 0},
		{"PCLMULQDQ", "660f3a44c101", 0xff00, 0xff, 0},
		{"INSERTPS", "660f3a21c1ff", 0, 0, 0},
		{"INSERTPS", "660f3a21c192", 0xff0f, 0, 0},
		{"VINSERTPS", "c4e37121c2ff", 0, 0, 0},
		{"VINSERTPS", "c4e37121c291", 0, 0xff00, 0xf00},
		{"BLENDPS", "660f3a0cc100", 0xffff, 0, 0},
		{"BLENDPD", "660f3a0dc100", 0xffff, 0, 0},
		{"PBLENDW", "660f3a0ec100", 0xffff, 0, 0},
		{"BLENDPS", "660f3a0cc103", 0xff00, 0xff, 0},
		{"DPPS", "660f3a40c100", 0, 0, 0},
		{"DPPD", "660f3a41c100", 0, 0, 0},
		{"DPPS", "660f3a40c15f", 0xf0f, 0xf0f, 0},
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

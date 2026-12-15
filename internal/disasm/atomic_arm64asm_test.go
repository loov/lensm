package disasm

import (
	"encoding/hex"
	"testing"
)

// Encodings from the Go assembler's arm64.s, including the SP and ZR cases.
func TestARMAtomics(t *testing.T) {
	for _, tc := range []struct {
		hex, goText, native string
		bits                int
		dst                 Register
	}{
		{"c700e5f8", "LDADDALD R5, (R6), R7", "ldaddal x5, x7, [x6]", 64, X0 + 7},
		{"c710e538", "LDCLRALB R5, (R6), R7", "ldclralb w5, w7, [x6]", 8, X0 + 7},
		{"c730e5b8", "LDORALW R5, (R6), R7", "ldsetal w5, w7, [x6]", 32, X0 + 7},
		{"e783e578", "SWPALH R5, (RSP), R7", "swpalh w5, w7, [sp]", 16, X0 + 7},
		{"c7fce5c8", "CASALD R5, (R6), R7", "casal x5, x7, [x6]", 64, X0 + 5},
		{"a8fcff48", "CASALH ZR, (R5), R8", "casalh wzr, w8, [x5]", 16, NoRegister},
	} {
		data, err := hex.DecodeString(tc.hex)
		if err != nil {
			t.Fatal(err)
		}
		a, ok := decodeAtomic(data)
		row := a.listing(8)
		if !ok || row.Text != tc.goText || row.GNU != tc.native || row.Addr != 8 || row.Len != 4 {
			t.Error(tc.goText, row)
		}
		e := DecodeEffects("arm64", data)
		if e == nil || !e.Load || !e.Store || !e.Reads.Has(e.Address.Base) || e.Operands[2].Bits != tc.bits {
			t.Fatal(tc, e)
		}
		if tc.dst != NoRegister && (e.WriteMask(tc.dst) != AllBytes || e.ReadMask(X0+5) != lowBytes(tc.bits)) {
			t.Fatal(tc, e)
		}
		if (e.Partial != "") != (a.op == "CAS") || e.Reads.Has(X0+7) != (tc.dst == X0+5) {
			t.Fatal(tc, e)
		}
	}
	for _, word := range [][]byte{{1, 2}, {0, 0, 0, 0}, {0x20, 0x04, 0xe2, 0xf8}, {0x20, 0x90, 0xe2, 0xf8}} {
		if _, ok := decodeAtomic(word); ok {
			t.Errorf("%x matched atomic", word)
		}
	}
}

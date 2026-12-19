package disasm

import (
	"encoding/hex"
	"iter"
	"strings"
	"testing"
)

func TestEffects(t *testing.T) {
	for _, tc := range []struct {
		arch, hex, reads, writes string
		load, store              bool
		flow                     Flow
	}{
		{"amd64", "f8", "", "CF", false, false, ""},
		{"amd64", "f5", "CF", "CF", false, false, ""},
		{"amd64", "f3a4", "DF RCX RSI RDI", "RCX RSI RDI", true, true, ""},
		{"amd64", "64a4", "DF FS RSI RDI", "RSI RDI", true, true, ""},
		{"amd64", "f348ab", "DF RCX RAX RDI", "RCX RDI", false, true, ""},
		{"386", "a5", "DF ESI EDI", "ESI EDI", true, true, ""},
		{"amd64", "0fa2", "RAX RCX", "RAX RCX RDX RBX", false, false, ""},
		{"arm64", "067c7dd3", "X0", "X6", false, false, ""},
		{"arm64", "0000621e", "X0", "V0", false, false, ""},
		{"arm64", "a67ca69b", "X5 X6", "X6", false, false, ""},
		{"amd64", "488b04cb", "RBX RCX", "RAX", true, false, ""},
		{"amd64", "488d04cb", "RBX RCX", "RAX", false, false, ""},
		{"amd64", "8903", "RBX RAX", "", false, true, ""},
		{"amd64", "31c0", "", "ZF SF PF OF CF RAX", false, false, ""},
		{"amd64", "b001", "", "RAX", false, false, ""},
		{"amd64", "7503", "ZF", "", false, false, "branch"},
		{"amd64", "7f03", "ZF SF OF", "", false, false, "branch"},
		{"amd64", "51", "RSP RCX", "RSP", false, true, ""},
		{"386", "58", "ESP", "ESP EAX", true, false, ""},
		{"amd64", "c9", "RBP", "RSP RBP", true, false, ""},
		{"386", "c9", "EBP", "ESP EBP", true, false, ""},
		{"amd64", "f7f1", "RAX RDX RCX", "RAX RDX", false, false, ""},
		{"amd64", "0fb10b", "RAX RBX RCX", "RAX ZF SF PF OF AF CF", true, true, ""},
		{"amd64", "ff10", "RSP RAX", "RSP", true, true, "call"},
		{"amd64", "f20f58d0", "X2 X0", "X2", false, false, ""},
		{"amd64", "f20f10c1", "X1", "X0", false, false, ""},
		{"amd64", "f30f10c1", "X1", "X0", false, false, ""},
		{"amd64", "f20f1003", "RBX", "X0", true, false, ""},
		{"amd64", "f30f1103", "RBX X0", "", false, true, ""},
		{"amd64", "c5f9ef00", "X0 RAX", "X0", true, false, ""},
		{"amd64", "c5f1efc1", "", "X0", false, false, ""},
		{"amd64", "c5f857c0", "", "X0", false, false, ""},
		{"amd64", "c5f057c1", "", "X0", false, false, ""},
		{"amd64", "c5f057c2", "X1 X2", "X0", false, false, ""},
		{"arm64", "200001ca", "", "X0", false, false, ""},
		{"arm64", "200401ca", "X1", "X0", false, false, ""},
		{"386", "8b03", "EBX", "EAX", true, false, ""},
		{"arm64", "2000028b", "X1 X2", "X0", false, false, ""},
		{"arm64", "200040f9", "X1", "X0", true, false, ""},
		{"arm64", "200000b9", "X0 X1", "", false, true, ""},
		{"arm64", "fd7bbfa9", "X29 X30 SP", "SP", false, true, ""},
		{"arm64", "3f0002eb", "X1 X2", "NZCV", false, false, ""},
		{"arm64", "41000054", "NZCV", "", false, false, "branch"},
		{"arm64", "c0035fd6", "X30", "", false, false, "return"},
	} {
		t.Run(tc.hex, func(t *testing.T) {
			b, err := hex.DecodeString(tc.hex)
			if err != nil {
				t.Fatal(err)
			}
			e := DecodeEffects(tc.arch, b)
			if e == nil || formatRegisters(e.ReadRegisters) != tc.reads || formatRegisters(e.WriteRegisters) != tc.writes || e.Load != tc.load || e.Store != tc.store || e.Flow != tc.flow {
				t.Fatalf("got %+v, want %+v", e, tc)
			}
		})
	}
	if DecodeEffects("amd64", []byte{0x48}) != nil || DecodeEffects("arm64", nil) != nil || DecodeEffects("wasm", []byte{1}) != nil {
		t.Fatal("guessed effects for an unsupported encoding")
	}
}

func TestShiftCount(t *testing.T) {
	for _, tc := range []struct {
		code  string
		carry bool
	}{
		{"48c1e83f", true}, {"48c1e840", false}, {"c1e820", false}, {"c1e821", true},
	} {
		b, _ := hex.DecodeString(tc.code)
		e := DecodeEffects("amd64", b)
		if e == nil || e.Writes.Has(CF) != tc.carry {
			t.Errorf("%s: %+v", tc.code, e)
		}
	}
}

func TestLeave16(t *testing.T) {
	e := DecodeEffects("amd64", []byte{0x66, 0xc9})
	if e == nil || e.ReadMask(RBP) != AllBytes || e.WriteMask(RBP) != lowBytes(16) || e.WriteMask(RSP) != AllBytes {
		t.Fatalf("LEAVE with 16-bit operand size: %+v", e)
	}
}

func TestMaskedSIMD(t *testing.T) {
	// KANDW K2, K1, K0 has two mask inputs, no conditional write.
	e := DecodeEffects("amd64", []byte{0xc5, 0xf4, 0x41, 0xc2})
	if e == nil || e.Partial != "" || formatRegisters(e.ReadRegisters) != "K1 K2" || formatRegisters(e.WriteRegisters) != "K0" {
		t.Fatalf("mask arithmetic: %+v", e)
	}
	for _, tc := range []struct {
		code  string
		merge bool
	}{{"62f17c4958ca", true}, {"62f17cc958ca", false}} {
		b, _ := hex.DecodeString(tc.code)
		e := DecodeEffects("amd64", b)
		if e == nil || e.Partial == "" || !e.Reads.Has(K0+1) || e.Reads.Has(X0+1) != tc.merge {
			t.Fatalf("%s: %+v", tc.code, e)
		}
	}
}

func TestNEON(t *testing.T) {
	for _, tc := range []struct {
		code, reads, writes string
		memory              int
	}{
		{"a50c014e", "X5", "V5", 0},
		{"e71c272e", "", "V7", 0},
		{"01a0df4c", "X0", "V1 V2 X0", 256},
		{"238c206e", "V1 V0", "V3", 0},
		{"40e9604d", "X10", "V0 V1 V2 V3", 128},
		{"20209f4c", "V0 V1 V2 V3 X1", "X1", 512},
		{"c4472c6f", "V4 V30", "V4", 0},
		{"8c011f4e", "V12 V31", "V12", 0},
		{"4048284e", "V0 V2", "V0", 0},
		{"063d084e", "V8", "X6", 0},
		{"2008c03d", "X1", "V0", 128},
	} {
		b, _ := hex.DecodeString(tc.code)
		e := DecodeEffects("arm64", b)
		if e == nil || formatRegisters(e.ReadRegisters) != tc.reads || formatRegisters(e.WriteRegisters) != tc.writes {
			t.Errorf("%s: %+v", tc.code, e)
			continue
		}
		if tc.memory > 0 && e.Operands[1].Bits != tc.memory {
			t.Errorf("%s: %+v", tc.code, e.Operands)
		}
	}
}

func TestDecodedAddresses(t *testing.T) {
	for _, tc := range []struct {
		arch, encoding string
		want           Address
	}{
		{"amd64", "488d44cb08", Address{Base: RBX, Index: RCX, Scale: 8, Disp: 8}},
		{"arm64", "fd7bbfa9", Address{Base: SP, Writeback: true, Disp: -16}},
		{"arm64", "fd7bc1a8", Address{Base: SP, Writeback: true, PostIndex: true, Disp: 16}},
	} {
		b, err := hex.DecodeString(tc.encoding)
		if err != nil {
			t.Fatal(err)
		}
		e := DecodeEffects(tc.arch, b)
		if e == nil || e.Address == nil || *e.Address != tc.want {
			t.Errorf("%s: %+v, want %+v", tc.encoding, e, tc.want)
		} else if e.WritesOperand(tc.want.Base, AllBytes) != tc.want.Writeback {
			t.Errorf("%s: wrong base writeback", tc.encoding)
		}
	}
}

func formatRegisters(each iter.Seq[Register]) string {
	var names []string
	for r := range each {
		names = append(names, r.String())
	}
	return strings.Join(names, " ")
}

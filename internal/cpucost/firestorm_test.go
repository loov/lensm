package cpucost

import (
	"encoding/hex"
	"testing"

	"loov.dev/lensm/internal/disasm"
)

func armInstruction(t *testing.T, op, encoding string) disasm.Inst {
	t.Helper()
	data, err := hex.DecodeString(encoding)
	if err != nil {
		t.Fatal(err)
	}
	e := disasm.DecodeEffects("arm64", data)
	if e == nil {
		t.Fatalf("cannot decode %s", encoding)
	}
	return disasm.Inst{Mnemonic: op, Effects: e}
}

func TestFirestorm(t *testing.T) {
	for _, tt := range []struct {
		op, hex string
		latency int // -1 when unmeasured
		tp      float64
		uops    int
		upper   bool
	}{
		{"ADD", "2000028b", 1, 0.167, 1, false},
		{"ADD", "200c028b", 2, 0.333, 1, false},
		{"ADD", "4986654e", 2, 0.25, 1, false},
		{"MOV", "201ca14e", 0, 0.125, 1, false},
		{"LDR", "e00740f9", 4, 0.333, 1, true},
		{"LDR", "40000058", -1, 0.333, 1, false},
		{"LDR", "e08740f8", 3, 0.368, 2, false},
		{"LDR", "e04f40b8", -1, 0.366, 2, false},
		{"LDUR", "20805ff8", 3, 0.333, 1, false},
		{"LDUR", "20805fb8", -1, 0.333, 1, false},
		{"LDUR", "20805ffc", -1, 0.333, 1, false},
		{"LDURSB", "20809f38", 4, 0.333, 1, false},
		{"LDURSH", "20809f78", 4, 0.333, 1, false},
		{"MOV", "e0030091", -1, 0.125, 1, false},
		{"LDR", "2078e23c", 11, 0.333, 2, true},
		{"STR", "e00700f9", -1, 0.5, 1, false},
		{"ST1", "2060000c", -1, 1, 3, false},
		{"LD3", "0040400c", -1, 1, 5, false},
		{"LD3", "6b4b404c", -1, 1, 6, false},
		{"FADD", "01d4204e", 3, 0.25, 1, false},
		{"FDIV", "2018621e", 10, 1, 1, false},
		{"FDIV", "2018221e", 8, 1, 1, false},
	} {
		ix := armInstruction(t, tt.op, tt.hex)
		p, ok := Measure("", "arm64", ix)
		if !ok || p.Arch != Firestorm || p.HasLatency != (tt.latency >= 0) || p.Latency != max(0, tt.latency) || p.Upper != tt.upper || p.NoTP || p.TP != tt.tp || p.NoUops || p.Uops != tt.uops {
			t.Errorf("%s %s: %+v", tt.op, tt.hex, p)
		}
	}
	ix := armInstruction(t, "LD1", "041cdf4d")
	if p, ok := Measure(Firestorm, "arm64", ix); ok {
		t.Errorf("single lane matched a full load: %+v", p)
	}
}

package cpucost

import "testing"

func TestARM64Benchmarks(t *testing.T) {
	mul := armInstruction(t, "MUL", "207c029b")
	want := map[string]int{
		Firestorm: 3, "AWS Graviton2": 4, "AWS Graviton3": 2, "GCP Ampere Altra": 4,
		"NXP LX2160A (Cortex-A72)": 5, "Raspberry Pi 3 (Cortex-A53)": 4, "Snapdragon 8cx Gen 3 (Cortex-X1)": 2,
	}
	if len(ARM64CPUs()) != len(want) {
		t.Fatal(ARM64CPUs())
	}
	for _, cpu := range ARM64CPUs() {
		p, ok := Measure(cpu, "arm64", mul)
		if !ok || p.Arch != cpu || !p.HasLatency || p.Latency != want[cpu] || p.NoUops != (cpu != Firestorm) {
			t.Errorf("%s MUL: %+v", cpu, p)
		}
	}
	if _, ok := Measure("SKL", "arm64", mul); ok {
		t.Error("unexpected fallback to M1")
	}
}

func TestARM64Forms(t *testing.T) {
	for _, tt := range []struct {
		op, hex, form string
		latency       int
		rate          float64
	}{
		{"ADD", "2000028b", "ADD register", 1, 4},
		{"ADD", "2008028b", "ADD LSL #2", 1, 4},
		{"ADD", "2044028b", "ADD LSL #17", 2, 2},
		{"ADD", "4986654e", "ADD.H", 2, 4},
		{"CMP", "3f0002eb", "CMP register", 1, 2.98},
		{"MUL", "207c029b", "MUL", 2, 2},
		{"LDR", "e00740f9", "LDR offset", 4, 3},
		{"STR", "e00700f9", "STR offset", -1, 1.99},
		{"LD3", "6b4b404c", "LD3.S multiple", -1, 0.5},
		{"FADD", "01d4204e", "FADD.S vector", 2, 3.99},
		{"FMADD", "4100401f", "FMADD.D", 4, 3.99},
	} {
		ix := armInstruction(t, tt.op, tt.hex)
		p, ok := Measure("AWS Graviton3", "arm64", ix)
		if !ok || p.Form != tt.form || p.HasLatency != (tt.latency >= 0) || p.Latency != max(0, tt.latency) || p.NoTP || p.TP != 1/tt.rate || !p.NoUops {
			t.Errorf("%s %s: %+v", tt.op, tt.hex, p)
		}
	}
	// Unsupported crypto and unmeasured vector widths must not borrow costs.
	for op, hex := range map[string]string{"AESE": "fd4b284e", "LD3": "0040400c", "LD1": "041cdf4d", "LDR": "e00740fd"} {
		if p, ok := Measure("Raspberry Pi 3 (Cortex-A53)", "arm64", armInstruction(t, op, hex)); ok {
			t.Errorf("unexpected %s %+v", op, p)
		}
	}
}

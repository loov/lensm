package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"loov.dev/lensm/internal/asmref"
)

func TestParseX86File(t *testing.T) {
	b := NewBuilder()
	if err := ParseX86File(b, "testdata/x86/instructions.xml"); err != nil {
		t.Fatal(err)
	}
	table := b.Table()

	add, ok := table["x86/ADD"]
	if !ok {
		t.Fatal("ADD missing")
	}
	if add.Brief != "Add" {
		t.Errorf("ADD brief = %q", add.Brief)
	}
	// Both operand forms merge as syntax and as perf variants.
	wantSyntax := []string{"ADD (R32, R32)", "ADD (M32, R32)"}
	if strings.Join(add.Syntax, "|") != strings.Join(wantSyntax, "|") {
		t.Errorf("ADD syntax = %#v", add.Syntax)
	}
	if len(add.Variants) != 2 {
		t.Fatalf("ADD should have 2 variants, got %d", len(add.Variants))
	}

	// First form carries all measured microarchitectures (IACA nodes ignored).
	regReg := findVariant(add, "ADD (R32, R32)")
	if regReg == nil {
		t.Fatal("ADD (R32, R32) variant missing")
	}
	if got := archNames(regReg.Perf); strings.Join(got, ",") != "ADL-P,ZEN5" {
		t.Errorf("ADD (R32, R32) arches = %v", got)
	}
	adl := findPerf(regReg.Perf, "ADL-P")
	if adl == nil || adl.Uops != 1 || adl.Ports != "1*p0156" || adl.Latency.Cycles != 1 || adl.TP != 0.25 {
		t.Errorf("ADD (R32, R32) ADL-P perf = %#v", adl)
	}

	// The memory form has higher latency and load ports.
	memReg := findVariant(add, "ADD (M32, R32)")
	adlMem := findPerf(memReg.Perf, "ADL-P")
	if adlMem == nil || adlMem.Latency.Cycles != 6 || adlMem.Uops != 2 {
		t.Errorf("ADD (M32, R32) ADL-P perf = %#v", adlMem)
	}

	crc, ok := table["x86/CRC32"]
	if !ok {
		t.Fatal("CRC32 missing")
	}
	if crc.Brief != "Accumulate CRC32 Value" {
		t.Errorf("CRC32 brief = %q", crc.Brief)
	}
	if p := findPerf(crc.Variants[0].Perf, "ADL-P"); p == nil || p.Latency.Cycles != 3 {
		t.Errorf("CRC32 ADL-P perf = %#v", p)
	}
}

func findVariant(e asmref.Entry, form string) *asmref.Variant {
	for i := range e.Variants {
		if e.Variants[i].Form == form {
			return &e.Variants[i]
		}
	}
	return nil
}

func findPerf(perf []asmref.ArchPerf, arch string) *asmref.ArchPerf {
	for i := range perf {
		if perf[i].Arch == arch {
			return &perf[i]
		}
	}
	return nil
}

func archNames(perf []asmref.ArchPerf) []string {
	var out []string
	for _, p := range perf {
		out = append(out, p.Arch)
	}
	return out
}

func TestSIMDRoles(t *testing.T) {
	const input = `<root>
 <instruction iclass="ADDPS" string="ADDPS (XMM, XMM)">
 <operand idx="1" r="1" w="1"/><operand idx="2" r="1"/>
 </instruction>
 <instruction iclass="VADDPS" string="VADDPS (YMM, YMM, YMM)">
 <operand idx="1" w="1"/><operand idx="2" r="1"/><operand idx="3" r="1"/>
 </instruction>
 <instruction iclass="VADDPS" string="VADDPS (ZMM, K, ZMM, ZMM)" mask="1">
 <operand idx="1" w="1" r="1"/>
 </instruction>
 <instruction iclass="SPECIAL" string="SPECIAL (XMM)">
 <operand idx="1" w="1"/><operand idx="2" suppressed="1" w="1"/>
 </instruction>
 </root>`
	path := filepath.Join(t.TempDir(), "simd.xml")
	if err := os.WriteFile(path, []byte(input), 0600); err != nil {
		t.Fatal(err)
	}
	b := NewBuilder()
	if err := ParseX86File(b, path); err != nil {
		t.Fatal(err)
	}
	if b.simd["ADDPS"] != readWrite || b.simd["VADDPS"] != writeOnly || b.simd["SPECIAL"] != unsupported {
		t.Fatal(b.simd)
	}
}

func TestAddressLatency(t *testing.T) {
	path := filepath.Join(t.TempDir(), "instructions.xml")
	const input = `<instruction asm="MOV" string="MOV (R64, M64)"><architecture name="CPU"><measurement>
 <latency cycles_addr="5" cycles_addr_index="8" cycles_mem="0" cycles_mem_is_upper_bound="1"/>
 </measurement></architecture></instruction>`
	if err := os.WriteFile(path, []byte(input), 0600); err != nil {
		t.Fatal(err)
	}
	b := NewBuilder()
	if err := ParseX86File(b, path); err != nil {
		t.Fatal(err)
	}
	m := b.Table()["x86/MOV"].Variants[0].Perf[0]
	if m.Latency != nil || m.Base.Cycles != 5 || m.Index.Cycles != 8 || !m.Memory.Upper || m.Memory.Cycles != 0 || !m.NoTP || !m.NoUops {
		t.Fatal(m)
	}
}

func TestInputTiming(t *testing.T) {
	path := filepath.Join(t.TempDir(), "inputs.xml")
	const input = `<instruction asm="ADD" string="ADD (R64, R64)">
    <operand idx="1"/><operand idx="2" suppressed="1"/><operand idx="3"/>
    <architecture name="CPU"><measurement>
    <latency start_op="1" cycles="2"/><latency start_op="3" cycles="4"/>
    <latency start_op="3" cycles="1"/><latency start_op="2" cycles="5"/>
    </measurement></architecture></instruction>`
	if err := os.WriteFile(path, []byte(input), 0600); err != nil {
		t.Fatal(err)
	}
	b := NewBuilder()
	if err := ParseX86File(b, path); err != nil {
		t.Fatal(err)
	}
	m := b.Table()["x86/ADD"].Variants[0].Perf[0]
	if len(m.Inputs) != 2 || m.Inputs[0].Cycles != 2 || m.Inputs[1].Cycles != 4 || m.Latency.Cycles != 5 {
		t.Fatal(m)
	}
}

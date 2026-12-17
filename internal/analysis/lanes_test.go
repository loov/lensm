package analysis

import (
	"slices"
	"strings"
	"testing"
)

func TestLaneFlow(t *testing.T) {
	for _, tc := range []struct {
		arch, hex, op, dst string
		want               []Lane
	}{
		{"amd64", "660f3a0cc103", "BLENDPS", "X0", []Lane{{1, 0}, {1, 1}, {0, 2}, {0, 3}}},
		{"amd64", "62f37d4819c101", "VEXTRACTF32X4", "X1", []Lane{{0, 1}}},
		{"amd64", "660f70c11b", "PSHUFD", "X0", []Lane{{0, 3}, {0, 2}, {0, 1}, {0, 0}}},
		{"amd64", "c5fd70c100", "VPSHUFD", "Y0", []Lane{{0, 0}, {0, 0}, {0, 0}, {0, 0}}},
		{"amd64", "0fc6c11b", "SHUFPS", "X0", []Lane{{0, 3}, {0, 2}, {1, 1}, {1, 0}}},
		{"amd64", "660f6ac1", "PUNPCKHDQ", "X0", []Lane{{0, 2}, {1, 2}, {0, 3}, {1, 3}}},
		{"amd64", "f30f10c1", "MOVSS", "X0", []Lane{{0, 0}, {0, 1}, {0, 2}, {0, 3}}},
		{"amd64", "88c4", "MOV", "AH", []Lane{{0, 0}}},
		{"arm64", "357bd64e", "ZIP2", "V21", []Lane{{0, 1}, {1, 1}}},
		{"arm64", "26189d4e", "UZP1", "V6", []Lane{{0, 0}, {0, 2}, {1, 0}, {1, 2}}},
		{"arm64", "5568c34e", "TRN2", "V21", []Lane{{0, 1}, {1, 1}}},
		{"arm64", "614d004c", "ST3", "[X11]", []Lane{{0, 0}, {1, 0}, {2, 0}, {0, 1}, {1, 1}, {2, 1}}},
		{"amd64", "c5fc77", "VZEROALL", "Z0–Z15", []Lane{{}, {}, {}, {}}},
		{"amd64", "62825d018dfa", "VPERMB", "", nil},
		{"amd64", "62f1fe486f00", "VMOVDQU64", "Z0", []Lane{{0, 0}, {0, 1}, {0, 2}, {0, 3}, {0, 4}, {0, 5}, {0, 6}, {0, 7}}},
		{"amd64", "62f1fe496f00", "VMOVDQU64", "", nil},
		{"amd64", "66450f3a22db07", "PINSRD", "X11", []Lane{{0, 0}, {0, 1}, {0, 2}, {1, 0}}},
		{"amd64", "66450f3a16db07", "PEXTRD", "R11L", []Lane{{0, 3}}},
		{"amd64", "66450fc6db07", "SHUFPD", "X11", []Lane{{0, 1}, {1, 1}}},
		{"amd64", "f3450f70db07", "PSHUFHW", "X11", []Lane{{0, 7}, {0, 5}, {0, 4}, {0, 4}}},
		{"amd64", "c4430546db21", "VPERM2I128", "Y11", []Lane{{0, 1}, {1, 0}}},
		{"amd64", "660f3a0fc108", "PALIGNR", "X0", []Lane{{0, 1}, {1, 0}}},
		{"arm64", "2340026e", "EXT", "V3", []Lane{{0, 1}, {1, 0}}},
		{"arm64", "f4071b4e", "DUP", "V20", []Lane{{}, {}, {}, {}, {}, {}, {}, {}}},
		{"arm64", "4108606e", "REV32", "V1", []Lane{{0, 1}, {0, 0}, {0, 3}, {0, 2}, {0, 5}, {0, 4}, {0, 7}, {0, 6}}},
	} {
		ix := decodedRows(t, tc.arch, tc.hex)[0]
		ix.Mnemonic = tc.op
		f := (Instruction{Arch: tc.arch, Inst: &ix}).LaneFlow()
		if tc.want == nil {
			if len(f.Outputs) > 0 {
				t.Errorf("%s unexpected flow %+v", tc.op, f)
			}
			continue
		}
		if len(f.Outputs) != 1 || f.Outputs[0].Name != tc.dst || !slices.Equal(f.Outputs[0].Lanes, tc.want) {
			t.Errorf("%s got %+v, want %s %v", tc.op, f, tc.dst, tc.want)
		}
	}
}

func TestConsecutiveVectors(t *testing.T) {
	for _, tc := range []struct {
		hex, op, addr string
		size          int
		regs          []string
	}{
		{"2060000c", "ST1", "[X1]", 8, []string{"V0", "V1", "V2"}},
		{"7fa4df4c", "LD1", "[X3]", 16, []string{"V31", "V0"}},
		{"3014c0ac", "LDP", "[X1]", 16, []string{"Q16", "Q5"}},
	} {
		ix := decodedRows(t, "arm64", tc.hex)[0]
		ix.Mnemonic = tc.op
		f := (Instruction{Arch: "arm64", Inst: &ix}).LaneFlow()
		mem, regs := f.Inputs, f.Outputs
		if tc.op == "ST1" {
			mem, regs = regs, mem
		}
		if f.RGB || f.BlockBytes != tc.size || len(mem) != 1 || mem[0].Name != tc.addr || len(regs) != len(tc.regs) || len(mem[0].Lanes) != len(regs) {
			t.Fatal(f)
		}
		for i, r := range regs {
			if r.Name != tc.regs[i] || len(r.Lanes) != 1 || r.Lanes[0] != mem[0].Lanes[i] || r.Lanes[0].Stream != i {
				t.Fatal(f)
			}
		}
	}
}

func TestBroadcastLoad(t *testing.T) {
	ix := decodedRows(t, "arm64", "efe5c64d")[0]
	ix.Mnemonic = "LD3R"
	f := (Instruction{Arch: "arm64", Inst: &ix}).LaneFlow()
	if f.RGB || len(f.Inputs) != 1 || len(f.Inputs[0].Lanes) != 3 || len(f.Outputs) != 3 {
		t.Fatal(f)
	}
	for i, reg := range f.Outputs {
		if !slices.Equal(reg.Lanes, []Lane{{i, 0}, {i, 0}}) || reg.Lanes[0] != f.Inputs[0].Lanes[i] {
			t.Fatal(f)
		}
	}
}

func TestDeinterleave(t *testing.T) {
	ix := decodedRows(t, "arm64", "6b4b404c")[0]
	ix.Mnemonic = "LD3"
	f := (Instruction{Arch: "arm64", Inst: &ix}).LaneFlow()
	if len(f.Inputs) != 1 || f.Inputs[0].Name != "[X27]" || len(f.Outputs) != 3 || f.Outputs[2].Name != "V13" || len(f.Inputs[0].Lanes) != 6 {
		t.Fatal(f)
	}
	for i, lane := range f.Inputs[0].Lanes {
		if lane != f.Outputs[i%3].Lanes[i/3] {
			t.Fatal(f)
		}
	}
	ix = decodedRows(t, "arm64", "1f03df0c")[0]
	ix.Mnemonic = "LD4"
	f = (Instruction{Arch: "arm64", Inst: &ix}).LaneFlow()
	if len(f.Inputs) != 1 || f.Inputs[0].Name != "[X24]" || len(f.Outputs) != 4 || f.Outputs[1].Name != "V0" {
		t.Fatal(f)
	}
}

func TestLaneAddresses(t *testing.T) {
	for _, tc := range []struct{ arch, hex, op, input, output string }{
		{"amd64", "660f3a0fc100", "PALIGNR", "X1", "X0"},
		{"amd64", "f3480f7e04c8", "MOVQ", "[RAX + 8 * RCX]", "X0"},
		{"amd64", "f20f1004c8", "MOVSD_XMM", "[RAX + 8 * RCX]", "X0"},
		{"amd64", "488944cbf0", "MOV", "RAX", "[RBX + 8 * RCX - 0x10]"},
		{"amd64", "64488b00", "MOV", "FS:[RAX]", "RAX"},
		{"amd64", "488b0508000000", "MOV", "[RIP + 0x8]", "RAX"},
		{"arm64", "041cdf4d", "LD1", "[X0]", "V4[15]"},
		{"arm64", "e00700f9", "STR", "X0", "[SP + 8]"},
		{"arm64", "e00740f9", "LDR", "[SP + 8]", "X0"},
	} {
		ix := decodedRows(t, tc.arch, tc.hex)[0]
		ix.Mnemonic = tc.op
		flow := (Instruction{Arch: tc.arch, Inst: &ix}).LaneFlow()
		if len(flow.Inputs) != 1 || flow.Inputs[0].Name != tc.input || len(flow.Outputs) != 1 || flow.Outputs[0].Name != tc.output {
			t.Errorf("%s: got %+v, want %s to %s", tc.hex, flow, tc.input, tc.output)
		}
	}
}

func TestLaneCalculations(t *testing.T) {
	for _, tc := range []struct {
		arch, hex, op string
		inputs        []string
		dst, first    string
		n             int
	}{
		{"amd64", "660ffec1", "PADDD", []string{"X0", "X1"}, "X0", "A0+B0", 4},
		{"amd64", "c5f5fec2", "VPADDD", []string{"Y1", "Y2"}, "Y0", "A0+B0", 4},
		{"amd64", "f20f5904c8", "MULSD", []string{"X0", "[RAX + 8 * RCX]"}, "X0", "A0×B0", 1},
		{"amd64", "660f72f007", "PSLLD", []string{"X0"}, "X0", "A0<<7", 3},
		{"amd64", "660f74c1", "PCMPEQB", []string{"X0", "X1"}, "X0", "A0=B0", 4},
		{"arm64", "4986654e", "ADD", []string{"V18", "V5"}, "V9", "A0+B0", 4},
		{"arm64", "471e242e", "EOR", []string{"V18", "V4"}, "V7", "A0^B0", 4},
		{"arm64", "ab59200e", "CNT", []string{"V13"}, "V11", "pop(A0)", 3},
	} {
		ix := decodedRows(t, tc.arch, tc.hex)[0]
		ix.Mnemonic = tc.op
		f := (Instruction{Arch: tc.arch, Inst: &ix}).LaneFlow()
		if len(f.Inputs) != len(tc.inputs) || len(f.Outputs) != 1 || f.Outputs[0].Name != tc.dst || len(f.Results) != tc.n || f.Results[0].Label != tc.first {
			t.Errorf("%s: %+v", tc.op, f)
			continue
		}
		for j, r := range f.Results {
			if len(r.Sources) != len(f.Inputs) {
				t.Fatal(f)
			}
			for s, lane := range r.Sources {
				if f.Inputs[s].Name != tc.inputs[s] || lane != (Lane{s, j}) || lane != f.Inputs[s].Lanes[j] {
					t.Fatal(f)
				}
			}
		}
	}
}

func TestClearVector(t *testing.T) {
	ix := decodedRows(t, "amd64", "0f57c0")[0]
	ix.Mnemonic = "XORPS"
	f := (Instruction{Arch: "amd64", Inst: &ix}).LaneFlow()
	if len(f.Inputs) != 1 || f.Inputs[0].Name != "Constant zero" || len(f.Outputs) != 1 || !slices.Equal(f.Outputs[0].Lanes, make([]Lane, 4)) {
		t.Fatal(f)
	}
}

func TestCombinedLanes(t *testing.T) {
	for _, tc := range []struct {
		arch, hex, op string
		index         int
		label         string
		sources       []Lane
	}{
		{"amd64", "c5f877", "VZEROUPPER", 0, "A0", []Lane{{0, 0}}},
		{"amd64", "c5f877", "VZEROUPPER", 1, "0", []Lane{{1, 0}}},
		{"amd64", "660fd7c1", "PMOVMSKB", 3, "bit 3", []Lane{{0, 3}}},
		{"amd64", "660f2ec1", "UCOMISD", 0, "compare(A0, B0)", []Lane{{0, 0}, {1, 0}}},
		{"amd64", "f2480f2ac1", "CVTSI2SD", 0, "float64(A0)", []Lane{{0, 0}}},
		{"amd64", "66450f38dcdb", "AESENC", 0, "round(A0,B0)", []Lane{{0, 0}, {1, 0}}},
		{"amd64", "66450f3a44db07", "PCLMULQDQ", 0, "clmul(A1, B0)", []Lane{{0, 1}, {1, 0}}},
		{"arm64", "fd4b284e", "AESE", 0, "round(A0,B0)", []Lane{{0, 0}, {1, 0}}},
		{"arm64", "dc69284e", "AESMC", 3, "mix(A3)", []Lane{{0, 3}}},
		{"arm64", "31bf674e", "ADDP", 2, "B0+B1", []Lane{{1, 0}, {1, 1}}},
		{"arm64", "eb3bb06e", "UADDLV", 0, "sum of all 4 lanes", []Lane{{0, 0}, {0, 1}, {0, 2}, {0, 3}}},
		{"arm64", "8ece3d0e", "FMLA", 1, "B1×C1+A1", []Lane{{0, 1}, {1, 1}, {2, 1}}},
		{"amd64", "c4e23198d2", "VFMADD132PS", 0, "A0×C0+B0", []Lane{{0, 0}, {1, 0}, {2, 0}}},
		{"amd64", "c4e231a8d2", "VFMADD213PS", 0, "B0×A0+C0", []Lane{{0, 0}, {1, 0}, {2, 0}}},
		{"amd64", "c4e231b8d2", "VFMADD231PS", 0, "B0×C0+A0", []Lane{{0, 0}, {1, 0}, {2, 0}}},
		{"amd64", "c4e2b1bdd2", "VFNMADD231SD", 0, "A0−B0×C0", []Lane{{0, 0}, {1, 0}, {2, 0}}},
		{"arm64", "22440e6f", "SRI", 1, "join(A1,B1)", []Lane{{0, 1}, {1, 1}}},
	} {
		ix := decodedRows(t, tc.arch, tc.hex)[0]
		ix.Mnemonic = tc.op
		f := (Instruction{Arch: tc.arch, Inst: &ix}).LaneFlow()
		if len(f.Results) <= tc.index || f.Results[tc.index].Label != tc.label || !slices.Equal(f.Results[tc.index].Sources, tc.sources) {
			t.Errorf("%s: %+v", tc.op, f)
		}
	}
}

func TestByteLookup(t *testing.T) {
	for _, tc := range []struct{ arch, hex, op, table, index string }{
		{"amd64", "660f3800c1", "PSHUFB", "X0", "X1"},
		{"amd64", "c4e2310013", "VPSHUFB", "X9", "[RBX]"},
		{"amd64", "62825d008dfa", "VPERMB", "X26", "X20"},
		{"arm64", "6803030e", "TBL", "V27", "V3"},
	} {
		ix := decodedRows(t, tc.arch, tc.hex)[0]
		ix.Mnemonic = tc.op
		f := (Instruction{Arch: tc.arch, Inst: &ix}).LaneFlow()
		if len(f.Inputs) != 2 || f.Inputs[0].Name != tc.table || len(f.Inputs[0].Lanes) != 1 || f.Inputs[1].Name != tc.index || len(f.Results) != 3 || f.Results[2].Label != "A0[B2]" || !slices.Equal(f.Results[2].Sources, []Lane{{0, 0}, {1, 2}}) {
			t.Errorf("%s: %+v", tc.op, f)
		}
	}
}

func TestTwoTableLookup(t *testing.T) {
	for _, tc := range []struct{ hex, op, first, second, index string }{
		{"62423d0875ff", "VPERMI2B", "X8", "X15", "X31"},
		{"62e27d087de2", "VPERMT2B", "X20", "X2", "X0"},
	} {
		ix := decodedRows(t, "amd64", tc.hex)[0]
		ix.Mnemonic = tc.op
		f := (Instruction{Arch: "amd64", Inst: &ix}).LaneFlow()
		if len(f.Inputs) != 3 || f.Inputs[0].Name != tc.first || f.Inputs[1].Name != tc.second || f.Inputs[2].Name != tc.index || f.RGB || len(f.Results) != 3 || f.Results[2].Label != "AB[C2]" {
			t.Errorf("%s: %+v", tc.op, f)
		}
	}
}

func TestLaneExamples(t *testing.T) {
	for _, tc := range []struct {
		arch, hex string
		op        string
		values    []string
	}{
		{"amd64", "660f70c11b", "PSHUFD", []string{"13", "12", "11", "10"}},
		{"amd64", "0fc6c01b", "SHUFPS", []string{"13", "12", "11", "10"}},
		{"amd64", "0fc6c11b", "SHUFPS", []string{"13", "12", "21", "20"}},
		{"amd64", "660ffec1", "PADDD", []string{"10", "15", "20", "25"}},
		{"amd64", "660ffec0", "PADDD", []string{"16", "24", "32", "40"}},
		{"arm64", "2060000c", "ST1", []string{"10…17", "20…27", "30…37"}},
		{"arm64", "6b4b404c", "LD3", []string{"10", "11", "20", "21", "30", "31"}},
		{"arm64", "8ece3d0e", "FMLA", []string{"14", "23"}},
		{"arm64", "31bf674e", "ADDP", []string{"3", "7", "11", "15"}},
		{"arm64", "eb3bb06e", "UADDLV", []string{"10"}},
		{"arm64", "ab59200e", "CNT", []string{"1", "2", "1"}},
		{"arm64", "4986654e", "ADD", []string{"10", "15", "20", "25"}},
		{"arm64", "f4071b4e", "DUP", []string{"10", "10", "10", "10", "10", "10", "10", "10"}},
	} {
		ix := decodedRows(t, tc.arch, tc.hex)[0]
		ix.Mnemonic = tc.op
		f := (Instruction{Arch: tc.arch, Inst: &ix}).LaneFlow()
		var values []string
		for _, g := range f.Outputs {
			for _, lane := range g.Lanes {
				values = append(values, f.Example[lane])
			}
		}
		if !slices.Equal(values, tc.values) {
			t.Errorf("%s: %v, want %v", tc.op, values, tc.values)
		}
	}
}

func TestComparisonOutputs(t *testing.T) {
	for _, tc := range []struct{ hex, op, yes string }{{"62f1754876ca", "VPCMPEQD", "1"}, {"660f76ca", "PCMPEQD", "all 1s"}} {
		ix := decodedRows(t, "amd64", tc.hex)[0]
		ix.Mnemonic = tc.op
		f := (Instruction{Arch: "amd64", Inst: &ix}).LaneFlow()
		if len(f.Results) != 4 || f.Example[f.Outputs[0].Lanes[0]] != tc.yes || f.Example[f.Outputs[0].Lanes[1]] != "0" {
			t.Fatalf("%s: %+v", tc.op, f)
		}
		if tc.yes == "1" && !strings.Contains(f.Caption, "16 mask bits") {
			t.Fatal(f.Caption)
		}
	}
}

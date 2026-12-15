package analysis

import (
	"encoding/hex"
	"reflect"
	"slices"
	"testing"

	"loov.dev/lensm/internal/disasm"
)

const (
	all = disasm.AllBytes
	xmm = 0xffff
	ymm = 0xffffffff
)

func TestDependencies(t *testing.T) {
	var insts []disasm.Inst
	for _, b := range []string{
		"\x31\xc0",     // XOR EAX,EAX
		"\x48\x8b\x08", // MOV RCX,[RAX]
		"\x48\x01\xc1", // ADD RCX,RAX
		"\x48\xff\xc0", // INC RAX preserves carry
		"\x72\x04",     // JB
		"\x48\x01\xc1",
		"\x31\xc0",
		"\x48\x8b\x08", // target of JB
		"\x00",         // unknown
		"\x48\x01\xc1",
		"\xe8\x00\x00\x00\x00",
		"\x48\x01\xc1",
	} {
		insts = append(insts, disasm.Inst{Effects: disasm.DecodeEffects("amd64", []byte(b))})
	}
	insts[4].RefOffset = 3
	want := [][]Dependency{nil, {{0, disasm.RAX, all}}, {{1, disasm.RCX, all}, {0, disasm.RAX, all}}, {{0, disasm.RAX, all}}, {{2, disasm.CF, all}}, nil, nil, nil, nil, nil, nil, nil}
	if got := Dependencies(insts); !reflect.DeepEqual(got, want) {
		t.Fatalf("inputs %v, want %v", got, want)
	}
}

func TestDataSymbolAndWideShift(t *testing.T) {
	rows := decodedRows(t, "amd64", "488b3500000000", "48c1ee20", "0f92c0", "4889f1")
	rows[0].Call = "pkg.data"
	inputs := Dependencies(rows)
	for i, want := range []Dependency{{0, disasm.RSI, all}, {1, disasm.CF, all}, {1, disasm.RSI, all}} {
		if !slices.Contains(inputs[i+1], want) {
			t.Fatalf("missing %v in %v", want, inputs)
		}
	}
}

func decodedRows(t *testing.T, arch string, instructions ...string) []disasm.Inst {
	t.Helper()
	var rows []disasm.Inst
	for _, str := range instructions {
		b, err := hex.DecodeString(str)
		if err != nil {
			t.Fatal(err)
		}
		e := disasm.DecodeEffects(arch, b)
		if e == nil {
			t.Fatalf("missing effects for %s", str)
		}
		rows = append(rows, disasm.Inst{Text: str, Effects: e})
	}
	return rows
}

func TestRegisterOverlap(t *testing.T) {
	for _, tc := range []struct {
		name string
		ops  []string
		want []int
	}{
		{"read AL after AH", []string{"4889d8", "88cc", "0fb6d0"}, []int{0}},
		{"read AH after AL", []string{"4889d8", "88c8", "0fb6d4"}, []int{0}},
		{"read whole after AH and AL", []string{"4889d8", "88cc", "88c8", "4889c1"}, []int{0, 1, 2}},
		{"read low word", []string{"4889d8", "88cc", "88c8", "0fb7c8"}, []int{1, 2}},
		{"write AL after call", []string{"4889d8", "e800000000", "b001", "4889c1"}, []int{2}},
		{"write AL only", []string{"4889d8", "b001"}, nil},
		{"zero extend EAX", []string{"4889d8", "89c8", "4889c2"}, []int{1}},
		{"read address and byte", []string{"4889d8", "b001", "8800"}, []int{0, 1}},
		{"merge legacy XMM", []string{"c5fc1000", "0f1002", "c5fc1101"}, []int{0, 1}},
		{"zero above VEX XMM", []string{"c5fc1000", "c5f81002", "c5fc1101"}, []int{1}},
		{"extract preserved lane", []string{"0f1000", "f30f10c1", "660f3a16c201"}, []int{0}},
		{"extract untouched byte", []string{"0f1000", "660f3a20c107", "660f3a14c202"}, []int{0}},
		{"extract inserted byte", []string{"0f1000", "660f3a20c107", "660f3a14c207"}, []int{1}},
		{"extract wrapped byte", []string{"0f1000", "660f3a20c107", "660f3a14c217"}, []int{1}},
		{"read scalar after merge", []string{"0f1000", "f30f10c1", "f30f1100"}, []int{1}},
		{"read packed after merge", []string{"0f1000", "f30f10c1", "0f1100"}, []int{0, 1}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rows := decodedRows(t, "amd64", tc.ops...)
			var got []int
			for _, in := range Dependencies(rows)[len(rows)-1] {
				got = append(got, in.From)
			}
			slices.Sort(got)
			if !slices.Equal(got, tc.want) {
				t.Fatalf("inputs %v, want %v", got, tc.want)
			}
		})
	}
}

func TestSIMDInputs(t *testing.T) {
	for _, tc := range []struct {
		name string
		ops  []string
		want [][]Dependency
	}{
		{"byte comparison", []string{"f30f6f06", "f30f6f0f", "660f74c8", "660fd7c1"}, [][]Dependency{nil, nil, {{1, disasm.X0 + 1, xmm}, {0, disasm.X0, xmm}}, {{2, disasm.X0 + 1, xmm}}}},
		{"packed add", []string{"0f1000", "0f58c1", "0f1101"}, [][]Dependency{nil, {{0, disasm.X0, xmm}}, {{1, disasm.X0, xmm}}}},
		{"AVX2", []string{"c5fd6f00", "c5fdfec1", "c5fe7f01"}, [][]Dependency{nil, {{0, disasm.X0, ymm}}, {{1, disasm.X0, ymm}}}},
		{"AVX512", []string{"62f1fe486f00", "62f17c4858c1", "62f1fe487f01"}, [][]Dependency{nil, {{0, disasm.X0, all}}, {{1, disasm.X0, all}}}},
		{"mask producer", []string{"62f1fe486f00", "c5f892c8", "62f17c4958ca"}, [][]Dependency{nil, nil, {{1, disasm.K0 + 1, all}, {0, disasm.X0, all}}}},
		{"unrelated integer", []string{"4889d8", "0f58c1", "0fb6c8"}, [][]Dependency{nil, nil, {{0, disasm.RAX, 1}}}},
		{"zero idiom", []string{"0f1000", "660fefc0", "660fd7c0"}, [][]Dependency{nil, nil, {{1, disasm.X0, xmm}}}},
		{"zero upper", []string{"c5fc1000", "c5f877", "0f1101", "c5fc1101"}, [][]Dependency{nil, nil, {{0, disasm.X0, xmm}}, {{0, disasm.X0, xmm}, {1, disasm.X0, ymm &^ xmm}}}},
		{"unknown shift count", []string{"4889d8", "48d3ea", "0fb6c8", "0f92c0"}, [][]Dependency{nil, nil, {{0, disasm.RAX, 1}}, nil}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := Dependencies(decodedRows(t, "amd64", tc.ops...)); !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("inputs %v, want %v", got, tc.want)
			}
		})
	}
}

func TestNEONDependencies(t *testing.T) {
	// Load four replicated words, compare V1 with V0, store V0..V3.
	rows := decodedRows(t, "arm64", "40e9604d", "238c206e", "20209f4c")
	want := [][]Dependency{nil, {{0, disasm.V0 + 1, xmm}, {0, disasm.V0, xmm}}, {{0, disasm.V0, xmm}, {0, disasm.V0 + 1, xmm}, {0, disasm.V0 + 2, xmm}, {1, disasm.V0 + 3, xmm}}}
	if got := Dependencies(rows); !reflect.DeepEqual(got, want) {
		t.Fatalf("inputs %v, want %v", got, want)
	}
	// Load Q0, replace D[1], then read D[0] and D[1].
	rows = decodedRows(t, "arm64", "2000c03d", "201c184e", "023c084e", "033c184e")
	want = [][]Dependency{nil, nil, {{0, disasm.V0, 0xff}}, {{1, disasm.V0, 0xff00}}}
	if got := Dependencies(rows); !reflect.DeepEqual(got, want) {
		t.Fatalf("lanes %v, want %v", got, want)
	}
}

func TestCommonChains(t *testing.T) {
	rows := decodedRows(t, "amd64", "660fd7c1", "f30fb8c8", "0fbae101", "0f92c2", "0fbcd9", "0fb11f")
	links := Dependencies(rows)
	for i, want := range map[int]string{1: "RAX", 2: "RCX", 3: "CF", 4: "RCX", 5: "RBX"} {
		if !slices.ContainsFunc(links[i], func(d Dependency) bool { return d.Register.String() == want }) {
			t.Fatalf("missing %s at %d: %v", want, i, links)
		}
	}
	if e := rows[5].Effects; !e.Load || !e.Store || !e.Writes.Has(disasm.RAX) || !e.Reads.Has(disasm.RAX) {
		t.Fatal(e)
	}
	rows = decodedRows(t, "arm64", "20fc5fc8", "20fc02c8", "42000035")
	links = Dependencies(rows)
	if !rows[0].Effects.Load || !rows[1].Effects.Store || rows[1].Effects.Operands[2].Bits != 64 || len(links[1]) != 1 || links[1][0].Register != disasm.X0 || len(links[2]) != 1 || links[2][0].Register != disasm.X0+2 {
		t.Fatal(rows[1].Effects, links)
	}
}

func TestStackDependencies(t *testing.T) {
	for _, tc := range []struct {
		arch, store, load, middle string
		link                      bool
	}{
		{"amd64", "4889442408", "488b4c2408", "4889542410", true},
		{"amd64", "4889442408", "488b4c2408", "8954240c", false},
		{"amd64", "4889442408", "488b4c2408", "488913", false},
		{"amd64", "4889442408", "488b4c2408", "4883c408", false},
		{"amd64", "4889442408", "67488b4c2408", "90", false},
		{"amd64", "4889442408", "8b4c2408", "90", false},
		{"amd64", "4889442408", "488b4c2408", "e800000000", false},
		{"arm64", "e00700f9", "e10740f9", "1f2003d5", true},
		{"arm64", "e00700f9", "e10740f9", "fd7bbfa9", false},
	} {
		rows := decodedRows(t, tc.arch, tc.store, tc.middle, tc.load)
		dep := Dependency{0, disasm.NoRegister, 255}
		if got := Dependencies(rows)[2]; slices.Contains(got, dep) != tc.link {
			t.Errorf("%+v: %v", tc, got)
		}
		rows[0].RefOffset = 2
		if slices.Contains(Dependencies(rows)[2], dep) {
			t.Fatal("crossed join")
		}
	}
}

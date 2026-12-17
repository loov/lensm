package pprof

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"

	"github.com/google/pprof/profile"

	"loov.dev/lensm/internal/disasm"
	"loov.dev/lensm/internal/goobj"
)

// TestLoadPlacesSamples profiles a program that spins in one function
// and checks that the samples land in its code in the binary. The
// program also compares bytes, in Go assembly that the profile names
// without a package, and the binary with one.
func TestLoadPlacesSamples(t *testing.T) {
	if testing.Short() {
		t.Skip("builds and runs a program")
	}
	dir := t.TempDir()
	src := filepath.Join(dir, "main.go")
	err := os.WriteFile(src, []byte(`package main

import (
	"bytes"
	"os"
	"runtime/pprof"
	"time"
)

var sink int

//go:noinline
func spin(until time.Time) {
	for time.Now().Before(until) {
		for i := range 100000 {
			sink += i * i
		}
	}
}

//go:noinline
func compare(until time.Time) {
	a, b := bytes.Repeat([]byte("x"), 1<<16), bytes.Repeat([]byte("x"), 1<<16)
	for time.Now().Before(until) {
		sink += bytes.Compare(a, b)
	}
}

func main() {
	f, _ := os.Create(os.Args[1])
	pprof.StartCPUProfile(f)
	spin(time.Now().Add(300 * time.Millisecond))
	compare(time.Now().Add(100 * time.Millisecond))
	pprof.StopCPUProfile()
	f.Close()
}
`), 0o644)
	if err != nil {
		t.Fatal(err)
	}
	bin := filepath.Join(dir, "spin.exe")
	if out, err := exec.Command("go", "build", "-o", bin, src).CombinedOutput(); err != nil {
		t.Fatalf("go build: %v\n%s", err, out)
	}
	prof := filepath.Join(dir, "cpu.pprof")
	if out, err := exec.Command(bin, prof).CombinedOutput(); err != nil {
		t.Fatalf("run: %v\n%s", err, out)
	}

	file, err := goobj.Load(bin)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	lookup := Lookup{}
	for _, fn := range file.Funcs() {
		addr, size := fn.(disasm.Ranged).Range()
		lookup[fn.Name()] = append(lookup[fn.Name()], Range{addr, size})
	}
	nameAt := func(pc uint64) string {
		if fn := disasm.FindPC(file, pc); fn != nil {
			return fn.Name()
		}
		return ""
	}
	p, err := Load(prof, "", lookup, nameAt)
	if err != nil {
		t.Fatal(err)
	}
	addr, size := lookup["main.spin"][0].Addr, lookup["main.spin"][0].Size
	var in, all int64
	for _, s := range p.Flat {
		pc, v := s.PC, s.Value
		all += v
		if addr <= pc && pc < addr+size {
			in += v
		}
	}
	if all == 0 || in*2 < all {
		t.Errorf("%d of %d %s in main.spin [%#x, %#x)", in, all, p.Type, addr, addr+size)
	}
	// main.main's call to main.spin carries nearly all the samples, and
	// the call's address lies inside the call instruction.
	if f := p.Funcs["main.spin"]; f.Cum < f.Flat || f.Flat*2 < all || p.Funcs["main.main"].Cum < f.Cum {
		t.Errorf("main.spin %+v, main.main %+v, of %d", f, p.Funcs["main.main"], all)
	}
	if e := p.Edges[Edge{"main.main", "main.spin"}]; e*2 < all {
		t.Errorf("edge main.main → main.spin = %d of %d", e, all)
	}
	if p.Type != "cpu nanoseconds" || !slices.Equal(p.Types, []string{"samples count", "cpu nanoseconds"}) {
		t.Errorf("Type %q of %q", p.Type, p.Types)
	}
	// The sample count is the other value, one per sample, each 10ms of
	// cpu time at the default rate.
	counts, err := Load(prof, "samples count", lookup, nameAt)
	if err != nil {
		t.Fatal(err)
	}
	if counts.Type != "samples count" || counts.Total*10_000_000 != p.Total {
		t.Errorf("%d samples, %d ns", counts.Total, p.Total)
	}
	if p.Funcs["internal/bytealg.cmpbody"].Flat == 0 || p.Funcs["cmpbody"] != (FuncSamples{}) {
		t.Errorf("cmpbody %+v, internal/bytealg.cmpbody %+v", p.Funcs["cmpbody"], p.Funcs["internal/bytealg.cmpbody"])
	}
	// The comparison profile has no binary to qualify cmpbody with.
	base, err := Load(prof, p.Type, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	diff, err := p.Minus(base)
	if err != nil {
		t.Fatal(err)
	}
	for name, samples := range diff.Funcs {
		if samples != (FuncSamples{}) {
			t.Errorf("comparing profile to itself changed %s by %+v", name, samples)
		}
	}
	for edge, v := range diff.Edges {
		if v != 0 {
			t.Errorf("comparing profile to itself changed %+v by %d", edge, v)
		}
	}

	mainCode, err := disasm.FindFunc(file, "main.main").Load(disasm.Options{})
	if err != nil {
		t.Fatal(err)
	}
	var atCall int64
	for i, ix := range mainCode.Insts {
		if ix.Call != "main.spin" {
			continue
		}
		end := ix.PC + 1
		for _, next := range mainCode.Insts[i+1:] {
			if next.Text != "" {
				end = next.PC
				break
			}
		}
		for _, s := range InRange(p.Calls, ix.PC, end) {
			atCall += s.Value
		}
	}
	if atCall*2 < all {
		t.Errorf("samples through the call to main.spin = %d of %d", atCall, all)
	}

	// With the shift right, every sample is at the start of an
	// instruction.
	code, err := disasm.FindFunc(file, "main.spin").Load(disasm.Options{})
	if err != nil {
		t.Fatal(err)
	}
	starts := map[uint64]bool{}
	for _, ix := range code.Insts {
		starts[ix.PC] = true
	}
	for _, s := range p.Flat {
		pc := s.PC
		if addr <= pc && pc < addr+size && !starts[pc] {
			t.Errorf("sample at %#x is inside an instruction", pc)
		}
	}
}

func TestShiftDuplicateName(t *testing.T) {
	lookup := Lookup{"f": {{0x100, 16}, {0x200, 16}}}
	loc := func(pc uint64) *profile.Location {
		return &profile.Location{Address: pc, Line: []profile.Line{{Function: &profile.Function{Name: "f"}}}}
	}
	for _, tc := range []struct {
		a, b  uint64
		shift int64
		ok    bool
	}{
		{0x205, 0x208, 0, true},
		{0x1205, 0x1108, 0x1000, true},
		{0x105, 0x180, 0, false},
	} {
		if got, ok := profileShift([]*profile.Location{loc(tc.a), loc(tc.b)}, lookup, nil); got != tc.shift || ok != tc.ok {
			t.Errorf("%#x, %#x: shift = %#x, %t, want %#x, %t", tc.a, tc.b, got, ok, tc.shift, tc.ok)
		}
	}
}

func TestShiftRequiresUniqueRelocation(t *testing.T) {
	loc := &profile.Location{Address: 0x1183, Line: []profile.Line{{Function: &profile.Function{Name: "f"}}}}
	for _, tc := range []struct {
		bodies []Range
		shift  int64
		ok     bool
	}{
		{[]Range{{0x1000, 16}}, 0, false},
		{[]Range{{0x180, 16}}, 0x1000, true},
		{[]Range{{0x2180, 16}}, -0x1000, true},
		{[]Range{{0x180, 16}, {0x2180, 16}}, 0, false},
		{[]Range{{0x180, 16}, {0x1180, 16}, {0x2180, 16}}, 0, true},
	} {
		if shift, ok := profileShift([]*profile.Location{loc}, Lookup{"f": tc.bodies}, nil); ok != tc.ok || shift != tc.shift {
			t.Errorf("%v: shift %#x, ok %v", tc.bodies, shift, ok)
		}
	}
}

func TestLoadUnnamedLeafAndDefaultMetric(t *testing.T) {
	fn := &profile.Function{ID: 1, Name: "main.caller"}
	caller := &profile.Location{ID: 1, Address: 0x100, Line: []profile.Line{{Function: fn}}}
	leaf := &profile.Location{ID: 2, Address: 0x200}
	p := &profile.Profile{
		Function: []*profile.Function{fn}, Location: []*profile.Location{caller, leaf},
		SampleType:        []*profile.ValueType{{Type: "alloc_space", Unit: "bytes"}, {Type: "inuse_space", Unit: "bytes"}},
		DefaultSampleType: "alloc_space",
		Sample:            []*profile.Sample{{Location: []*profile.Location{leaf, caller}, Value: []int64{1000, 10}}},
	}
	f, err := os.Create(t.TempDir() + "/allocs")
	if err != nil {
		t.Fatal(err)
	}
	if err := p.Write(f); err != nil {
		t.Fatal(err)
	}
	f.Close()
	lookup := Lookup{fn.Name: {{0x100, 16}}, "main.leaf": {{0x200, 16}}}
	q, err := Load(f.Name(), "", lookup, func(pc uint64) string {
		if pc == 0x200 {
			return "main.leaf"
		}
		return ""
	})
	if err != nil {
		t.Fatal(err)
	}
	if q.Type != "alloc_space bytes" || q.Total != 1000 || q.Funcs["main.caller"] != (FuncSamples{Cum: 1000}) || q.Funcs["main.leaf"].Flat != 1000 {
		t.Fatalf("default %s %+v", q.Type, q.Funcs)
	}
	q, err = Load(f.Name(), "inuse_space bytes", lookup, nil)
	if err != nil {
		t.Fatal(err)
	}
	if q.Total != 10 || q.Funcs["[unknown]"].Flat != 10 || q.Funcs["main.caller"].Flat != 0 {
		t.Fatalf("explicit %s %+v", q.Type, q.Funcs)
	}
}

func TestReturnAddressAtNextFunction(t *testing.T) {
	for _, caller := range []string{"caller", "pkg.caller"} {
		t.Run(caller, func(t *testing.T) { testReturnAddress(t, caller) })
	}
}

func testReturnAddress(t *testing.T, caller string) {
	f := &profile.Function{ID: 1, Name: "leaf"}
	g := &profile.Function{ID: 2, Name: caller}
	a := &profile.Location{ID: 1, Address: 16, Line: []profile.Line{{Function: f}}}
	b := &profile.Location{ID: 2, Address: 32, Line: []profile.Line{{Function: g}}}
	p := profile.Profile{
		SampleType: []*profile.ValueType{{Type: "cpu", Unit: "nanoseconds"}},
		Function:   []*profile.Function{f, g},
		Location:   []*profile.Location{a, b},
		Sample: []*profile.Sample{
			{Location: []*profile.Location{a, b}, Value: []int64{100}},
			{Location: []*profile.Location{b}, Value: []int64{1}},
		},
	}
	if caller == "pkg.caller" {
		p.Sample = p.Sample[:1]
	}
	path := t.TempDir() + "/pc.pprof"
	file, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := p.Write(file); err != nil {
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
	lookup := Lookup{"leaf": {{16, 8}}, "pkg.caller": {{24, 8}}, "unrelated": {{32, 8}}}
	at := func(pc uint64) string {
		for name, r := range lookup {
			if pc >= r[0].Addr && pc < r[0].Addr+r[0].Size {
				return name
			}
		}
		return ""
	}
	q, err := Load(path, "", lookup, at)
	if err != nil {
		t.Fatal(err)
	}
	if (caller == "caller" && q.Flat[1].PC != 32) || q.Calls[0].PC != 31 {
		t.Fatalf("flat %v, calls %v", q.Flat, q.Calls)
	}
	if q.Stacks[0].Funcs[1] != at(q.Calls[0].PC) {
		t.Fatalf("caller=%s, recorded address in %s", q.Stacks[0].Funcs[1], at(q.Calls[0].PC))
	}
}

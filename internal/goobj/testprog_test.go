package goobj

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/loov/disasm/objfile"

	"loov.dev/lensm/internal/analysis"
	"loov.dev/lensm/internal/disasm"
)

// TestLoadCrossCompiledTestprog cross-compiles testdata/testprog for each
// supported architecture and checks the result disassembles.
func TestLoadCrossCompiledTestprog(t *testing.T) {
	if testing.Short() {
		t.Skip("builds test binaries")
	}
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	// ELF, PE and Mach-O.
	for _, target := range []struct{ os, arch string }{
		{"linux", "amd64"},
		{"linux", "arm64"},
		{"windows", "amd64"},
		{"darwin", "arm64"},
	} {
		arch := target.arch
		t.Run(target.os+"/"+arch, func(t *testing.T) {
			bin := filepath.Join(t.TempDir(), "testprog_"+arch+".exe")
			cmd := exec.Command("go", "build", "-o", bin, "./testdata/testprog")
			cmd.Dir = root
			cmd.Env = append(os.Environ(), "GOOS="+target.os, "GOARCH="+arch, "CGO_ENABLED=0")
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("go build: %v\n%s", err, out)
			}

			file, err := Load(bin)
			if err != nil {
				t.Fatal(err)
			}
			defer file.Close()

			// Indexing another file can decode the same instruction at
			// the same time as Load. Exercise both paths under -race.
			if arch == "arm64" && target.os == "linux" {
				other, err := Load(bin)
				if err != nil {
					t.Fatal(err)
				}
				defer other.Close()
				done := make(chan struct{})
				go func() {
					defer close(done)
					other.Index()
				}()
				defer func() { <-done }()
			}

			checkRefs(t, file)
			checkMarks(t, file)
			checkIndex(t, file)
			checkQualified(t, file)
			if target.os == "linux" {
				checkVectorDependencies(t, file, arch)
			}

			for _, fn := range file.Funcs() {
				if !strings.Contains(fn.Name(), "main.sumInts") {
					continue
				}
				code, err := fn.Load(disasm.Options{Context: 1})
				if err != nil {
					t.Fatal(err)
				}
				if code.Arch != arch {
					t.Errorf("Arch = %q, want %q", code.Arch, arch)
				}
				if len(code.Insts) == 0 {
					t.Error("main.sumInts disassembled to 0 instructions")
				} else if in := code.Insts[0]; in.NativeText == "" || in.Mnemonic == "" {
					t.Errorf("main.sumInts has no native syntax or mnemonic: %+v", in)
				} else if in.Line == 0 || !strings.HasSuffix(in.File, "main.go") {
					t.Errorf("main.sumInts has no source location: %+v", in)
				}
				return
			}
			t.Fatal("main.sumInts not found in binary")
		})
	}
}

// Exercise the real Go assembler, symbol resolution and decoder together.
// These routines use vector operations even with the default GOAMD64.
func checkVectorDependencies(t *testing.T, file *File, arch string) {
	t.Helper()
	vector := regexp.MustCompile("(?i)%[xyz]mm[0-9]+")
	first := disasm.X0
	if arch == "arm64" {
		vector = regexp.MustCompile("(?i)\\bv[0-9]+\\.")
		first = disasm.V0
	}
	rows, edges := 0, 0
	for _, fn := range file.Funcs() {
		if !strings.HasPrefix(fn.Name(), "internal/bytealg.") && !strings.HasPrefix(fn.Name(), "internal/chacha8rand.") {
			continue
		}
		code, err := fn.Load(disasm.Options{})
		if err != nil {
			t.Fatal(err)
		}
		for i, inputs := range analysis.Dependencies(code.Insts) {
			ix := code.Insts[i]
			if !vector.MatchString(ix.NativeText) {
				continue
			}
			rows++
			if ix.Effects == nil {
				t.Errorf("%s: no effects for %s", fn.Name(), ix.NativeText)
			}
			for _, in := range inputs {
				if in.Register >= first && in.Register < first+32 {
					edges++
				}
			}
		}
	}
	if edges == 0 {
		t.Errorf("no vector dependencies across %d vector instructions", rows)
	}
	t.Logf("%d vector instructions, %d vector dependencies", rows, edges)
}

// checkMarks checks that bounds checks and heap allocations are found.
func checkMarks(t *testing.T, file *File) {
	t.Helper()
	marks := func(name string) (calls, branches disasm.Mark) {
		fn := disasm.FindFunc(file, name)
		if fn == nil {
			t.Fatalf("%s not found", name)
		}
		code, err := fn.Load(disasm.Options{})
		if err != nil {
			t.Fatal(err)
		}
		for _, ix := range code.Insts {
			if ix.Call != "" {
				calls |= ix.Marks
			} else {
				branches |= ix.Marks
			}
		}
		return calls, branches
	}
	// dot indexes b with the indices of a.
	if calls, branches := marks("main.dot"); calls&branches&disasm.MarkBoundsCheck == 0 {
		t.Errorf("main.dot: bounds check calls %v, branches %v", calls&disasm.MarkBoundsCheck, branches&disasm.MarkBoundsCheck)
	}
	// newBox stores the address of its argument in a global.
	if calls, _ := marks("main.newBox"); calls&disasm.MarkAlloc == 0 {
		t.Error("main.newBox: no allocation marked")
	}
}

// checkRefs checks that a tail call links to its target and that no
// address computation is drawn as a jump.
func checkRefs(t *testing.T, file *File) {
	t.Helper()
	tailCall := false
	for _, fn := range file.Funcs() {
		code, err := fn.Load(disasm.Options{})
		if err != nil {
			continue
		}
		for _, in := range code.Insts {
			if fn.Name() == "runtime.morestack_noctxt.abi0" && in.Call == "runtime.morestack.abi0" {
				tailCall = true
			}
			if in.RefPC != 0 && (in.Mnemonic == "ADRP" || in.Mnemonic == "ADR") {
				t.Fatalf("%s: %s is drawn as a jump", fn.Name(), in.Text)
			}
		}
	}
	if !tailCall {
		t.Error("runtime.morestack_noctxt.abi0 has no link to runtime.morestack.abi0")
	}
}

// checkIndex checks that the scan finds the callers and counts the
// marks the code view shows.
func checkIndex(t *testing.T, file *File) {
	t.Helper()
	index := file.Index()
	if index == nil {
		t.Fatal("Index = nil")
	}
	dot := disasm.FindFunc(file, "main.dot")
	addr, size := dot.(disasm.Ranged).Range()
	if got := disasm.FindPC(file, addr+size-1); got != dot {
		t.Errorf("FindPC(end of main.dot) = %v", got)
	}
	if got := index.Callers[disasm.Ref(dot)]; !slices.Contains(got, disasm.Ref(disasm.FindFunc(file, "main.main"))) {
		t.Errorf("callers of main.dot = %v, want main.main", got)
	}
	for i, fn := range file.Funcs() {
		if !strings.HasPrefix(fn.Name(), "main.") {
			continue
		}
		code, err := fn.Load(disasm.Options{})
		if err != nil {
			t.Fatal(err)
		}
		var want [len(disasm.Marks)]int
		for _, ix := range code.Insts {
			for k, m := range disasm.Marks {
				if ix.CountedMarks()&m != 0 {
					want[k]++
				}
			}
		}
		if index.Stats[i].Marks != want {
			t.Errorf("%s: marks %v, want %v", fn.Name(), index.Stats[i].Marks, want)
		}
		if index.Stats[i].Size == 0 {
			t.Errorf("%s: size 0", fn.Name())
		}
	}
}

// checkQualified checks that Go assembly local to its file, which the
// symbol table names without a package, gets one from its source.
func checkQualified(t *testing.T, file *File) {
	t.Helper()
	if disasm.FindFunc(file, "gogo") != nil {
		t.Error("gogo has no package")
	}
	if disasm.FindFunc(file, "runtime.gogo") == nil {
		t.Error("runtime.gogo is missing")
	}
}

func TestCallerBodies(t *testing.T) {
	a, b := disasm.FuncRef{Name: "f", Entry: 10}, disasm.FuncRef{Name: "f", Entry: 20}
	c := disasm.FuncRef{Name: "g", Entry: 30}
	ix := disasm.Index{Callers: map[disasm.FuncRef][]disasm.FuncRef{}}
	ix.AddCaller(a, []disasm.FuncRef{a, b, c})
	ix.AddCaller(b, []disasm.FuncRef{c})
	if len(ix.Callers[a]) != 0 || !slices.Equal(ix.Callers[b], []disasm.FuncRef{a}) || !slices.Equal(ix.Callers[c], []disasm.FuncRef{a, b}) {
		t.Fatal(ix.Callers)
	}
}

func TestARMReferences(t *testing.T) {
	for _, op := range []string{"LDR", "LDRSW", "ADR", "ADRP", "PRFM"} {
		if jumpReference("arm64", op) {
			t.Errorf("%s is data", op)
		}
	}
	if !jumpReference("arm64", "B") {
		t.Fatal("missing branch")
	}
}

func TestCASStackAliases(t *testing.T) {
	for _, r := range []string{"R5", "R7"} {
		const cas = "CASALD R5, (R6), R7"
		rows := []objfile.Inst{{Op: "MOV", Text: "MOVD RSP, " + r}, {Op: "CASAL", Text: cas}, {Op: "LDR", Text: "MOVD (" + r + "), R0"}}
		got := stackAccesses("arm64", rows)
		if (got[2].Regs > 0) != (r == "R7") || rows[1].Text != cas {
			t.Errorf("%s: %v, %v", r, got, rows)
		}
	}
}

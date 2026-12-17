package comparison

import (
	"strings"
	"testing"

	"loov.dev/lensm/internal/analysis"
	"loov.dev/lensm/internal/disasm"
)

type navigationTestFile struct{ funcs []disasm.Func }

func (file navigationTestFile) Close() error         { return nil }
func (file navigationTestFile) Funcs() []disasm.Func { return file.funcs }

type sameNameFunc uint64

func (fn sameNameFunc) Name() string            { return "f" }
func (fn sameNameFunc) Range() (uint64, uint64) { return uint64(fn), 4 }
func (fn sameNameFunc) Load(disasm.Options) (*disasm.Code, error) {
	return &disasm.Code{Name: fn.Name(), Insts: []disasm.Inst{{PC: uint64(fn), Text: "RET"}}}, nil
}

func TestCompareStats(t *testing.T) {
	a := &disasm.Code{Insts: []disasm.Inst{{Text: "JAE", Marks: disasm.MarkBoundsCheck}, {}, {Text: "CALL", Call: "runtime.panicIndex", Marks: disasm.MarkBoundsCheck}}}
	b := &disasm.Code{Insts: []disasm.Inst{{Text: "MOV", Marks: disasm.MarkReload}}}
	summary := compareStats(sameNameFunc(16), analysis.New(a).Stats(), sameNameFunc(32), analysis.New(b).Stats())
	for _, want := range []string{"Instructions 2 → 1", "Size 4 → 4 B", "Bounds checks 1 → 0", "Reloads 0 → 1"} {
		if !strings.Contains(summary, want) {
			t.Errorf("missing %q in %q", want, summary)
		}
	}
}

func TestCompareNamesakes(t *testing.T) {
	c := View{File: disasm.Share(navigationTestFile{[]disasm.Func{sameNameFunc(16), sameNameFunc(32)}})}
	fn := sameNameFunc(32)
	code, _ := fn.Load(disasm.Options{})
	c.update(fn, analysis.New(code), disasm.Options{})
	if got := c.other.Insts[0].PC; got != 32 {
		t.Errorf("compared with entry %d", got)
	}
}

func TestMovedNamesakes(t *testing.T) {
	c := View{File: disasm.Share(navigationTestFile{[]disasm.Func{sameNameFunc(16), sameNameFunc(32)}})}
	fn := sameNameFunc(64)
	code, _ := fn.Load(disasm.Options{})
	data := analysis.New(code)
	c.update(fn, data, disasm.Options{})
	if c.other != nil || len(c.rows) != 0 || c.selected != -1 || len(c.bodies) != 2 {
		t.Fatal(c.summary)
	}
	c.selected = 1
	c.compare(fn, data, disasm.Options{})
	if c.other.Insts[0].PC != 32 {
		t.Fatal(c.other)
	}
	c = View{File: disasm.Share(navigationTestFile{[]disasm.Func{sameNameFunc(16)}})}
	c.update(fn, data, disasm.Options{})
	if c.other.Insts[0].PC != 16 {
		t.Fatal(c.other)
	}
}

func TestLateComparison(t *testing.T) {
	var work func() func()
	file := disasm.Share(navigationTestFile{[]disasm.Func{sameNameFunc(16), sameNameFunc(32)}})
	defer file.Close()
	c := View{File: file, Run: func(w func() func()) { work = w }}
	fn := sameNameFunc(16)
	code, _ := fn.Load(disasm.Options{})
	data := analysis.New(code)
	c.update(fn, data, disasm.Options{})
	if work == nil || c.other != nil {
		t.Fatal("compared during layout")
	}
	first := work
	c.selected = 1
	c.compare(fn, data, disasm.Options{})
	work()()
	first()()
	if c.other.Insts[0].PC != 32 {
		t.Fatal("old comparison replaced selection")
	}
}

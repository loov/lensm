package analysis

import (
	"testing"

	"loov.dev/lensm/internal/disasm"
	"loov.dev/lensm/internal/pprof"
)

func TestSamples(t *testing.T) {
	f := New(&disasm.Code{Insts: []disasm.Inst{
		{Text: "call", PC: 10, Size: 4, File: "f", Line: 2}, {},
		{Text: "call", PC: 20, File: "f", Line: 2}, {Text: "ret", PC: 24, Size: 1},
	}})
	p := &pprof.Profile{Flat: []pprof.Sample{{PC: 10, Value: 3}}, Calls: []pprof.Sample{{PC: 13, Value: 5}, {PC: 15, Value: 1}, {PC: 23, Value: 7}, {PC: 25, Value: 9}}}
	s := f.Samples(p)
	if s.Below[0] != 5 || s.Below[2] != 7 || s.Below[3] != 0 || s.MaxLine != 15 || s.Line("f", 2) != 15 {
		t.Fatal(s)
	}
	if n := testing.AllocsPerRun(10, func() { f.Samples(p) }); n != 0 {
		t.Fatal("cached lookup allocated", n)
	}
	if f.Samples(nil).Any() || f.Samples(&pprof.Profile{}).Any() {
		t.Fatal("stale samples")
	}
}

func TestRecursiveLine(t *testing.T) {
	f := New(&disasm.Code{Insts: []disasm.Inst{{Text: "load", PC: 10, Size: 4, File: "f", Line: 10}, {Text: "call", PC: 20, Size: 4, File: "f", Line: 10}}})
	p := &pprof.Profile{Total: 200, Flat: []pprof.Sample{{ID: 1, PC: 13, Value: 100}, {ID: 2, PC: 14, Value: 100}}, Calls: []pprof.Sample{{ID: 1, PC: 23, Value: 100}}}
	s := f.Samples(p)
	if s.Flat[0] != 100 || s.Below[1] != 100 || s.Line("f", 10) != p.Total/2 {
		t.Fatal(s)
	}
}

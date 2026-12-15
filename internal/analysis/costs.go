package analysis

import (
	"loov.dev/lensm/internal/asmref"
	"loov.dev/lensm/internal/cpucost"
)

type Measurement struct {
	cpucost.Perf
	Known bool
}

// Costs returns read-only measurements in listing order. An unknown
// measurement is distinct from a measured zero.
func (f *Function) Costs(cpu string) []Measurement {
	if f.costs != nil && f.cpu == cpu {
		return f.costs
	}
	f.cpu = cpu
	f.hints = nil
	f.loopStats = nil
	f.costs = make([]Measurement, len(f.code.Insts))
	if !f.code.Statements && (asmref.IsX86(f.code.Arch) || f.code.Arch == "arm64") {
		for i, ix := range f.code.Insts {
			if ix.NativeText != "" || ix.Effects != nil {
				m, ok := cpucost.Measure(cpu, f.code.Arch, ix)
				f.costs[i] = Measurement{m, ok}
			}
		}
	}
	return f.costs
}

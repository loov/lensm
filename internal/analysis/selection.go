package analysis

import "loov.dev/lensm/internal/disasm"

type Selection struct {
	Instructions, Bytes, Sized, Measured, Uops int
	CPU                                        string
	Path                                       *CriticalPath
}

// Selection summarizes an inclusive row range, ignoring visual spacers.
// Compute dependencies only for multi-row selections with known semantics.
func (f *Function) Selection(cpu string, first, last int) Selection {
	var s Selection
	costs := f.Costs(cpu)
	for i := max(first, 0); i <= min(last, len(f.code.Insts)-1); i++ {
		ix := f.code.Insts[i]
		if ix.Text == "" {
			continue
		}
		s.Instructions++
		if ix.Size > 0 {
			s.Bytes += ix.Size
			s.Sized++
		}
		if p := costs[i]; p.Known && !p.NoUops {
			s.CPU = p.Arch
			s.Uops += p.Uops
			s.Measured++
		}
	}
	if first < last && disasm.SupportsEffects(f.code.Arch) {
		path := estimate(f.code.Insts, f.Dependencies(), costs, first, last)
		s.Path = &path
	}
	return s
}

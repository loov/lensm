package analysis

import "loov.dev/lensm/internal/disasm"

type Selection struct {
	Instructions   int
	Bytes, Sized   int
	Measured, Uops int
	CPU            string
	Path           *CriticalPath
}

// Selection summarizes an inclusive row range, ignoring visual spacers.
// Compute dependencies only for multi-row selections with known semantics.
func (f *Function) Selection(cpu string, first, last int) Selection {
	var s Selection
	costs := f.Costs(cpu)
	start, end := -1, -1
	for i := max(first, 0); i <= min(last, len(f.code.Insts)-1); i++ {
		ix := f.code.Insts[i]
		if ix.Text == "" {
			continue
		}
		if start < 0 {
			start = i
		}
		end = i
		s.Instructions++
		if ix.Size > 0 {
			s.Bytes += ix.Size
			s.Sized++
		}
		if p := costs[i]; p.Known {
			s.CPU = p.Arch
			if p.NoUops {
				continue
			}
			s.Uops += p.Uops
			s.Measured++
		}
	}
	if s.Instructions > 1 && disasm.SupportsEffects(f.code.Arch) {
		path := estimate(f.code.Insts, f.dependencies(), costs, start, end)
		s.Path = &path
	}
	return s
}

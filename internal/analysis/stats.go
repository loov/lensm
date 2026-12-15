package analysis

import "loov.dev/lensm/internal/disasm"

type Stats struct {
	Instructions int
	Jumps        int
	Marks        [len(disasm.Marks)]int
}

func (f *Function) Stats() Stats {
	if f.stats != nil {
		return *f.stats
	}
	var s Stats
	for _, inst := range f.code.Insts {
		if inst.Text == "" {
			continue
		}
		s.Instructions++
		if inst.RefOffset != 0 {
			s.Jumps++
		}
		marks := inst.CountedMarks()
		for i, m := range disasm.Marks {
			if marks&m != 0 {
				s.Marks[i]++
			}
		}
	}

	f.stats = &s
	return s
}

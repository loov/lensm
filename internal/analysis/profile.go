package analysis

import "loov.dev/lensm/internal/pprof"

// Samples holds the flat and cumulative call samples on instruction
// rows and the combined weights on source lines. Treat it as read-only.
type Samples struct {
	Flat, Below                []int64
	MaxFlat, MaxBelow, MaxLine int64
	lines                      map[position]int64
}

type position struct {
	file string
	line int
}

func (s *Samples) Line(file string, line int) int64 { return s.lines[position{file, line}] }
func (s *Samples) Any() bool                        { return s.MaxFlat > 0 || s.MaxBelow > 0 }

// Samples attributes a return PC inside a call to that instruction.
// Prefer the encoded length. Only fall back to the next PC (or the
// existing final-instruction estimate) when no length is available.
func (f *Function) Samples(p *pprof.Profile) *Samples {
	if f.profile == p {
		return &f.samples
	}
	f.profile = p
	f.samples = Samples{}
	if p == nil {
		return &f.samples
	}
	insts := f.code.Insts
	s := &f.samples
	s.Flat = make([]int64, len(insts))
	s.Below = make([]int64, len(insts))
	s.lines = make(map[position]int64)
	type visit struct {
		pos position
		id  int
	}
	seen := map[visit]bool{}
	sum := func(samples []pprof.Sample, pos position, lo, hi uint64) int64 {
		var total int64
		for _, sample := range pprof.InRange(samples, lo, hi) {
			total += sample.Value
			key := visit{pos, sample.ID}
			if sample.ID != 0 && seen[key] {
				continue
			}
			seen[key] = true
			s.lines[pos] += sample.Value
		}
		return total
	}
	var next uint64
	for i := len(insts) - 1; i >= 0; i-- {
		ix := insts[i]
		if ix.Text == "" {
			continue
		}
		end := next
		if ix.Size > 0 {
			end = ix.PC + uint64(ix.Size)
		} else if end <= ix.PC {
			end = ix.PC + 16
		}
		next = ix.PC
		pos := position{ix.File, ix.Line}
		s.Flat[i] = sum(p.Flat, pos, ix.PC, end)
		s.Below[i] = sum(p.Calls, pos, ix.PC, end)
		s.MaxFlat = max(s.MaxFlat, s.Flat[i])
		s.MaxBelow = max(s.MaxBelow, s.Below[i])
		s.MaxLine = max(s.MaxLine, s.lines[pos])
	}
	return s
}

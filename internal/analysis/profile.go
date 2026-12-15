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
		s.Flat[i] = p.Flat[ix.PC]
		s.Below[i] = pprof.Sum(p.Calls, ix.PC, end)
		s.MaxFlat = max(s.MaxFlat, s.Flat[i])
		s.MaxBelow = max(s.MaxBelow, s.Below[i])
		if v := s.Flat[i] + s.Below[i]; v > 0 {
			pos := position{ix.File, ix.Line}
			s.lines[pos] += v
			s.MaxLine = max(s.MaxLine, s.lines[pos])
		}
	}
	return s
}

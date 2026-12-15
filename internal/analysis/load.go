package analysis

import (
	"cmp"
	"slices"

	"loov.dev/lensm/internal/disasm"
	"loov.dev/lensm/internal/pprof"
)

// LoadProfile resolves samples against this build and returns flat
// totals in file order, including functions without samples.
func LoadProfile(funcs []disasm.Func, path, sample string) (*pprof.Profile, []int64, error) {
	type span struct {
		addr, size uint64
		i          int
	}
	byName := pprof.Lookup{}
	var spans []span
	for i, fn := range funcs {
		r, ok := fn.(disasm.Ranged)
		if !ok {
			continue
		}
		addr, size := r.Range()
		if size == 0 {
			continue
		}
		s := span{addr, size, i}
		byName[fn.Name()] = append(byName[fn.Name()], pprof.Range{Addr: addr, Size: size})
		spans = append(spans, s)
	}
	slices.SortFunc(spans, func(a, b span) int { return cmp.Compare(a.addr, b.addr) })
	// spanAt is the index into spans of the function holding pc, or -1.
	spanAt := func(pc uint64) int {
		k, _ := slices.BinarySearchFunc(spans, pc, func(s span, pc uint64) int { return cmp.Compare(s.addr, pc+1) })
		if k > 0 && pc-spans[k-1].addr < spans[k-1].size {
			return k - 1
		}
		return -1
	}
	prof, err := pprof.Load(path, sample, byName, func(pc uint64) string {
		if k := spanAt(pc); k >= 0 {
			return funcs[spans[k].i].Name()
		}
		return ""
	})
	if err != nil {
		return nil, nil, err
	}
	// Sum the samples per function for the function list.
	flat := make([]int64, len(funcs))
	for _, s := range prof.Flat {
		pc, v := s.PC, s.Value
		if k := spanAt(pc); k >= 0 {
			flat[spans[k].i] += v
		}
	}
	return prof, flat, nil
}

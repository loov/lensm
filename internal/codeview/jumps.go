package codeview

import (
	"cmp"
	"iter"
	"slices"

	"loov.dev/lensm/internal/disasm"
)

// Jump columns belong to the viewport. The same disassembly can be
// shown simultaneously in windows with different heights.
type jumpLayout struct {
	code     *disasm.Code
	far      int
	rows     []jumpRow
	columns  int
	arrivals map[int][]int // far jump sources in listing order, by target
}

type jumpRow struct {
	outgoing, incoming int
	far                bool
}

// visible yields the outgoing jumps that can cross the viewport and
// one incoming stub per direction. The last backward jump spans the
// entire loop. Keep all its sources for highlighting.
func (l *jumpLayout) visible(first, last int) iter.Seq2[int, []int] {
	return func(yield func(int, []int) bool) {
		for i := max(0, first-l.far); i < min(len(l.rows), last+l.far); i++ {
			if l.rows[i].outgoing != 0 && !yield(i, nil) {
				return
			}
		}
		for target := first; target < last; target++ {
			if l.rows[target].incoming == 0 {
				continue
			}
			sources := l.arrivals[target]
			mid, _ := slices.BinarySearch(sources, target)
			if mid > 0 && !yield(sources[mid-1], sources[:mid]) {
				return
			}
			if mid < len(sources) && !yield(sources[len(sources)-1], sources[mid:]) {
				return
			}
		}
	}
}

// A shared arrow takes the strongest highlight of any contributing jump.
func jumpHighlight(from, to int, sources []int, focus int, ranges []disasm.LineRange) (active, related bool) {
	if focus == from || focus == to {
		return true, false
	}
	if len(sources) > 0 {
		if _, ok := slices.BinarySearch(sources, focus); ok {
			return true, false
		}
		for _, r := range ranges {
			if i, _ := slices.BinarySearch(sources, r.From); i < len(sources) && sources[i] < r.To {
				return false, true
			}
		}
	}
	return false, disasm.LineRangesContain(ranges, from, to)
}

// update gives each jump a column, so jumps whose spans overlap get
// separate lines. Near jumps to one target share a column and join into
// one arrow. A jump over more than far rows gets a stub at each end
// instead, as its line could not show both ends, and the far jumps to
// one target share the stub there. It does nothing when the code is
// already laid out for far.
func (l *jumpLayout) update(code *disasm.Code, far int) {
	if l.code == code && l.far == far {
		return
	}
	*l = jumpLayout{code: code, far: far, rows: make([]jumpRow, len(code.Insts))}
	// A span covers rows in thirds: a jump leaves its row two thirds
	// down and arrives one third down.
	type span struct {
		min, max int
		insts    []*jumpRow
		in       bool // the incoming stub of far jumps
	}
	var spans, stubs []*span
	near := map[int]*span{}
	in := map[int]*span{}
	grow := func(spans map[int]*span, target, lo, hi int, ix *jumpRow, isIn bool) *span {
		s, ok := spans[target]
		if !ok {
			s = &span{min: lo, max: hi, in: isIn}
			spans[target] = s
		}
		s.min, s.max = min(s.min, lo), max(s.max, hi)
		if !isIn || len(s.insts) == 0 {
			s.insts = append(s.insts, ix)
		}
		return s
	}
	for i := range code.Insts {
		ix := &code.Insts[i]
		row := &l.rows[i]
		if ix.RefOffset == 0 {
			continue
		}
		target := i + ix.RefOffset
		if target < 0 || target >= len(code.Insts) {
			// The target was trimmed with the function's padding.

			continue
		}
		from, to := 3*i+2, 3*target+1
		if -far <= ix.RefOffset && ix.RefOffset <= far {
			grow(near, target, min(from, to), max(from, to), row, false)
			continue
		}
		row.far = true
		if l.arrivals == nil {
			l.arrivals = make(map[int][]int)
		}
		l.arrivals[target] = append(l.arrivals[target], i)
		if ix.RefOffset > 0 {
			stubs = append(stubs, &span{min: from, max: from + 2, insts: []*jumpRow{row}})
			grow(in, target, to-2, to, &l.rows[target], true)
		} else {
			stubs = append(stubs, &span{min: from - 2, max: from, insts: []*jumpRow{row}})
			grow(in, target, to, to+2, &l.rows[target], true)
		}
	}
	for _, s := range near {
		spans = append(spans, s)
	}
	for _, s := range in {
		stubs = append(stubs, s)
	}
	byStart := func(a, b *span) int {
		return cmp.Or(cmp.Compare(a.min, b.min), cmp.Compare(b.max, a.max))
	}
	slices.SortFunc(spans, byStart)
	slices.SortFunc(stubs, byStart)

	// Taking spans by their start and the first free column gives the
	// fewest columns. Any order of the columns works after that, so the
	// ones with the shortest spans go next to the code.
	type column struct {
		end, longest int
		spans        []*span
		remaining    []*span
		lastStub     *span
	}
	var columns []*column
	for _, s := range spans {
		k := slices.IndexFunc(columns, func(c *column) bool { return c.end < s.min })
		if k < 0 {
			k = len(columns)
			columns = append(columns, &column{})
		}
		c := columns[k]
		c.end = s.max
		c.longest = max(c.longest, s.max-s.min)
		c.spans = append(c.spans, s)
	}
	slices.SortStableFunc(columns, func(a, b *column) int { return cmp.Compare(a.longest, b.longest) })

	// Both lists are sorted by start. Only the last stub and the first
	// remaining near span can conflict with the next stub.
	for _, c := range columns {
		c.remaining = c.spans
	}

	// Stubs go in the innermost column free at their rows, so their
	// line out of the code stays short. One that fits nowhere gets a
	// new column next to the code.
	for _, s := range stubs {
		k := slices.IndexFunc(columns, func(c *column) bool {
			if c.lastStub != nil && c.lastStub.max >= s.min {
				return false
			}
			for len(c.remaining) > 0 && c.remaining[0].max < s.min {
				c.remaining = c.remaining[1:]
			}
			return len(c.remaining) == 0 || c.remaining[0].min > s.max
		})
		if k < 0 {
			k = 0
			columns = slices.Insert(columns, 0, &column{})
		}
		columns[k].lastStub = s
		columns[k].spans = append(columns[k].spans, s)
	}

	for k, c := range columns {
		for _, s := range c.spans {
			for _, ix := range s.insts {
				if s.in {
					ix.incoming = k + 1
				} else {
					ix.outgoing = k + 1
				}
			}
		}
	}
	// Without jumps the code keeps the gap of one column.
	l.columns = max(len(columns), 1)
}

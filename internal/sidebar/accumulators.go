package sidebar

import (
	"fmt"
	"strconv"
	"strings"

	"gioui.org/layout"

	"loov.dev/lensm/internal/analysis"
)

// Match the example variables by source line. The compiler can issue
// the four additions in any order and use different registers per CPU.
func (ui LoopStyle) accumulator(name string) *carriedRow {
	var found *carriedRow
	for i := range ui.values {
		row := &ui.values[i]
		v := row.trace.Value
		if v.Role != analysis.LoopAccumulator {
			continue
		}
		ix := ui.code.Insts[row.trace.Header+v.Writer]
		for _, src := range ui.code.Source {
			if src.File != ix.File {
				continue
			}
			for _, block := range src.Blocks {
				j := ix.Line - block.From
				if j >= 0 && j < len(block.Lines) && strings.HasPrefix(strings.TrimSpace(block.Lines[j]), name+" +=") {
					if found != nil {
						return nil
					}
					found = row
				}
			}
		}
	}
	return found
}

// LayoutAccumulators illustrates the first loop with the inputs 1 to 8.
func (ui LoopStyle) LayoutAccumulators(gtx layout.Context, names []string) layout.Dimensions {
	ui.Trace = nil
	ui.update()
	if len(ui.rows) == 0 || len(names) == 0 || gtx.Constraints.Max.Y < gtx.Dp(180) || gtx.Constraints.Max.X < len(names)*gtx.Dp(100) {
		return layout.Dimensions{}
	}
	ui.prepare()
	var sums []layout.FlexChild
	for i, name := range names {
		row := ui.accumulator(name)
		if row == nil {
			return layout.Dimensions{}
		}
		flow := "0"
		total := 0
		for x := i + 1; x <= 8; x += len(names) {
			total += x
			flow += " → " + strconv.Itoa(total)
		}
		sums = append(sums, layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			return ui.valueRow(gtx, row, name, flow)
		}))
	}
	caption := "Hover over a sum to trace the next pass."
	t := ui.stats.Throughput
	if c := t.Cycles(); c > 0 {
		caption += fmt.Sprintf("   %s · ~%.3gc/pass · ~%.3gc/element", t.CPU, c, c/float64(len(names)))
		if t.Incomplete {
			caption += " (partial)"
		}
	}
	return layout.Inset{Top: 6, Bottom: 6}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
			layout.Rigid(ui.Theme.Label(caption, 0.9).Layout),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions { return layout.Flex{}.Layout(gtx, sums...) }))
	})
}

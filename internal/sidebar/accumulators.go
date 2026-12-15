package sidebar

import (
	"fmt"

	"gioui.org/layout"
)

type Accumulator struct {
	Value int // index in the first loop's carried values
	Name  string
	Flow  string
}

// LayoutAccumulators illustrates the first loop with the inputs 1 to 8.
func (ui LoopStyle) LayoutAccumulators(gtx layout.Context, examples []Accumulator) layout.Dimensions {
	ui.Trace = nil
	ui.update()
	if len(ui.rows) == 0 || len(examples) == 0 || gtx.Constraints.Max.Y < gtx.Dp(180) || gtx.Constraints.Max.X < len(examples)*gtx.Dp(100) {
		return layout.Dimensions{}
	}
	ui.prepare()
	var sums []layout.FlexChild
	for _, example := range examples {
		if example.Value < 0 || example.Value >= len(ui.values) {
			return layout.Dimensions{}
		}
		row := &ui.values[example.Value]
		sums = append(sums, layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			return ui.valueRow(gtx, row, example.Name, example.Flow)
		}))
	}
	caption := "Hover over a sum to trace the next pass."
	t := ui.stats.Throughput
	if c := t.Cycles(); c > 0 {
		caption += fmt.Sprintf("   %s · ~%.3gc/pass · ~%.3gc/element", t.CPU, c, c/float64(len(examples)))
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

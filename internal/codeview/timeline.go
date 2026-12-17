package codeview

import (
	"fmt"
	"image"
	"image/color"
	"strconv"

	"gioui.org/font"
	"gioui.org/io/semantic"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"

	"loov.dev/lensm/internal/disasm"
	"loov.dev/lensm/internal/gui"
)

// Number rows within the selection, including when it was dragged upwards.
func (ui Style) timingLabels(i int) (string, string, string) {
	first, _, _ := ui.stats.selection.Range()
	native := ui.stats.selection.View == ViewNativeAsm
	text := func(row int) string {
		ix := ui.Insts[row]
		if native && ix.NativeText != "" {
			return formatNativeAsm(ix.NativeText)
		}
		return ix.Text
	}
	t := ui.stats.path.Timeline[i]
	span := fmt.Sprintf("%d–%d", t.Start, t.Ready)
	var needs string
	if t.From >= 0 {
		needs = fmt.Sprintf("Needs %s from row %d", DependencyName(ui.Code, t.Dependency, native), t.From-first+1)
	}
	for _, in := range ui.Analysis().Dependencies()[first+i] {
		if in.From < first || in == t.Dependency {
			continue
		}
		if needs != "" {
			needs += "\n"
		}
		needs += fmt.Sprintf("Uses %s from row %d", DependencyName(ui.Code, in, native), in.From-first+1)
	}
	return strconv.Itoa(i+1) + "  " + text(first+i), span, needs
}

func (ui Style) layoutTiming(gtx layout.Context, i int, inspected *disasm.Inst) layout.Dimensions {
	p := ui.stats.path
	t := p.Timeline[i]
	total := p.Cycles
	unit := "est. cycles"
	if p.Timed != p.Count {
		total = len(p.Rows)
		unit = "steps"
	}
	th := ui.Theme
	name, span, needs := ui.timingLabels(i)
	first, _, _ := ui.stats.selection.Range()
	current := &ui.Insts[first+i] == inspected
	if current {
		name = "> " + name
	} else {
		name = "  " + name
	}
	inst := th.Label(name, 0.87)
	inst.Font.Typeface = gui.Monospace
	inst.MaxLines = 2
	bar := th.Colors.Dependencies[1]
	if t.Critical {
		bar = th.Colors.Accent
		inst.Font.Weight = font.SemiBold
		span = "Chain · " + span
	}
	timing := th.Label(span, 0.82)

	return layout.Inset{Left: 16, Right: 12, Bottom: 9}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		if current {
			semantic.DescriptionOp("Inspected instruction").Add(gtx.Ops)
		}
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				if i != 0 {
					return layout.Dimensions{}
				}
				return layout.Inset{Bottom: 6}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return timingPair(gtx, th.Label("0 · start", 0.79).Layout, th.Label(fmt.Sprintf("%d %s", total, unit), 0.79).Layout)
				})
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return timingPair(gtx, inst.Layout, timing.Layout)
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				if needs == "" {
					return layout.Dimensions{}
				}
				return th.Label(needs, 0.82).Layout(gtx)
			}),
			layout.Rigid(layout.Spacer{Height: 3}.Layout),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				w, h := gtx.Constraints.Max.X, max(1, gtx.Dp(6))
				fill := func(r image.Rectangle, c color.NRGBA) {
					if !r.Empty() {
						paint.FillShape(gtx.Ops, c, clip.Rect(r).Op())
					}
				}
				fill(image.Rect(0, 0, w, h), th.Colors.Fill)
				x := func(at int) int { return int(int64(w) * int64(at) / int64(max(total, 1))) }
				left, right := x(t.Start), x(t.Ready)
				step := max(1, gtx.Dp(2))
				for j := 0; j < left; j += step * 3 {
					fill(image.Rect(j, h/3, min(j+step, left), h-h/3), th.Colors.MutedText)
				}
				// A zero-latency result still needs a visible marker.
				if left == right {
					left = max(0, min(left, w-step))
					right = min(w, left+step)
				}
				fill(image.Rect(left, 0, right, h), bar)
				return layout.Dimensions{Size: image.Pt(w, h)}
			}))
	})
}

// Give both labels the full width before deciding whether they fit side by side.
// Reuse the shaped text when stacking the pair in a narrow inspector.
func timingPair(gtx layout.Context, left, right layout.Widget) layout.Dimensions {
	gtx.Constraints.Min = image.Point{}
	a := left(gtx)
	m := op.Record(gtx.Ops)
	b := right(gtx)
	call := m.Stop()
	x := gtx.Constraints.Max.X - b.Size.X
	y := 0
	if a.Size.X+gtx.Dp(5) > x {
		y = a.Size.Y
	}
	defer op.Offset(image.Pt(x, y)).Push(gtx.Ops).Pop()
	call.Add(gtx.Ops)
	return layout.Dimensions{Size: image.Pt(gtx.Constraints.Max.X, max(a.Size.Y, y+b.Size.Y))}
}

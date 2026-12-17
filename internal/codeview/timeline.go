package codeview

import (
	"fmt"
	"image"
	"image/color"
	"strconv"

	"gioui.org/font"
	"gioui.org/layout"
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
		input := "stack"
		if t.Input != disasm.NoRegister {
			input = WrittenRegister(ui.Arch, text(t.From), native, t.Input, t.Mask)
		}
		needs = fmt.Sprintf("Needs %s from row %d", input, t.From-first+1)
	}
	for _, in := range ui.Analysis().Dependencies()[first+i] {
		if in.From < first || in.From == t.From && in.Register == t.Input {
			continue
		}
		input := "stack"
		if in.Register != disasm.NoRegister {
			input = WrittenRegister(ui.Arch, text(in.From), native, in.Register, in.Mask)
		}
		if needs != "" {
			needs += "\n"
		}
		needs += fmt.Sprintf("Uses %s from row %d", input, in.From-first+1)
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
	inst := th.Label(name, 0.87)
	inst.Font.Typeface = gui.Monospace
	inst.MaxLines = 2
	first, _, _ := ui.stats.selection.Range()
	if &ui.Insts[first+i] == inspected {
		inst.Color = th.Colors.Accent
	}
	bar := th.Colors.Dependencies[1]
	if t.Critical {
		bar = th.Colors.Accent
		inst.Font.Weight = font.SemiBold
	}
	timing := th.Label(span, 0.82)
	timing.MaxLines = 1
	return layout.Inset{Left: 16, Right: 12, Bottom: 9}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				if i != 0 {
					return layout.Dimensions{}
				}
				return layout.Inset{Bottom: 6}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return layout.Flex{}.Layout(gtx, layout.Rigid(th.Muted("0 · selection start", 0.79).Layout), layout.Flexed(1, layout.Spacer{}.Layout), layout.Rigid(th.Muted(fmt.Sprintf("%d %s", total, unit), 0.79).Layout))
				})
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Alignment: layout.Baseline}.Layout(gtx,
					layout.Flexed(1, inst.Layout),
					layout.Rigid(layout.Spacer{Width: 5}.Layout),
					layout.Rigid(timing.Layout))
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

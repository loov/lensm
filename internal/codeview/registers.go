package codeview

import (
	"fmt"
	"image"
	"image/color"
	"strings"

	"gioui.org/font"
	"gioui.org/layout"
	"gioui.org/op/clip"
	"gioui.org/op/paint"

	"loov.dev/lensm/internal/disasm"
	"loov.dev/lensm/internal/gui"
)

func registerBytes(arch string, reg disasm.Register) int {
	switch {
	case arch == "arm64" && reg >= disasm.V0:
		return 16
	case arch != "arm64" && reg >= disasm.X0 && reg < disasm.V0:
		return 64
	case arch == "386" && reg >= disasm.EAX && reg <= disasm.EDI:
		return 4
	default:
		return 8
	}
}

func bitRanges(mask disasm.ByteMask, n int) string {
	var parts []string
	for i := 0; i < n; {
		if mask&(1<<i) == 0 {
			i++
			continue
		}
		start := i
		for i < n && mask&(1<<i) != 0 {
			i++
		}
		parts = append(parts, fmt.Sprintf("%d–%d", start*8, i*8-1))
	}
	return strings.Join(parts, ", ")
}

func layoutRegister(gtx layout.Context, th *gui.Theme, arch string, e *disasm.Effects, reg disasm.Register) layout.Dimensions {
	n := registerBytes(arch, reg)
	name := reg.String()
	if n == 64 {
		name = "ZMM" + name[1:]
	}
	title := th.Label(name, 0.95)
	title.Font.Typeface = gui.Monospace
	title.Font.Weight = font.SemiBold
	return layout.Flex{}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			w := min(gtx.Sp(th.TextSize*4.5), gtx.Constraints.Max.X/3)
			gtx.Constraints.Min.X, gtx.Constraints.Max.X = w, w
			return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
				layout.Rigid(title.Layout),
				layout.Rigid(th.Muted(fmt.Sprintf("%d bits", 8*n), 0.8).Layout))
		}),
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			var actions []layout.FlexChild
			add := func(action string, mask disasm.ByteMask, col color.NRGBA) {
				if mask == 0 {
					return
				}
				if len(actions) > 0 {
					actions = append(actions, layout.Rigid(layout.Spacer{Height: 5}.Layout))
				}
				actions = append(actions,
					layout.Rigid(th.Label(action+" bits "+bitRanges(mask, n), 0.86).Layout),
					layout.Rigid(layout.Spacer{Height: 3}.Layout),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return byteBar(gtx, n, mask, col, th.Colors.Divider)
					}))
			}
			add("Reads", e.ReadMask(reg), th.Colors.Dependencies[0])
			add("Writes", e.WriteMask(reg), th.Colors.Dependencies[1])
			return layout.Flex{Axis: layout.Vertical}.Layout(gtx, actions...)
		}))
}

func byteBar(gtx layout.Context, n int, mask disasm.ByteMask, active, inactive color.NRGBA) layout.Dimensions {
	width, h := gtx.Constraints.Max.X, gtx.Dp(9)
	gap := 0
	if width >= 2*n {
		gap = 1
	}
	for i := range n {
		col := inactive
		if mask&(1<<i) != 0 {
			col = active
		}
		x := (n - i - 1) * width / n
		end := (n - i) * width / n
		paint.FillShape(gtx.Ops, col, clip.Rect(image.Rect(x, 0, end-gap, h)).Op())
	}
	return layout.Dimensions{Size: image.Pt(width, h)}
}

package codeview

import (
	"fmt"
	"image"
	"image/color"
	"strings"

	"gioui.org/layout"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/widget"

	"loov.dev/lensm/internal/disasm"
	"loov.dev/lensm/internal/gui"
)

const registerLabel = "Register bytes"

type registerDiagram struct {
	next  widget.Clickable
	index int
	regs  []disasm.Register
}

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

func (d *registerDiagram) layout(gtx layout.Context, th *gui.Theme, arch string, e *disasm.Effects) layout.Dimensions {
	if d.next.Clicked(gtx) {
		d.index = (d.index + 1) % len(d.regs)
	}
	reg := d.regs[d.index]
	n := registerBytes(arch, reg)
	header := func(gtx layout.Context) layout.Dimensions {
		label := reg.String()
		if n == 64 {
			label = "ZMM" + label[1:]
		}
		title := th.Label(fmt.Sprintf("%s · %d bits", label, 8*n), 0.94)
		if len(d.regs) == 1 {
			return title.Layout(gtx)
		}
		btn := gui.Button{Theme: th, Clickable: &d.next, Text: fmt.Sprintf("Next  %d/%d", d.index+1, len(d.regs))}
		return layout.Flex{Alignment: layout.Middle}.Layout(gtx, layout.Flexed(1, title.Layout), layout.Rigid(btn.Layout))
	}
	rows := []layout.FlexChild{layout.Rigid(header)}
	add := func(label string, mask disasm.ByteMask, c color.NRGBA) {
		rows = append(rows, layout.Rigid(layout.Spacer{Height: 5}.Layout),
			layout.Rigid(th.Muted(label+" bits "+bitRanges(mask, n), 0.86).Layout),
			layout.Rigid(layout.Spacer{Height: 3}.Layout),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				width, h := gtx.Constraints.Max.X, gtx.Dp(9)
				for i := range n {
					col := th.Colors.Divider
					if mask&(1<<i) != 0 {
						col = c
					}
					x := (n - i - 1) * width / n
					end := (n - i) * width / n
					if end-x > 2 {
						end--
					}
					paint.FillShape(gtx.Ops, col, clip.Rect(image.Rect(x, 0, end, h)).Op())
				}
				return layout.Dimensions{Size: image.Pt(width, h)}
			}))
	}
	if e.Reads.Has(reg) {
		add("Reads", e.ReadMask(reg), th.Colors.Dependencies[0])
	}
	if e.Writes.Has(reg) {
		add("Writes", e.WriteMask(reg), th.Colors.Dependencies[1])
	}
	rows = append(rows, layout.Rigid(layout.Spacer{Height: 3}.Layout), layout.Rigid(func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{Spacing: layout.SpaceBetween}.Layout(gtx,
			layout.Rigid(th.Muted(fmt.Sprint(8*n-1), 0.8).Layout),
			layout.Rigid(th.Muted("one byte per cell", 0.8).Layout),
			layout.Rigid(th.Muted("0", 0.8).Layout))
	}))
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx, rows...)
}

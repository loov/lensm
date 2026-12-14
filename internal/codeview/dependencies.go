package codeview

import (
	"image"
	"image/color"
	"slices"
	"strings"

	"gioui.org/layout"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"loov.dev/lensm/internal/disasm"
	"loov.dev/lensm/internal/gui"
)

func (ui *UI) traceDependencies() {
	ui.inputs = disasm.Dependencies(ui.Insts)
	ui.outputs = make([][]string, len(ui.inputs))
	for _, deps := range ui.inputs {
		for _, in := range deps {
			if names := ui.outputs[in.From]; !slices.Contains(names, in.Name) {
				ui.outputs[in.From] = append(names, in.Name)
			}
		}
	}
}

func (ui Style) dependencyLegend(gtx layout.Context) layout.Dimensions {
	th := ui.Theme
	bars := gui.StatusBar{Theme: th}
	i := ui.SelectedAsm
	switch {
	case i < 0 || i >= len(ui.inputs):
		bars.Left = []layout.Widget{th.StatusText("Select an instruction to trace its register and flag dependencies")}
	case ui.Insts[i].Effects == nil:
		bars.Left = []layout.Widget{th.StatusText("No dependency data for this instruction")}
	default:
		var from []string
		for _, in := range ui.inputs[i] {
			from = append(from, in.Name)
		}
		add := func(col color.NRGBA, label string, names []string) {
			value := "none"
			if len(names) > 0 {
				value = strings.Join(names, ", ")
			}
			bars.Left = append(bars.Left, gui.Dot(col), th.StatusText(label+"  "+value))
		}
		add(th.Colors.Accent, "From earlier rows", from)
		add(th.Colors.Positive, "Used below", ui.outputs[i])
		bars.Right = []layout.Widget{th.StatusText("Within this block")}
	}
	return bars.Layout(gtx)
}

func (ui Style) drawDependency(gtx layout.Context, c codeColumns, i int) {
	color := ui.Theme.Colors.Accent
	if i < ui.SelectedAsm {
		if !slices.ContainsFunc(ui.inputs[ui.SelectedAsm], func(d disasm.Dependency) bool { return d.From == i }) {
			return
		}
	} else {
		if !slices.ContainsFunc(ui.inputs[i], func(d disasm.Dependency) bool { return d.From == ui.SelectedAsm }) {
			return
		}
		color = ui.Theme.Colors.Positive
	}
	y := i*c.lineHeight + int(ui.asm.Offset)
	x := int(c.asm.Min)
	paint.FillShape(gtx.Ops, color, clip.Rect(image.Rect(x-gtx.Dp(4), y, x, y+c.lineHeight)).Op())
	color.A = 38
	paint.FillShape(gtx.Ops, color, clip.Rect(image.Rect(x, y, int(c.gutter.Min), y+c.lineHeight)).Op())
}

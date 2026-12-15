package codeview

import (
	"fmt"
	"image"
	"strconv"
	"strings"

	"gioui.org/f32"
	"gioui.org/font"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/widget/material"

	"loov.dev/lensm/internal/asmhelp"
	"loov.dev/lensm/internal/gui"
)

type instructionHelp struct {
	asmhelp.Help
	instruction, idiom, statement string
}

func (ui Style) helpForRow(row int, native bool) (instructionHelp, bool) {
	inst := ui.Insts[row]
	h, ok := asmhelp.ForDecoded(ui.CPU, ui.Arch, inst, native)
	m, sequence := ui.idiomAt(row)
	if m == nil {
		return instructionHelp{Help: h}, ok
	}
	// Keep the hovered instruction and its effect separate from the
	// interpretation, which may describe more than one instruction.
	text := inst.Text
	if native {
		text = formatNativeAsm(inst.NativeText)
	}
	title := m.Title
	if sequence != "" {
		title += " · " + sequence
	}
	return instructionHelp{Help: h, instruction: text, idiom: title, statement: m.Statement}, true
}

// layoutHelp draws the instruction help tooltip for the hovered assembly
// line, when help is enabled and the user is not selecting or editing.
func (ui Style) layoutHelp(gtx layout.Context, c codeColumns, hover codeHover) {
	commentEditing := ui.CommentEditor != nil && gtx.Focused(&ui.CommentEditor.Editor)
	if !ui.ShowHelp || ui.selecting || commentEditing || hover.asmIndex < 0 || hover.asmIndex >= len(ui.Code.Insts) {
		return
	}
	inst := ui.Code.Insts[hover.asmIndex]
	// The reference covers machine instructions; a wasm mnemonic only
	// ever matches its generic fallback, which says nothing. What the
	// instruction works on does.
	if ui.Code.Arch == "wasm" {
		if len(inst.Stack) > 0 {
			op, _, _ := strings.Cut(inst.Text, " ")
			help := asmhelp.Help{Mnemonic: op, Description: "the stack before it, top first", Explanation: strings.Join(inst.Stack, "\n")}
			ui.layoutAssemblyHelp(gtx, instructionHelp{Help: help}, instPerf{}, hover.position, bounds{})
		}
		return
	}
	nativeHovered := c.assemblyView(hover.position.X) == ViewNativeAsm
	help, ok := ui.helpForRow(hover.asmIndex, nativeHovered)
	if ok {
		var avoid bounds
		if ui.ShowDependencies {
			avoid = c.asm
			if nativeHovered {
				avoid = c.native
			}
		}
		ui.layoutAssemblyHelp(gtx, help, ui.UI.hl.perf[hover.asmIndex], hover.position, avoid)
	}
}

func (ui Style) layoutAssemblyHelp(gtx layout.Context, help instructionHelp, perf instPerf, position f32.Point, avoid bounds) {
	maxWidth := gtx.Metric.Dp(460)
	if maxWidth > gtx.Constraints.Max.X-16 {
		maxWidth = max(0, gtx.Constraints.Max.X-16)
	}
	if maxWidth == 0 {
		return
	}

	contentContext := gtx
	contentContext.Constraints.Min = image.Point{}
	contentContext.Constraints.Max = image.Pt(maxWidth, gtx.Metric.Dp(140))
	if help.idiom != "" {
		// Leave room for the timing rows when the interpretation wraps.
		contentContext.Constraints.Max.Y = max(0, gtx.Constraints.Max.Y-8)
	}
	macro := op.Record(gtx.Ops)
	dims := layout.UniformInset(8).Layout(contentContext, func(gtx layout.Context) layout.Dimensions {
		children := []layout.FlexChild{
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				title := help.instruction
				if title == "" {
					title = help.Mnemonic
				}
				if help.Description != "" {
					title += " — " + help.Description
				}
				label := material.Body1(ui.Theme.Theme, title)
				label.Font.Weight = font.Bold
				label.Color = ui.Theme.Colors.Text
				label.TextSize = ui.TextHeight * 9 / 10
				return label.Layout(gtx)
			}),
		}
		effect := func(text string) layout.FlexChild {
			return layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				label := material.Body1(ui.Theme.Theme, text)
				label.Font.Typeface = gui.Monospace
				label.Color = ui.Syntax.Plain
				label.TextSize = ui.TextHeight * 9 / 10
				return layout.Inset{Top: 5}.Layout(gtx, label.Layout)
			})
		}
		if help.Explanation != "" {
			children = append(children, effect(help.Explanation))
		}
		if help.idiom != "" {
			children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				label := material.Body1(ui.Theme.Theme, help.idiom)
				label.Font.Weight = font.SemiBold
				label.Color = ui.Theme.Colors.Accent
				label.TextSize = ui.TextHeight * 9 / 10
				return layout.Inset{Top: 6}.Layout(gtx, label.Layout)
			}), effect(help.statement))
		}
		ports := strings.Join(help.Ports, ", ")
		if perf.ok {
			ports = perf.Ports
			children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				label := material.Body1(ui.Theme.Theme, perfLine(perf.Perf))
				label.Font.Typeface = gui.Monospace
				label.Color = ui.Syntax.Comment
				label.TextSize = ui.TextHeight * 8 / 10
				return layout.Inset{Top: 5}.Layout(gtx, label.Layout)
			}))
		}
		if ports != "" {
			children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				label := material.Body1(ui.Theme.Theme, "ports: "+ports)
				label.Font.Typeface = gui.Monospace
				label.Color = ui.Syntax.Comment
				label.TextSize = ui.TextHeight * 8 / 10
				return layout.Inset{Top: 5}.Layout(gtx, label.Layout)
			}))
		}
		if help.Note != "" {
			children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				label := material.Body1(ui.Theme.Theme, help.Note)
				label.Font.Style = font.Italic
				label.Color = ui.Syntax.Comment
				label.TextSize = ui.TextHeight * 8 / 10
				return layout.Inset{Top: 5}.Layout(gtx, label.Layout)
			}))
		}
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx, children...)
	})
	call := macro.Stop()
	ui.drawTooltip(gtx, position, avoid, dims, call)
}

func (ui Style) drawTooltip(gtx layout.Context, position f32.Point, avoid bounds, dims layout.Dimensions, call op.CallOp) {
	left := int(position.X) + gtx.Metric.Dp(12)
	top := int(position.Y) + gtx.Metric.Dp(18)
	if avoid.Width() > 0 {
		gap := gtx.Dp(6)
		switch {
		case int(avoid.Max)+gap+dims.Size.X <= gtx.Constraints.Max.X-4:
			left = int(avoid.Max) + gap
		case int(avoid.Min)-gap-dims.Size.X >= 4:
			left = int(avoid.Min) - gap - dims.Size.X
		}
	}
	if left+dims.Size.X > gtx.Constraints.Max.X-4 {
		left = gtx.Constraints.Max.X - dims.Size.X - 4
	}
	if top+dims.Size.Y > gtx.Constraints.Max.Y-4 {
		top = int(position.Y) - dims.Size.Y - gtx.Metric.Dp(8)
	}
	left = max(4, left)
	top = max(4, top)

	ui.paintTooltip(gtx, image.Pt(left, top), dims, call)
}

func (ui Style) paintTooltip(gtx layout.Context, at image.Point, dims layout.Dimensions, call op.CallOp) {
	stack := op.Offset(at).Push(gtx.Ops)
	paint.FillShape(gtx.Ops, ui.Theme.Colors.SecondaryBackground, clip.UniformRRect(image.Rectangle{Max: dims.Size}, 5).Op(gtx.Ops))
	paint.FillShape(gtx.Ops, ui.Theme.Colors.Splitter, clip.Stroke{
		Path:  clip.UniformRRect(image.Rectangle{Max: dims.Size}, 5).Path(gtx.Ops),
		Width: 1,
	}.Op())
	call.Add(gtx.Ops)
	stack.Pop()
}

// perfLine formats one instruction's measurement for the tooltip, e.g.
// "ADD (M64, R64) · 4 uops · lat 6 · tp 0.54 (ADL-P)".
func perfLine(p asmhelp.Perf) string {
	line := p.Form + " · " + uopsLabel(p.Uops)
	if p.Latency > 0 {
		line += fmt.Sprintf(" · lat %d", p.Latency)
	}
	return line + " · tp " + strconv.FormatFloat(p.TP, 'g', 3, 64) + " (" + p.Arch + ")"
}

func uopsLabel(n int) string {
	if n == 1 {
		return "1 uop"
	}
	return strconv.Itoa(n) + " uops"
}

// Adding instruction timings cannot predict a block's runtime. Report
// the encoded size, measured micro-ops and coverage instead.
func (ui Style) selectionPerf() string {
	if ui.Selection.View != ViewGoAsm && ui.Selection.View != ViewNativeAsm {
		return ""
	}
	from, to, ok := ui.Selection.Range()
	if !ok {
		return ""
	}
	var instructions, measured, uops, size, sized int
	var cpu string
	for i := max(from, 0); i <= min(to, len(ui.Code.Insts)-1); i++ {
		ix := &ui.Code.Insts[i]
		if ix.Text == "" {
			continue
		}
		instructions++
		if ix.Size > 0 {
			size += ix.Size
			sized++
		}
		if p := ui.hl.perf[i]; p.ok {
			cpu = p.Arch
			uops += p.Uops
			measured++
		}
	}
	if instructions == 0 || measured == 0 && sized != instructions {
		return ""
	}
	text := "1 instruction"
	if instructions > 1 {
		text = fmt.Sprintf("%d instructions", instructions)
	}
	if sized == instructions {
		text += fmt.Sprintf(" · %d B", size)
	}
	if measured > 0 {
		text += fmt.Sprintf(" · %s (%s", uopsLabel(uops), cpu)
		if measured < instructions {
			text += fmt.Sprintf(", %d/%d measured", measured, instructions)
		}
		text += ")"
	}
	return text
}

// The footer and Inspect share the same analysis. A pointer move over
// another instruction doesn't change the selected range.
type selectionStats struct {
	selection    TextSelection
	cpu          string
	dependencies bool
	summary      string
	path         criticalPath
	rows         []detail
}

func (s selectionStats) multiple() bool {
	return s.selection.Active && s.selection.Anchor != s.selection.Head &&
		(s.selection.View == ViewGoAsm || s.selection.View == ViewNativeAsm)
}

func (ui Style) updateSelectionStats() bool {
	s := &ui.stats
	if s.selection == ui.Selection && s.cpu == ui.CPU && s.dependencies == ui.ShowDependencies {
		return false
	}
	wasMultiple := s.multiple()
	*s = selectionStats{
		selection: ui.Selection, cpu: ui.CPU,
		dependencies: ui.ShowDependencies, summary: ui.selectionPerf(),
	}
	if s.dependencies && s.multiple() {
		a, b, _ := ui.Selection.Range()
		s.path = estimate(ui.Insts, ui.inputs, ui.hl.perf, a, b)
	}
	if s.multiple() {
		s.rows = s.details(ui.Code.Name, ui.Code.Arch)
	}
	return wasMultiple || s.multiple()
}

func (ui Style) layoutSelectionPerf(gtx layout.Context, c codeColumns) {
	text := ui.stats.summary
	var path string
	if ui.stats.dependencies && ui.stats.multiple() {
		path = ui.stats.path.label()
	}
	if text == "" && path == "" {
		return
	}

	left := int(c.asm.Min)
	right := int(c.asm.Max)
	if ui.ShowNative {
		right = int(c.native.Max)
	}
	height := c.lineHeight + c.pad/2
	if path != "" {
		right = gtx.Constraints.Max.X
		if text != "" {
			height += c.lineHeight
		}
	}
	top := gtx.Constraints.Max.Y - height
	paint.FillShape(gtx.Ops, ui.Theme.Colors.SecondaryBackground, clip.Rect{
		Min: image.Pt(left, top),
		Max: image.Pt(right, gtx.Constraints.Max.Y),
	}.Op())
	paint.FillShape(gtx.Ops, ui.Theme.Colors.Splitter, clip.Rect{
		Min: image.Pt(left, top),
		Max: image.Pt(right, top+1),
	}.Op())
	for _, line := range []string{text, path} {
		if line == "" {
			continue
		}
		sourceLine{
			TopLeft:    image.Pt(left+c.pad/2, top+c.pad/4),
			Width:      right - left - c.pad,
			Text:       line,
			TextHeight: ui.TextHeight,
			Color:      ui.Theme.Colors.Text,
		}.Layout(ui.Theme.Theme, gtx)
		top += c.lineHeight
	}
}

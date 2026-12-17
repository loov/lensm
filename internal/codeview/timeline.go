package codeview

import (
	"fmt"
	"image"
	"image/color"
	"strconv"

	"gioui.org/font"
	"gioui.org/gesture"
	"gioui.org/io/pointer"
	"gioui.org/io/semantic"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"

	"loov.dev/lensm/internal/analysis"
)

// Number rows within the selection, including when it was dragged upwards.
func (ui Style) timingLabels(i int) (string, string, string) {
	path := ui.stats.path
	first := path.First
	native := ui.stats.selection.View == ViewNativeAsm
	if ui.ShowGo != ui.ShowNative {
		native = ui.ShowNative
	}
	text := func(row int) string {
		ix := ui.Insts[row]
		if native && ix.NativeText != "" {
			return formatNativeAsm(ix.NativeText)
		}
		return ix.Text
	}
	t := path.Timeline[i]
	span := fmt.Sprintf("%d–%d", t.Start, t.Ready)
	var needs string
	if t.From >= 0 {
		needs = fmt.Sprintf("Needs %s from row %d", DependencyName(ui.Code, t.Dependency, native), path.Timeline[t.From-first].Number)
	}
	for _, in := range path.Inputs[i] {
		if in.From < first || in == t.Dependency {
			continue
		}
		if needs != "" {
			needs += "\n"
		}
		needs += fmt.Sprintf("Uses %s from row %d", DependencyName(ui.Code, in, native), path.Timeline[in.From-first].Number)
	}
	return strconv.Itoa(t.Number) + "  " + text(first+i), span, needs
}

func (ui Style) resizeTimeline(gtx layout.Context, initial, assembly int) int {
	limit := initial + assembly/2
	width := gtx.Dp(*ui.TimelineWidth)
	if width == 0 {
		width = initial
	}
	width = min(limit, max(gtx.Dp(112), width))
	// All drag events in a frame use the same divider position.
	initialWidth := width
	for {
		ev, ok := ui.timelineDrag.Update(gtx.Metric, gtx.Source, gesture.Horizontal)
		if !ok {
			break
		}
		if ev.Kind == pointer.Drag {
			width = min(limit, max(gtx.Dp(112), initialWidth-int(ev.Position.X)))
			*ui.TimelineWidth = gtx.Metric.PxToDp(width)
		}
	}
	return width
}

func timingScale(p *analysis.CriticalPath) (int, string) {
	if p.Timed != p.Count {
		return len(p.Rows), "steps"
	}
	return p.Cycles, "est. cycles"
}

// layoutTimeline shares the assembly's visible rows, line height and offset.
func (ui Style) layoutTimeline(gtx layout.Context, c codeColumns, hover codeHover, first, last int) {
	left, right := int(c.timeline.Min), int(c.timeline.Max)
	height := gtx.Constraints.Max.Y
	colors := ui.Theme.Colors
	fill := func(x0, y0, x1, y1 int, col color.NRGBA) {
		if x1 > x0 && y1 > y0 {
			paint.FillShape(gtx.Ops, col, clip.Rect(image.Rect(x0, y0, x1, y1)).Op())
		}
	}
	fill(left, 0, left+1, height, colors.Splitter)
	handle := op.Offset(image.Pt(left, 0)).Push(gtx.Ops)
	area := clip.Rect(image.Rect(-gtx.Dp(4), 0, gtx.Dp(4), height)).Push(gtx.Ops)
	ui.timelineDrag.Add(gtx.Ops)
	pointer.CursorColResize.Add(gtx.Ops)
	area.Pop()
	handle.Pop()

	path := ui.stats.path
	if path == nil {
		return
	}
	start, end := path.First, path.First+len(path.Timeline)-1
	lh := c.lineHeight
	y := func(row int) int { return row*lh + int(ui.asm.Offset) }
	gap := gtx.Dp(8)
	notice := func(text string, top int) {
		label := ui.Theme.Muted(text, .93)
		label.Font.Style = font.Italic
		content := gtx
		bottom := height
		if ui.Inspector == nil {
			bottom -= 2*lh + c.pad/2
		}
		content.Constraints = layout.Constraints{Max: image.Pt(right-left-2*gap, max(0, bottom))}
		m := op.Record(gtx.Ops)
		dims := label.Layout(content)
		call := m.Stop()
		if len(path.Timeline) == 0 {
			top = min(top, bottom-dims.Size.Y-gap)
		}
		offset := op.Offset(image.Pt(left+gap, max(0, top))).Push(gtx.Ops)
		call.Add(gtx.Ops)
		offset.Pop()
	}
	if len(path.Timeline) == 0 {
		_, reason := chain(*path)
		notice("Timeline unavailable. "+reason+".", y(start))
		return
	}
	axis := y(start) - lh
	if axis < 0 {
		axis = y(end + 1)
	}
	noteTop := max(y(end+1), axis+lh)
	switch {
	case path.Loop && path.Truncated:
		notice("Only one loop iteration is shown.", noteTop)
	case path.Loop:
		notice("Assumes the loop continues.", noteTop)
	case path.Truncated:
		notice("Only the first basic block is shown.", noteTop)
	}
	total, unit := timingScale(path)
	x0, x1 := left+min(2*lh, (right-left)/4), right-gap
	x := func(at int) int { return x0 + (x1-x0)*at/max(total, 1) }
	label := func(text string, at, top int, alignRight bool) {
		line := sourceLine{Text: text, TextHeight: ui.TextHeight * .8, Color: colors.MutedText}
		if alignRight {
			at -= glyphWidth(gtx, ui.Theme.Theme, line)
		}
		line.TopLeft = image.Pt(at, top+lh/10)
		line.Layout(ui.Theme.Theme, gtx)
	}
	defer clip.Rect(image.Rect(left+1, 0, right, height)).Push(gtx.Ops).Pop()
	scale := fmt.Sprintf("%d %s", total, unit)
	scaleWidth := glyphWidth(gtx, ui.Theme.Theme, sourceLine{Text: scale, TextHeight: ui.TextHeight * .8})
	if scaleWidth+lh < x1-x0 {
		label("0", x0, axis, false)
	}
	label(scale, x1, axis, true)
	stride := 1
	for total/stride > (x1-x0)/max(1, lh) {
		stride *= 2
	}
	for i := 0; i < total; i += stride {
		fill(x(i), y(start), x(i)+1, y(end+1), colors.Divider)
		if i > 0 && i%(2*stride) == 0 && x(i)+lh*2 < x1-scaleWidth {
			label(strconv.Itoa(i), x(i), axis, false)
		}
	}
	fill(x1, y(start), x1+1, y(end+1), colors.Divider)
	for row := max(first, start); row < min(last, end+1); row++ {
		t := path.Timeline[row-start]
		if t.Number == 0 {
			continue
		}
		top := y(row)
		if row == hover.asmIndex || row == ui.SelectedAsm {
			fill(left+1, top, right, top+lh, colors.Selection)
		}
		area := clip.Rect(image.Rect(left, top, right, top+lh)).Push(gtx.Ops)
		semantic.DescriptionOp(ui.timingDescription(row - start)).Add(gtx.Ops)
		area.Pop()
		label(strconv.Itoa(t.Number), x0-gap, top, true)
		color := colors.Dependencies[1]
		if t.Critical {
			color = colors.Accent
		}
		a, b := x(t.Start), x(t.Ready)
		step := max(1, gtx.Dp(2))
		middle := top + lh/2
		for j := x0; j < a; j += step * 3 {
			fill(j, middle-step/2, min(j+step, a), middle-step/2+step, colors.MutedText)
		}
		// Zero latency and subpixel bars still need a visible tick.
		if a == b {
			a = min(a, x1-step)
			b = a + step
		}
		fill(a, top+lh/4, b, top+lh-lh/4, color)
	}
}

func (ui Style) timingDescription(i int) string {
	name, span, needs := ui.timingLabels(i)
	_, unit := timingScale(ui.stats.path)
	text := name + "\n" + span + " " + unit
	if ui.stats.path.Timeline[i].Critical {
		text += " · Critical path"
	}
	if needs != "" {
		text += "\n" + needs
	}
	return text
}

func (ui Style) layoutTimingTip(gtx layout.Context, c codeColumns, hover codeHover) {
	p := ui.stats.path
	if ui.selecting || p == nil || ui.timelineDrag.Dragging() {
		return
	}
	i := hover.asmIndex - p.First
	if i < 0 || i >= len(p.Timeline) || p.Timeline[i].Number == 0 {
		return
	}
	text := ui.timingDescription(i)
	content := gtx
	content.Constraints = layout.Constraints{Max: image.Pt(min(gtx.Dp(360), gtx.Constraints.Max.X), gtx.Constraints.Max.Y)}
	m := op.Record(gtx.Ops)
	dims := layout.UniformInset(8).Layout(content, ui.Theme.Label(text, .93).Layout)
	ui.drawTooltip(gtx, hover.position, c.timeline, dims, m.Stop())
}

package codeview

import (
	"cmp"
	"image"
	"math"
	"slices"
	"strings"

	"gioui.org/f32"
	"gioui.org/font"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
)

type loopLine struct {
	top, bottom f32.Point
	flat        int64
}

type loopLines struct {
	tip    string
	labels map[int]loopLine
	ends   []f32.Point // horizontal jump segments start here and run to the right
}

func (l *loopLines) add(header int, line loopLine, flat int64) {
	if l.labels == nil {
		l.labels = make(map[int]loopLine)
	}
	// Jumps to one header share a line. The last jump spans them all.
	line.flat = flat
	l.labels[header] = line
}

func (l loopLine) hit(p f32.Point, c codeColumns, far bool) bool {
	// Give each vertical line half the gap to its neighbours, including
	// its label. The two horizontal arms are only a third of a row apart.
	dx := float32(c.jumpStep) / 2
	third := float32(c.lineHeight) / 3
	dy := third / 2
	near := func(a, b, d float32) bool { return a-d <= b && b < a+d }
	if near(l.bottom.Y, p.Y, dy) && p.X >= l.bottom.X-dx && p.X < c.jump.Max+float32(c.pad/2) ||
		near(l.top.Y, p.Y, dy) && p.X >= l.top.X-dx && p.X <= c.jump.Max+dy {
		return true
	}
	if p.Y < l.top.Y-dy || p.Y > l.bottom.Y+dy {
		return false
	}
	if far {
		return near(l.top.X, p.X, dx) && p.Y <= l.top.Y+2*third+dy ||
			near(l.bottom.X, p.X, dx) && p.Y >= l.bottom.Y-2*third-dy
	}
	return near(l.top.X, p.X, dx)
}

// gap finds the longest stretch of the line free of crossing jumps.
// The ends are sorted from top to bottom.
func (l loopLine) gap(ends []f32.Point) bounds {
	var best bounds
	start := l.top.Y
	for _, end := range ends {
		if end.Y >= l.bottom.Y {
			break
		}
		if end.X > l.top.X || end.Y <= start {
			continue
		}
		if end.Y-start > best.Width() {
			best = bounds{start, end.Y}
		}
		start = end.Y
	}
	if l.bottom.Y-start > best.Width() {
		best = bounds{start, l.bottom.Y}
	}
	return best
}

func (ui Style) layoutLoopLabels(gtx layout.Context, c codeColumns, loops loopLines) {
	if len(loops.labels) == 0 {
		return
	}
	slices.SortFunc(loops.ends, func(a, b f32.Point) int { return cmp.Compare(a.Y, b.Y) })
	gtx.Constraints = layout.Constraints{Max: image.Pt(c.lineHeight*8, c.lineHeight)}
	for _, line := range loops.labels {
		gap := line.gap(loops.ends)
		label := ui.Theme.Label(ProfilePercent(line.flat, ui.ProfileTotal), 0.8)
		label.Color = ui.Theme.Colors.Accent
		macro := op.Record(gtx.Ops)
		size := label.Layout(gtx).Size
		call := macro.Stop()
		if int(gap.Width()) < size.X+c.lineHeight {
			continue
		}
		// Read bottom to top, in the direction of the arrow.
		at := f32.Pt(line.top.X-float32(size.Y)/2, gap.Lerp(0.5)+float32(size.X)/2).Round()
		stack := op.Affine(f32.Affine2D{}.Rotate(f32.Point{}, -math.Pi/2).Offset(layout.FPt(at))).Push(gtx.Ops)
		pad := c.lineHeight / 6
		inset := max(0, (size.Y-c.jumpStep+1)/2)
		paint.FillShape(gtx.Ops, ui.Theme.Colors.Background, clip.Rect(image.Rect(-pad, inset, size.X+pad, size.Y-inset)).Op())
		call.Add(gtx.Ops)
		stack.Pop()
	}
}

func (ui Style) layoutLoopTip(gtx layout.Context, c codeColumns, position f32.Point, tip string) {
	content := gtx
	content.Constraints = layout.Constraints{Max: image.Pt(min(gtx.Dp(340), max(0, gtx.Constraints.Max.X-8)), max(0, gtx.Constraints.Max.Y-8))}
	title, body, _ := strings.Cut(tip, "\n")
	header := ui.Theme.Label(title, 0.95)
	header.Font.Weight = font.Bold
	macro := op.Record(gtx.Ops)
	dims := layout.UniformInset(8).Layout(content, func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
			layout.Rigid(header.Layout),
			layout.Rigid(layout.Spacer{Height: 4}.Layout),
			layout.Rigid(ui.Theme.Label(body, 0.9).Layout),
		)
	})
	ui.drawTooltip(gtx, position, bounds{c.jump.Min, c.gutter.Min}, dims, macro.Stop())
}

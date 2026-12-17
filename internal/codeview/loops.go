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

	"loov.dev/lensm/internal/analysis"
	"loov.dev/lensm/internal/disasm"
)

// LoopInfo describes one backward jump in the listing.
type LoopInfo struct {
	Flat         int64
	Tip          string
	LimitingRows []int // relative to the header
}

// LoopTrace follows one write across the backward branch.
type LoopTrace struct {
	Header   int
	Value    analysis.LoopValue
	Limiting bool
}

// WrittenRegister uses the spelling in the displayed destination operand.
func WrittenRegister(arch, text string, native bool, reg disasm.Register, mask disasm.ByteMask) string {
	name := reg.String()
	for _, token := range registerToken.FindAllString(strings.ToUpper(text), -1) {
		if disasm.ParseRegister(arch, token) == reg && mask&^disasm.RegisterByte(token) == 0 {
			name = strings.TrimPrefix(token, "%")
			if native && arch == "arm64" {
				break
			}
		}
	}
	return name
}

// Keep the highlight while the complete loop is selected. Hovering
// a different loop temporarily replaces it, even for nested loops.
func (ui Style) selectedLoop() (int, []int) {
	from, to, ok := ui.Selection.Range()
	if !ok || ui.selecting || ui.Selection.View != ViewGoAsm && ui.Selection.View != ViewNativeAsm {
		return 0, nil
	}
	if from < 0 || to >= len(ui.Insts) || to+ui.Insts[to].RefOffset != from || from == to && ui.Insts[to].RefPC == 0 {
		return 0, nil
	}
	return from, ui.LoopInfo(from, to, true).LimitingRows
}

func (ui Style) layoutLoopLimits(gtx layout.Context, c codeColumns, header int, rows []int, first, last int) {
	left := int(c.asm.Min)
	right := int(c.gutter.Min)
	col := ui.Theme.Colors.LoopLimit
	if l := ui.LoopTrace; l != nil {
		header, rows = l.Header, l.Value.Path
		if !l.Limiting {
			col = ui.Theme.Colors.LoopCarry
		}
	}
	tint := col
	tint.A = 40
	for _, row := range rows {
		i := header + row
		if i < first || i >= last {
			continue
		}
		y := i*c.lineHeight + int(ui.asm.Offset)
		paint.FillShape(gtx.Ops, tint, clip.Rect(image.Rect(left, y, right, y+c.lineHeight)).Op())
		paint.FillShape(gtx.Ops, col, clip.Rect(image.Rect(left-gtx.Dp(4), y, left, y+c.lineHeight)).Op())
	}
}

type loopLine struct {
	top, bottom f32.Point
	flat        int64
}

type loopLines struct {
	tip    loopTip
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
		label := ui.Theme.Label(ProfilePercent(line.flat, ui.Profile.Total), 0.8)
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

type loopTip struct {
	at   image.Point
	text string
}

func (l loopLine) tooltip(y float32, text string) loopTip {
	// Anchor even a horizontal arm to its vertical line. The two
	// stubs of a long jump can occupy different columns.
	x := l.top.X
	if y > (l.top.Y+l.bottom.Y)/2 {
		x = l.bottom.X
	}
	return loopTip{at: f32.Pt(x, y).Round(), text: text}
}

// column chooses the edge nearest the line and how much room the text
// has to wrap. Prefer the sidebar unless it leaves too little room.
func (tip loopTip) column(gtx layout.Context, sidebarWidth int) (edge, width int, onLeft bool) {
	gap := gtx.Dp(8)
	left := sidebarWidth + tip.at.X - gap - 4
	right := gtx.Constraints.Max.X - tip.at.X - gap - 4
	if left < gtx.Dp(128) && right > left {
		return tip.at.X + gap, max(0, right), false
	}
	return tip.at.X - gap, max(0, left), true
}

func (ui Style) layoutLoopTip(gtx layout.Context, tip loopTip) {
	edge, width, onLeft := tip.column(gtx, ui.SidebarWidth)
	height := gtx.Constraints.Max.Y
	content := gtx
	content.Constraints = layout.Constraints{Max: image.Pt(min(gtx.Dp(340), width), max(0, height-8))}
	title, body, _ := strings.Cut(tip.text, "\n")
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
	call := macro.Stop()
	at := image.Pt(edge, tip.at.Y-dims.Size.Y/2)
	if onLeft {
		at.X -= dims.Size.X
	}
	at.Y = max(4, min(at.Y, height-dims.Size.Y-4))
	// Draw outside the code view's clip so the tip can sit over the sidebar.
	popup := op.Record(gtx.Ops)
	ui.paintTooltip(gtx, at, dims, call)
	op.Defer(gtx.Ops, popup.Stop())
}

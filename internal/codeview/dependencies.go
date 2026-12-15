package codeview

import (
	"image"
	"image/color"
	"regexp"
	"slices"

	"gioui.org/f32"
	"gioui.org/layout"
	"gioui.org/op/clip"
	"gioui.org/op/paint"

	"loov.dev/lensm/internal/disasm"
)

// A trace points from the hovered instruction to its sources above
// and its users below. Only collect edges in the visible listing.
type dependencyTrace struct {
	view  View
	row   int
	edges []dependencyEdge
}

type dependencyEdge struct {
	from, to       int
	name           string
	writer, reader image.Rectangle
}

// Hover arrows and selection analysis share the graph for this listing.
func (ui *UI) dependencyInputs() [][]disasm.Dependency {
	if ui.inputs == nil {
		ui.inputs = disasm.Dependencies(ui.Insts)
	}
	return ui.inputs
}

func (ui Style) dependencies(c codeColumns, hover codeHover, first, last int) dependencyTrace {
	var trace dependencyTrace
	row := hover.asmIndex
	if !ui.ShowDependencies || ui.selecting || row < first || row >= last || row >= len(ui.Insts) {
		return trace
	}
	view := c.assemblyView(hover.position.X)
	if ui.keyboardRow {
		view = ui.SelectedView
	}
	if view != ViewGoAsm && view != ViewNativeAsm {
		return trace
	}
	trace.view, trace.row = view, row
	inputs := ui.dependencyInputs()
	for i := row; i < last; i++ {
		for _, in := range inputs[i] {
			if in.From >= first && (i == row || in.From == row) {
				trace.edges = append(trace.edges, dependencyEdge{from: in.From, to: i, name: in.Name})
			}
		}
	}
	return trace
}

// The syntax highlighter can merge several tokens in monochrome mode.
var registerToken = regexp.MustCompile(`%?[A-Za-z0-9_]+`)

// Use the actual shaped spans, including bold text and column clipping.
// Implicit registers and condition flags attach to the mnemonic.
func (t dependencyTrace) capture(arch string, view View, row int) func(string, image.Rectangle) {
	if view != t.view || !slices.ContainsFunc(t.edges, func(e dependencyEdge) bool { return e.from == row || e.to == row }) {
		return nil
	}
	var mnemonic image.Rectangle
	destFirst := arch == "arm64" && view == ViewNativeAsm
	return func(text string, rect image.Rectangle) {
		if mnemonic.Empty() {
			mnemonic = rect
			for j := range t.edges {
				e := &t.edges[j]
				if row == e.from {
					e.writer = rect
				}
				if row == e.to {
					e.reader = rect
				}
			}
			return
		}
		for _, word := range registerToken.FindAllStringIndex(text, -1) {
			name := disasm.RegisterName(arch, text[word[0]:word[1]])
			if name == "" {
				continue
			}
			box := rect
			box.Min.X = rect.Min.X + rect.Dx()*word[0]/len(text)
			box.Max.X = rect.Min.X + rect.Dx()*word[1]/len(text)
			for j := range t.edges {
				e := &t.edges[j]
				if name != e.name {
					continue
				}
				// In a load like MOVQ (AX), AX the two occurrences have
				// different roles. Respect the order of the displayed syntax.
				if row == e.from && (!destFirst || e.writer == mnemonic) {
					e.writer = box
				}
				if row == e.to && (destFirst || e.reader == mnemonic) {
					e.reader = box
				}
			}
		}
	}
}

func (t dependencyTrace) draw(gtx layout.Context, c codeColumns, colors [2]color.NRGBA) {
	if len(t.edges) == 0 {
		return
	}
	left := c.goCol.textLeft
	if t.view == ViewNativeAsm {
		left = c.nativeCol.textLeft
	}
	h := float32(c.lineHeight)
	rail := float32(left) - 0.28*h
	// Several flags can connect the same pair of mnemonics.
	seen := make(map[[2]image.Rectangle]bool)
	shaded := make(map[image.Rectangle]bool)
	for _, e := range t.edges {
		a, b, col := e.reader, e.writer, colors[0]
		if e.from == t.row {
			a, b, col = b, a, colors[1]
		}
		pair := [2]image.Rectangle{a, b}
		if a.Empty() || b.Empty() || seen[pair] {
			continue
		}
		seen[pair] = true
		shade := col
		shade.A = 41
		for _, r := range pair {
			if shaded[r] {
				continue
			}
			shaded[r] = true
			paint.FillShape(gtx.Ops, shade, clip.UniformRRect(r, gtx.Dp(3)).Op(gtx.Ops))
		}
		dependencyArrow(gtx, a, b, h, rail, col)
	}
}

func dependencyArrow(gtx layout.Context, a, b image.Rectangle, h, rail float32, col color.NRGBA) {
	dir := float32(1)
	if a.Min.Y > b.Min.Y {
		dir = -1
	}
	center := func(r image.Rectangle) float32 { return float32(r.Min.X+r.Max.X) / 2 }
	x, y := center(a), float32(a.Min.Y)+h*(0.5+dir*0.36)
	end, tip := center(b), float32(b.Min.Y)+h*(0.5-dir*0.36)
	var p clip.Path
	p.Begin(gtx.Ops)
	p.MoveTo(f32.Pt(x, y))
	dx := float32(0)
	if b.Min.Y-a.Min.Y == int(dir*h) {
		// Adjacent operands share the space between the lines.
		mid := (y + tip) / 2
		dx = max(-1, min(1, (end-x)/h))
		p.CubeTo(f32.Pt(x, mid), f32.Pt(end-dx*h*0.32, mid), f32.Pt(end, tip))
	} else {
		// Route longer links around the intervening instructions.
		r := h * 0.24
		y1, y2 := y+dir*h*0.14, tip-dir*h*0.14
		p.QuadTo(f32.Pt(x, y1), f32.Pt(x-r, y1))
		p.LineTo(f32.Pt(rail+r, y1))
		p.QuadTo(f32.Pt(rail, y1), f32.Pt(rail, y1+dir*r))
		p.LineTo(f32.Pt(rail, y2-dir*r))
		p.QuadTo(f32.Pt(rail, y2), f32.Pt(rail+r, y2))
		p.LineTo(f32.Pt(end-r, y2))
		p.QuadTo(f32.Pt(end, y2), f32.Pt(end, tip))
	}
	paint.FillShape(gtx.Ops, col, clip.Stroke{Path: p.End(), Width: max(1, h*0.1)}.Op())
	var head clip.Path
	head.Begin(gtx.Ops)
	// Tilt the head along a short diagonal link.
	v := f32.Pt(dx*0.8, dir*(1-0.4*dx*dx))
	wing := f32.Pt(-v.Y, v.X).Mul(h * 0.19)
	point := f32.Pt(end, tip)
	base := point.Sub(v.Mul(h * 0.2))
	head.MoveTo(point.Add(v.Mul(h * 0.08)))
	head.LineTo(base.Add(wing))
	head.LineTo(base.Sub(wing))
	head.Close()
	paint.FillShape(gtx.Ops, col, clip.Outline{Path: head.End()}.Op())
}

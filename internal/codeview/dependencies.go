package codeview

import (
	"image"
	"image/color"
	"regexp"
	"slices"
	"strings"

	"gioui.org/f32"
	"gioui.org/layout"
	"gioui.org/op/clip"
	"gioui.org/op/paint"

	"loov.dev/lensm/internal/analysis"
	"loov.dev/lensm/internal/disasm"
	"loov.dev/lensm/internal/gui"
)

// A trace points from the hovered instruction to its sources above
// and its users below. Only collect edges in the visible listing.
type dependencyTrace struct {
	code        *disasm.Code
	view        View
	row         int
	edges       []dependencyEdge
	back        int // number of leading edges crossing the loop boundary
	pointer     image.Point
	focus       image.Rectangle
	read, write bool
	effects     *disasm.Effects
}

type dependencyEdge struct {
	analysis.Dependency
	to             int
	writer, reader image.Rectangle
}

func (t *dependencyTrace) carry(header int, v analysis.LoopValue) {
	for _, r := range v.Reads {
		t.edges = append(t.edges, dependencyEdge{Dependency: analysis.Dependency{From: header + v.Writer, Register: v.Register, Mask: r.Mask}, to: header + r.Row})
	}
	t.back = len(t.edges)
}

func (ui Style) dependencies(c codeColumns, hover codeHover, first, last int) dependencyTrace {
	var trace dependencyTrace
	if ui.UI != nil {
		trace.code = ui.Code
	}
	if l := ui.LoopTrace; l != nil && (ui.ShowGo || ui.ShowNative) {
		trace.view, trace.row = ViewGoAsm, -1
		if !ui.ShowGo {
			trace.view = ViewNativeAsm
		}
		trace.carry(l.Header, l.Value)
		return trace
	}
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
	inputs := ui.Analysis().Dependencies()
	if !ui.keyboardRow {
		trace.pointer = hover.position.Round()
		trace.effects = ui.Insts[row].Effects
		if span, ok := ui.Analysis().LoopAt(row); ok {
			for _, v := range ui.Analysis().LoopStats(ui.CPU, span).Carried {
				if v.Writer == row-span.From || slices.ContainsFunc(v.Reads, func(r analysis.LoopRead) bool { return r.Row == row-span.From }) {
					trace.carry(span.From, v)
				}
			}
		}
	}
	// Collect possible ancestors and descendants before shaping the operands.
	for i := first; i < last; i++ {
		rowInputs := inputs[i]
		if p := ui.stats.path; p != nil && p.Loop && i >= p.First && i-p.First < len(p.Inputs) {
			rowInputs = p.Inputs[i-p.First]
		}
		for _, in := range rowInputs {
			if in.From < first || in.From < row && i > row {
				continue
			}
			if trace.effects != nil || i == row || in.From == row {
				trace.edges = append(trace.edges, dependencyEdge{Dependency: in, to: i})
			}
		}
	}
	return trace
}

// The syntax highlighter can merge several tokens in monochrome mode.
var registerToken = regexp.MustCompile(`V[0-9]+\.[A-Za-z0-9]+|%?[A-Za-z0-9_]+`)

// Use the actual shaped spans, including bold text and column clipping.
// Implicit registers and condition flags attach to the mnemonic.
func (t *dependencyTrace) capture(arch string, view View, row int) func(string, image.Rectangle) {
	if view != t.view || row != t.row && !slices.ContainsFunc(t.edges, func(e dependencyEdge) bool { return e.From == row || e.to == row }) {
		return nil
	}
	var mnemonic image.Rectangle
	var seen disasm.RegisterSet
	destFirst := arch == "arm64" && view == ViewNativeAsm
	return func(text string, rect image.Rectangle) {
		if mnemonic.Empty() {
			mnemonic = rect
			for j := range t.edges {
				e := &t.edges[j]
				if row == e.From {
					e.writer = rect
				}
				if row == e.to {
					e.reader = rect
				}
			}
		}
		for _, word := range registerToken.FindAllStringIndex(text, -1) {
			token := text[word[0]:word[1]]
			reg := disasm.ParseRegister(arch, token)
			if reg == disasm.NoRegister {
				continue
			}
			box := rect
			box.Min.X = rect.Min.X + rect.Dx()*word[0]/len(text)
			box.Max.X = rect.Min.X + rect.Dx()*word[1]/len(text)
			mask := disasm.RegisterByte(token)
			focused := row == t.row && t.effects != nil && t.pointer.In(box)
			if focused {
				e := t.effects
				t.focus = box
				t.read = e.ReadMask(reg)&mask != 0
				written := e.WriteMask(reg) & mask
				t.write = written != 0 && e.WritesOperand(reg, written)
				// A load can overwrite its own address register. Only the
				// destination token writes it, except for address writeback.
				if a := e.Address; t.write && a != nil && !a.Writeback && (a.Base == reg || a.Index == reg) {
					t.write = destFirst != seen.Has(reg)
					if t.write {
						t.read = slices.ContainsFunc(e.Operands, func(op disasm.Operand) bool {
							return op.Register == reg && op.Write && op.Read
						})
					}
				}
			}
			seen.Add(reg)
			for j := range t.edges {
				e := &t.edges[j]
				if reg != e.Register || e.Mask&mask == 0 {
					continue
				}
				// In a load like MOVQ (AX), AX the two occurrences have
				// different roles. Respect the order of the displayed syntax.
				if row == e.From && (!destFirst || e.writer == mnemonic) && explicitWriter(t.code, e.Dependency) {
					e.writer = box
				}
				// A single producer can supply both AH and AL. Prefer the
				// hovered read over the first token matching the merged mask.
				if row == e.to && (e.reader == mnemonic || destFirst && e.reader != t.focus || focused && t.read) {
					e.reader = box
				}
			}
		}
	}
}

// Edges are in reader order. Walk backwards for producers and forwards
// for consumers without joining unrelated inputs of a later instruction.
func (t dependencyTrace) links() []dependencyEdge {
	t.edges = t.edges[t.back:]
	if t.focus.Empty() {
		return slices.DeleteFunc(t.edges, func(e dependencyEdge) bool { return e.to != t.row && e.From != t.row })
	}
	if !t.read && !t.write {
		return nil
	}
	reached := map[int]bool{}
	for _, e := range slices.Backward(t.edges) {
		if e.to == t.row && (!t.read || e.reader == t.focus) || reached[e.to] {
			reached[e.From] = true
		}
	}
	return slices.DeleteFunc(t.edges, func(e dependencyEdge) bool {
		switch {
		case e.to < t.row:
			return !reached[e.to]
		case e.to == t.row:
			return t.read && e.reader != t.focus
		case e.From == t.row:
			if t.write && e.writer != t.focus {
				return true
			}
		default:
			if !reached[e.From] {
				return true
			}
		}
		reached[e.to] = true
		return false
	})
}

func (t dependencyTrace) draw(gtx layout.Context, c codeColumns, palette *gui.UIColors) {
	colors := palette.Dependencies
	back := t.edges[:t.back]
	if t.row >= 0 {
		back = slices.DeleteFunc(back, func(e dependencyEdge) bool { return t.focus.Empty() || e.reader != t.focus && e.writer != t.focus })
	}
	t.edges = append(back, t.links()...)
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
	if !t.focus.Empty() {
		shade := colors[0]
		if t.write {
			shade = colors[1]
		}
		if len(back) > 0 {
			shade = palette.LoopCarry
		}
		shade.A = 70
		paint.FillShape(gtx.Ops, shade, clip.UniformRRect(t.focus, gtx.Dp(3)).Op(gtx.Ops))
		shaded[t.focus] = true
	}
	for i, e := range t.edges {
		a, b, col := e.reader, e.writer, colors[0]
		if e.From >= t.row {
			a, b, col = b, a, colors[1]
		}
		if i < len(back) {
			a, b, col = e.writer, e.reader, palette.LoopCarry
		} else if e.From != t.row && e.to != t.row {
			col.A = 170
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
	dx := float32(0)
	if a == b {
		// A two-operand add reads and writes the very same token.
		x, end = float32(a.Max.X), float32(a.Max.X)
		y, tip = float32(a.Min.Y)+0.21*h, float32(a.Min.Y)+0.79*h
		p.MoveTo(f32.Pt(x, y))
		p.CubeTo(f32.Pt(x+h*0.85, y), f32.Pt(x+h*0.85, tip), f32.Pt(end, tip))
	} else if a.Min.Y == b.Min.Y {
		y, tip = float32(a.Min.Y)+h*0.12, float32(b.Min.Y)+h*0.12
		p.MoveTo(f32.Pt(x, y))
		p.CubeTo(f32.Pt(x, y-h*0.23), f32.Pt(end, y-h*0.23), f32.Pt(end, tip))
	} else if b.Min.Y-a.Min.Y == int(dir*h) {
		p.MoveTo(f32.Pt(x, y))
		// Adjacent operands share the space between the lines.
		mid := (y + tip) / 2
		dx = max(-1, min(1, (end-x)/h))
		p.CubeTo(f32.Pt(x, mid), f32.Pt(end-dx*h*0.32, mid), f32.Pt(end, tip))
	} else {
		p.MoveTo(f32.Pt(x, y))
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
	if a == b {
		v = f32.Pt(-1, 0)
	}
	wing := f32.Pt(-v.Y, v.X).Mul(h * 0.19)
	point := f32.Pt(end, tip)
	base := point.Sub(v.Mul(h * 0.2))
	head.MoveTo(point.Add(v.Mul(h * 0.08)))
	head.LineTo(base.Add(wing))
	head.LineTo(base.Sub(wing))
	head.Close()
	paint.FillShape(gtx.Ops, col, clip.Outline{Path: head.End()}.Op())
}

func explicitWriter(code *disasm.Code, in analysis.Dependency) bool {
	if code == nil {
		return true
	}
	e := code.Insts[in.From].Effects
	return e != nil && e.WritesOperand(in.Register, in.Mask)
}

// DependencyName uses the displayed spelling only for a written operand.
// An implicit write can share its register with an explicit input.
func DependencyName(code *disasm.Code, in analysis.Dependency, native bool) string {
	if in.Register == disasm.NoRegister {
		return "stack"
	}
	ix := &code.Insts[in.From]
	name := in.Register.NameForBytes(in.Mask)
	if !explicitWriter(code, in) {
		return name
	}
	text := ix.Text
	if native && ix.NativeText != "" {
		text = ix.NativeText
	}
	for _, token := range registerToken.FindAllString(strings.ToUpper(text), -1) {
		if disasm.ParseRegister(code.Arch, token) == in.Register && in.Mask&^disasm.RegisterByte(token) == 0 {
			name = strings.TrimPrefix(token, "%")
			if native && code.Arch == "arm64" {
				break
			}
		}
	}
	return name
}

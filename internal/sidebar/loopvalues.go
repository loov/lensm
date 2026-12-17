package sidebar

import (
	"fmt"
	"image"
	"strings"

	"gioui.org/font"
	"gioui.org/gesture"
	"gioui.org/layout"
	"gioui.org/op/clip"
	"gioui.org/op/paint"

	"loov.dev/lensm/internal/analysis"
	"loov.dev/lensm/internal/codeview"
)

type carriedRow struct {
	trace codeview.LoopTrace
	hover gesture.Hover
	name  string
	flow  string
	cost  string
}

func (p *Loops) describe(header int, s analysis.LoopStats) []carriedRow {
	text := func(row int) string {
		ix := p.code.Insts[header+row]
		if p.native && ix.NativeText != "" {
			return strings.ToUpper(ix.NativeText)
		}
		return ix.Text
	}
	op := func(row int) string {
		op, _, _ := strings.Cut(strings.TrimSpace(text(row)), " ")
		return op
	}
	rows := make([]carriedRow, len(s.Carried))
	for i, v := range s.Carried {
		row := &rows[i]
		row.trace = codeview.LoopTrace{Header: header, Value: v, Limiting: v.Limiting(s.Throughput)}
		row.name = codeview.WrittenRegister(p.code.Arch, text(v.Writer), p.native, v.Register, p.code.Insts[header+v.Writer].Effects.WriteMask(v.Register))
		row.flow = op(v.Writer) + " → " + op(v.Reads[0].Row)
		if len(v.Reads) > 1 {
			row.flow += fmt.Sprintf(" +%d", len(v.Reads)-1)
		}
		if len(v.Path) > 0 {
			row.cost = fmt.Sprintf("%dc", v.Cycles)
			if v.Approximate {
				row.cost = "≈" + row.cost
			}
		}
	}
	return rows
}

func carriedText(s analysis.LoopStats, rows []carriedRow) string {
	if !s.Linear {
		return "Unknown across calls, internal branches or incomplete effects."
	}
	if len(rows) == 0 {
		return "None found"
	}
	var lines []string
	for i, r := range rows {
		if i == 6 {
			lines = append(lines, fmt.Sprintf("+ %d more", len(rows)-i))
			break
		}
		line := r.name + "  " + r.flow
		for _, label := range []string{string(r.trace.Value.Role), r.cost} {
			if label != "" {
				line += " · " + label
			}
		}
		if r.trace.Limiting {
			line += " · limit"
		}
		lines = append(lines, line)
	}
	return strings.Join(lines, "\n")
}

func (ui LoopStyle) valueRow(gtx layout.Context, row *carriedRow, label, content string) layout.Dimensions {
	th := ui.Theme
	hovered := row.hover.Update(gtx.Source)
	if hovered {
		ui.Trace = &row.trace
	}
	gtx.Constraints.Min.X = gtx.Constraints.Max.X
	inset := layout.Inset{Left: 8, Right: 8, Top: 2, Bottom: 2}
	return inset.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return layout.Background{}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			box := image.Rectangle{Max: gtx.Constraints.Min}
			defer clip.UniformRRect(box, gtx.Dp(6)).Push(gtx.Ops).Pop()
			row.hover.Add(gtx.Ops)
			bg := th.Colors.Text
			bg.A = 12
			if hovered {
				bg = th.Colors.LoopCarry
				bg.A = 36
			}
			paint.Fill(gtx.Ops, bg)
			if row.trace.Limiting {
				paint.FillShape(gtx.Ops, th.Colors.LoopLimit, clip.Rect(image.Rect(0, 0, gtx.Dp(4), box.Dy())).Op())
			}
			return layout.Dimensions{Size: box.Max}
		}, func(gtx layout.Context) layout.Dimensions {
			name := th.Label(row.name, 0.95)
			name.Font.Weight = font.Bold
			role := th.Label("  "+label, 0.85)
			role.MaxLines = 1
			cost := th.Label(row.cost, 0.9)
			flow := th.Label(content, 0.9)
			flow.Color = th.Colors.LoopCarry
			return layout.Inset{Left: 9, Right: 8, Top: 4, Bottom: 4}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return layout.Flex{Alignment: layout.Baseline}.Layout(gtx,
							layout.Rigid(name.Layout),
							layout.Flexed(1, role.Layout),
							layout.Rigid(cost.Layout))
					}),
					layout.Rigid(flow.Layout))
			})
		})
	})
}

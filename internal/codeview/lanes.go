package codeview

import (
	"image"
	"image/color"
	"strconv"
	"strings"
	"unicode/utf8"

	"gioui.org/f32"
	"gioui.org/font"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/text"
	"gioui.org/unit"

	"loov.dev/lensm/internal/analysis"
	"loov.dev/lensm/internal/asmref"
	"loov.dev/lensm/internal/gui"
)

// Keep the decoder names in the analysis and use the spelling of the
// inspected assembly column for ARM64 addresses and general registers.
func (sel inspected) laneFlow() analysis.LaneFlow {
	flow := sel.LaneFlow()
	ix := sel.Inst
	if sel.native || sel.Arch != "arm64" || ix.Text == ix.NativeText || len(flow.Outputs) == 0 {
		return flow
	}
	e := ix.Effects
	var address string
	if e.Load || e.Store {
		_, args := asmref.SplitInstruction(ix.Text)
		if len(args) > 0 {
			address = args[0]
			if e.Store {
				address = args[len(args)-1]
			}
			// Post-index offsets update the base after the transfer.
			if e.Address != nil && e.Address.PostIndex {
				if _, rest, ok := strings.Cut(address, "("); ok {
					base, _, _ := strings.Cut(rest, ")")
					address = "(" + base + ")"
				}
			}
		}
	}
	for _, groups := range [][]analysis.LaneGroup{flow.Inputs, flow.Outputs} {
		for j, g := range groups {
			switch {
			case address != "" && strings.HasPrefix(g.Name, "["):
				groups[j].Name = address
			case g.Name == "SP" || g.Name == "WSP":
				groups[j].Name = "RSP"
			case g.Name == "XZR" || g.Name == "WZR":
				groups[j].Name = "ZR"
			case strings.HasPrefix(g.Name, "X") || strings.HasPrefix(g.Name, "W"):
				groups[j].Name = "R" + g.Name[1:]
			}
		}
	}
	return flow
}

func layoutLaneFlow(gtx layout.Context, th *gui.Theme, flow *analysis.LaneFlow) layout.Dimensions {
	heading := flow.Title
	if flow.RGB {
		heading += " · RGB example"
	} else if len(flow.Example) > 0 {
		heading += " · example"
	}
	title := th.Muted(heading, 0.84)
	title.Font.Weight = font.SemiBold
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(title.Layout),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions { return laneNames(gtx, th, flow.Inputs) }),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return drawLanes(gtx, th, flow)
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions { return laneNames(gtx, th, flow.Outputs) }),
		layout.Rigid(th.Muted(flow.Caption, 0.82).Layout))
}

func laneNames(gtx layout.Context, th *gui.Theme, groups []analysis.LaneGroup) layout.Dimensions {
	var cols []layout.FlexChild
	for i, group := range groups {
		if i > 0 {
			cols = append(cols, layout.Rigid(layout.Spacer{Width: 7}.Layout))
		}
		label := th.Label(group.Name, 0.9)
		label.Font.Typeface = gui.Monospace
		label.Font.Weight = font.SemiBold
		label.Alignment = text.Middle
		cols = append(cols, layout.Flexed(1, label.Layout))
	}
	return layout.Inset{Top: 4, Bottom: 4}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{Alignment: layout.Middle}.Layout(gtx, cols...)
	})
}

func drawLanes(gtx layout.Context, th *gui.Theme, flow *analysis.LaneFlow) layout.Dimensions {
	streams := max(len(flow.Inputs), len(flow.Outputs))
	letters := "ABCD"
	if flow.RGB {
		letters = "RGB"
	}
	width := gtx.Constraints.Max.X
	if width < gtx.Dp(40) {
		return layout.Dimensions{}
	}
	h := gtx.Dp(23)
	if len(flow.Example) > 0 {
		h = gtx.Dp(37)
	}
	gap := gtx.Dp(40)
	cs := th.Colors
	palette := [...]color.NRGBA{cs.Marks.BoundsCheck, cs.Dependencies[1], cs.Accent, cs.Dependencies[0]}
	cellText := func(rect image.Rectangle, value string, numeric bool) {
		defer op.Offset(rect.Min).Push(gtx.Ops).Pop()
		label := th.Label(value, 0.9)
		if numeric {
			label.Font.Weight = font.Bold
		} else if len(flow.Example) > 0 {
			label = th.Muted(value, 0.82)
		}
		if len(value) > 1 {
			label.TextSize = min(label.TextSize, unit.Sp(float32(rect.Dx()-1)/(float32(utf8.RuneCountInString(value))*0.66*gtx.Metric.PxPerSp)))
		}
		label.MaxLines = 1
		local := gtx
		local.Constraints = layout.Exact(rect.Size())
		layout.Center.Layout(local, label.Layout)
	}
	origins := make(map[analysis.Lane]int)
	draw := func(groups []analysis.LaneGroup, top int, source bool) {
		margin := min(gtx.Dp(7), width/12)
		space := width - margin*(len(groups)-1)
		for k, group := range groups {
			left := space*k/len(groups) + k*margin
			right := space*(k+1)/len(groups) + k*margin
			for i, lane := range group.Lanes {
				x := left + (right-left)*i/len(group.Lanes)
				end := left + (right-left)*(i+1)/len(group.Lanes)
				id := lane.Stream
				name := strconv.Itoa(lane.Index)
				if flow.BlockBytes > 0 {
					start := lane.Stream * flow.BlockBytes
					name = strconv.Itoa(start) + "–" + strconv.Itoa(start+flow.BlockBytes-1)
				} else if streams > 1 || len(flow.Results) > 0 {
					name = letters[id:id+1] + name
				} else {
					id = lane.Index % len(palette)
				}
				col := palette[id]
				center := (x + end) / 2
				if source {
					origins[lane] = center
				} else if len(flow.Results) > 0 {
					result := flow.Results[i]
					name, col = result.Label, cs.Accent
					for j, src := range result.Sources {
						dx := (2*j + 1 - len(result.Sources)) * min(gtx.Dp(5), (end-x)/(2*len(result.Sources)))
						laneArrow(gtx, image.Pt(origins[src], top-gap), image.Pt(center+dx, top), palette[src.Stream], cs.Sidebar)
					}
				} else {
					laneArrow(gtx, image.Pt(origins[lane], top-gap), image.Pt(center, top), col, cs.Sidebar)
				}
				rect := image.Rect(x+1, top, end-1, top+h)
				fill := col
				fill.A = 54
				paint.FillShape(gtx.Ops, fill, clip.UniformRRect(rect, gtx.Dp(3)).Op(gtx.Ops))
				if value, ok := flow.Example[lane]; ok {
					bottom := rect
					bottom.Min.Y = top + h/2
					rect.Max.Y = bottom.Min.Y
					cellText(bottom, value, true)
				}
				cellText(rect, name, false)
			}
		}
	}
	draw(flow.Inputs, 0, true)
	draw(flow.Outputs, h+gap, false)
	return layout.Dimensions{Size: image.Pt(width, 2*h+gap)}
}

func laneArrow(gtx layout.Context, start, end image.Point, col, bg color.NRGBA) {
	x, y := float32(start.X), float32(start.Y)
	tx, ty := float32(end.X), float32(end.Y)
	mid := (y + ty) / 2
	size := float32(gtx.Dp(5))
	var path clip.Path
	path.Begin(gtx.Ops)
	path.MoveTo(f32.Pt(x, y))
	path.CubeTo(f32.Pt(x, mid), f32.Pt(tx, mid), f32.Pt(tx, ty-size*0.7))
	line := path.End()
	// A narrow gap keeps crossing arrows distinct.
	paint.FillShape(gtx.Ops, bg, clip.Stroke{Path: line, Width: size * 0.8}.Op())
	paint.FillShape(gtx.Ops, col, clip.Stroke{Path: line, Width: size * 0.34}.Op())
	path.Begin(gtx.Ops)
	path.MoveTo(f32.Pt(tx, ty))
	path.LineTo(f32.Pt(tx-size*0.65, ty-size))
	path.LineTo(f32.Pt(tx+size*0.65, ty-size))
	path.Close()
	paint.FillShape(gtx.Ops, col, clip.Outline{Path: path.End()}.Op())
}

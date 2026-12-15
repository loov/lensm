package gui

import (
	"image"
	"image/color"

	"gioui.org/font"
	"gioui.org/io/semantic"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/widget"
	"gioui.org/widget/material"
)

// IconStrip is the narrow column of tool buttons at the window edge.
// Top buttons stack from the top, Bottom ones from the bottom.
type IconStrip struct {
	Theme  *Theme
	Top    []layout.Widget
	Bottom []layout.Widget
	// Scroll lets the top buttons scroll while the bottom ones stay put.
	Scroll *widget.List
	// Right puts the strip at the window's right edge, with its border
	// on the left.
	Right bool
}

func (s IconStrip) Layout(gtx layout.Context) layout.Dimensions {
	c := s.Theme.Colors
	size := image.Pt(gtx.Metric.Dp(40), gtx.Constraints.Max.Y)
	gtx.Constraints = layout.Exact(size)
	paint.FillShape(gtx.Ops, c.Sidebar, clip.Rect{Max: size}.Op())
	border, inset := clip.Rect{Min: image.Pt(size.X-gtx.Metric.Dp(1), 0), Max: size}, layout.Inset{Top: 6, Bottom: 6, Right: 1}
	if s.Right {
		border, inset = clip.Rect{Max: image.Pt(gtx.Metric.Dp(1), size.Y)}, layout.Inset{Top: 6, Bottom: 6, Left: 1}
	}
	paint.FillShape(gtx.Ops, c.Splitter, border.Op())

	stack := func(widgets []layout.Widget, scroll *widget.List) layout.Widget {
		return func(gtx layout.Context) layout.Dimensions {
			padding := layout.Inset{Top: 2, Bottom: 2}
			if scroll != nil {
				scroll.Axis = layout.Vertical
				list := material.List(s.Theme.Theme, scroll)
				s.Theme.StyleScrollbar(&list.ScrollbarStyle)
				list.AnchorStrategy = material.Overlay
				list.Track.MinorPadding, list.Indicator.MinorWidth = 1, 2
				gtx.Constraints.Min.X = gtx.Constraints.Max.X
				return list.Layout(gtx, len(widgets), func(gtx layout.Context, i int) layout.Dimensions {
					return layout.Center.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						return padding.Layout(gtx, widgets[i])
					})
				})
			}
			gtx.Constraints.Min.X = 0
			children := make([]layout.FlexChild, len(widgets))
			for i, w := range widgets {
				children[i] = layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return padding.Layout(gtx, w)
				})
			}
			return layout.Flex{Axis: layout.Vertical}.Layout(gtx, children...)
		}
	}
	return inset.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{Axis: layout.Vertical, Alignment: layout.Middle}.Layout(gtx,
			layout.Flexed(1, stack(s.Top, s.Scroll)),
			layout.Rigid(stack(s.Bottom, nil)),
		)
	})
}

// StripDivider separates related groups of tool buttons.
func (th *Theme) StripDivider(gtx layout.Context) layout.Dimensions {
	size := image.Pt(gtx.Dp(24), gtx.Dp(9))
	y := gtx.Dp(4)
	paint.FillShape(gtx.Ops, th.Colors.Splitter, clip.Rect(image.Rect(0, y, size.X, y+gtx.Dp(1))).Op())
	return layout.Dimensions{Size: size}
}

// ToolButton is a square icon button for an IconStrip. Selected tints
// it with the accent. With a Tip it shows Description on hover.
type ToolButton struct {
	Theme       *Theme
	Clickable   *widget.Clickable
	Tip         *Tooltip
	Icon        *widget.Icon
	Description string
	KeyHint     string
	Selected    bool
}

func (b ToolButton) Layout(gtx layout.Context) layout.Dimensions {
	if b.Tip != nil {
		return b.Tip.Layout(gtx, b.Theme, b.Description, b.layout)
	}
	return b.layout(gtx)
}

func (b ToolButton) layout(gtx layout.Context) layout.Dimensions {
	c := b.Theme.Colors
	dims := b.Clickable.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		semantic.Button.Add(gtx.Ops)
		semantic.DescriptionOp(b.Description).Add(gtx.Ops)
		size := image.Pt(gtx.Metric.Dp(30), gtx.Metric.Dp(30))
		var bg color.NRGBA
		fg := c.MutedText
		switch {
		case b.Selected:
			bg, fg = c.Selection, c.Accent
		case b.Clickable.Hovered():
			bg, fg = c.Hover, c.Text
		}
		if bg != (color.NRGBA{}) {
			paint.FillShape(gtx.Ops, bg, clip.UniformRRect(image.Rectangle{Max: size}, gtx.Metric.Dp(6)).Op(gtx.Ops))
		}
		icon := gtx.Metric.Dp(18)
		at := (size.X - icon) / 2
		trans := op.Offset(image.Pt(at, at)).Push(gtx.Ops)
		gtx.Constraints = layout.Exact(image.Pt(icon, icon))
		b.Icon.Layout(gtx, fg)
		trans.Pop()
		return layout.Dimensions{Size: size}
	})
	if b.KeyHint != "" {
		offset := op.Offset(image.Pt(dims.Size.X-gtx.Dp(10), -gtx.Dp(2))).Push(gtx.Ops)
		keyBadge(gtx, b.Theme, b.KeyHint, gtx.Dp(14))
		offset.Pop()
	}
	return dims
}

// keyBadge overlays a single key without changing the control's size.
func keyBadge(gtx layout.Context, th *Theme, key string, side int) layout.Dimensions {
	size := image.Pt(side, side)
	paint.FillShape(gtx.Ops, th.Colors.Accent, clip.UniformRRect(image.Rectangle{Max: size}, gtx.Dp(4)).Op(gtx.Ops))
	gtx.Constraints = layout.Exact(size)
	label := th.Label(key, 1)
	label.TextSize = 11
	label.Font.Weight = font.SemiBold
	label.Color = th.Colors.AccentText
	return layout.Center.Layout(gtx, label.Layout)
}

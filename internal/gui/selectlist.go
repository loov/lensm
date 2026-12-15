package gui

import (
	"image"
	"image/color"

	"gioui.org/f32"
	"gioui.org/io/event"
	"gioui.org/io/key"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/widget"
	"gioui.org/widget/material"
)

// NewVerticalSelectList creates a new select list.
func NewVerticalSelectList() SelectList {
	return SelectList{
		Hovered: -1,
		List: widget.List{
			List: layout.List{
				Axis: layout.Vertical,
			},
		},
	}
}

// SelectList draws a list where items can be selected.
type SelectList struct {
	widget.List

	Selected int
	Hovered  int

	// activated is set by Enter on the selected row, see Activated.
	activated bool
}

// Activated reports whether Enter was pressed on the selected row since
// the last call.
func (list *SelectList) Activated() bool {
	activated := list.activated
	list.activated = false
	return activated
}

// Layout draws the list.
func (list *SelectList) Layout(th *Theme, gtx layout.Context, length int, element layout.ListElement) layout.Dimensions {
	{
		size := gtx.Constraints.Max
		gtx.Constraints = layout.Exact(size)
		defer clip.Rect{Max: size}.Push(gtx.Ops).Pop()

		event.Op(gtx.Ops, list)

		changed := false
		grabbed := false

		// Follow the text size, which settings can change at any time.
		itemHeight := gtx.Metric.Sp(th.TextSize) + gtx.Metric.Dp(8)

		pointerClicked := false
		pointerHovered := false
		pointerPosition := f32.Point{}
		for {
			ev, ok := gtx.Event(
				key.Filter{Focus: list, Name: key.NameReturn},
				key.FocusFilter{Target: list},
				key.Filter{Focus: list, Name: key.NameUpArrow},
				key.Filter{Focus: list, Name: key.NameDownArrow},
				key.Filter{Focus: list, Name: key.NameHome},
				key.Filter{Focus: list, Name: key.NameEnd},
				key.Filter{Focus: list, Name: key.NamePageUp},
				key.Filter{Focus: list, Name: key.NamePageDown},
				pointer.Filter{
					Target: list,
					Kinds:  pointer.Press | pointer.Move,
				},
			)
			if !ok {
				break
			}

			switch ev := ev.(type) {
			case key.Event:
				if ev.State == key.Press {
					offset := 0
					switch ev.Name {
					case key.NameHome:
						offset = -length
					case key.NameEnd:
						offset = length
					case key.NameUpArrow:
						offset = -1
					case key.NameDownArrow:
						offset = 1
					case key.NamePageUp:
						offset = -list.List.Position.Count
					case key.NamePageDown:
						offset = list.List.Position.Count
					case key.NameReturn:
						list.activated = list.Selected >= 0
					}

					if offset != 0 {
						target := max(list.Selected+offset, 0)
						if target >= length {
							target = length - 1
						}
						if list.Selected != target {
							list.Selected = target
							changed = true
						}
					}

					// if we get input and don't have a focus, then grab it
					if !gtx.Focused(list) {
						gtx.Execute(op.InvalidateCmd{})
					}
				}

			case pointer.Event:
				switch ev.Kind {
				case pointer.Press:
					if !gtx.Focused(list) && !grabbed {
						grabbed = true
						gtx.Execute(key.FocusCmd{Tag: list})
					}
					pointerClicked = true
					pointerPosition = ev.Position
				case pointer.Move:
					pointerHovered = true
					pointerPosition = ev.Position
				case pointer.Cancel:
					list.Hovered = -1
				}
			}
		}

		if pointerClicked || pointerHovered {
			// TODO: make this independent of fixed item height
			clientClickY := list.Position.First*itemHeight + list.Position.Offset + int(pointerPosition.Y)
			target := clientClickY / itemHeight
			if 0 <= target && target < length {
				if pointerClicked && list.Selected != target {
					list.Selected = target
				}
				if pointerHovered && list.Hovered != target {
					list.Hovered = target
				}
			}
		}

		if changed {
			pos := &list.List.Position
			switch {
			case list.Selected < pos.First+1:
				list.List.Position = layout.Position{First: list.Selected - 1}
			case pos.First+pos.Count-1 <= list.Selected:
				list.List.Position = layout.Position{First: list.Selected - pos.Count + 2}
			}
		}

		style := material.List(th.Theme, &list.List)
		th.StyleScrollbar(&style.ScrollbarStyle)
		style.AnchorStrategy = material.Overlay
		return style.Layout(gtx, length,
			func(gtx layout.Context, index int) layout.Dimensions {
				gtx.Constraints = layout.Exact(image.Point{
					X: gtx.Constraints.Max.X,
					Y: itemHeight,
				})
				return element(gtx, index)
			})
	}
}

// NameListItem draws a qualified name with its package path dimmed,
// reacting to hover and selection.
func NameListItem(th *Theme, state *SelectList, item func(int) string) layout.ListElement {
	return nameListItem(th, state, item, nil)
}

func nameListItem(th *Theme, state *SelectList, item, value func(int) string) layout.ListElement {
	return func(gtx layout.Context, index int) layout.Dimensions {
		defer clip.Rect{Max: gtx.Constraints.Max}.Push(gtx.Ops).Pop()

		c := th.Colors
		var bg color.NRGBA
		fg, muted := c.Text, c.MutedText
		switch {
		case state.Selected == index && gtx.Focused(state):
			bg, fg, muted = c.Accent, c.AccentText, c.AccentText
			muted.A = 0xc0
		case state.Selected == index:
			bg = c.Selection
		case state.Hovered == index:
			bg = c.Hover
		}
		side := gtx.Metric.Dp(8)
		if bg != (color.NRGBA{}) {
			rect := image.Rect(side, 0, gtx.Constraints.Max.X-side, gtx.Constraints.Max.Y)
			paint.FillShape(gtx.Ops, bg, clip.UniformRRect(rect, gtx.Metric.Dp(6)).Op(gtx.Ops))
		}
		pkg, name := SplitPackage(ShortName(item(index)))
		return layout.Inset{Left: 16, Right: 16}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			return Start(gtx, func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Alignment: layout.Baseline}.Layout(gtx,
					layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
						return layout.Flex{Alignment: layout.Baseline}.Layout(gtx,
							layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								if pkg == "" {
									return layout.Dimensions{}
								}
								if value != nil {
									// A ranked row also needs room for the name and value.
									gtx.Constraints.Max.X = max(gtx.Constraints.Max.X-gtx.Dp(64), 0)
								}
								label := th.Label(pkg, 0.92)
								label.Color, label.MaxLines = muted, 1
								return label.Layout(gtx)
							}),
							layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
								label := th.Label(name, 0.92)
								label.Color, label.MaxLines = fg, 1
								return label.Layout(gtx)
							}),
						)
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						if value == nil {
							return layout.Dimensions{}
						}
						v := value(index)
						if v == "" {
							return layout.Dimensions{}
						}
						label := th.Label(v, 0.88)
						label.Color, label.MaxLines = fg, 1
						return layout.Inset{Left: 6}.Layout(gtx, label.Layout)
					}),
				)
			})
		})
	}
}

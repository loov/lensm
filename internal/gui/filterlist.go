package gui

import (
	"fmt"
	"regexp"
	"slices"
	"strings"

	"gioui.org/io/key"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/widget"
)

type FilterListItem interface {
	comparable
	Name() string
}

// FilterList lists symbols for filtering and selection.
type FilterList[T FilterListItem] struct {
	All []T
	// lower holds the names of All in lower case, for plain filters.
	lower       []string
	Filter      widget.Editor
	FilterError string
	Filtered    []T

	// Keep matches in file order so changing the sort also works
	// while an invalid regexp leaves the last results on screen.
	matches        []bool
	order, indices []int
	// Value supplies a right-aligned label by original item index.
	Value func(int) string

	SelectedItem T

	List SelectList
}

// NewFilterList creates an empty list.
func NewFilterList[T FilterListItem]() *FilterList[T] {
	ui := &FilterList[T]{}
	ui.Filter.SingleLine = true
	ui.Filter.Submit = true
	ui.List = NewVerticalSelectList()
	return ui
}

// SelectIndex selects the specified item.
func (ui *FilterList[T]) SelectIndex(index int) {
	if index < 0 || index >= len(ui.Filtered) {
		return
	}

	ui.List.Selected = index

	ui.SelectedItem = ui.Filtered[index]
}

// SelectItem retains the exact item even when hidden by the filter.
func (ui *FilterList[T]) SelectItem(item T) {
	ui.SelectedItem = item
	ui.List.Selected = slices.Index(ui.Filtered, item)
}

// SetItems updates the full list.
func (ui *FilterList[T]) SetItems(all []T) {
	ui.All = all
	// An invalid regexp keeps the last results only within the same file.
	ui.Filtered = nil
	ui.indices, ui.order, ui.Value = nil, nil, nil
	ui.List.Selected = -1
	ui.matches = make([]bool, len(all))
	var zero T
	ui.SelectedItem = zero
	ui.lower = make([]string, len(all))
	for i, item := range all {
		ui.lower[i] = strings.ToLower(item.Name())
	}
	ui.updateFiltered()
	if ui.List.Selected == -1 && len(ui.Filtered) > 0 {
		ui.SelectIndex(0)
	}
}

// SetFilter sets the filter.
func (ui *FilterList[T]) SetFilter(filter string) {
	ui.Filter.SetText(filter)
	ui.updateFiltered()
}

// updateFiltered updates the filtered list from the unfiltered content.
func (ui *FilterList[T]) updateFiltered() {
	filter := ui.Filter.Text()
	ui.FilterError = ""
	// Most filters are plain text. A substring search over names
	// lowercased once is about 13x faster than (?i) matching, which ran
	// 60 ms per keystroke on a binary with 66k functions.
	if regexp.QuoteMeta(filter) == filter {
		filter = strings.ToLower(filter)
		for i, name := range ui.lower {
			ui.matches[i] = strings.Contains(name, filter)
		}
	} else {
		rx, err := regexp.Compile("(?i)" + filter)
		if err != nil {
			ui.FilterError = err.Error()
			return
		}
		for i, item := range ui.All {
			ui.matches[i] = rx.MatchString(item.Name())
		}
	}
	ui.refresh()
}

// SetOrder displays a permutation of All, or the original order for nil.
func (ui *FilterList[T]) SetOrder(order []int) {
	ui.order = order
	ui.List.Position = layout.Position{}
	ui.List.Hovered = -1
	ui.refresh()
}

func (ui *FilterList[T]) refresh() {
	ui.Filtered = ui.Filtered[:0]
	ui.indices = ui.indices[:0]
	for i := range ui.All {
		if ui.order != nil {
			i = ui.order[i]
		}
		if ui.matches[i] {
			ui.indices = append(ui.indices, i)
			ui.Filtered = append(ui.Filtered, ui.All[i])
		}
	}
	ui.SelectItem(ui.SelectedItem)
}

// SelectedIndex returns the original index of the selected result.
func (ui *FilterList[T]) SelectedIndex() int {
	if i := ui.List.Selected; i >= 0 && i < len(ui.indices) {
		return ui.indices[i]
	}
	return -1
}

// Layout draws the list.
func (ui *FilterList[T]) Layout(th *Theme, gtx layout.Context) layout.Dimensions {
	paint.FillShape(gtx.Ops, th.Colors.Sidebar, clip.Rect{Max: gtx.Constraints.Min}.Op())

	// The list consumes movement and Enter during its layout.
	defer func() { ui.SelectIndex(ui.List.Selected) }()

	changed := false
	for {
		ev, ok := ui.Filter.Update(gtx)
		if !ok {
			break
		}
		switch ev.(type) {
		case widget.ChangeEvent:
			changed = true
		case widget.SubmitEvent:
			// Enter moves on to the matches.
			gtx.Execute(key.FocusCmd{Tag: &ui.List})
		}
	}
	for {
		ev, ok := gtx.Event(key.Filter{Focus: &ui.Filter, Name: key.NameDownArrow})
		if !ok {
			break
		}
		if ev, ok := ev.(key.Event); ok && ev.State == key.Press {
			gtx.Execute(key.FocusCmd{Tag: &ui.List})
		}
	}

	if changed {
		ui.updateFiltered()
		gtx.Execute(op.InvalidateCmd{})
	}

	return layout.Flex{
		Axis: layout.Vertical,
	}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layout.UniformInset(10).Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				gtx.Constraints.Min.X = gtx.Constraints.Max.X
				return SearchField(gtx, th, gtx.Focused(&ui.Filter), Editor(th, &ui.Filter, "Filter functions"))
			})
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			if ui.FilterError == "" {
				return layout.Dimensions{}
			}
			return layout.Inset{Left: 10, Right: 10, Bottom: 6}.Layout(gtx, th.ErrorLabel(ui.FilterError, 0.85).Layout)
		}),
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			name := func(i int) string { return ui.Filtered[i].Name() }
			var value func(int) string
			if ui.Value != nil {
				value = func(i int) string { return ui.Value(ui.indices[i]) }
			}
			return ui.List.Layout(th, gtx, len(ui.Filtered), nameListItem(th, &ui.List, name, value))
		}),
	)
}

// CountText says how many items the filter shows.
func (ui *FilterList[T]) CountText() string {
	if len(ui.Filtered) == len(ui.All) {
		return fmt.Sprintf("%d functions", len(ui.All))
	}
	return fmt.Sprintf("%d of %d functions", len(ui.Filtered), len(ui.All))
}

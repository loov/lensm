package sidebar

import (
	"cmp"
	"fmt"
	"slices"

	"gioui.org/io/key"
	"gioui.org/layout"

	"loov.dev/lensm/internal/codeview"
	"loov.dev/lensm/internal/disasm"
	"loov.dev/lensm/internal/gui"
	"loov.dev/lensm/internal/pprof"
)

type Functions struct {
	Sort    gui.Select
	tip     gui.Tooltip
	SortKey int
	order   functionOrder
}

type FunctionsStyle struct {
	*Functions
	Funcs       *gui.FilterList[disasm.Func]
	Theme       *gui.Theme
	Index       *disasm.Index
	IndexError  error
	Profile     *pprof.Profile
	ProfileFlat []int64
	Loaded      bool
	Shortcut    string
}

const (
	SortName = iota
	SortSize
	SortFirstMark
	SortProfile = SortFirstMark + len(codeview.MarkTitles)
)

// functionOrder identifies the data behind the current sort. The
// asynchronous index and the profile can change independently.
type functionOrder struct {
	key     int
	index   *disasm.Index
	profile *pprof.Profile
}

func (ui FunctionsStyle) functionSortKeys() []string {
	keys := append([]string{"Name", "Size"}, codeview.MarkTitles[:]...)
	if ui.Profile != nil {
		keys = append(keys, "Profile")
	}
	return keys
}

func (ui FunctionsStyle) SortFunctions() {
	order := functionOrder{key: ui.SortKey}
	switch order.key {
	case SortName:
	case SortProfile:
		order.profile = ui.Profile
		if order.profile == nil {
			order.key = SortName
		}
	default:
		order.index = ui.Index
		if order.index == nil {
			order.key = SortName
		}
	}
	if ui.order == order {
		return
	}
	ui.order = order
	ui.Funcs.Value = nil
	if order.key == SortName {
		ui.Funcs.SetOrder(nil)
		return
	}

	// Sort file indices once, then apply the search to that order.
	// Keep zeroes so every function stays reachable.
	indices := make([]int, len(ui.Funcs.All))
	for i := range indices {
		indices[i] = i
	}
	var compare func(a, b int) int
	switch order.key {
	case SortProfile:
		compare = func(a, b int) int { return cmp.Compare(ui.ProfileFlat[b], ui.ProfileFlat[a]) }
		ui.Funcs.Value = func(i int) string {
			if ui.ProfileFlat[i] == 0 {
				return "0%"
			}
			return pprof.Percent(ui.ProfileFlat[i], ui.Profile.Total)
		}
	case SortSize:
		compare = func(a, b int) int { return cmp.Compare(ui.Index.Stats[b].Size, ui.Index.Stats[a].Size) }
		stats := ui.Index.Stats
		ui.Funcs.Value = func(i int) string { return fmt.Sprintf("%d B", stats[i].Size) }
	default:
		m := order.key - SortFirstMark
		compare = func(a, b int) int { return cmp.Compare(ui.Index.Stats[b].Marks[m], ui.Index.Stats[a].Marks[m]) }
		stats := ui.Index.Stats
		ui.Funcs.Value = func(i int) string { return fmt.Sprint(stats[i].Marks[m]) }
	}
	slices.SortStableFunc(indices, compare)
	ui.Funcs.SetOrder(indices)
}

func (ui FunctionsStyle) functionSummary(i int) string {
	s := ui.Index.Stats[i]
	detail := fmt.Sprintf("%d B", s.Size)
	for m, n := range s.Marks {
		if n > 0 {
			detail += fmt.Sprintf("  %d %s", n, disasm.Marks[m])
		}
	}
	if ui.Profile != nil && ui.ProfileFlat[i] > 0 {
		detail += "  " + percentOf(ui.ProfileFlat[i], ui.Profile.Total)
	}
	return detail
}

func (ui FunctionsStyle) Layout(gtx layout.Context) layout.Dimensions {
	keys := ui.functionSortKeys()
	if ui.SortKey >= len(keys) {
		ui.SortKey = SortName
	}
	wasOpen := ui.Sort.Menu.Open
	if i, ok := ui.Sort.UpdateNumbered(gtx, ui.SortKey, len(keys)); ok {
		ui.SortKey = i
	}
	if !wasOpen && ui.Sort.Menu.Open {
		// Keep the digits for the popup out of a focused text editor.
		gtx.Execute(key.FocusCmd{Tag: &ui.Funcs.List})
	}
	ui.SortFunctions()
	th := ui.Theme
	sortBy := func(gtx layout.Context) layout.Dimensions {
		ui.Sort.Menu.MaxHeight = max(1, gtx.Constraints.Max.Y-gtx.Dp(60))
		return layout.Inset{Left: 8}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			return ui.tip.Layout(gtx, th, "Sort by  "+ui.Shortcut, func(gtx layout.Context) layout.Dimensions {
				return ui.Sort.Layout(gtx, th, keys, ui.SortKey)
			})
		})
	}
	title := "SORT BY"
	if gtx.Constraints.Max.X < gtx.Metric.Dp(150) {
		title = "SORT"
	}
	return gui.PanelFrame{Theme: th, Title: title, Action: sortBy}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
			layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
				return ui.Funcs.Layout(th, gtx)
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				if ui.SortKey == SortName || !ui.Loaded {
					return layout.Dimensions{}
				}
				msg := ""
				if ui.Index == nil && ui.SortKey != SortProfile {
					msg = "Scanning functions..."
					if ui.IndexError != nil {
						msg = ui.IndexError.Error()
					}
				} else if i := ui.Funcs.SelectedIndex(); i >= 0 && ui.Index != nil {
					msg = ui.Funcs.All[i].Name() + "\n" + ui.functionSummary(i)
				}
				if msg == "" {
					return layout.Dimensions{}
				}
				label := th.Muted(msg, 0.9)
				label.MaxLines = 4
				gtx.Constraints.Max.Y /= 3
				return layout.Inset{Top: 8, Bottom: 8, Left: 16, Right: 16}.Layout(gtx, label.Layout)
			}),
		)
	})
}

// percentOf spells v as a share of total.
func percentOf(v, total int64) string {
	if total <= 0 {
		return ""
	}
	return fmt.Sprintf("%.1f%% samples", 100*float64(v)/float64(total))
}

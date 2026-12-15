package main

import (
	"cmp"
	"fmt"
	"slices"
	"strings"

	"gioui.org/io/key"
	"gioui.org/layout"
	"gioui.org/op"

	"loov.dev/lensm/internal/codeview"
	"loov.dev/lensm/internal/disasm"
	"loov.dev/lensm/internal/gui"
	"loov.dev/lensm/internal/pprof"
)

type indexResult struct {
	file  *disasm.Shared
	index *disasm.Index
}

// startIndex scans the loaded file for callers and stats on its own
// goroutine, as it disassembles every function.
func (ui *FileUI) startIndex() {
	ui.Index = nil
	file := ui.File
	if ui.indexResults == nil {
		ui.Index = file.Index()
		return
	}
	held := file.Acquire()
	results, exited := ui.indexResults, ui.exited
	go func() {
		defer held.Close()
		index := held.Index()
		select {
		case results <- indexResult{file, index}:
		case <-exited:
		}
	}()
}

// setIndex installs a scan unless another file loaded since.
func (ui *FileUI) setIndex(res indexResult) {
	if res.file == ui.File {
		ui.Index = res.index
	}
}

// layoutCallsPanel shares the function selection between the static
// callers and the edges observed in the profile.
func (ui *FileUI) layoutCallsPanel(gtx layout.Context) layout.Dimensions {
	if ui.callersView.Update(gtx) {
		ui.graphView.Value = false
	}
	if ui.graphView.Update(gtx) {
		ui.graphView.Value = true
	}
	ui.callersView.Value = !ui.graphView.Value
	views := gui.Segmented{Theme: ui.Theme, Segments: []gui.Segment{
		{Label: "Callers", Value: &ui.callersView},
		{Label: "Graph", Value: &ui.graphView},
	}}
	body := ui.layoutCallers
	if ui.graphView.Value {
		body = ui.graphStyle().LayoutCalls
	}
	return gui.PanelFrame{Theme: ui.Theme, Title: "CALLS", Action: views.Layout}.Layout(gtx, body)
}

// layoutCallers lists the functions that call the open one.
func (ui *FileUI) layoutCallers(gtx layout.Context) layout.Dimensions {
	th := ui.Theme
	tab := ui.activeTab()
	var callers []string
	if tab != nil && ui.Index != nil {
		callers = ui.Index.Callers[tab.Name]
	}
	// With a profile the callers that spend the most through the open
	// function come first.
	var sent func(caller string) int64
	if ui.Profile != nil && tab != nil {
		sent = func(caller string) int64 { return ui.Profile.Edges[pprof.Edge{Caller: caller, Callee: tab.Name}] }
		callers = slices.Clone(callers)
		slices.SortStableFunc(callers, func(a, b string) int { return cmp.Compare(sent(b), sent(a)) })
	}
	if i, ok := ui.CallersList.Clicked(gtx); ok && i < len(callers) {
		ui.openTab(ui.findFunc(callers[i]), true)
		gtx.Execute(op.InvalidateCmd{})
	}
	var empty string
	switch {
	case tab == nil:
		empty = "Open a function to see what calls it."
	case ui.Index == nil && ui.File != nil:
		empty = "Looking for callers..."
	case len(callers) == 0:
		empty = "No function calls this one directly."
	}
	if empty != "" {
		return gui.PanelNote(th, empty)(gtx)
	}
	return ui.CallersList.Layout(gtx, th, len(callers), -1, func(i int) (string, string) {
		pkg, name := gui.SplitPackage(callers[i])
		detail := strings.TrimSuffix(pkg, ".")
		if sent != nil {
			if v := sent(callers[i]); v > 0 {
				detail += "  " + percentOf(v, ui.Profile.Total)
			}
		}
		return name, detail
	})
}

const (
	sortName = iota
	sortSize
	sortFirstMark
	sortProfile = sortFirstMark + len(codeview.MarkTitles)
)

// functionOrder identifies the data behind the current sort. The
// asynchronous index and the profile can change independently.
type functionOrder struct {
	key     int
	index   *disasm.Index
	profile *pprof.Profile
}

func (ui *FileUI) functionSortKeys() []string {
	keys := append([]string{"Name", "Size"}, codeview.MarkTitles[:]...)
	if ui.Profile != nil {
		keys = append(keys, "Profile")
	}
	return keys
}

func (ui *FileUI) sortFunctions() {
	order := functionOrder{key: ui.funcSortKey}
	switch order.key {
	case sortName:
	case sortProfile:
		order.profile = ui.Profile
		if order.profile == nil {
			order.key = sortName
		}
	default:
		order.index = ui.Index
		if order.index == nil {
			order.key = sortName
		}
	}
	if ui.funcOrder == order {
		return
	}
	ui.funcOrder = order
	ui.Funcs.Value = nil
	if order.key == sortName {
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
	case sortProfile:
		compare = func(a, b int) int { return cmp.Compare(ui.ProfileFlat[b], ui.ProfileFlat[a]) }
		ui.Funcs.Value = func(i int) string {
			if ui.ProfileFlat[i] == 0 {
				return "0%"
			}
			return pprof.Percent(ui.ProfileFlat[i], ui.Profile.Total)
		}
	case sortSize:
		compare = func(a, b int) int { return cmp.Compare(ui.Index.Stats[b].Size, ui.Index.Stats[a].Size) }
		ui.Funcs.Value = func(i int) string { return fmt.Sprintf("%d B", ui.Index.Stats[i].Size) }
	default:
		m := order.key - sortFirstMark
		compare = func(a, b int) int { return cmp.Compare(ui.Index.Stats[b].Marks[m], ui.Index.Stats[a].Marks[m]) }
		ui.Funcs.Value = func(i int) string { return fmt.Sprint(ui.Index.Stats[i].Marks[m]) }
	}
	slices.SortStableFunc(indices, compare)
	ui.Funcs.SetOrder(indices)
}

func (ui *FileUI) functionSummary(i int) string {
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

func (ui *FileUI) layoutFunctionsPanel(gtx layout.Context) layout.Dimensions {
	keys := ui.functionSortKeys()
	if ui.funcSortKey >= len(keys) {
		ui.funcSortKey = sortName
	}
	if ui.QuickOpen.Open || ui.Shortcuts.Open || ui.SettingsDialog.open || ui.examples.open {
		ui.funcSort.Menu.Open = false
	}
	wasOpen := ui.funcSort.Menu.Open
	if i, ok := ui.funcSort.UpdateNumbered(gtx, ui.funcSortKey, len(keys)); ok {
		ui.funcSortKey = i
	}
	if !wasOpen && ui.funcSort.Menu.Open {
		// Keep the digits for the popup out of a focused text editor.
		gtx.Execute(key.FocusCmd{Tag: &ui.Funcs.List})
	}
	ui.sortFunctions()
	th := ui.Theme
	ui.funcSort.KeyHint = ""
	if ui.showShortcutHints() {
		ui.funcSort.KeyHint = "S"
	}
	sortBy := func(gtx layout.Context) layout.Dimensions {
		ui.funcSort.Menu.MaxHeight = max(1, gtx.Constraints.Max.Y-gtx.Dp(60))
		return layout.Inset{Left: 8}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			return ui.funcSortTip.Layout(gtx, th, "Sort by  "+commandShortcut(menuSort), func(gtx layout.Context) layout.Dimensions {
				return ui.funcSort.Layout(gtx, th, keys, ui.funcSortKey)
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
				if ui.funcSortKey == sortName || ui.File == nil {
					return layout.Dimensions{}
				}
				msg := ""
				if ui.Index == nil && ui.funcSortKey != sortProfile {
					msg = "Scanning functions..."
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

package sidebar

import (
	"cmp"
	"slices"
	"strings"

	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/widget"

	"loov.dev/lensm/internal/disasm"
	"loov.dev/lensm/internal/graphs"
	"loov.dev/lensm/internal/gui"
	"loov.dev/lensm/internal/pprof"
)

type Calls struct {
	list           gui.ClickList
	Callers, Graph widget.Bool
}

type CallsStyle struct {
	*Calls
	graphs.Style
	Index  *disasm.Index
	Loaded bool
}

// Layout shares the function selection between the static
// callers and the edges observed in the profile.
func (ui CallsStyle) Layout(gtx layout.Context) layout.Dimensions {
	if ui.Callers.Update(gtx) {
		ui.Graph.Value = false
	}
	if ui.Graph.Update(gtx) {
		ui.Graph.Value = true
	}
	ui.Callers.Value = !ui.Graph.Value
	views := gui.Segmented{Theme: ui.Theme, Segments: []gui.Segment{
		{Label: "Callers", Value: &ui.Callers},
		{Label: "Graph", Value: &ui.Graph},
	}}
	body := ui.layoutCallers
	if ui.Graph.Value {
		body = ui.Style.LayoutCalls
	}
	return gui.PanelFrame{Theme: ui.Theme, Title: "CALLS", Action: views.Layout}.Layout(gtx, body)
}

// layoutCallers lists the functions that call the open one.
func (ui CallsStyle) layoutCallers(gtx layout.Context) layout.Dimensions {
	th := ui.Theme

	var callers []string
	if ui.Focus != "" && ui.Index != nil {
		callers = ui.Index.Callers[ui.Focus]
	}
	// With a profile the callers that spend the most through the open
	// function come first.
	var sent func(caller string) int64
	if ui.Profile != nil && ui.Focus != "" {
		sent = func(caller string) int64 { return ui.Profile.Edges[pprof.Edge{Caller: caller, Callee: ui.Focus}] }
		callers = slices.Clone(callers)
		slices.SortStableFunc(callers, func(a, b string) int { return cmp.Compare(sent(b), sent(a)) })
	}
	if i, ok := ui.list.Clicked(gtx); ok && i < len(callers) {
		ui.Open(callers[i])
		gtx.Execute(op.InvalidateCmd{})
	}
	var empty string
	switch {
	case ui.Focus == "":
		empty = "Open a function to see what calls it."
	case ui.Index == nil && ui.Loaded:
		empty = "Looking for callers..."
	case len(callers) == 0:
		empty = "No function calls this one directly."
	}
	if empty != "" {
		return gui.PanelNote(th, empty)(gtx)
	}
	return ui.list.Layout(gtx, th, len(callers), -1, func(i int) (string, string) {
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

package sidebar

import (
	"cmp"
	"fmt"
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
	Index      *disasm.Index
	IndexError error
	Body       disasm.FuncRef
	OpenBody   func(disasm.FuncRef)
	Loaded     bool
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

	var callers []disasm.FuncRef
	if ui.Focus != "" && ui.Index != nil {
		callers = ui.Index.Callers[ui.Body]
	}
	// With a profile the callers that spend the most through the open
	// function come first.
	var sent func(caller disasm.FuncRef) int64
	if ui.Profile != nil && ui.Focus != "" {
		callee := ui.Profile.LabelFor(ui.Body)
		sent = func(caller disasm.FuncRef) int64 {
			return ui.Profile.Edges[pprof.Edge{Caller: ui.Profile.LabelFor(caller), Callee: callee}]
		}
		callers = slices.Clone(callers)
		slices.SortStableFunc(callers, func(a, b disasm.FuncRef) int { return cmp.Compare(sent(b), sent(a)) })
	}
	if i, ok := ui.list.Clicked(gtx); ok && i < len(callers) {
		ui.OpenBody(callers[i])
		gtx.Execute(op.InvalidateCmd{})
	}
	var empty string
	switch {
	case ui.Focus == "":
		empty = "Open a function to see what calls it."
	case ui.IndexError != nil:
		empty = ui.IndexError.Error()
	case ui.Index == nil && ui.Loaded:
		empty = "Looking for callers..."
	case len(callers) == 0:
		empty = "No function calls this one directly."
	}
	if empty != "" {
		return gui.PanelNote(th, empty)(gtx)
	}
	return ui.list.Layout(gtx, th, len(callers), -1, func(i int) (string, string) {
		pkg, name := gui.SplitPackage(callers[i].Name)
		detail := strings.TrimSuffix(pkg, ".")
		if ui.Profile != nil && ui.Profile.LabelFor(callers[i]) != callers[i].Name ||
			i > 0 && callers[i-1].Name == callers[i].Name ||
			i+1 < len(callers) && callers[i+1].Name == callers[i].Name {
			detail += fmt.Sprintf("  %#x", callers[i].Entry)
		}
		if sent != nil {
			if v := sent(callers[i]); v > 0 {
				detail += "  " + percentOf(v, ui.Profile.Total)
			}
		}
		return name, detail
	})
}

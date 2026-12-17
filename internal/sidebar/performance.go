package sidebar

import (
	"fmt"
	"path/filepath"
	"slices"

	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/widget"

	"loov.dev/lensm/internal/analysis"
	"loov.dev/lensm/internal/codeview"
	"loov.dev/lensm/internal/comments"
	"loov.dev/lensm/internal/disasm"
	"loov.dev/lensm/internal/gui"
	"loov.dev/lensm/internal/pprof"
)

type Performance struct {
	MarkToggles  [len(codeview.MarkTitles)]widget.Bool
	NoteToggles  [len(codeview.NoteTitles)]widget.Bool
	filterButton widget.Clickable
	ShowFilters  bool
	MarkedOnly   widget.Bool
	filterList   widget.List
	observations observationPanel
}
type PerformanceStyle struct {
	*Performance
	Listing
	CPU         string
	HiddenMarks disasm.Mark
	HiddenNotes disasm.NoteKind
	Change      func(disasm.Mark, disasm.NoteKind)
	Inspect     func(row int)
}

type observationPanel struct {
	filter  analysis.PerformanceFilter
	code    *disasm.Code
	profile *pprof.Profile
	cpu     string
	rows    []analysis.Observation
	list    gui.ClickList
	inspect widget.Clickable
}

// update only examines the open function. A new tab, profile or reference
// processor invalidates both the ranking and the old list's click targets.
func (p *observationPanel) update(fn *analysis.Function, profile *pprof.Profile, cpu string, filter analysis.PerformanceFilter) {
	code := fn.Code()
	if p.code == code && p.profile == profile && p.cpu == cpu && p.filter == filter {
		return
	}
	*p = observationPanel{code: code, profile: profile, cpu: cpu, filter: filter}
	p.rows = fn.Observations(profile, cpu, filter)
}

func (p *observationPanel) label(i int) (string, string) {
	o := p.rows[i]
	ix := p.code.Insts[o.Row]
	where := comments.FormatPC(ix.PC)
	if ix.File != "" && ix.Line > 0 {
		where = fmt.Sprintf("%s:%d · %s", filepath.Base(ix.File), ix.Line, where)
	}
	if o.Weight() > 0 && p.profile.Total > 0 {
		place := "here"
		if o.Below > o.Flat {
			place = "in callees"
		}
		share := pprof.Percent(o.Weight(), p.profile.Total)
		return o.Title + " · " + share + " " + place, ix.Text + "\n" + where
	}
	return o.Title, ix.Text + "\n" + where
}

func (ui PerformanceStyle) Layout(gtx layout.Context) layout.Dimensions {
	if ui.filterButton.Clicked(gtx) {
		ui.ShowFilters = !ui.ShowFilters
	}
	label := "Filters"
	if ui.HiddenMarks != 0 || ui.MarkedOnly.Value {
		label = "Filtered"
	}
	button := gui.Button{Theme: ui.Theme, Clickable: &ui.filterButton, Text: label, Primary: ui.ShowFilters}
	return gui.PanelFrame{Theme: ui.Theme, Title: "PERFORMANCE", Action: button.Layout}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
			layout.Rigid(ui.layoutPerformanceFilters),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				if !ui.ShowFilters {
					return layout.Dimensions{}
				}
				return layout.Inset{Top: 8, Bottom: 8}.Layout(gtx, gui.HorizontalLine{Height: 1, Color: ui.Theme.Colors.Divider}.Layout)
			}),
			layout.Flexed(1, ui.layoutObservations),
		)
	})
}

func (ui PerformanceStyle) layoutObservations(gtx layout.Context) layout.Dimensions {
	th := ui.Theme
	code := ui.Code
	if code == nil || !code.Loaded() {
		return gui.PanelNote(th, "Open a function to inspect its instructions.")(gtx)
	}
	if ui.Comparing {
		return gui.PanelNote(th, "Stop comparing builds to inspect individual instructions.")(gtx)
	}
	p := &ui.observations
	filter := analysis.PerformanceFilter{Hidden: ui.HiddenMarks, MarkedOnly: ui.MarkedOnly.Value}
	p.update(code.Analysis(), ui.Profile, ui.CPU, filter)
	if len(p.rows) == 0 {
		if filter != (analysis.PerformanceFilter{}) {
			return gui.PanelNote(th, "No matching instructions. Check the filters.")(gtx)
		}
		return gui.PanelNote(th, "No candidates in this function. Try a profile from a representative run.")(gtx)
	}
	if i, ok := p.list.Clicked(gtx); ok && i < len(p.rows) {
		ui.Reveal(p.rows[i].Row, -1)
		gtx.Execute(op.InvalidateCmd{})
	}
	note := "Open a profile to rank by samples."
	if ui.Profile != nil {
		note = "Ranked by share of " + ui.Profile.Type + "."
	}
	selected := slices.IndexFunc(p.rows, func(o analysis.Observation) bool { return code.SelectedAsm == o.Row })
	check := "Select a row to see what to check."
	if selected >= 0 {
		check = p.rows[selected].Check
		if p.inspect.Clicked(gtx) && ui.Inspect != nil {
			ui.Inspect(p.rows[selected].Row)
			gtx.Execute(op.InvalidateCmd{})
		}
	}
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(gui.PanelNote(th, note)),
		layout.Rigid(layout.Spacer{Height: 8}.Layout),
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			return p.list.Layout(gtx, th, len(p.rows), selected, p.label)
		}),
		layout.Rigid(gui.HorizontalLine{Height: 1, Color: th.Colors.Divider}.Layout),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Top: 12, Bottom: 12}.Layout(gtx, gui.PanelNote(th, check))
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			if selected < 0 || ui.Inspect == nil {
				return layout.Dimensions{}
			}
			button := gui.Button{Theme: th, Clickable: &p.inspect, Text: "Inspect instruction"}
			return layout.Inset{Left: 16, Right: 12, Bottom: 12}.Layout(gtx, button.Layout)
		}),
	)
}

func (p *Performance) ResetProfile() { p.observations = observationPanel{} }

package main

import (
	"loov.dev/lensm/internal/analysis"

	"cmp"
	"fmt"
	"path/filepath"
	"slices"

	"gioui.org/layout"
	"gioui.org/op"

	"loov.dev/lensm/internal/comments"
	"loov.dev/lensm/internal/cpucost"
	"loov.dev/lensm/internal/disasm"
	"loov.dev/lensm/internal/gui"
	"loov.dev/lensm/internal/pprof"
)

type performanceFilter struct {
	hidden     disasm.Mark
	markedOnly bool
}

type observationPanel struct {
	filter  performanceFilter
	code    *disasm.Code
	profile *pprof.Profile
	cpu     string
	rows    []observation
	list    gui.ClickList
}

type observation struct {
	row          int
	title, check string
	flat, below  int64
}

// The same sample can land here and pass through this call recursively.
func (o observation) weight() int64 { return max(o.flat, o.below) }

// update only examines the open function. A new tab, profile or reference
// processor invalidates both the ranking and the old list's click targets.
func (p *observationPanel) update(fn *analysis.Function, profile *pprof.Profile, cpu string, filter performanceFilter) {
	code := fn.Code()
	if p.code == code && p.profile == profile && p.cpu == cpu && p.filter == filter {
		return
	}
	*p = observationPanel{code: code, profile: profile, cpu: cpu, filter: filter}
	samples := fn.Samples(profile)
	for i, ix := range code.Insts {
		marked := ix.Marks != 0
		ix.Marks &^= filter.hidden
		if ix.Text == "" || ix.Marks == 0 && (marked || filter.markedOnly) {
			continue
		}
		o := observation{row: i}
		if profile != nil {
			o.flat, o.below = samples.Flat[i], samples.Below[i]
		}
		o.title, o.check = investigation(ix, cpu, code.Arch)
		if o.title == "" {
			if o.weight() <= 0 {
				continue
			}
			switch {
			case o.below > o.flat:
				o.title, o.check = "Call", "Follow the call to see which callee accounts for these samples."
			case ix.Effects != nil && ix.Effects.Load:
				o.title, o.check = "Load", "Check locality and address dependencies. Samples alone cannot identify cache misses."
			default:
				o.title, o.check = "Sampled instruction", "Inspect nearby instructions and dependencies. A sample can land after the work that caused a stall."
			}
		}
		p.rows = append(p.rows, o)
	}
	if profile != nil {
		slices.SortStableFunc(p.rows, func(a, b observation) int { return cmp.Compare(b.weight(), a.weight()) })
	}
}

func investigation(ix disasm.Inst, cpu, arch string) (title, check string) {
	switch {
	case ix.Marks&disasm.MarkAlloc != 0:
		return "Allocation", "Check escape notes and the allocation profile. Could this storage be reused?"
	case ix.Marks&disasm.MarkBoundsCheck != 0:
		if ix.Call != "" {
			return "Bounds failure", "Trace the incoming branch. This call runs only when a bounds check fails."
		}
		return "Bounds check", "Check whether a loop condition already proves the index is in range."
	case ix.Marks&disasm.MarkWriteBarrier != 0:
		return "Write barrier", "Look for repeated pointer writes on the hot path."
	case ix.Marks&disasm.MarkSpill != 0 && (ix.Effects == nil || ix.Effects.Store):
		return "Spill", "Find the matching stack reload. Check which values must stay live across this point."
	case ix.Marks&disasm.MarkReload != 0 && (ix.Effects == nil || ix.Effects.Load):
		return "Reload", "Trace this stack slot to its store. Check for register pressure around calls."
	}
	if e := ix.Effects; e != nil && e.Flow == disasm.FlowCall && len(e.Operands) > 0 {
		switch e.Operands[0].Kind {
		case disasm.OperandRegister, disasm.OperandMemory:
			return "Indirect call", "Check which targets appear in the profile and whether the compiler can resolve the call."
		}
	}
	if m, ok := cpucost.Measure(cpu, arch, ix); ok && m.Latency >= 8 {
		return fmt.Sprintf("%s · %d cycles", ix.Mnemonic, m.Latency), "Reference latency on " + m.Arch + ". Check which later instructions wait for the result."
	}
	switch ix.Mnemonic {
	case "SDIV", "UDIV", "IDIV", "DIV", "FDIV", "DIVSD", "DIVSS":
		return "Division", "Check whether the divisor changes inside the loop and whether later work needs the quotient."
	}
	return "", ""
}

func (p *observationPanel) label(i int) (string, string) {
	o := p.rows[i]
	ix := p.code.Insts[o.row]
	where := comments.FormatPC(ix.PC)
	if ix.File != "" && ix.Line > 0 {
		where = fmt.Sprintf("%s:%d · %s", filepath.Base(ix.File), ix.Line, where)
	}
	if o.weight() > 0 && p.profile.Total > 0 {
		place := "here"
		if o.below > o.flat {
			place = "in callees"
		}
		share := pprof.Percent(o.weight(), p.profile.Total)
		return o.title + " · " + share + " " + place, ix.Text + "\n" + where
	}
	return o.title, ix.Text + "\n" + where
}

func (ui *FileUI) layoutPerformancePanel(gtx layout.Context) layout.Dimensions {
	if ui.filterButton.Clicked(gtx) {
		ui.showFilters = !ui.showFilters
	}
	label := "Filters"
	if ui.Settings.HiddenMarks != 0 || ui.markedOnly.Value {
		label = "Filtered"
	}
	button := gui.Button{Theme: ui.Theme, Clickable: &ui.filterButton, Text: label, Primary: ui.showFilters}
	return gui.PanelFrame{Theme: ui.Theme, Title: "PERFORMANCE", Action: button.Layout}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
			layout.Rigid(ui.layoutPerformanceFilters),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				if !ui.showFilters {
					return layout.Dimensions{}
				}
				return layout.Inset{Top: 8, Bottom: 8}.Layout(gtx, gui.HorizontalLine{Height: 1, Color: ui.Theme.Colors.Divider}.Layout)
			}),
			layout.Flexed(1, ui.layoutObservations),
		)
	})
}

func (ui *FileUI) layoutObservations(gtx layout.Context) layout.Dimensions {
	th := ui.Theme
	code := ui.activeCode()
	if code == nil || !code.Loaded() {
		return gui.PanelNote(th, "Open a function to inspect its instructions.")(gtx)
	}
	if ui.Compare.file != nil {
		return gui.PanelNote(th, "Stop comparing builds to inspect individual instructions.")(gtx)
	}
	p := &ui.observations
	filter := performanceFilter{hidden: ui.Settings.HiddenMarks, markedOnly: ui.markedOnly.Value}
	p.update(code.Analysis(), ui.Profile, ui.Settings.CPU, filter)
	if len(p.rows) == 0 {
		if filter != (performanceFilter{}) {
			return gui.PanelNote(th, "No matching instructions. Check the filters.")(gtx)
		}
		return gui.PanelNote(th, "No candidates in this function. Try a profile from a representative run.")(gtx)
	}
	if i, ok := p.list.Clicked(gtx); ok && i < len(p.rows) {
		ix := code.Insts[p.rows[i].row]
		view := comments.ViewGoAsm
		if !ui.ShowGoAsm.Value {
			if ui.ShowNativeAsm.Value {
				view = comments.ViewNativeAsm
			} else {
				ui.toggleColumn(&ui.ShowGoAsm)
			}
		}
		code.Selection.Clear()
		code.Reveal(comments.Coord{View: view, PC: ix.PC, File: ix.File, Line: ix.Line})
		ui.keepActiveTab()
		gtx.Execute(op.InvalidateCmd{})
	}
	note := "Open a profile to rank by samples."
	if ui.Profile != nil {
		note = "Ranked by share of " + ui.Profile.Type + "."
	}
	selected := slices.IndexFunc(p.rows, func(o observation) bool { return code.SelectedAsm == o.row })
	check := "Select a row to see what to check."
	if selected >= 0 {
		check = p.rows[selected].check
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
	)
}

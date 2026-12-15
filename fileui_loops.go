package main

import (
	"cmp"
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"gioui.org/layout"
	"gioui.org/op"

	"loov.dev/lensm/internal/analysis"
	"loov.dev/lensm/internal/codeview"
	"loov.dev/lensm/internal/comments"
	"loov.dev/lensm/internal/disasm"
	"loov.dev/lensm/internal/gui"
	"loov.dev/lensm/internal/pprof"
)

type loopRow struct {
	disasm.LineRange
	flat int64
	tip  string
}

type loopPanel struct {
	code     *disasm.Code
	profile  *pprof.Profile
	rows     []loopRow
	byHeader map[int]int
	list     gui.ClickList
	current  int
	stats    loopStats
}

func (p *loopPanel) update(code *disasm.Code, profile *pprof.Profile) {
	if code == p.code && profile == p.profile {
		return
	}
	var keep disasm.LineRange
	if p.code == code && len(p.rows) > 0 {
		keep = p.rows[p.current].LineRange
	}
	*p = loopPanel{code: code, profile: profile}
	ranges := analysis.Loops(code.Insts)
	if len(ranges) == 0 {
		return
	}
	// Prefix sums also give the outer loop its inner loops' samples.
	var weights []int64
	if profile != nil {
		weights = make([]int64, len(code.Insts)+1)
		for i, ix := range code.Insts {
			weights[i+1] = weights[i]
			if ix.Text != "" {
				weights[i+1] += profile.Flat[ix.PC]
			}
		}
	}
	for _, span := range ranges {
		row := loopRow{LineRange: span}
		if profile != nil {
			row.flat = weights[span.To] - weights[span.From]
		}
		p.rows = append(p.rows, row)
	}
	slices.SortStableFunc(p.rows, func(a, b loopRow) int { return cmp.Compare(b.flat, a.flat) })
	p.byHeader = make(map[int]int, len(p.rows))
	for i, row := range p.rows {
		p.byHeader[row.From] = i
		if row.LineRange == keep {
			p.current = i
		}
	}
	p.inspect(p.current)
}

func (p *loopPanel) inspect(i int) {
	p.current = i
	p.stats = p.statsFor(i)
}

func (p *loopPanel) statsFor(i int) loopStats {
	row := p.rows[i]
	insts := p.code.Insts
	stats := inspectLoop(insts[row.From:row.To])
	// The repeat branch can fall straight into the bounds failure.
	if e := insts[row.To-1].Effects; e.Flow == disasm.FlowBranch && insts[row.To-1].Marks&disasm.MarkBoundsCheck == 0 {
		for _, next := range insts[row.To:] {
			if next.Text != "" {
				if next.Marks&disasm.MarkBoundsCheck != 0 {
					stats.boundsExit = true
				}
				break
			}
		}
	}
	return stats
}

type loopStats struct {
	instructions, bytes, known, branches, loads, stores int
	marks                                               [len(disasm.Marks)]int
	carried                                             []string
	linear, boundsExit                                  bool
}

// A register used before its first definition can take its value from
// the previous iteration. Only infer this on a single path around the loop.
func inspectLoop(body []disasm.Inst) loopStats {
	st := loopStats{linear: true}
	live := map[string]bool{}
	defined := map[string]bool{}
	for i, ix := range body {
		if ix.Text == "" {
			continue
		}
		st.instructions++
		st.bytes += ix.Size
		for k, m := range disasm.Marks {
			// Count the guard in the loop, even if its panic call is outside.
			if ix.Marks&m != 0 && (m != disasm.MarkBoundsCheck || ix.Call == "") {
				st.marks[k]++
			}
		}
		e := ix.Effects
		if e == nil {
			st.linear = false
			continue
		}
		st.known++
		if e.Load {
			st.loads++
		}
		if e.Store {
			st.stores++
		}
		switch e.Flow {
		case disasm.FlowJump, disasm.FlowBranch:
			st.branches++
			target := i + ix.RefOffset
			if i < len(body)-1 && (e.Flow == disasm.FlowJump || target >= 0 && target < len(body)) {
				st.linear = false
			}
		case disasm.FlowCall, disasm.FlowReturn:
			st.linear = false
		}
		for _, reg := range e.Reads {
			if _, ok := defined[reg]; !ok {
				live[reg] = true
			}
		}
		for _, reg := range e.Writes {
			defined[reg] = true
		}
		for _, reg := range e.Undefined {
			defined[reg] = false
		}
	}
	if st.linear {
		for reg := range live {
			if defined[reg] {
				st.carried = append(st.carried, reg)
			}
		}
		slices.Sort(st.carried)
	}
	return st
}

func (s loopStats) summary() string {
	lines := []string{plural(s.instructions, "instruction") + fmt.Sprintf("  ·  %d B", s.bytes)}
	if s.known < s.instructions {
		lines = append(lines, fmt.Sprintf("Known effects  %d/%d", s.known, s.instructions))
	}
	lines = append(lines, fmt.Sprintf("Loads  %d   Stores  %d", s.loads, s.stores), fmt.Sprintf("Branches  %d", s.branches))
	for i, n := range s.marks {
		if s.boundsExit && disasm.Marks[i] == disasm.MarkBoundsCheck {
			n++
		}
		if n > 0 {
			lines = append(lines, fmt.Sprintf("%s  %d", markTitles[i], n))
		}
	}
	return strings.Join(lines, "\n")
}

func (s loopStats) carriedText() string {
	switch {
	case !s.linear:
		return "Unknown across calls, internal branches or missing effects."
	case len(s.carried) > 0:
		return strings.Join(s.carried, ", ") + "\nRead before the next write on each pass."
	}
	return "None found"
}

func (p *loopPanel) share(row loopRow) string {
	if p.profile == nil || p.profile.Total <= 0 {
		return ""
	}
	return codeview.ProfilePercent(row.flat, p.profile.Total) + " flat samples\n"
}

// loopInfo looks up the backward jump without changing the sidebar selection.
// The header identifies the loop even when a nested loop extends its span.
func (ui *FileUI) loopInfo(header, branch int, hovered bool) (int64, string) {
	p := &ui.Loops
	p.update(ui.activeCode().Code, ui.Profile)
	i, ok := p.byHeader[header]
	if !ok || branch >= p.rows[i].To {
		return 0, ""
	}
	row := &p.rows[i]
	if !hovered {
		return row.flat, ""
	}
	if row.tip == "" {
		stats := p.statsFor(i)
		row.tip = fmt.Sprintf("Loop at %#x\n%s%s\n\nLoop-carried values\n%s",
			p.code.Insts[header].PC, p.share(*row), stats.summary(), stats.carriedText())
	}
	return row.flat, row.tip
}

func (ui *FileUI) selectLoop(i int) {
	p := &ui.Loops
	span := p.rows[i]
	p.inspect(i)
	if !ui.ShowGoAsm.Value && !ui.ShowNativeAsm.Value {
		ui.toggleColumn(&ui.ShowGoAsm)
	}
	view := codeview.ViewGoAsm
	if !ui.ShowGoAsm.Value {
		view = codeview.ViewNativeAsm
	}
	code := ui.activeCode()
	code.Selection.Begin(view, span.From, false)
	code.Selection.Extend(view, span.To-1)
	code.Reveal(comments.Coord{View: view, PC: p.code.Insts[span.From].PC})
	ui.keepActiveTab()
}

func (ui *FileUI) layoutLoopsPanel(gtx layout.Context) layout.Dimensions {
	th := ui.Theme
	return gui.PanelFrame{Theme: th, Title: "LOOPS"}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		code := ui.activeCode()
		if code == nil || code.Code == nil {
			return gui.PanelNote(th, "Open a function to see its loops.")(gtx)
		}
		if ui.Compare.file != nil {
			return gui.PanelNote(th, "Stop comparing to select loops.")(gtx)
		}
		if !disasm.SupportsEffects(code.Code.Arch) {
			return gui.PanelNote(th, "Loop analysis is available for x86 and ARM64.")(gtx)
		}
		p := &ui.Loops
		p.update(code.Code, ui.Profile)
		if len(p.rows) == 0 {
			return gui.PanelNote(th, "No loops found among decoded branches.")(gtx)
		}
		if i, ok := p.list.Clicked(gtx); ok && i < len(p.rows) {
			ui.selectLoop(i)
			gtx.Execute(op.InvalidateCmd{})
		}
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
			layout.Rigid(gui.PanelNote(th, "Choose a loop to select its assembly.")),
			layout.Rigid(layout.Spacer{Height: 8}.Layout),
			layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
				return p.list.Layout(gtx, th, len(p.rows), p.current, func(i int) (string, string) {
					row := p.rows[i]
					start, end := p.code.Insts[row.From], p.code.Insts[row.To-1]
					title := fmt.Sprintf("Loop at %#x", start.PC)
					if start.File != "" && start.Line > 0 {
						title = fmt.Sprintf("%s:%d", filepath.Base(start.File), start.Line)
					}
					detail := fmt.Sprintf("%#x  ·  %d B", start.PC, end.PC-start.PC+uint64(end.Size))
					return title, p.share(row) + detail
				})
			}),
			layout.Rigid(gui.HorizontalLine{Height: 1, Color: th.Colors.Divider}.Layout),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return layout.Inset{Top: 12, Bottom: 14, Left: 16, Right: 12}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
						layout.Rigid(th.Muted("ESTIMATED LOOP BODY", 0.82).Layout),
						layout.Rigid(layout.Spacer{Height: 5}.Layout),
						layout.Rigid(th.Label(p.stats.summary(), 0.95).Layout),
						layout.Rigid(layout.Spacer{Height: 12}.Layout),
						layout.Rigid(th.Muted("LOOP-CARRIED VALUES", 0.82).Layout),
						layout.Rigid(layout.Spacer{Height: 5}.Layout),
						layout.Rigid(th.Label(p.stats.carriedText(), 0.95).Layout),
					)
				})
			}),
		)
	})
}

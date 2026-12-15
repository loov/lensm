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
	stats    analysis.LoopStats
}

func (p *loopPanel) update(fn *analysis.Function, profile *pprof.Profile) {
	code := fn.Code()
	if code == p.code && profile == p.profile {
		return
	}
	var keep disasm.LineRange
	if p.code == code && len(p.rows) > 0 {
		keep = p.rows[p.current].LineRange
	}
	*p = loopPanel{code: code, profile: profile}
	ranges := fn.Loops()
	if len(ranges) == 0 {
		return
	}
	// Prefix sums also give the outer loop its inner loops' samples.
	var weights []int64
	if profile != nil {
		weights = make([]int64, len(code.Insts)+1)
		for i, v := range fn.Samples(profile).Flat {
			weights[i+1] = weights[i] + v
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
	p.stats = analysis.LoopStatsFor(p.code.Insts, p.rows[i].LineRange)
}

func loopSummary(s analysis.LoopStats) string {
	lines := []string{plural(s.Instructions, "instruction") + fmt.Sprintf("  ·  %d B", s.Bytes)}
	if s.Known < s.Instructions {
		lines = append(lines, fmt.Sprintf("Known effects  %d/%d", s.Known, s.Instructions))
	}
	lines = append(lines, fmt.Sprintf("Loads  %d   Stores  %d", s.Loads, s.Stores), fmt.Sprintf("Branches  %d", s.Branches))
	for i, n := range s.Marks {
		if s.BoundsExit && disasm.Marks[i] == disasm.MarkBoundsCheck {
			n++
		}
		if n > 0 {
			lines = append(lines, fmt.Sprintf("%s  %d", codeview.MarkTitles[i], n))
		}
	}
	return strings.Join(lines, "\n")
}

func carriedText(s analysis.LoopStats) string {
	switch {
	case !s.Linear:
		return "Unknown across calls, internal branches or missing effects."
	case len(s.Carried) > 0:
		return strings.Join(s.Carried, ", ") + "\nRead before the next write on each pass."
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
	p.update(ui.activeCode().Analysis(), ui.Profile)
	i, ok := p.byHeader[header]
	if !ok || branch >= p.rows[i].To {
		return 0, ""
	}
	row := &p.rows[i]
	if !hovered {
		return row.flat, ""
	}
	if row.tip == "" {
		stats := analysis.LoopStatsFor(p.code.Insts, p.rows[i].LineRange)
		row.tip = fmt.Sprintf("Loop at %#x\n%s%s\n\nLoop-carried values\n%s",
			p.code.Insts[header].PC, p.share(*row), loopSummary(stats), carriedText(stats))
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
		if ui.Compare.File != nil {
			return gui.PanelNote(th, "Stop comparing to select loops.")(gtx)
		}
		if !disasm.SupportsEffects(code.Code.Arch) {
			return gui.PanelNote(th, "Loop analysis is available for x86 and ARM64.")(gtx)
		}
		p := &ui.Loops
		p.update(code.Analysis(), ui.Profile)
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
						layout.Rigid(th.Label(loopSummary(p.stats), 0.95).Layout),
						layout.Rigid(layout.Spacer{Height: 12}.Layout),
						layout.Rigid(th.Muted("LOOP-CARRIED VALUES", 0.82).Layout),
						layout.Rigid(layout.Spacer{Height: 5}.Layout),
						layout.Rigid(th.Label(carriedText(p.stats), 0.95).Layout),
					)
				})
			}),
		)
	})
}

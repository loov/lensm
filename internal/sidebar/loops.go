package sidebar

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
	"loov.dev/lensm/internal/disasm"
	"loov.dev/lensm/internal/gui"
	"loov.dev/lensm/internal/pprof"
)

type LoopStyle struct {
	CPU    string
	Native bool
	*Loops
	Listing
}

type loopRow struct {
	disasm.LineRange
	codeview.LoopInfo
}

type Loops struct {
	fn       *analysis.Function
	cpu      string
	native   bool
	values   []carriedRow
	Trace    *codeview.LoopTrace
	details  layout.List
	code     *disasm.Code
	profile  *pprof.Profile
	rows     []loopRow
	byHeader map[int]int
	list     gui.ClickList
	Current  int
	stats    analysis.LoopStats
}

func (ui LoopStyle) update() {
	p := ui.Loops
	fn, profile, cpu := ui.Code.Analysis(), ui.Profile, ui.CPU
	code := fn.Code()
	if code == p.code && profile == p.profile && p.cpu == cpu && p.native == ui.Native {
		return
	}
	var keep disasm.LineRange
	if p.code == code && len(p.rows) > 0 {
		keep = p.rows[p.Current].LineRange
	}
	*p = Loops{code: code, profile: profile, fn: fn, cpu: cpu, native: ui.Native}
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
			row.Flat = weights[span.To] - weights[span.From]
		}
		p.rows = append(p.rows, row)
	}
	slices.SortStableFunc(p.rows, func(a, b loopRow) int { return cmp.Compare(b.Flat, a.Flat) })
	p.byHeader = make(map[int]int, len(p.rows))
	for i, row := range p.rows {
		p.byHeader[row.From] = i
		if row.LineRange == keep {
			p.Current = i
		}
	}
	p.inspect(p.Current)
}

func (p *Loops) inspect(i int) {
	p.Current = i
	p.details = layout.List{Axis: layout.Vertical}
	p.values = nil
	p.Trace = nil
}

func (p *Loops) prepare() {
	if p.values == nil {
		span := p.rows[p.Current].LineRange
		p.stats = p.fn.LoopStats(p.cpu, span)
		p.values = p.describe(span.From, p.stats)
	}
}

func loopSummary(s analysis.LoopStats) string {
	lines := []string{gui.Plural(s.Instructions, "instruction") + fmt.Sprintf("  ·  %d B", s.Bytes)}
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

func throughputText(s analysis.LoopStats, values []carriedRow) string {
	t := s.Throughput
	if !s.Linear {
		return "Throughput needs a single path with known effects."
	}
	if t.Cycles() == 0 {
		return "No throughput measurements for this loop."
	}
	unit := "cycles"
	if t.Cycles() == 1 {
		unit = "cycle"
	}
	title := fmt.Sprintf("~%.3g %s/iteration\n%s", t.Cycles(), unit, t.CPU)
	if t.Incomplete {
		title += " (partial)"
	}
	lines := []string{title}
	// The estimate prefers a chain, then a port group, when limits tie.
	limit := t.Cycles()
	add := func(cost float64, text string) {
		if cost == limit && len(t.LimitingRows) > 0 {
			text = "Limit · " + text
			limit = 0
		}
		lines = append(lines, text)
	}
	if t.Recurrence > 0 {
		cost := fmt.Sprintf("%.3gc", t.Recurrence)
		if t.Approximate {
			cost = "≈" + cost
		}
		name := t.Register.String()
		count := 0
		for _, row := range values {
			if row.trace.Value.Register == t.Register && row.trace.Value.Writer == t.Writer {
				name = row.name
			}
			if float64(row.trace.Value.Cycles) == t.Recurrence {
				count++
			}
		}
		if count > 1 {
			add(t.Recurrence, gui.Plural(count, "chain")+" · "+cost+" each")
		} else {
			add(t.Recurrence, "Chain "+cost+" · "+name)
		}
	}
	if t.Pressure > 0 {
		add(t.Pressure, fmt.Sprintf("Ports %s · %.3gc", t.Group, t.Pressure))
	}
	if t.Issue > 0 {
		add(t.Issue, fmt.Sprintf("%s issue · %.3gc", t.Form, t.Issue))
	}
	return strings.Join(lines, "\n")
}

func (p *Loops) share(row loopRow) string {
	if p.profile == nil || p.profile.Total <= 0 {
		return ""
	}
	return codeview.ProfilePercent(row.Flat, p.profile.Total) + " flat samples\n"
}

// Info looks up the backward jump without changing the sidebar selection.
// The header identifies the loop even when a nested loop extends its span.
func (ui LoopStyle) Info(header, branch int, details bool) codeview.LoopInfo {
	p := ui.Loops
	ui.update()
	i, ok := p.byHeader[header]
	if !ok || branch >= p.rows[i].To {
		return codeview.LoopInfo{}
	}
	row := &p.rows[i]
	if !details {
		return codeview.LoopInfo{Flat: row.Flat}
	}
	if row.Tip == "" {
		if i == p.Current {
			p.prepare()
		}
		stats, values := p.stats, p.values
		if i != p.Current {
			stats = p.fn.LoopStats(p.cpu, row.LineRange)
			values = p.describe(header, stats)
		}
		row.LimitingRows = stats.Throughput.LimitingRows
		row.Tip = fmt.Sprintf("Loop at %#x\n%s%s\n\n%s\n\nLoop-carried values\n%s",
			p.code.Insts[header].PC, p.share(*row), loopSummary(stats), throughputText(stats, values), carriedText(stats, values))
	}
	return row.LoopInfo
}

func (ui LoopStyle) Count() int {
	ui.update()
	return len(ui.rows)
}

func (ui LoopStyle) Select(i int) {
	ui.inspect(i)
	span := ui.rows[i]
	ui.Reveal(span.From, span.To-1)
}

func (ui LoopStyle) Layout(gtx layout.Context) layout.Dimensions {
	th := ui.Theme
	return gui.PanelFrame{Theme: th, Title: "LOOPS"}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		code := ui.Code
		if code == nil || code.Code == nil {
			return gui.PanelNote(th, "Open a function to see its loops.")(gtx)
		}
		if ui.Comparing {
			return gui.PanelNote(th, "Stop comparing to select loops.")(gtx)
		}
		if !disasm.SupportsEffects(code.Code.Arch) {
			return gui.PanelNote(th, "Loop analysis is available for x86 and ARM64.")(gtx)
		}
		p := ui.Loops
		ui.update()
		if len(p.rows) == 0 {
			return gui.PanelNote(th, "No loops found among decoded branches.")(gtx)
		}
		if i, ok := p.list.Clicked(gtx); ok && i < len(p.rows) {
			ui.Select(i)
			gtx.Execute(op.InvalidateCmd{})
		}
		p.prepare()
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
			layout.Rigid(gui.PanelNote(th, "Select a loop. Amber marks its estimated limit.")),
			layout.Rigid(layout.Spacer{Height: 8}.Layout),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				gtx.Constraints.Max.Y /= 3
				return p.list.Layout(gtx, th, len(p.rows), p.Current, func(i int) (string, string) {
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
			layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
				return p.details.Layout(gtx, 3+len(p.values), func(gtx layout.Context, i int) layout.Dimensions {
					if i >= 2 && i < 2+len(p.values) {
						row := &p.values[i-2]
						return ui.valueRow(gtx, row, string(row.trace.Value.Role), row.flow)
					}
					var title, text string
					switch i {
					case 0:
						title, text = "THROUGHPUT", throughputText(p.stats, p.values)
					case 1:
						title, text = "LOOP-CARRIED VALUES", "Hover to trace the next pass."
						if len(p.values) == 0 {
							text = carriedText(p.stats, nil)
						}
					default:
						title, text = "ESTIMATED LOOP BODY", loopSummary(p.stats)
					}
					return layout.Inset{Top: 10, Bottom: 4, Left: 16, Right: 12}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
							layout.Rigid(th.Muted(title, 0.82).Layout),
							layout.Rigid(layout.Spacer{Height: 5}.Layout),
							layout.Rigid(th.Label(text, 0.95).Layout))
					})
				})
			}),
		)
	})
}

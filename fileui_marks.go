package main

import (
	"strconv"

	"gioui.org/font"
	"gioui.org/layout"
	"gioui.org/text"
	"gioui.org/widget/material"

	"loov.dev/lensm/internal/codeview"
	"loov.dev/lensm/internal/disasm"
	"loov.dev/lensm/internal/gui"
)

// markTitles name the marks in disasm.Marks order.
var markTitles = [...]string{"Spills", "Reloads", "Bounds checks", "Allocations", "Write barriers"}

// noteTitles name the compiler note kinds in disasm.NoteKinds order.
var noteTitles = [...]string{"Escapes", "Leaking parameters", "Inlining", "Bounds checks", "Nil checks", "Copies"}

// layoutPerformanceFilters shares the visibility settings with the code view.
func (ui *FileUI) layoutPerformanceFilters(gtx layout.Context) layout.Dimensions {
	if !ui.showFilters {
		return layout.Dimensions{}
	}
	ui.markedOnly.Update(gtx)
	th := ui.Theme
	code := ui.activeCode()
	shown := disasm.AllMarks &^ ui.Settings.HiddenMarks

	for i, m := range disasm.Marks {
		ui.MarkToggles[i].Value = shown&m != 0
		if ui.MarkToggles[i].Update(gtx) {
			ui.applySetting(func(s *AppSettings) { s.HiddenMarks ^= m })
		}
	}

	shownNotes := disasm.AllNotes &^ ui.Settings.HiddenNotes
	for i, k := range disasm.NoteKinds {
		ui.NoteToggles[i].Value = shownNotes&k != 0
		if ui.NoteToggles[i].Update(gtx) {
			ui.applySetting(func(s *AppSettings) { s.HiddenNotes ^= k })
		}
	}
	var noteCounts [len(noteTitles)]int
	hasNotes := false
	if code != nil && code.Code != nil {
		for _, src := range code.Code.Source {
			for _, block := range src.Blocks {
				hasNotes = hasNotes || block.Notes != nil
				for _, notes := range block.Notes {
					for _, n := range notes {
						for i, k := range disasm.NoteKinds {
							if n.Kind() == k {
								noteCounts[i]++
							}
						}
					}
				}
			}
		}
	}

	var counts [len(markTitles)]int
	if code != nil && code.Code != nil {
		for _, ix := range code.Code.Insts {
			counted := ix.CountedMarks()
			for k, m := range disasm.Marks {
				if counted&m != 0 {
					counts[k]++
				}
			}
		}
	}

	children := []layout.Widget{func(gtx layout.Context) layout.Dimensions {
		return layout.Inset{Left: 16, Right: 16, Bottom: 4}.Layout(gtx, gui.Checkbox{Theme: th, Value: &ui.markedOnly, Label: "Marked instructions only"}.Layout)
	}}
	for i, m := range disasm.Marks {
		children = append(children, func(gtx layout.Context) layout.Dimensions {
			gtx.Constraints.Min.X = gtx.Constraints.Max.X
			return layout.Inset{Left: 16, Right: 16}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Alignment: layout.Middle, Spacing: layout.SpaceBetween}.Layout(gtx,
					layout.Rigid(gui.Checkbox{Theme: th, Value: &ui.MarkToggles[i], Label: markTitles[i]}.Layout),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						// The letter is the legend for the code view.
						glyph := th.Label(codeview.MarkGlyph(m)+" ", 0.95)
						glyph.Font.Style = font.Italic
						glyph.Color = codeview.MarkColor(th.Colors.Marks, m)
						count := th.Muted(strconv.Itoa(counts[i]), 0.9)
						count.Alignment = text.End
						return layout.Flex{Alignment: layout.Baseline}.Layout(gtx,
							layout.Rigid(glyph.Layout),
							layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								gtx.Constraints.Min.X = gtx.Metric.Dp(24)
								return count.Layout(gtx)
							}),
						)
					}),
				)
			})
		})
	}
	children = append(children, func(gtx layout.Context) layout.Dimensions {
		return layout.Inset{Top: 12, Bottom: 4, Left: 16, Right: 16}.Layout(gtx, th.Muted("COMPILER NOTES", 0.8).Layout)
	})
	if !hasNotes {
		children = append(children, func(gtx layout.Context) layout.Dimensions {
			return gui.PanelNote(th, "Open a package directory to build it with the compiler's notes.")(gtx)
		})
	} else {
		for i := range disasm.NoteKinds {
			children = append(children, func(gtx layout.Context) layout.Dimensions {
				gtx.Constraints.Min.X = gtx.Constraints.Max.X
				return layout.Inset{Left: 16, Right: 16}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					count := th.Muted(strconv.Itoa(noteCounts[i]), 0.9)
					count.Alignment = text.End
					return layout.Flex{Alignment: layout.Middle, Spacing: layout.SpaceBetween}.Layout(gtx,
						layout.Rigid(gui.Checkbox{Theme: th, Value: &ui.NoteToggles[i], Label: noteTitles[i]}.Layout),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							gtx.Constraints.Min.X = gtx.Metric.Dp(24)
							return count.Layout(gtx)
						}),
					)
				})
			})
		}
	}
	// Leave room for the results even with all compiler notes present.
	gtx.Constraints.Max.Y /= 2
	ui.filterList.Axis = layout.Vertical
	list := material.List(th.Theme, &ui.filterList)
	th.StyleScrollbar(&list.ScrollbarStyle)
	list.AnchorStrategy = material.Overlay
	return list.Layout(gtx, len(children), func(gtx layout.Context, i int) layout.Dimensions {
		return children[i](gtx)
	})
}

// Package comparison aligns two builds and displays their benchmark results.
package comparison

import (
	"fmt"
	"image/color"
	"path/filepath"
	"strings"

	"gioui.org/layout"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/widget"

	"loov.dev/lensm/internal/analysis"
	"loov.dev/lensm/internal/asmdiff"
	"loov.dev/lensm/internal/codeview"
	"loov.dev/lensm/internal/disasm"
	"loov.dev/lensm/internal/gui"
)

// View shows the open function next to the same function in
// another build, with the instructions aligned.
type View struct {
	Path       string
	File       *disasm.Shared
	Run        func(func() func())
	Stop       widget.Clickable
	List       widget.List
	Benchmarks benchmarkView

	code, other *disasm.Code
	rows        []asmdiff.Row
	summary     string
	bodies      []disasm.Func
	labels      []string
	picker      gui.Select
	selected    int
}

// ResetListing keeps the baseline and drops the results for the previous build.
func (c *View) ResetListing() {
	c.Benchmarks.ClearAfter()
	c.code, c.other, c.rows = nil, nil, nil
	c.bodies, c.labels, c.summary = nil, nil, ""
	c.picker.Menu.Open = false
}

// update diffs the current function against the other build once per load.
func (c *View) update(current disasm.Func, fnData *analysis.Function, opts disasm.Options) {
	code := fnData.Code()
	if c.code == code {
		return
	}
	c.code, c.other, c.rows = code, nil, nil
	c.List.Position = layout.Position{}
	c.bodies, c.labels, c.selected = nil, []string{"Choose baseline"}, -1
	c.picker.Menu.Open = false
	ref := disasm.Ref(current)
	for fn := range disasm.FindAll(c.File, ref.Name) {
		entry := disasm.Ref(fn).Entry
		if entry != 0 && entry == ref.Entry {
			c.selected = len(c.bodies)
		}
		c.bodies = append(c.bodies, fn)
		c.labels = append(c.labels, fmt.Sprintf("Baseline %#x", entry))
	}
	switch len(c.bodies) {
	case 0:
		c.summary = fmt.Sprintf("%s is not in %s", current.Name(), filepath.Base(c.Path))
		return
	}
	if len(c.bodies) == 1 {
		c.selected = 0
	}
	if c.selected < 0 {
		c.summary = fmt.Sprintf("Multiple baseline bodies for %s. Choose an entry.", current.Name())
		return
	}
	c.compare(current, fnData, opts)
}

func (c *View) compare(current disasm.Func, fnData *analysis.Function, opts disasm.Options) {
	fn := c.bodies[c.selected]
	code := fnData.Code()
	c.other, c.rows = nil, nil
	c.List.Position = layout.Position{}
	c.summary = "Comparing..."
	file, path := c.File.Acquire(), c.Path
	work := func() func() {
		defer file.Close()
		other, rows, summary := compare(path, fn, current, code, opts)
		return func() {
			if c.File == file && c.code == code && c.selected >= 0 && c.bodies[c.selected] == fn {
				c.other, c.rows, c.summary = other, rows, summary
			}
		}
	}
	if c.Run == nil {
		work()()
	} else {
		c.Run(work)
	}
}

func compare(path string, fn, current disasm.Func, code *disasm.Code, opts disasm.Options) (*disasm.Code, []asmdiff.Row, string) {
	other, err := fn.Load(opts)
	if err != nil {
		return nil, nil, err.Error()
	}
	rows := asmdiff.DiffInsts(other.Insts, code.Insts)
	removed, added := 0, 0
	for _, r := range rows {
		switch r.Op {
		case asmdiff.Removed:
			removed++
		case asmdiff.Added:
			added++
		}
	}
	return other, rows, fmt.Sprintf("%s → this build   ·   %d removed, %d added\n%s", filepath.Base(path), removed, added,
		compareStats(fn, analysis.New(other).Stats(), current, analysis.New(code).Stats()))
}

func compareStats(before disasm.Func, a analysis.Stats, after disasm.Func, b analysis.Stats) string {

	parts := []string{fmt.Sprintf("Instructions %d → %d", a.Instructions, b.Instructions)}
	x, xok := before.(disasm.Ranged)
	y, yok := after.(disasm.Ranged)
	if xok && yok {
		_, left := x.Range()
		_, right := y.Range()
		if left > 0 && right > 0 {
			parts = append(parts, fmt.Sprintf("Size %d → %d B", left, right))
		}
	}
	for i, title := range codeview.MarkTitles {
		if a.Marks[i] != 0 || b.Marks[i] != 0 {
			parts = append(parts, fmt.Sprintf("%s %d → %d", title, a.Marks[i], b.Marks[i]))
		}
	}
	return strings.Join(parts, "   ·   ")
}

// Layout draws the other build's instructions left and the open
// one's right, removed rows red and added rows green.
func (c *View) Layout(gtx layout.Context, th *gui.Theme, current disasm.Func, fn *analysis.Function, opts disasm.Options, pick func(before bool)) layout.Dimensions {
	c.update(current, fn, opts)
	if i, ok := c.picker.Update(gtx); ok && i > 0 && i <= len(c.bodies) {
		c.selected = i - 1
		c.compare(current, fn, opts)
	}
	removedTint, addedTint := th.Colors.Error, th.Colors.Positive
	removedTint.A, addedTint.A = 0x30, 0x30
	c.List.Axis = layout.Vertical

	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Top: 6, Bottom: 6, Left: 14, Right: 14}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				gtx.Constraints.Min.X = gtx.Constraints.Max.X
				return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
					layout.Flexed(1, th.Muted(c.summary, 0.9).Layout),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						if len(c.bodies) < 2 {
							return layout.Dimensions{}
						}
						return c.picker.Layout(gtx, th, c.labels, c.selected+1)
					}),
					layout.Rigid(gui.Button{Theme: th, Clickable: &c.Stop, Text: "Stop comparing"}.Layout),
				)
			})
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions { return c.Benchmarks.layout(gtx, th, pick) }),
		layout.Rigid(gui.HorizontalLine{Height: 1, Color: th.Colors.Divider}.Layout),
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			return c.List.Layout(gtx, len(c.rows), func(gtx layout.Context, i int) layout.Dimensions {
				r := c.rows[i]
				var left, right string
				if r.Old >= 0 {
					left = c.other.Insts[r.Old].Text
				}
				if r.New >= 0 {
					right = c.code.Insts[r.New].Text
				}
				return layout.Flex{}.Layout(gtx,
					layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
						return compareCell(gtx, th, left, r.Op == asmdiff.Removed, removedTint)
					}),
					layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
						return compareCell(gtx, th, right, r.Op == asmdiff.Added, addedTint)
					}),
				)
			})
		}),
	)
}

// compareCell draws one side of a row, over tint when changed.
func compareCell(gtx layout.Context, th *gui.Theme, s string, changed bool, tint color.NRGBA) layout.Dimensions {
	label := th.Label(s, 1)
	label.Font.Typeface = gui.Monospace
	label.MaxLines = 1
	if !changed {
		label.Color = th.Colors.MutedText
	}
	gtx.Constraints.Min.X = gtx.Constraints.Max.X
	return layout.Background{}.Layout(gtx,
		func(gtx layout.Context) layout.Dimensions {
			if changed {
				paint.FillShape(gtx.Ops, tint, clip.Rect{Max: gtx.Constraints.Min}.Op())
			}
			return layout.Dimensions{Size: gtx.Constraints.Min}
		},
		func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Top: 1, Bottom: 1, Left: 14, Right: 14}.Layout(gtx, label.Layout)
		},
	)
}

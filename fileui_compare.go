package main

import (
	"fmt"
	"image/color"
	"path/filepath"
	"strings"

	"gioui.org/layout"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/widget"

	"loov.dev/lensm/internal/asmdiff"
	"loov.dev/lensm/internal/disasm"
	"loov.dev/lensm/internal/goobj"
	"loov.dev/lensm/internal/gui"
)

// compareView shows the open function next to the same function in
// another build, with the instructions aligned.
type compareView struct {
	path       string
	file       disasm.File
	Stop       widget.Clickable
	List       widget.List
	benchmarks benchmarkView
	pinning    bool

	code, other *disasm.Code
	rows        []asmdiff.Row
	summary     string
}

func (c *compareView) canStop() bool {
	return c.file != nil || c.pinning
}

// setCompare compares with file, the binary at path, or stops for nil.
func (ui *FileUI) setCompare(path string, file disasm.File) {
	if ui.Compare.file != nil {
		_ = ui.Compare.file.Close()
	}
	ui.Compare = compareView{path: path, file: file}
}

// A package build lives in its own temporary directory until the last
// reference closes. A user-supplied executable may be overwritten in place.
func (ui *FileUI) pinBaseline() {
	if ui.File == nil || ui.pickerOpen {
		return
	}
	info := ui.loadedInfo
	if info == nil {
		ui.setCompare("Pinned baseline", ui.File.Acquire())
		return
	}
	ui.pickerOpen = true
	ui.Compare.pinning = true
	path, results, exited := ui.loadedPath, ui.pickerResults, ui.exited
	go func() {
		file, err := goobj.Snapshot(path, info)
		res := pickerResult{kind: pickBaseline, path: path, err: err, ok: err == nil}
		if err == nil {
			res.file = file
		}
		select {
		case results <- res:
		case <-exited:
			if res.file != nil {
				_ = res.file.Close()
			}
		}
	}()
}

func (ui *FileUI) finishBaseline(res pickerResult) {
	active := ui.Compare.pinning
	ui.Compare.pinning = false
	if !active || ui.loadedPath != res.path {
		if res.file != nil {
			_ = res.file.Close()
		}
		return
	}
	if res.err != nil {
		ui.LoadError = res.err
		return
	}
	ui.setCompare("Pinned baseline", res.file)
}

// update diffs the current function against the other build once per load.
func (c *compareView) update(tab *CodeTab, opts disasm.Options) {
	code := tab.Code.Code
	if c.code == code {
		return
	}
	c.code, c.other, c.rows = code, nil, nil
	c.List.Position = layout.Position{}
	fn := disasm.Resolve(c.file, disasm.Ref(tab.Func))
	if fn == nil {
		c.summary = fmt.Sprintf("%s is not in %s", tab.Name, filepath.Base(c.path))
		return
	}
	other, err := fn.Load(opts)
	if err != nil {
		c.summary = err.Error()
		return
	}
	c.other = other
	c.rows = asmdiff.DiffInsts(other.Insts, code.Insts)
	removed, added := 0, 0
	for _, r := range c.rows {
		switch r.Op {
		case asmdiff.Removed:
			removed++
		case asmdiff.Added:
			added++
		}
	}
	c.summary = fmt.Sprintf("%s → this build   ·   %d removed, %d added\n%s", filepath.Base(c.path), removed, added,
		compareStats(fn, other, tab.Func, code))
}

func compareStats(before disasm.Func, old *disasm.Code, after disasm.Func, next *disasm.Code) string {
	count := func(code *disasm.Code) (n int, marks [len(disasm.Marks)]int) {
		for _, inst := range code.Insts {
			if inst.Text == "" {
				continue
			}
			n++
			for i, m := range disasm.Marks {
				if inst.CountedMarks()&m != 0 {
					marks[i]++
				}
			}
		}
		return
	}
	a, ma := count(old)
	b, mb := count(next)
	parts := []string{fmt.Sprintf("Instructions %d → %d", a, b)}
	x, xok := before.(disasm.Ranged)
	y, yok := after.(disasm.Ranged)
	if xok && yok {
		_, left := x.Range()
		_, right := y.Range()
		if left > 0 && right > 0 {
			parts = append(parts, fmt.Sprintf("Size %d → %d B", left, right))
		}
	}
	for i, title := range markTitles {
		if ma[i] != 0 || mb[i] != 0 {
			parts = append(parts, fmt.Sprintf("%s %d → %d", title, ma[i], mb[i]))
		}
	}
	return strings.Join(parts, "   ·   ")
}

// layoutCompare draws the other build's instructions left and the open
// one's right, removed rows red and added rows green.
func (ui *FileUI) layoutCompare(gtx layout.Context, tab *CodeTab) layout.Dimensions {
	c := &ui.Compare
	th := ui.Theme
	for c.Stop.Clicked(gtx) {
		ui.setCompare("", nil)
		return layout.Dimensions{}
	}
	c.update(tab, ui.loadOptions())
	removedTint, addedTint := th.Colors.Error, th.Colors.Positive
	removedTint.A, addedTint.A = 0x30, 0x30
	c.List.Axis = layout.Vertical

	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Top: 6, Bottom: 6, Left: 14, Right: 14}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				gtx.Constraints.Min.X = gtx.Constraints.Max.X
				return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
					layout.Flexed(1, th.Muted(c.summary, 0.9).Layout),
					layout.Rigid(gui.Button{Theme: th, Clickable: &c.Stop, Text: "Stop comparing"}.Layout),
				)
			})
		}),
		layout.Rigid(ui.layoutBenchmarks),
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
						return ui.compareCell(gtx, left, r.Op == asmdiff.Removed, removedTint)
					}),
					layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
						return ui.compareCell(gtx, right, r.Op == asmdiff.Added, addedTint)
					}),
				)
			})
		}),
	)
}

// compareCell draws one side of a row, over tint when changed.
func (ui *FileUI) compareCell(gtx layout.Context, s string, changed bool, tint color.NRGBA) layout.Dimensions {
	label := ui.Theme.Label(s, 1)
	label.Font.Typeface = gui.Monospace
	label.MaxLines = 1
	if !changed {
		label.Color = ui.Theme.Colors.MutedText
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

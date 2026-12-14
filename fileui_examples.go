package main

import (
	"context"
	"time"

	"gioui.org/io/key"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/widget"

	"loov.dev/lensm/internal/codeview"
	"loov.dev/lensm/internal/disasm"
	"loov.dev/lensm/internal/gui"
	"loov.dev/lensm/internal/syntax"
)

var exampleTargets = [...]string{"amd64", "arm64"}

type exampleSheet struct {
	open     bool
	close    widget.Clickable
	list     gui.SelectList
	target   gui.Select
	arch     int
	native   widget.Bool
	code     codeview.UI
	listings [len(exampleTargets)][]*disasm.Code
	pending  chan exampleResult
	cancel   context.CancelFunc
	err      error
}

type exampleResult struct {
	codes []*disasm.Code
	err   error
}

func (s *exampleSheet) stop() {
	if s.cancel != nil {
		s.cancel()
		s.cancel = nil
		s.pending = nil
	}
	s.err = nil
}

func (s *exampleSheet) show(gtx layout.Context) {
	s.open = true
	s.list = gui.NewVerticalSelectList()
	gtx.Execute(key.FocusCmd{Tag: &s.list})
}

func (s *exampleSheet) layout(gtx layout.Context, ui *FileUI) {
	if i, ok := s.target.Update(gtx); ok && i != s.arch {
		s.stop()
		s.arch = i
	}
	for s.native.Update(gtx) {
	}
	dismiss := s.close.Clicked(gtx)
	for {
		ev, ok := gtx.Event(key.Filter{Name: key.NameEscape})
		if !ok {
			break
		}
		if ev.(key.Event).State == key.Press {
			dismiss = true
		}
	}
	if dismiss {
		s.stop()
		s.open = false
		gtx.Execute(op.InvalidateCmd{})
		return
	}
	th := ui.Theme
	gui.Dialog{
		Theme: th, Width: 1200, Height: 680,
		Nav: func(gtx layout.Context) layout.Dimensions {
			return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
				layout.Rigid(th.Title("Assembly examples")),
				layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
					return s.list.Layout(th, gtx, len(examples), gui.NameListItem(th, &s.list, func(i int) string { return examples[i].title }))
				}),
			)
		},
		Page: func(gtx layout.Context) layout.Dimensions {
			ex := examples[s.list.Selected]
			return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
				layout.Rigid(th.Title(ex.title)),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return layout.Inset{Bottom: 16}.Layout(gtx, th.Label(ex.guide, 1).Layout)
				}),
				layout.Rigid(gui.HorizontalLine{Height: 1, Color: th.Colors.Divider}.Layout),
				layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
					return s.layoutCode(gtx, ui)
				}),
				layout.Rigid(th.Muted("Hover over an instruction for help. Right-click a source line to find its instructions.", 0.9).Layout),
			)
		},
		Footer: func(gtx layout.Context) layout.Dimensions {
			gtx.Constraints.Max.Y = min(gtx.Constraints.Max.Y, gtx.Metric.Sp(th.TextSize)+gtx.Metric.Dp(16))
			return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					gtx.Constraints.Max.X = min(gtx.Constraints.Max.X, gtx.Metric.Dp(100))
					s.target.Menu.Up = true
					return s.target.Layout(gtx, th, exampleTargets[:], s.arch)
				}),
				layout.Rigid(layout.Spacer{Width: 18}.Layout),
				layout.Rigid(gui.Checkbox{Theme: th, Value: &s.native, Label: "Native syntax"}.Layout),
				layout.Rigid(layout.Spacer{Width: 24}.Layout),
				layout.Rigid(gui.Button{Theme: th, Clickable: &s.close, Text: "Close", Primary: true}.Layout),
			)
		},
	}.Layout(gtx, s)
}

func (s *exampleSheet) layoutCode(gtx layout.Context, ui *FileUI) layout.Dimensions {
	th := ui.Theme
	arch := exampleTargets[s.arch]
	if s.listings[s.arch] == nil && s.err == nil {
		if s.pending == nil {
			ctx, cancel := context.WithCancel(context.Background())
			results := make(chan exampleResult, 1)
			s.pending, s.cancel = results, cancel
			go func() {
				codes, err := buildExamples(ctx, arch)
				results <- exampleResult{codes, err}
			}()
		}
		select {
		case result := <-s.pending:
			s.stop()
			s.listings[s.arch], s.err = result.codes, result.err
		default:
			gtx.Execute(op.InvalidateCmd{At: gtx.Now.Add(100 * time.Millisecond)})
			return layout.Center.Layout(gtx, th.Muted("Compiling examples for "+arch+"…", 1).Layout)
		}
	}
	if s.err != nil {
		return layout.Center.Layout(gtx, th.ErrorLabel(s.err.Error(), 1).Layout)
	}
	code := s.listings[s.arch][s.list.Selected]
	if s.code.Code != code {
		s.code = codeview.UI{Code: code, SelectedAsm: -1}
		s.code.ResetScroll()
	}
	// Both syntaxes use the same instruction rows. Keep the range and
	// move selection and keyboard focus to the visible column.
	view := codeview.ViewGoAsm
	if s.native.Value {
		view = codeview.ViewNativeAsm
	}
	if s.code.SelectedView == codeview.ViewGoAsm || s.code.SelectedView == codeview.ViewNativeAsm {
		s.code.SelectedView = view
	}
	if s.code.Selection.View == codeview.ViewGoAsm || s.code.Selection.View == codeview.ViewNativeAsm {
		s.code.Selection.View = view
	}
	return codeview.Style{
		UI: &s.code, Theme: th, TextHeight: th.TextSize,
		CPU: ui.Settings.CPU, Cost: ui.Settings.Cost, ShowDependencies: ui.ShowDependencies,
		Syntax: syntax.PaletteFor(ui.Settings.SyntaxStyle, codeview.SyntaxColors(th.Colors)),
		ShowGo: !s.native.Value, ShowNative: s.native.Value, ShowSource: true, ShowHelp: true,
		Marks: disasm.AllMarks, SyncScroll: true,
		CopyText: func(gtx layout.Context, text string) { ui.writeClipboardText(gtx, text, "Copied selection") },
	}.Layout(gtx)
}

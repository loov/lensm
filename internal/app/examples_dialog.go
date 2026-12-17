package app

import (
	"context"
	"image"
	"runtime"
	"time"

	"gioui.org/io/key"
	"gioui.org/io/semantic"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/widget"

	"loov.dev/lensm/internal/codeview"
	"loov.dev/lensm/internal/disasm"
	"loov.dev/lensm/internal/gui"
	"loov.dev/lensm/internal/sidebar"
	"loov.dev/lensm/internal/syntax"
)

var exampleTargets = [...]string{"amd64", "arm64"}

type exampleSheet struct {
	open     bool
	close    widget.Clickable
	list     gui.SelectList
	targets  [len(exampleTargets)]widget.Clickable
	arch     int
	native   widget.Bool
	code     codeview.UI
	loops    sidebar.Loops
	sums     []sidebar.Accumulator
	listings [len(exampleTargets)][]*disasm.Code
	pending  chan exampleResult
	cancel   context.CancelFunc
	err      error

	measure   widget.Clickable
	measuring chan string
	report    string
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
	s.measuring = nil
	s.report = ""
}

func (s *exampleSheet) show(gtx layout.Context) {
	s.open = true
	s.list = gui.NewVerticalSelectList()
	gtx.Execute(key.FocusCmd{Tag: &s.list})
}

func (s *exampleSheet) layout(gtx layout.Context, ui *FileUI) {
	for i := range s.targets {
		if s.targets[i].Clicked(gtx) && i != s.arch {
			s.stop()
			s.arch = i
		}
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
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return s.layoutHeading(gtx, th, ex.title)
				}),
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
			gtx.Constraints.Min.Y = 0
			return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
				layout.Rigid(gui.Checkbox{Theme: th, Value: &s.native, Label: "Native syntax"}.Layout),
				layout.Rigid(layout.Spacer{Width: 24}.Layout),
				layout.Rigid(gui.Button{Theme: th, Clickable: &s.close, Text: "Close", Primary: true}.Layout),
			)
		},
	}.Layout(gtx, s)
}

func (s *exampleSheet) layoutHeading(gtx layout.Context, th *gui.Theme, title string) layout.Dimensions {
	children := []layout.FlexChild{layout.Flexed(1, th.Title(title))}
	for i := range exampleTargets {
		children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Left: 6, Bottom: 10}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return s.layoutTarget(gtx, th, i)
			})
		}))
	}
	return layout.Flex{Alignment: layout.Middle}.Layout(gtx, children...)
}

func (s *exampleSheet) layoutTarget(gtx layout.Context, th *gui.Theme, i int) layout.Dimensions {
	click := &s.targets[i]
	return click.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		semantic.RadioButton.Add(gtx.Ops)
		semantic.SelectedOp(s.arch == i).Add(gtx.Ops)
		label := th.Label(exampleTargets[i], 0.95)
		label.MaxLines = 1
		bg := th.Colors.Fill
		if s.arch == i {
			bg, label.Color = th.Colors.Accent, th.Colors.AccentText
		} else if click.Hovered() {
			bg = th.Colors.Hover
		}
		return layout.Background{}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			size := gtx.Constraints.Min
			paint.FillShape(gtx.Ops, bg, clip.UniformRRect(image.Rectangle{Max: size}, size.Y/2).Op(gtx.Ops))
			return layout.Dimensions{Size: size}
		}, func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Top: 5, Bottom: 5, Left: 12, Right: 12}.Layout(gtx, label.Layout)
		})
	})
}

func (s *exampleSheet) layoutCode(gtx layout.Context, ui *FileUI) layout.Dimensions {
	th := ui.Theme
	arch := exampleTargets[s.arch]
	if s.listings[s.arch] == nil && s.err == nil {
		if s.pending == nil {
			ctx, cancel := context.WithCancel(context.Background())
			results := make(chan exampleResult, 1)
			s.pending, s.cancel = results, cancel
			ui.workers.Go(func() {
				codes, err := buildExamples(ctx, arch)
				results <- exampleResult{codes, err}
			})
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
		s.sums = exampleSums(s.code.Analysis(), ui.Settings.cpuFor(&s.code), sumVariables[examples[s.list.Selected].name])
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
	loops := sidebar.LoopStyle{
		Loops: &s.loops, CPU: ui.Settings.cpuFor(&s.code), Native: s.native.Value,
		Listing: sidebar.Listing{Code: &s.code, Theme: th},
	}
	viewStyle := codeview.Style{
		UI: &s.code, Theme: th, TextHeight: th.TextSize,
		CPU: loops.CPU, LoopInfo: loops.Info, Cost: ui.Settings.Cost, ShowDependencies: ui.ShowDependencies,
		TimelineWidth: ui.timelineColumn(),
		Syntax:        syntax.PaletteFor(ui.Settings.SyntaxStyle, codeview.SyntaxColors(th.Colors)),
		ShowGo:        !s.native.Value, ShowNative: s.native.Value, ShowSource: true, ShowHelp: true,
		Marks: disasm.AllMarks, SyncScroll: true,
		CopyText: func(gtx layout.Context, text string) { ui.writeClipboardText(gtx, text, "Copied selection") },
	}
	if len(s.sums) == 0 {
		return viewStyle.Layout(gtx)
	}
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions { return loops.LayoutAccumulators(gtx, s.sums) }),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			if arch != runtime.GOARCH {
				return layout.Dimensions{}
			}
			return s.layoutBenchmark(gtx, ui, loops.CPU)
		}),
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			viewStyle.LoopTrace = loops.Trace
			return viewStyle.Layout(gtx)
		}))
}

func (s *exampleSheet) layoutBenchmark(gtx layout.Context, ui *FileUI, cpu string) layout.Dimensions {
	th := ui.Theme
	if s.measure.Clicked(gtx) && s.measuring == nil {
		ctx, cancel := context.WithCancel(context.Background())
		ch := make(chan string, 1)
		s.measuring, s.cancel = ch, cancel
		ui.workers.Go(func() {
			report, err := benchmarkLoops(ctx, cpu, "200ms")
			if err != nil {
				ch <- err.Error()
				return
			}
			ch <- report.String()
		})
	}
	if s.measuring != nil {
		select {
		case report := <-s.measuring:
			s.stop()
			s.report = report
		default:
			gtx.Execute(op.InvalidateCmd{At: gtx.Now.Add(100 * time.Millisecond)})
			return th.Muted("Benchmarking one, two and four accumulators…", 0.9).Layout(gtx)
		}
	}
	text := s.report
	if text == "" {
		text = "Compare all three loops on this machine. Speedups are relative to one accumulator."
	}
	return layout.Inset{Bottom: 6}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
			layout.Rigid(gui.Button{Theme: th, Clickable: &s.measure, Text: "Run benchmarks"}.Layout),
			layout.Rigid(layout.Spacer{Width: 10}.Layout),
			layout.Flexed(1, th.Label(text, 0.88).Layout))
	})
}

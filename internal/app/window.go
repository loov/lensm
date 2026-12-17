package app

import (
	"cmp"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"gioui.org/app"
	"gioui.org/font"
	"gioui.org/io/clipboard"
	"gioui.org/io/event"
	"gioui.org/io/key"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/text"
	"gioui.org/widget"
	"gioui.org/widget/material"
	"gioui.org/x/explorer"

	"loov.dev/lensm/internal/codeview"
	"loov.dev/lensm/internal/comments"
	"loov.dev/lensm/internal/disasm"
	"loov.dev/lensm/internal/graphs"
	"loov.dev/lensm/internal/gui"
	"loov.dev/lensm/internal/mcp"
	"loov.dev/lensm/internal/syntax"
)

type FileUIConfig struct {
	Path         string
	Watch        bool
	Context      int
	CommentsPath string
	// ProfilePath is a pprof profile of the binary to show.
	ProfilePath string
	// BaseProfilePath is a profile to compare the profile with, in the
	// graphs.
	BaseProfilePath string
	// ProfileSample names the profile's value to show, such as
	// "alloc_space bytes"; empty is the profile's default.
	ProfileSample string
}

type FileUI struct {
	Windows *gui.Windows
	Theme   *gui.Theme

	Config   FileUIConfig
	Settings AppSettings

	LoadError error

	Document
	// The loader keeps watching this request even after its first result.
	requested fileLoadRequest
	Funcs     *gui.FilterList[disasm.Func]

	// Active code view.
	Navigation
	Tabs gui.Tabs

	// split divides the function list from the code view.
	split gui.Split
	// graphSplit divides the code from the profile graph on its right.
	graphSplit gui.Split
	// belowSplit divides the sidebar and code from a graph below them.
	belowSplit gui.Split

	// Window chrome.
	AppMenu        gui.Menu
	submenu        int
	GoToButton     widget.Clickable
	BackButton     widget.Clickable
	ForwardButton  widget.Clickable
	BackTip        gui.Tooltip
	ForwardTip     gui.Tooltip
	HistoryMenu    gui.Menu
	HistoryTip     gui.Tooltip
	SettingsTip    gui.Tooltip
	QuickOpen      gui.QuickOpen[disasm.Func]
	EmptyOpen      widget.Clickable
	EmptyExamples  widget.Clickable
	examples       exampleSheet
	SettingsButton widget.Clickable
	side           sidebarState
	shortcutHeld   bool

	// Column toggles and settings.
	ShowGoAsm     widget.Bool
	ShowNativeAsm widget.Bool
	// ShowDiagnostics shows the marks and notes, all of them at once.
	ShowDiagnostics  widget.Bool
	ShowSource       widget.Bool
	ShowAsmHelp      widget.Bool
	ShowDependencies bool
	HoverLinksOnly   widget.Bool
	SyncScroll       widget.Bool
	// SettingsDialog is the state of the settings dialog.
	SettingsDialog settingsDialog
	Comment        codeview.CommentEditor
	openCall       disasm.FuncRef
	Find           findBar
	Shortcuts      shortcutSheet
	Compare        compareView
	Graphs         graphs.View
	// ShowGraph puts the whole profile's graph in place of the code.
	ShowGraph bool

	// GraphButton on the right strip shows and hides the profile graph.
	GraphButton widget.Clickable
	GraphTip    gui.Tooltip
	FlameButton widget.Clickable
	FlameTip    gui.Tooltip
	// ProfileMenu picks the profile value to show.
	ProfileMenu gui.Menu
	// settingsPath is where Settings are saved, empty for none.
	settingsPath string

	unsavedComments map[string]*comments.Store
	MCP             *mcp.AppServer

	window *app.Window
	// menuQueue holds the menu bar items chosen since the last frame;
	// menuStates the checkmarks and enabled items last sent to it.
	menuQueue  []int
	menuStates map[int]uint8
	// fullscreen hides the window buttons, so the toolbar needs no
	// room for them; titleDrag tracks the pointer over its empty space.
	fullscreen    bool
	titleDrag     struct{}
	picker        *explorer.Explorer
	loader        *loader
	invalidate    chan struct{}
	completed     chan func()
	pickerResults chan pickerResult
	codeResults   chan codeResult
	indexResults  chan indexResult
	exited        chan struct{}
	workers       sync.WaitGroup
	flushTimer    *time.Timer
	sessionDirty  bool
	copyStatus    string
	copyStatusAt  time.Time
	saveError     string
	pickerOpen    bool
}

func NewFileUI(windows *gui.Windows, theme *material.Theme) *FileUI {
	settings := DefaultAppSettings()
	path, err := AppSettingsPath()
	if err == nil {
		settings, err = LoadAppSettings(path)
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "unable to load settings: %v\n", err)
	}
	ui := newFileUI(windows, theme, settings)
	ui.settingsPath = path
	return ui
}

func newFileUI(windows *gui.Windows, theme *material.Theme, settings AppSettings) *FileUI {
	ui := &FileUI{Windows: windows, Settings: settings}
	ui.Theme = gui.NewTheme(theme, settings.Dark)
	ui.Funcs = gui.NewFilterList[disasm.Func]()
	ui.ActiveTab = -1
	ui.ShowGoAsm.Value = settings.ShowGoAsm
	ui.ShowNativeAsm.Value = settings.ShowNativeAsm
	ui.ShowDiagnostics.Value = !settings.HideDiagnostics
	ui.ShowSource.Value = settings.ShowSource
	ui.ShowAsmHelp.Value = settings.ShowAsmHelp
	ui.HoverLinksOnly.Value = settings.HoverLinksOnly
	ui.SyncScroll.Value = settings.SyncScroll
	ui.SettingsDialog.SyncScroll.Value = settings.SyncScroll
	ui.split.Axis = layout.Horizontal
	ui.split.Ratio = settings.SidebarRatio
	ui.graphSplit.Axis = layout.Horizontal
	ui.graphSplit.Ratio = settings.GraphRatio
	ui.belowSplit.Axis = layout.Vertical
	ui.belowSplit.Ratio = settings.BelowRatio
	ui.SettingsDialog.TextSize.SingleLine = true
	ui.SettingsDialog.TextSize.Submit = true
	ui.SettingsDialog.TextSize.SetText(strconv.Itoa(settings.TextSize))
	ui.Comments = comments.NewMemory("")
	ui.QuickOpen.Lookup = func(pattern string) (disasm.Func, bool) {
		pc, ok := parseAddress(pattern)
		if !ok {
			return nil, false
		}
		fn := ui.findPC(pc)
		return fn, fn != nil
	}
	return ui
}

func (ui *FileUI) Run(w *app.Window) error {
	var ops op.Ops
	defer ui.Close()

	ui.window = w
	loader := newLoader(loadFile, ui.Config.Watch)
	ui.loader = loader
	defer loader.Close()
	picker := explorer.NewExplorer(w)
	ui.picker = picker
	invalidate := make(chan struct{}, 1)
	ui.invalidate = invalidate
	ui.completed = make(chan func())
	pickerResults := make(chan pickerResult)
	ui.pickerResults = pickerResults
	codeResults := make(chan codeResult)
	ui.codeResults = codeResults
	indexResults := make(chan indexResult)
	ui.indexResults = indexResults
	ui.exited = make(chan struct{})
	profileTick := time.NewTicker(time.Second)
	defer profileTick.Stop()
	flushTimer := time.NewTimer(time.Hour)
	flushTimer.Stop()
	ui.flushTimer = flushTimer
	defer func() {
		// The selected rows change without a save; keep them too.
		ui.saveSessionState()
		ui.flushPending()
	}()
	defer func() {
		ui.window = nil
		ui.picker = nil
		ui.loader = nil
		ui.invalidate = nil
		ui.completed = nil
		ui.pickerResults = nil
		ui.codeResults = nil
		ui.indexResults = nil
		ui.flushTimer = nil
	}()

	if ui.Config.Path != "" {
		ui.requestLoad(ui.Config.Path)
	}
	if nativeMenu {
		installMenu(menuBar)
	}

	var bar titleBar
	events := make(chan event.Event)
	acks := make(chan struct{})

	go func() {
		for {
			ev := w.Event()
			events <- ev
			<-acks
			if _, ok := ev.(app.DestroyEvent); ok {
				return
			}
		}
	}()

	for {
		select {
		case result := <-loader.Results():
			ui.finishLoad(result)
			w.Invalidate()
		case apply := <-ui.completed:
			apply()
			w.Invalidate()
		case <-invalidate:
			w.Invalidate()
		case <-windowClosed:
			return nil
		case item := <-menuActions:
			ui.menuQueue = append(ui.menuQueue, item)
			w.Invalidate()
		case res := <-indexResults:
			ui.setIndex(res)
			w.Invalidate()
		case res := <-codeResults:
			ui.setTabCode(res)
			w.Invalidate()
		case <-profileTick.C:
			if ui.profileChanged() {
				ui.loadProfile()
				w.Invalidate()
			}
		case <-flushTimer.C:
			ui.flushPending()
			w.Invalidate()
		case res := <-pickerResults:
			ui.finishPick(res)
			w.Invalidate()
		case e := <-events:
			picker.ListenEvents(e)
			bar.event(e)
			switch e := e.(type) {
			case app.ConfigEvent:
				ui.fullscreen = e.Config.Mode == app.Fullscreen
				// The release can go to another window after a keyboard switch.
				if !e.Config.Focused && ui.shortcutHeld {
					ui.shortcutHeld = false
					w.Invalidate()
				}
			case app.FrameEvent:
				gtx := app.NewContext(&ops, e)
				ui.Layout(gtx)
				e.Frame(gtx.Ops)

			case app.DestroyEvent:
				acks <- struct{}{}
				return e.Err
			}
			acks <- struct{}{}
		}
	}
}

func (ui *FileUI) Layout(gtx layout.Context) {
	colors := ui.Theme.Colors
	paint.FillShape(gtx.Ops, colors.Background, clip.Rect{Max: gtx.Constraints.Max}.Op())

	event.Op(gtx.Ops, ui)
	ui.updateShortcutHints(gtx)
	if ui.examples.open {
		ui.handleMenuBar(gtx)
	} else {
		ui.handleActions(gtx)
	}
	if ui.examples.open {
		defer ui.examples.layout(gtx, ui)
		gtx = gtx.Disabled()
	}

	layout.Flex{
		Axis: layout.Vertical,
	}.Layout(gtx,
		layout.Rigid(ui.layoutToolbar),
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			return layout.Flex{}.Layout(gtx,
				layout.Rigid(ui.layoutStrip),
				layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
					return ui.layoutContent(gtx, colors)
				}),
				layout.Rigid(ui.layoutRightStrip),
			)
		}),
		layout.Rigid(ui.layoutStatus),
	)

	if fn, ok := ui.QuickOpen.Update(gtx); ok {
		tab := ui.openTab(fn, false)
		if pc, ok := parseAddress(ui.QuickOpen.Editor.Text()); ok && tab != nil && fn == ui.findPC(pc) {
			ui.reveal(&tab.Code, comments.Coord{View: ui.assemblyView(), PC: pc})
		}
		// The arrows step through the opened code at once.
		if code := ui.activeCode(); code != nil {
			gtx.Execute(key.FocusCmd{Tag: code})
		}
	}
	ui.QuickOpen.Layout(gtx, ui.Theme, "Go to function")
	if ui.SettingsDialog.open {
		ui.layoutSettings(gtx)
	}
	ui.layoutShortcuts(gtx)
	// Apply the final list selection before Enter pins the preview.
	activated := ui.Funcs.List.Activated()
	if fn := ui.Funcs.SelectedItem; fn != nil {
		if tab := ui.activeTab(); tab == nil || tab.Func != fn {
			ui.previewTab(fn)
			gtx.Execute(op.InvalidateCmd{})
		}
		if activated {
			ui.keepActiveTab()
			gtx.Execute(op.InvalidateCmd{})
		}
	}
	// A call can replace the tab that issued it. Finish its frame first.
	if ref := ui.openCall; ref.Name != "" {
		ui.openCall = disasm.FuncRef{}
		if fn := disasm.Resolve(ui.File, ref); fn != nil {
			ui.openTab(fn, true)
			gtx.Execute(op.InvalidateCmd{})
		}
	}
}

func (ui *FileUI) invalidateMain() {
	if ui.invalidate == nil {
		return
	}
	select {
	case ui.invalidate <- struct{}{}:
	default:
	}
}

func (ui *FileUI) layoutContent(gtx layout.Context, colors gui.UIColors) layout.Dimensions {
	if !ui.ShowGraph || ui.Profile == nil || ui.File == nil {
		return ui.layoutMain(gtx, colors)
	}
	if ui.Graphs.Full {
		return ui.layoutProfileGraph(gtx)
	}
	if !ui.graphBelow() {
		return ui.layoutMain(gtx, colors)
	}
	// Below the sidebar and the code the graph gets the whole width,
	// which suits the flame graph, wide rather than tall.
	dims, moved := ui.belowSplit.Layout(gtx, ui.Theme, 160, 160, func(gtx layout.Context) layout.Dimensions {
		return ui.layoutMain(gtx, colors)
	}, ui.layoutProfileGraph)
	if moved {
		ui.saveSetting(func(s *AppSettings) { s.BelowRatio = ui.belowSplit.Ratio })
	}
	return dims
}

// graphBelow reports whether the profile graph shown goes below the
// code rather than right of it.
func (ui *FileUI) graphBelow() bool {
	if ui.Graphs.Tools.Flame {
		return !ui.Settings.FlameRight
	}
	return ui.Settings.CallGraphBelow
}

// layoutMain draws the sidebar and the code, with the call graph, when
// shown, right of the code.
func (ui *FileUI) layoutMain(gtx layout.Context, colors gui.UIColors) layout.Dimensions {
	var inspector *codeview.Inspector
	var sidebarWidth int
	ui.side.Loops.Trace = nil
	if ui.side.Panel == panelInspector && !ui.Settings.HideSidebar {
		inspector = &ui.side.Inspector
	}
	content := ui.withGraph(func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				if err := cmp.Or(ui.LoadError, ui.profileError, ui.baseError); err != nil {
					return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							txt := ui.Theme.ErrorLabel(err.Error(), 1)
							return layout.UniformInset(6).Layout(gtx, txt.Layout)
						}),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							if ui.File == nil {
								return layout.Dimensions{}
							}
							return ui.layoutCodeTabs(gtx)
						}),
					)
				}
				return ui.layoutCodeTabs(gtx)
			}),
			layout.Rigid(ui.layoutCrumbs),
			layout.Rigid(ui.layoutFind),
			layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
				if ui.LoadError != nil && ui.File == nil {
					return layout.Dimensions{}
				}
				if ui.File == nil && ui.currentPath() == "" {
					return ui.layoutEmptyState(gtx)
				}
				if tab := ui.activeTab(); tab != nil && tab.LoadError != nil {
					txt := ui.Theme.ErrorLabel(tab.LoadError.Error(), 1)
					return layout.UniformInset(6).Layout(gtx, txt.Layout)
				}
				if tab := ui.activeTab(); tab != nil && tab.loading {
					txt := ui.Theme.Muted("Disassembling "+tab.Name+"...", 1)
					return layout.UniformInset(6).Layout(gtx, txt.Layout)
				}
				code := ui.activeCode()
				if code == nil {
					return layout.Dimensions{}
				}
				if ui.Compare.File != nil {
					return ui.layoutCompare(gtx, ui.activeTab())
				}

				gtx.Constraints = layout.Exact(gtx.Constraints.Max)
				return layout.Stack{
					Alignment: layout.SE,
				}.Layout(gtx,
					layout.Expanded(func(gtx layout.Context) layout.Dimensions {
						code.Notes = disasm.AllNotes &^ ui.Settings.HiddenNotes
						marks := disasm.AllMarks &^ ui.Settings.HiddenMarks
						if ui.Settings.HideDiagnostics {
							code.Notes, marks = 0, 0
						}
						return codeview.Style{
							UI:    code,
							Entry: disasm.Ref(ui.activeTab().Func).Entry,
							CPU:   ui.Settings.cpuFor(code),
							Cost:  ui.Settings.Cost,

							Inspector:  inspector,
							Open:       &ui.openCall,
							OnInteract: ui.keepActiveTab,
							CopyText: func(gtx layout.Context, text string) {
								ui.writeClipboardText(gtx, text, "Copied selection")
							},

							Comments:      ui.Comments,
							OnComment:     ui.commentChanged,
							CommentEditor: &ui.Comment,

							Theme:            ui.Theme,
							Syntax:           syntax.PaletteFor(ui.Settings.SyntaxStyle, codeview.SyntaxColors(colors)),
							ShowGo:           ui.ShowGoAsm.Value,
							ShowNative:       ui.ShowNativeAsm.Value,
							ShowSource:       ui.ShowSource.Value,
							ShowHelp:         ui.ShowAsmHelp.Value,
							ShowDependencies: ui.ShowDependencies,
							HoverLinksOnly:   ui.HoverLinksOnly.Value,
							SyncScroll:       ui.SyncScroll.Value,
							Marks:            marks,
							TextHeight:       ui.Theme.TextSize,
							Profile:          ui.Profile,
							LoopInfo:         ui.loopStyle().Info,
							LoopTrace:        ui.side.Loops.Trace,
							SidebarWidth:     sidebarWidth,
						}.Layout(gtx)
					}),
				)
			}),
		)
	})
	if ui.Settings.HideSidebar {
		return content(gtx)
	}
	width := gtx.Constraints.Max.X
	dims, moved := ui.split.Layout(gtx, ui.Theme, ui.side.minWidth(), 240, ui.layoutPanel, func(gtx layout.Context) layout.Dimensions {
		sidebarWidth = width - gtx.Constraints.Max.X
		return content(gtx)
	})
	if moved {
		ui.saveSetting(func(s *AppSettings) { s.SidebarRatio = ui.split.Ratio })
	}
	return dims
}

// withGraph puts the profile graph, when shown, right of content.
func (ui *FileUI) withGraph(content layout.Widget) layout.Widget {
	return func(gtx layout.Context) layout.Dimensions {
		if !ui.ShowGraph || ui.Profile == nil || ui.File == nil || ui.graphBelow() {
			return content(gtx)
		}
		dims, moved := ui.graphSplit.Layout(gtx, ui.Theme, 240, 240, content, ui.layoutProfileGraph)
		if moved {
			ui.saveSetting(func(s *AppSettings) { s.GraphRatio = ui.graphSplit.Ratio })
		}
		return dims
	}
}

// layoutEmptyState invites the user to open a binary when none is loaded.
func (ui *FileUI) layoutEmptyState(gtx layout.Context) layout.Dimensions {
	return layout.Center.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		gtx.Constraints.Max.X = min(gtx.Constraints.Max.X, gtx.Metric.Dp(420))
		return layout.Flex{Axis: layout.Vertical, Alignment: layout.Middle}.Layout(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				title := ui.Theme.Label("No binary open", 1.3)
				title.Font.Weight = font.SemiBold
				return layout.Inset{Bottom: 8}.Layout(gtx, title.Layout)
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				txt := ui.Theme.Muted("Open a Go, C, C++, Rust or TinyGo executable, an object file or a wasm module. "+
					"You can also pass it on the command line: lensm <path>", 0.95)
				txt.Alignment = text.Middle
				return layout.Inset{Bottom: 16}.Layout(gtx, txt.Layout)
			}),
			layout.Rigid(gui.Button{Theme: ui.Theme, Clickable: &ui.EmptyOpen, Text: "Open binary\u2026", Primary: true}.Layout),
			layout.Rigid(layout.Spacer{Height: 8}.Layout),
			layout.Rigid(gui.Button{Theme: ui.Theme, Clickable: &ui.EmptyExamples, Text: "Assembly examples"}.Layout),
		)
	})
}

func (ui *FileUI) writeClipboardText(gtx layout.Context, text, status string) {
	if text == "" {
		return
	}
	gtx.Execute(clipboard.WriteCmd{
		Type: "text/plain",
		Data: io.NopCloser(strings.NewReader(text)),
	})
	ui.copyStatus = status
	ui.copyStatusAt = gtx.Now
}

// Close releases the binary, pinned comparison and background services.
func (ui *FileUI) Close() {
	if ui.exited != nil {
		close(ui.exited)
		ui.exited = nil
	}
	ui.examples.stop()
	if ui.cancel != nil {
		ui.cancel()
	}
	ui.workers.Wait()
	if ui.MCP != nil {
		_ = ui.MCP.Close()
	}
	ui.Document.close()
	ui.setCompare("", nil)
}

package app

import (
	"strconv"

	"gioui.org/io/key"
	"gioui.org/layout"
	"gioui.org/unit"
	"gioui.org/widget"

	"loov.dev/lensm/internal/codeview"
	"loov.dev/lensm/internal/comments"
	"loov.dev/lensm/internal/disasm"
	"loov.dev/lensm/internal/gui"
	"loov.dev/lensm/internal/sidebar"
)

type sidebarState struct {
	// Panel is the sidebar panel picked in the icon strip.
	Panel int

	panelStrip   widget.List
	PanelButtons [panelCount]widget.Clickable
	PanelTips    [panelCount]gui.Tooltip
	WatchButton  widget.Clickable
	WatchTip     gui.Tooltip
	Comments     sidebar.Comments
	Performance  sidebar.Performance
	Calls        sidebar.Calls
	Functions    sidebar.Functions
	Inspector    codeview.Inspector
	Loops        sidebar.Loops
}

func (ui *FileUI) functionsStyle() sidebar.FunctionsStyle {
	return sidebar.FunctionsStyle{
		Functions: &ui.side.Functions, Funcs: ui.Funcs, Theme: ui.Theme,
		Index: ui.Index, IndexError: ui.IndexError, Profile: ui.Profile, ProfileFlat: ui.ProfileFlat,
		Loaded: ui.File != nil, Shortcut: commandShortcut(menuSort),
	}
}

// Panels of the sidebar, picked in the icon strip.
const (
	panelFunctions = iota
	panelComments
	panelInspector
	panelLoops
	panelPerformance
	panelCalls
	panelCount
)

// The strip, tooltips and shortcut sheet use the same numbering.
var sidebarPanels = [panelCount]struct {
	name    string
	icon    *widget.Icon
	divider bool // start a new group
}{
	panelFunctions:   {"Functions", FunctionsIcon, false},
	panelComments:    {"Comments", CommentsIcon, false},
	panelInspector:   {"Instruction inspector", InspectorIcon, true},
	panelLoops:       {"Loops", LoopsIcon, false},
	panelPerformance: {"Performance", PerformanceIcon, false},
	panelCalls:       {"Calls", GraphIcon, true},
}

func panelShortcut(panel int) string { return shortcut(strconv.Itoa(panel + 1)) }

// showPanel reveals the chosen panel even in a short window or when
// the profile graph fills the window. Only clicking the icon toggles it.
func (ui *FileUI) showPanel(panel int) {
	ui.side.Panel, ui.Graphs.Full = panel, false
	ui.showSidebar(true)
	ui.AppMenu.Open, ui.HistoryMenu.Open, ui.ProfileMenu.Open = false, false, false
	ui.side.Functions.Sort.Menu.Open = false
	row := panel
	for _, p := range sidebarPanels[:panel+1] {
		if p.divider {
			row++
		}
	}
	ui.side.panelStrip.ScrollTo(row)
}

// showSidebar shows or hides the panel left of the code.
func (ui *FileUI) showSidebar(show bool) {
	if !show {
		ui.side.Functions.Sort.Menu.Open = false
	}
	if ui.Settings.HideSidebar == !show {
		return
	}
	ui.saveSetting(func(s *AppSettings) { s.HideSidebar = !show })
}

// focusFilter puts the caret at the end of the function filter, showing
// the function list first.
func (ui *FileUI) focusFilter(gtx layout.Context) {
	ui.showPanel(panelFunctions)
	gtx.Execute(key.FocusCmd{Tag: &ui.Funcs.Filter})
	ui.Funcs.Filter.SetCaret(ui.Funcs.Filter.Len(), 0)
}

func (ui *FileUI) layoutStrip(gtx layout.Context) layout.Dimensions {
	th := ui.Theme
	for i := range ui.side.PanelButtons {
		for ui.side.PanelButtons[i].Clicked(gtx) {
			// The open panel's button hides the sidebar, for room. With
			// the graph filling the window, any shows the panel again.
			ui.showSidebar(ui.side.Panel != i || ui.Settings.HideSidebar || ui.Graphs.Full)
			ui.side.Panel, ui.Graphs.Full = i, false
		}
	}
	for ui.side.WatchButton.Clicked(gtx) {
		ui.setWatch(!ui.Config.Watch)
	}
	top := make([]layout.Widget, 0, panelCount+2)
	for i, panel := range sidebarPanels {
		if panel.divider {
			top = append(top, th.StripDivider)
		}
		button := gui.ToolButton{
			Theme: th, Clickable: &ui.side.PanelButtons[i], Tip: &ui.side.PanelTips[i], Icon: panel.icon,
			Description: panel.name + "  " + panelShortcut(i),
			Selected:    ui.side.Panel == i && !ui.Settings.HideSidebar && !(ui.Graphs.Full && ui.ShowGraph),
		}
		if ui.showShortcutHints() {
			button.KeyHint = strconv.Itoa(i + 1)
		}
		top = append(top, button.Layout)
	}
	watch := "Watch for changes"
	if ui.Config.Watch {
		watch = "Stop watching for changes"
	}
	return gui.IconStrip{
		Theme:  th,
		Scroll: &ui.side.panelStrip,
		Top:    top,
		Bottom: []layout.Widget{
			gui.ToolButton{Theme: th, Clickable: &ui.side.WatchButton, Tip: &ui.side.WatchTip, Icon: WatchIcon, Description: watch, Selected: ui.Config.Watch}.Layout,
		},
	}.Layout(gtx)
}

func (ui *FileUI) layoutPanel(gtx layout.Context) layout.Dimensions {
	gtx.Constraints = layout.Exact(gtx.Constraints.Max)
	switch ui.side.Panel {
	case panelInspector:
		return ui.side.Inspector.Layout(gtx, ui.inspectorStyle())
	case panelComments:
		return ui.layoutCommentsPanel(gtx)
	case panelPerformance:
		return ui.performanceStyle().Layout(gtx)
	case panelLoops:
		return ui.loopStyle().Layout(gtx)
	case panelCalls:
		var body disasm.FuncRef
		if tab := ui.activeTab(); tab != nil {
			body = disasm.Ref(tab.Func)
		}
		return sidebar.CallsStyle{Body: body, OpenBody: func(ref disasm.FuncRef) { ui.openTab(disasm.Resolve(ui.File, ref), true) }, Calls: &ui.side.Calls, Style: ui.graphStyle(), Index: ui.Index, IndexError: ui.IndexError, Loaded: ui.File != nil}.Layout(gtx)
	}
	f := &ui.side.Functions
	if ui.QuickOpen.Open || ui.Shortcuts.Open || ui.SettingsDialog.open || ui.examples.open {
		f.Sort.Menu.Open = false
	}
	f.Sort.KeyHint = ""
	if ui.showShortcutHints() {
		f.Sort.KeyHint = commands[menuSort].key
	}
	return ui.functionsStyle().Layout(gtx)
}

func (ui *FileUI) listing() sidebar.Listing {
	return sidebar.Listing{Theme: ui.Theme, Code: ui.activeCode(), Profile: ui.Profile,
		Comparing: ui.Compare.File != nil, Reveal: ui.revealAssembly}
}

func (ui *FileUI) loopStyle() sidebar.LoopStyle {
	listing := ui.listing()
	return sidebar.LoopStyle{CPU: ui.Settings.cpuFor(listing.Code), Loops: &ui.side.Loops, Listing: listing, Native: ui.assemblyView() == comments.ViewNativeAsm}
}

func (ui *FileUI) inspectorStyle() codeview.Style {
	code := ui.activeCode()
	return codeview.Style{
		UI: code, Theme: ui.Theme, CPU: ui.Settings.cpuFor(code),
		ShowGo: ui.ShowGoAsm.Value, ShowNative: ui.ShowNativeAsm.Value,
	}
}

func (ui *FileUI) performanceStyle() sidebar.PerformanceStyle {
	listing := ui.listing()
	return sidebar.PerformanceStyle{
		Performance: &ui.side.Performance, Listing: listing, CPU: ui.Settings.cpuFor(listing.Code),
		HiddenMarks: ui.Settings.HiddenMarks, HiddenNotes: ui.Settings.HiddenNotes,
		Inspect: func(row int) {
			ui.revealAssembly(row, -1)
			ui.side.Inspector.Pin(ui.inspectorStyle(), row, ui.assemblyView())
			ui.showPanel(panelInspector)
		},
		Change: func(marks disasm.Mark, notes disasm.NoteKind) {
			ui.applySetting(func(s *AppSettings) { s.HiddenMarks, s.HiddenNotes = marks, notes })
		},
	}
}

func (ui *FileUI) assemblyView() comments.View {
	if ui.ShowNativeAsm.Value && !ui.ShowGoAsm.Value {
		return comments.ViewNativeAsm
	}
	return comments.ViewGoAsm
}

func (ui *FileUI) reveal(code *codeview.UI, c comments.Coord) {
	column := &ui.ShowGoAsm
	switch c.View {
	case comments.ViewNativeAsm:
		column = &ui.ShowNativeAsm
	case comments.ViewSource:
		column = &ui.ShowSource
	}
	if !column.Value {
		ui.toggleColumn(column)
	}
	code.Reveal(c)
}

// A loop selects a range. A Performance result only reveals its row.
func (ui *FileUI) revealAssembly(first, last int) {
	view := ui.assemblyView()
	code := ui.activeCode()
	ix := code.Insts[first]
	code.Selection.Clear()
	if last >= first {
		code.Selection.Begin(view, first, false)
		code.Selection.Extend(view, last)
	}
	ui.reveal(code, comments.Coord{View: view, PC: ix.PC, File: ix.File, Line: ix.Line})
	ui.keepActiveTab()
}

// Clear references to the old listing, but keep the panel and filter choices.
func (s *sidebarState) resetDocument() {
	s.Inspector = codeview.Inspector{}
	s.Loops = sidebar.Loops{}
	s.Comments = sidebar.Comments{}
	s.Functions = sidebar.Functions{SortKey: s.Functions.SortKey}
	s.Performance = sidebar.Performance{ShowFilters: s.Performance.ShowFilters, MarkedOnly: widget.Bool{Value: s.Performance.MarkedOnly.Value}}
}

func (s *sidebarState) minWidth() unit.Dp {
	switch s.Panel {
	case panelInspector, panelPerformance, panelCalls, panelLoops:
		return 216
	case panelFunctions:
		if s.Functions.SortKey != sidebar.SortName {
			return 216
		}
	}
	return 120
}

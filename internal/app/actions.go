package app

import (
	"strconv"

	"gioui.org/io/event"
	"gioui.org/io/key"
	"gioui.org/layout"
	"gioui.org/widget"
)

var editorKeys = actionFilters(true)

var windowKeys = actionFilters(false)

func actionFilters(editorFocused bool) []event.Filter {
	filters := []event.Filter{key.Filter{Required: key.ModCtrl, Optional: key.ModShift, Name: key.NameTab}}
	for tag, c := range commands {
		if c.key == "" || tag == menuQuit {
			continue
		}
		filter := key.Filter{Required: key.ModShortcut, Name: key.Name(c.key)}
		if tag == menuFindNext {
			filter.Optional = key.ModShift
		}
		filters = append(filters, filter)
	}
	for i := range sidebarPanels {
		filters = append(filters, key.Filter{Required: key.ModShortcut, Name: key.Name(strconv.Itoa(i + 1))})
	}
	if !editorFocused {
		filters = append(filters,
			key.Filter{Required: key.ModAlt, Name: key.NameLeftArrow},
			key.Filter{Required: key.ModAlt, Name: key.NameRightArrow},
			key.Filter{Name: "?", Optional: key.ModShift},
			key.Filter{Name: "/", Required: key.ModShift},
		)
	}
	return filters
}

func (ui *FileUI) handleActions(gtx layout.Context) {
	ui.Comment.CommitInput(gtx, ui.Comments, ui.commentChanged)
	// widget.Editor claims Option+arrow word-jumps on macOS, and this
	// unfocused poll runs before any editor's Update, so it would steal
	// them from a focused editor. Only listen for Alt+arrows while no
	// text editor has focus.
	editorFocused := gtx.Focused(&ui.Comment.Editor) || gtx.Focused(&ui.Funcs.Filter) || gtx.Focused(&ui.QuickOpen.Editor) ||
		gtx.Focused(&ui.Find.Editor) || gtx.Focused(&ui.Graphs.Tools.Find)
	filters := windowKeys
	if editorFocused {
		filters = editorKeys
	}
	for {
		ev, ok := gtx.Event(filters...)
		if !ok {
			break
		}
		keyEvent, ok := ev.(key.Event)
		if !ok || keyEvent.State != key.Press {
			continue
		}
		// The settings dialog keeps its own keys.
		if ui.SettingsDialog.open {
			continue
		}
		if panel, err := strconv.Atoi(string(keyEvent.Name)); err == nil && panel >= 1 && panel <= panelCount {
			if !ui.QuickOpen.Open && !ui.Shortcuts.Open {
				ui.showPanel(panel - 1)
			}
			continue
		}
		switch keyEvent.Name {
		case key.NameLeftArrow:
			ui.runMenuItem(gtx, menuBack)
		case key.NameRightArrow:
			ui.runMenuItem(gtx, menuForward)
		case "?", "/":
			ui.runMenuItem(gtx, menuShortcuts)
		case key.NameTab:
			if n := len(ui.CodeTabs); n > 0 {
				step := 1
				if keyEvent.Modifiers.Contain(key.ModShift) {
					step = n - 1
				}
				ui.activateTab((ui.ActiveTab + step) % n)
			}
		default:
			for tag, c := range commands {
				if c.key != "" && key.Name(c.key) == keyEvent.Name {
					if tag == menuFindNext && keyEvent.Modifiers.Contain(key.ModShift) {
						ui.stepFind(-1)
					} else {
						ui.runMenuItem(gtx, tag)
					}
					break
				}
			}
		}
	}
	for ui.EmptyExamples.Clicked(gtx) {
		ui.runMenuItem(gtx, menuExamples)
	}
	for ui.EmptyOpen.Clicked(gtx) {
		ui.runMenuItem(gtx, menuOpen)
	}
	for ui.SettingsButton.Clicked(gtx) {
		ui.runMenuItem(gtx, menuSettings)
	}
	for ui.BackButton.Clicked(gtx) {
		ui.runMenuItem(gtx, menuBack)
	}
	for ui.ForwardButton.Clicked(gtx) {
		ui.runMenuItem(gtx, menuForward)
	}
	ui.updateHistoryMenu(gtx)
	for ui.GoToButton.Clicked(gtx) {
		ui.runMenuItem(gtx, menuGoTo)
	}
	ui.AppMenu.MaxHeight = max(1, gtx.Constraints.Max.Y-gtx.Dp(toolbarHeight+8))
	ui.handleAppMenu(gtx)
	ui.handleMenuBar(gtx)
	ui.handleColumnToggles(gtx)
}

// handleColumnToggles saves the column and diagnostics choices and
// keeps at least one column showing.
func (ui *FileUI) handleColumnToggles(gtx layout.Context) {
	for _, b := range []*widget.Bool{&ui.ShowGoAsm, &ui.ShowNativeAsm, &ui.ShowSource, &ui.ShowDiagnostics} {
		for b.Update(gtx) {
			ui.saveColumns(b)
		}
	}
}

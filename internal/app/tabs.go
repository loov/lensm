package app

import (
	"slices"
	"strconv"
	"strings"

	"gioui.org/layout"
	"gioui.org/widget"

	"loov.dev/lensm/internal/codeview"
	"loov.dev/lensm/internal/disasm"
	"loov.dev/lensm/internal/gui"
)

type CodeTab struct {
	Name    string
	Func    disasm.Func
	Code    codeview.UI
	Preview bool
	// LoadError is why the function failed to disassemble. It is kept
	// apart from FileUI.LoadError, which is about the file.
	LoadError error
	// loading is set while the code is disassembled in the background.
	loading bool
	Tab     widget.Clickable
	Close   widget.Clickable
}

func (ui *Navigation) activeTab() *CodeTab {
	if ui.ActiveTab < 0 || ui.ActiveTab >= len(ui.CodeTabs) {
		return nil
	}
	return ui.CodeTabs[ui.ActiveTab]
}

func (ui *FileUI) activeCode() *codeview.UI {
	tab := ui.activeTab()
	if tab == nil {
		return nil
	}
	return &tab.Code
}

// codeResult is a function disassembled for a tab off the UI thread.
type codeResult struct {
	tab  *CodeTab
	fn   disasm.Func
	code *disasm.Code
	err  error
}

func newCodeTab(fn disasm.Func, preview bool) *CodeTab {
	tab := &CodeTab{Name: fn.Name(), Func: fn, Preview: preview}
	tab.Code.SelectedAsm = -1
	tab.Code.SelectedView = codeview.ViewGoAsm
	tab.Code.ResetScroll()
	return tab
}

// loadTabCode starts disassembly without disturbing a restored view.
func (ui *FileUI) loadTabCode(tab *CodeTab) {
	tab.loading = true
	if ui.loadingCode {
		return
	}
	ui.loadingCode = true
	fn, opts := tab.Func, ui.loadOptions()
	ui.runDocumentTask(func() func() {
		code, err := fn.Load(opts)
		return func() {
			ui.loadingCode = false
			ui.setTabCode(codeResult{tab, fn, code, err})
			// The live tabs are the queue. Replaced previews disappear from it.
			if active := ui.activeTab(); active != nil && active.loading {
				ui.loadTabCode(active)
				return
			}
			for _, next := range ui.CodeTabs {
				if next.loading {
					ui.loadTabCode(next)
					return
				}
			}
		}
	})
}

// setTabCode installs a load result unless the tab has moved on to
// another function since.
func (ui *FileUI) setTabCode(res codeResult) {
	if res.tab.Func != res.fn || !slices.Contains(ui.CodeTabs, res.tab) {
		return
	}
	res.tab.loading = false
	res.tab.LoadError = res.err
	res.tab.Code.SetCode(res.code)
}

// syncNavigation publishes a completed transition to the window.
func (ui *FileUI) syncNavigation() *CodeTab {
	ui.pendingComment = nil
	tab := ui.activeTab()
	var fn disasm.Func
	if tab != nil {
		fn = tab.Func
		if !tab.loading && tab.Code.Code == nil && tab.LoadError == nil {
			ui.loadTabCode(tab)
		}
	}
	ui.Funcs.SelectItem(fn)
	ui.Comment.Reset()
	ui.saveSessionState()
	return tab
}

func (ui *FileUI) previewTab(fn disasm.Func) *CodeTab {
	if fn == nil {
		return nil
	}
	ui.Navigation.show(fn, openPreview)
	return ui.syncNavigation()
}

func (ui *FileUI) openTab(fn disasm.Func, next bool) *CodeTab {
	if fn == nil {
		return nil
	}
	mode := openPinned
	if next {
		mode = openNext
	}
	ui.Navigation.show(fn, mode)
	return ui.syncNavigation()
}

func (ui *FileUI) keepActiveTab() {
	if tab := ui.activeTab(); tab != nil && (tab.Preview || ui.Navigation.browsing) {
		ui.Navigation.activate(ui.ActiveTab, openPinned)
		ui.saveSessionState()
	}
}

func (ui *FileUI) selectTab(i int) {
	if i < 0 || i >= len(ui.CodeTabs) {
		return
	}
	ui.Navigation.activate(i, openPinned)
	ui.syncNavigation()
}

func (ui *FileUI) activateTab(i int) {
	if i < 0 || i >= len(ui.CodeTabs) {
		return
	}
	ui.Navigation.activate(i, activateExisting)
	ui.syncNavigation()
}

func (ui *FileUI) closeTab(i int) {
	if i < 0 || i >= len(ui.CodeTabs) {
		return
	}
	previous := ui.activeTab()
	ui.Navigation.closeTab(i)
	if ui.activeTab() != previous {
		ui.syncNavigation()
	} else {
		ui.saveSessionState()
	}
}

func (ui *FileUI) layoutCodeTabs(gtx layout.Context) layout.Dimensions {
	for i := 0; i < len(ui.CodeTabs); i++ {
		tab := ui.CodeTabs[i]
		for tab.Tab.Clicked(gtx) {
			ui.selectTab(i)
		}
		closed := false
		for tab.Close.Clicked(gtx) {
			ui.closeTab(i)
			closed = true
		}
		if closed {
			i--
		}
	}

	tabs := make([]gui.Tab, len(ui.CodeTabs))
	for i, tab := range ui.CodeTabs {
		tabs[i] = gui.Tab{Tab: &tab.Tab, Close: &tab.Close, Label: gui.ShortName(tab.Name), Italic: tab.Preview}
	}
	return ui.Tabs.Layout(gtx, ui.Theme, tabs, ui.ActiveTab)
}

// parseAddress reads a hex address such as 0x4a2f10, as stack traces
// and profiles print them.
func parseAddress(s string) (uint64, bool) {
	s, ok := strings.CutPrefix(strings.TrimSpace(s), "0x")
	if !ok {
		return 0, false
	}
	pc, err := strconv.ParseUint(s, 16, 64)
	return pc, err == nil
}

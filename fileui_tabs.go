package main

import (
	"slices"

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

// loadTabCode shows fn in tab. A large function takes a good part of a
// second to disassemble, so with an event loop running the work happens
// on a goroutine and setTabCode installs the result.
func (ui *FileUI) loadTabCode(tab *CodeTab, fn disasm.Func) {
	tab.Name = fn.Name()
	tab.Func = fn
	tab.Code = codeview.UI{}
	tab.LoadError = nil
	tab.Code.SelectedAsm = -1
	tab.Code.SelectedView = codeview.ViewGoAsm
	tab.Code.ResetScroll()

	opts := ui.loadOptions()
	if ui.codeResults == nil || ui.File == nil {
		code, err := fn.Load(opts)
		ui.setTabCode(codeResult{tab, fn, code, err})
		return
	}
	tab.loading = true
	// Hold the file open: a reload may close it while this runs.
	file := ui.File.Acquire()
	results, exited := ui.codeResults, ui.exited
	go func() {
		defer file.Close()
		code, err := fn.Load(opts)
		select {
		case results <- codeResult{tab, fn, code, err}:
		case <-exited:
		}
	}()
}

// setTabCode installs a load result unless the tab has moved on to
// another function since.
func (ui *FileUI) setTabCode(res codeResult) {
	if res.tab.Func != res.fn || !slices.Contains(ui.CodeTabs, res.tab) {
		return
	}
	res.tab.loading = false
	res.tab.LoadError = res.err
	if res.code != nil {
		// LayoutJumps writes into the instructions. MCP reads the cached copy.
		code := *res.code
		code.Insts = slices.Clone(code.Insts)
		res.tab.Code.Code = &code
	}
}

// Navigation owns tab membership, selection and the history cursor.
// Moving through history reuses the preview slot without recording a visit.
type Navigation struct {
	CodeTabs  []*CodeTab
	ActiveTab int
	NavigationHistory
}

type openMode int

const (
	openPinned openMode = iota
	openNext
	openPreview
	openHistory
	activateExisting
)

func (n *Navigation) show(fn disasm.Func, mode openMode) {
	preview := mode == openPreview || mode == openHistory
	slot := -1
	for i, t := range n.CodeTabs {
		if t.Name == fn.Name() {
			// Keep the tab slot, but never recycle a view with a load in flight.
			if t.Func != fn {
				n.CodeTabs[i] = &CodeTab{Name: fn.Name(), Func: fn, Preview: t.Preview}
			}
			n.activate(i, mode)
			return
		}
		if preview && t.Preview {
			slot = i
		}
	}
	tab := &CodeTab{Name: fn.Name(), Func: fn, Preview: preview}
	if slot >= 0 {
		n.CodeTabs[slot] = tab
	} else {
		slot = len(n.CodeTabs)
		if mode == openNext && n.activeTab() != nil {
			slot = n.ActiveTab + 1
		}
		n.CodeTabs = slices.Insert(n.CodeTabs, slot, tab)
	}
	n.activate(slot, mode)
}

func (n *Navigation) activate(i int, mode openMode) {
	n.ActiveTab = i
	t := n.activeTab()
	if t == nil {
		return
	}
	if mode == openPinned || mode == openNext {
		t.Preview = false
	}
	if mode != openHistory {
		n.visit(disasm.Ref(t.Func), mode == openPreview && t.Preview)
	}
}

func (n *Navigation) closeTab(i int) {
	n.CodeTabs = slices.Delete(n.CodeTabs, i, i+1)
	active := n.ActiveTab
	if active > i {
		active--
	}
	n.activate(min(active, len(n.CodeTabs)-1), activateExisting)
}

// syncNavigation publishes a completed transition to the window.
func (ui *FileUI) syncNavigation() *CodeTab {
	tab := ui.activeTab()
	var fn disasm.Func
	if tab != nil {
		fn = tab.Func
		if !tab.loading && tab.Code.Code == nil && tab.LoadError == nil {
			ui.loadTabCode(tab, fn)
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
	if tab := ui.activeTab(); tab != nil && tab.Preview {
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

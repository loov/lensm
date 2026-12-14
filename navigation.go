package main

import (
	"slices"
	"strings"

	"gioui.org/layout"

	"loov.dev/lensm/internal/comments"
	"loov.dev/lensm/internal/disasm"
	"loov.dev/lensm/internal/gui"
)

const navigationHistoryLimit = 256

// Navigation owns tab membership, selection and the history cursor.
// Moving through history reuses the preview slot without recording a visit.
type Navigation struct {
	CodeTabs  []*CodeTab
	ActiveTab int
	entries   []disasm.FuncRef
	index     int
	// Consecutive previews share a visit until the tab is kept.
	preview bool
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
				n.CodeTabs[i] = newCodeTab(fn, t.Preview)
			}
			n.activate(i, mode)
			return
		}
		if preview && t.Preview {
			slot = i
		}
	}
	tab := newCodeTab(fn, preview)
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

// restore keeps live views on a rebuild. A different binary uses its
// saved rows, or matches the open tabs by name on the first visit.
func (n *Navigation) restore(file disasm.File, session Session, reload bool, fallback disasm.Func) {
	old, active := n.CodeTabs, ""
	if t := n.activeTab(); t != nil {
		active = t.Name
	}
	n.CodeTabs = nil
	n.ActiveTab = -1
	if !reload {
		n.entries, n.index, n.preview = nil, -1, false
	}
	add := func(ref disasm.FuncRef, preview bool) *CodeTab {
		fn := disasm.Resolve(file, ref)
		if fn == nil {
			return nil
		}
		if n.ActiveTab < 0 || fn.Name() == active {
			n.ActiveTab = len(n.CodeTabs)
		}
		tab := newCodeTab(fn, preview)
		n.CodeTabs = append(n.CodeTabs, tab)
		return tab
	}
	if !reload && len(session.Tabs) > 0 {
		active = session.Active
		for _, saved := range session.Tabs {
			tab := add(disasm.FuncRef{Name: saved.Func, Entry: saved.Entry}, false)
			if tab != nil && saved.View != "" {
				tab.Code.Reveal(comments.Coord{View: saved.View, File: saved.File, Line: saved.Line, PC: saved.PC})
			}
		}
	} else {
		for _, prev := range old {
			ref := disasm.FuncRef{Name: prev.Name}
			if reload {
				ref = disasm.Ref(prev.Func)
			}
			if tab := add(ref, reload && prev.Preview); tab != nil && reload {
				tab.Code.KeepView(&prev.Code)
			}
		}
	}
	if t := n.activeTab(); t != nil {
		// A rebuild can move the body without changing the visit.
		if reload && n.index >= 0 && n.index < len(n.entries) && n.entries[n.index].Name == t.Name {
			n.entries[n.index] = disasm.Ref(t.Func)
		} else {
			n.visit(disasm.Ref(t.Func), t.Preview)
		}
	} else if fallback != nil {
		n.show(fallback, openPinned)
	}
}

func (n *Navigation) visit(v disasm.FuncRef, preview bool) {
	if v.Name == "" {
		return
	}
	if n.index >= 0 && n.index < len(n.entries) && n.entries[n.index] == v {
		n.preview = n.preview && preview
		return
	}
	if preview && n.preview && n.index == len(n.entries)-1 {
		n.entries[n.index] = v
		return
	}
	n.preview = preview
	if n.index+1 < len(n.entries) {
		n.entries = n.entries[:n.index+1]
	}
	n.entries = append(n.entries, v)
	if len(n.entries) > navigationHistoryLimit {
		drop := len(n.entries) - navigationHistoryLimit
		n.entries = n.entries[drop:]
	}
	n.index = len(n.entries) - 1
}

func (n *Navigation) CanBack() bool {
	return n.index > 0
}

func (n *Navigation) CanForward() bool {
	return n.index >= 0 && n.index+1 < len(n.entries)
}

// Entries returns the visits, oldest first, and the index of the
// current one.
func (n *Navigation) Entries() ([]disasm.FuncRef, int) {
	return n.entries, n.index
}

func (n *Navigation) Current() string {
	if n.index < 0 || n.index >= len(n.entries) {
		return ""
	}
	return n.entries[n.index].Name
}

// Keep the cursor on the visible entry if the destination disappeared.
func (n *Navigation) goTo(file disasm.File, i int) bool {
	if i < 0 || i >= len(n.entries) {
		return false
	}
	fn := disasm.Resolve(file, n.entries[i])
	if fn == nil {
		return false
	}
	n.index = i
	n.entries[i] = disasm.Ref(fn)
	n.preview = false
	n.show(fn, openHistory)
	return true
}

func (ui *FileUI) navigateBack()    { ui.navigateHistory(ui.Navigation.index-1, -1) }
func (ui *FileUI) navigateForward() { ui.navigateHistory(ui.Navigation.index+1, 1) }

func (ui *FileUI) navigateHistory(i, step int) {
	for i >= 0 && i < len(ui.Navigation.entries) {
		if ui.Navigation.goTo(ui.File, i) {
			ui.syncNavigation()
			ui.copyStatus = ""
			ui.invalidateMain()
			return
		}
		if step == 0 {
			return
		}
		i += step
	}
}

func (ui *FileUI) layoutHistoryPanel(gtx layout.Context) layout.Dimensions {
	entries, current := ui.Navigation.Entries()
	// Newest first.
	at := func(i int) int { return len(entries) - 1 - i }
	if i, ok := ui.HistoryList.Clicked(gtx); ok && i < len(entries) {
		ui.navigateHistory(at(i), 0)
	}
	return gui.PanelFrame{Theme: ui.Theme, Title: "HISTORY"}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		if len(entries) == 0 {
			return gui.PanelNote(ui.Theme, "Functions you visit show up here.")(gtx)
		}
		return ui.HistoryList.Layout(gtx, ui.Theme, len(entries), at(current), func(i int) (string, string) {
			pkg, name := gui.SplitPackage(entries[at(i)].Name)
			return name, strings.TrimSuffix(pkg, ".")
		})
	})
}

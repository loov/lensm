package app

import (
	"slices"

	"loov.dev/lensm/internal/comments"
	"loov.dev/lensm/internal/disasm"
)

const navigationHistoryLimit = 256

// Navigation owns tab membership, selection and the history cursor.
// Moving through history reuses the preview slot without recording a visit.
type Navigation struct {
	CodeTabs  []*CodeTab
	ActiveTab int
	entries   []disasm.FuncRef
	index     int
	// Browsing shares one visit even when it passes a pinned tab.
	browsing bool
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
		n.visit(disasm.Ref(t.Func), mode == openPreview)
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
		n.entries, n.index, n.browsing = nil, -1, false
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
	if !reload && session.Path != "" {
		if len(session.Tabs) == 0 {
			return
		}
		active = session.Active
		for _, saved := range session.Tabs {
			tab := add(disasm.FuncRef{Name: saved.Func, Entry: saved.Entry}, false)
			if tab != nil && saved.View != "" && saved.matches(tab.Func) {
				tab.Code.Reveal(comments.Coord{View: saved.View, File: saved.File, Line: saved.Line, PC: saved.PC})
			}
		}
	} else {
		for _, prev := range old {
			ref := disasm.FuncRef{Name: prev.Name}
			if reload {
				ref = disasm.Ref(prev.Func)
			}
			if tab := add(ref, prev.Preview); tab != nil && reload {
				tab.Code.KeepView(&prev.Code, disasm.Ref(tab.Func) == ref)
			}
		}
	}
	if reload && len(n.entries) != 0 {
		n.reconcile(file)
		if len(n.entries) != 0 {
			if t := n.activeTab(); t == nil || disasm.Ref(t.Func) != n.entries[n.index] {
				n.goTo(file, n.index)
			}
			return
		}
	}
	if t := n.activeTab(); t != nil {
		n.visit(disasm.Ref(t.Func), t.Preview)
	} else if fallback != nil {
		n.show(fallback, openPinned)
	}
}

// A rebuild can move or remove any visit. Prefer the previous surviving
// visit if the current one vanished, keeping forward history intact.
func (n *Navigation) reconcile(file disasm.File) {
	// Resolve all visits in one pass over the binary.
	first := make(map[string]disasm.FuncRef)
	for _, ref := range n.entries {
		first[ref.Name] = disasm.FuncRef{}
	}
	live := make(map[disasm.FuncRef]bool)
	for _, fn := range file.Funcs() {
		if ref, ok := first[fn.Name()]; ok {
			body := disasm.Ref(fn)
			live[body] = true
			if ref.Name == "" {
				first[body.Name] = body
			}
		}
	}
	visits := n.entries[:0]
	index := -1
	for i, ref := range n.entries {
		if !live[ref] {
			ref = first[ref.Name]
		}
		if ref.Name == "" {
			continue
		}
		if len(visits) == 0 || visits[len(visits)-1] != ref {
			visits = append(visits, ref)
		}
		if i <= n.index || index < 0 {
			index = len(visits) - 1
		}
	}
	n.entries, n.index = visits, index
}

func (n *Navigation) visit(v disasm.FuncRef, preview bool) {
	if v.Name == "" {
		return
	}
	if n.index >= 0 && n.index < len(n.entries) && n.entries[n.index] == v {
		n.browsing = n.browsing && preview
		return
	}
	if preview && n.browsing && n.index == len(n.entries)-1 {
		if n.index > 0 && n.entries[n.index-1] == v {
			n.entries = n.entries[:n.index]
			n.index--
			n.browsing = false
		} else {
			n.entries[n.index] = v
		}
		return
	}
	n.browsing = preview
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
	n.browsing = false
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

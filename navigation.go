package main

import (
	"strings"

	"gioui.org/layout"

	"loov.dev/lensm/internal/gui"
)

const navigationHistoryLimit = 256

type functionVisit struct {
	name  string
	entry uint64
}

// NavigationHistory tracks function visits independently from open tabs.
type NavigationHistory struct {
	entries []functionVisit
	index   int
	// preview marks the current entry as a preview visit, which the next
	// preview visit replaces.
	preview bool
}

func (h *NavigationHistory) Reset() {
	h.entries = nil
	h.index = -1
	h.preview = false
}

// Visit records a visit to name.
func (h *NavigationHistory) Visit(name string) { h.visit(functionVisit{name: name}, false) }

// VisitPreview records a preview visit. Consecutive previews, such as
// arrowing through the function list, share one entry, so Back skips
// over everything passed on the way.
func (h *NavigationHistory) VisitPreview(name string) { h.visit(functionVisit{name: name}, true) }

func (h *NavigationHistory) visit(v functionVisit, preview bool) {
	if v.name == "" {
		return
	}
	if h.index >= 0 && h.index < len(h.entries) && h.entries[h.index] == v {
		h.preview = h.preview && preview
		return
	}
	if preview && h.preview && h.index == len(h.entries)-1 {
		h.entries[h.index] = v
		return
	}
	h.preview = preview
	if h.index+1 < len(h.entries) {
		h.entries = h.entries[:h.index+1]
	}
	h.entries = append(h.entries, v)
	if len(h.entries) > navigationHistoryLimit {
		drop := len(h.entries) - navigationHistoryLimit
		h.entries = h.entries[drop:]
	}
	h.index = len(h.entries) - 1
}

func (h *NavigationHistory) CanBack() bool {
	return h.index > 0
}

func (h *NavigationHistory) CanForward() bool {
	return h.index >= 0 && h.index+1 < len(h.entries)
}

func (h *NavigationHistory) Back() (string, bool) {
	if !h.CanBack() {
		return "", false
	}
	h.index--
	return h.Current(), true
}

func (h *NavigationHistory) Forward() (string, bool) {
	if !h.CanForward() {
		return "", false
	}
	h.index++
	return h.Current(), true
}

// Entries returns the visits, oldest first, and the index of the
// current one.
func (h *NavigationHistory) Entries() ([]functionVisit, int) {
	return h.entries, h.index
}

// Go moves to entry i, as Back or Forward repeated would.
func (h *NavigationHistory) Go(i int) (string, bool) {
	if i < 0 || i >= len(h.entries) {
		return "", false
	}
	h.index = i
	return h.Current(), true
}

func (h *NavigationHistory) Current() string {
	if h.index < 0 || h.index >= len(h.entries) {
		return ""
	}
	return h.entries[h.index].name
}

func (ui *FileUI) recordNavigation(name string, preview bool) {
	if ui.navigatingHistory {
		return
	}
	ui.Navigation.visit(functionVisit{name: name, entry: funcEntry(ui.activeTab().Func)}, preview)
}

func (ui *FileUI) navigateBack() {
	for ui.Navigation.CanBack() {
		name, _ := ui.Navigation.Back()
		if ui.navigateHistoryEntry(name) {
			return
		}
	}
}

func (ui *FileUI) navigateForward() {
	for ui.Navigation.CanForward() {
		name, _ := ui.Navigation.Forward()
		if ui.navigateHistoryEntry(name) {
			return
		}
	}
}

func (ui *FileUI) navigateHistoryEntry(name string) bool {
	fn := ui.findFuncEntry(name, ui.Navigation.entries[ui.Navigation.index].entry)
	if fn == nil {
		return false
	}
	// previewTab activates an open tab as it is, and shows a closed one
	// in the preview slot, so going back doesn't pin or add tabs.
	ui.navigatingHistory = true
	ui.previewTab(fn)
	ui.navigatingHistory = false
	ui.copyStatus = ""
	ui.invalidateMain()
	return true
}

func (ui *FileUI) layoutHistoryPanel(gtx layout.Context) layout.Dimensions {
	entries, current := ui.Navigation.Entries()
	// Newest first.
	at := func(i int) int { return len(entries) - 1 - i }
	if i, ok := ui.HistoryList.Clicked(gtx); ok && i < len(entries) {
		if name, ok := ui.Navigation.Go(at(i)); ok {
			ui.navigateHistoryEntry(name)
		}
	}
	return gui.PanelFrame{Theme: ui.Theme, Title: "HISTORY"}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		if len(entries) == 0 {
			return gui.PanelNote(ui.Theme, "Functions you visit show up here.")(gtx)
		}
		return ui.HistoryList.Layout(gtx, ui.Theme, len(entries), at(current), func(i int) (string, string) {
			pkg, name := gui.SplitPackage(entries[at(i)].name)
			return name, strings.TrimSuffix(pkg, ".")
		})
	})
}

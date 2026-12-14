package main

import (
	"strings"

	"gioui.org/layout"

	"loov.dev/lensm/internal/disasm"
	"loov.dev/lensm/internal/gui"
)

const navigationHistoryLimit = 256

// NavigationHistory tracks function visits independently from open tabs.
type NavigationHistory struct {
	entries []disasm.FuncRef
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
func (h *NavigationHistory) Visit(name string) { h.visit(disasm.FuncRef{Name: name}, false) }

// VisitPreview records a preview visit. Consecutive previews, such as
// arrowing through the function list, share one entry, so Back skips
// over everything passed on the way.
func (h *NavigationHistory) VisitPreview(name string) { h.visit(disasm.FuncRef{Name: name}, true) }

func (h *NavigationHistory) visit(v disasm.FuncRef, preview bool) {
	if v.Name == "" {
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
func (h *NavigationHistory) Entries() ([]disasm.FuncRef, int) {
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
	return h.entries[h.index].Name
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

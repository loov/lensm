package app

import (
	"fmt"
	"os"
	"slices"
	"time"

	"loov.dev/lensm/internal/codeview"
	"loov.dev/lensm/internal/comments"
	"loov.dev/lensm/internal/disasm"
)

// scheduleFlush arranges for buffered comment and settings changes to
// reach disk once the user pauses, instead of on every keystroke or tab
// switch. Main event loop only.
func (ui *FileUI) scheduleFlush() {
	if ui.flushTimer == nil {
		ui.flushPending()
		return
	}
	ui.flushTimer.Reset(time.Second)
}

func (ui *FileUI) flushPending() {
	ui.saveError = ""
	// A FileUI without a settings path, as in tests, doesn't save.
	if ui.sessionDirty && ui.settingsPath != "" {
		if err := SaveAppSettings(ui.settingsPath, ui.savedSettings, ui.Settings); err != nil {
			ui.saveError = "settings not saved: " + err.Error()
			fmt.Fprintf(os.Stderr, "unable to save settings: %v\n", err)
		} else {
			ui.savedSettings = ui.Settings
			ui.sessionDirty = false
		}
	}
	for path, store := range ui.unsavedComments {
		if ui.flushComments(store) {
			delete(ui.unsavedComments, path)
		}
	}
	ui.flushComments(ui.Comments)
}

func (ui *FileUI) saveSessionState() {
	if ui.File == nil || ui.loadedPath == "" {
		return
	}
	old, _ := ui.Settings.session(ui.loadedPath)
	oldRows := map[disasm.FuncRef]TabSession{}
	for _, tab := range old.Tabs {
		oldRows[disasm.FuncRef{Name: tab.Func, Entry: tab.Entry}] = tab
	}
	session := Session{Path: ui.loadedPath, ProfileSample: ui.Config.ProfileSample}
	session.Profile = comments.CleanPath(ui.Config.ProfilePath)
	session.BaseProfile = comments.CleanPath(ui.Config.BaseProfilePath)
	for _, tab := range ui.CodeTabs {
		if tab.Name == "" || tab.Preview {
			continue
		}
		ref := disasm.Ref(tab.Func)
		saved := selectedRow(tab, oldRows[ref])
		saved.Func = tab.Name
		saved.Entry = ref.Entry
		session.Tabs = append(session.Tabs, saved)
	}
	if tab := ui.activeTab(); tab != nil && !tab.Preview {
		session.Active = tab.Name
	}
	if ui.Settings.LastPath == ui.loadedPath && old.Active == session.Active && slices.Equal(old.Tabs, session.Tabs) &&
		old.Profile == session.Profile && old.ProfileSample == session.ProfileSample && old.BaseProfile == session.BaseProfile {
		return
	}

	settings := ui.Settings.withSession(session)
	settings.LastPath = ui.loadedPath
	ui.Settings = settings
	ui.sessionDirty = true
	ui.scheduleFlush()
}

// Save an explicit navigation target even if the tab hasn't rendered yet.
func selectedRow(tab *CodeTab, saved TabSession) TabSession {
	code := &tab.Code
	if c, ok := code.PendingReveal(); ok {
		saved = TabSession{View: c.View, File: c.File, Line: c.Line, PC: c.PC}
	} else if code.Loaded() {
		switch {
		case code.SelectedView == codeview.ViewSource && code.SelectedLine > 0:
			return TabSession{View: code.SelectedView, File: code.SelectedFile, Line: code.SelectedLine}
		case 0 <= code.SelectedAsm && code.SelectedAsm < len(code.Insts):
			return TabSession{View: code.SelectedView, PC: code.Insts[code.SelectedAsm].PC}
		}
	}
	if saved.View != "" && saved.View != codeview.ViewSource {
		if !saved.matches(tab.Func) || code.Loaded() && saved.View.AssemblyRow(code.Code, saved.PC) < 0 {
			return TabSession{}
		}
	}
	return saved
}

// A saved PC can belong to a namesake or to a previous build.
func (s TabSession) matches(fn disasm.Func) bool {
	if r, ok := fn.(disasm.Ranged); ok && s.View != codeview.ViewSource {
		entry, size := r.Range()
		// Wasm uses instruction indices. Validate them when the listing loads.
		if entry == 0 && size == 0 {
			return s.Entry == 0
		}
		return (s.Entry == 0 || s.Entry == entry) && s.PC >= entry && s.PC-entry < size
	}
	return true
}

package app

import (
	"os"
	"path/filepath"
	"testing"

	"gioui.org/layout"
	"gioui.org/op"

	"loov.dev/lensm/internal/disasm"
)

func TestSettingsKeepUnreadableConfig(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	backup := path + ".corrupt"
	if err := os.WriteFile(path, []byte("{"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(backup, []byte("first"), 0600); err != nil {
		t.Fatal(err)
	}
	check := func(path, want string) {
		t.Helper()
		if got, err := os.ReadFile(path); err != nil || string(got) != want {
			t.Errorf("%s = %q, %v, want %q", path, got, err, want)
		}
	}
	settings, err := LoadAppSettings(path)
	if err == nil {
		t.Fatal("expected a decode error")
	}
	if err := SaveAppSettings(path, DefaultAppSettings(), settings); err == nil {
		t.Error("overwrote a broken config without a backup")
	}
	check(path, "{")
	check(backup, "first")
	if err := os.Remove(backup); err != nil {
		t.Fatal(err)
	}
	if err := SaveAppSettings(path, DefaultAppSettings(), settings); err != nil {
		t.Fatal(err)
	}
	check(backup, "{")
	if _, err := LoadAppSettings(path); err != nil {
		t.Fatal(err)
	}
}

func TestCancelPreservesSession(t *testing.T) {
	ui := NewPreview()
	defer ui.Close()
	dir := t.TempDir()
	ui.Config.Path = filepath.Join(dir, "a")
	file := navigationTestFile{[]disasm.Func{navigationTestFunc("f")}}
	ui.SetFile(file)
	ui.openSettings()
	ui.applySetting(func(s *AppSettings) { s.Dark = true })
	ui.Config.Path = filepath.Join(dir, "b")
	ui.SetFile(file)
	ui.openTab(file.funcs[0], false)
	ui.closeSettings(false)
	session, ok := ui.Settings.session(ui.loadedPath)
	if ui.Settings.Dark || !ok || len(session.Tabs) != 1 || ui.Settings.LastPath != ui.loadedPath {
		t.Errorf("Cancel restored unrelated state: %+v", ui.Settings)
	}
}

func TestTextSizeOverride(t *testing.T) {
	ui := NewPreview()
	defer ui.Close()
	ui.Theme.TextSize = 23
	gtx := layout.Context{Ops: new(op.Ops)}
	ui.runMenuItem(gtx, menuSyncScroll)
	ui.openSettings()
	ui.handleSettingsActions(gtx)
	if ui.Theme.TextSize != 23 || ui.Settings.TextSize != 12 || ui.SettingsDialog.TextSize.Text() != "23" {
		t.Errorf("override lost or persisted on open: %v, %v", ui.Theme.TextSize, ui.Settings.TextSize)
	}
	ui.SettingsDialog.TextSize.SetText("18")
	ui.handleSettingsActions(gtx)
	if ui.Theme.TextSize != 18 || ui.Settings.TextSize != 18 {
		t.Errorf("edit ignored: %v, %v", ui.Theme.TextSize, ui.Settings.TextSize)
	}
	ui.closeSettings(false)
	if ui.Theme.TextSize != 23 || ui.Settings.TextSize != 12 {
		t.Errorf("Cancel did not restore override: %v, %v", ui.Theme.TextSize, ui.Settings.TextSize)
	}
}

func TestIndependentSettingsChanges(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.json")
	open := func() *FileUI {
		ui := NewPreview()
		ui.settingsPath = path
		t.Cleanup(ui.Close)
		return ui
	}
	a, b := open(), open()
	file := navigationTestFile{[]disasm.Func{navigationTestFunc("f")}}
	a.Config.Path = filepath.Join(dir, "a")
	b.Config.Path = filepath.Join(dir, "b")
	a.SetFile(file)
	a.saveSetting(func(s *AppSettings) { s.Dark = true })
	b.SetFile(file)
	b.saveSetting(func(s *AppSettings) { s.ShowSource = false })
	a.saveSetting(func(s *AppSettings) { s.SidebarRatio = 0.3 })
	saved, err := LoadAppSettings(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(saved.Sessions) != 2 || saved.Sessions[0].Path != b.loadedPath || saved.Sessions[1].Path != a.loadedPath || saved.LastPath != b.loadedPath {
		t.Errorf("lost another window's session: %+v", saved.Sessions)
	}
	if !saved.Dark || saved.ShowSource || saved.SidebarRatio != 0.3 {
		t.Errorf("lost another window's preferences: %+v", saved)
	}
}

func TestRevisitKeepsExternalSessionEdits(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.json")
	a, b := filepath.Join(dir, "a"), filepath.Join(dir, "b")
	original := DefaultAppSettings().withSession(Session{Path: a, Profile: "old"}).withSession(Session{Path: b})
	original.LastPath = b
	updated := original.withSession(Session{Path: a, Profile: "new"}).withSession(Session{Path: b})
	if err := SaveAppSettings(path, DefaultAppSettings(), updated); err != nil {
		t.Fatal(err)
	}
	first, _ := original.session(a)
	revisit := original.withSession(first)
	revisit.LastPath = a
	if err := SaveAppSettings(path, original, revisit); err != nil {
		t.Fatal(err)
	}
	saved, err := LoadAppSettings(path)
	if err != nil || len(saved.Sessions) != 2 || saved.Sessions[0].Profile != "new" || saved.LastPath != a {
		t.Errorf("revisit overwrote profile: %v, %v", saved.Sessions, err)
	}
}

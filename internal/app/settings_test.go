package app

import (
	"os"
	"path/filepath"
	"testing"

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
	if err := SaveAppSettings(path, settings); err == nil {
		t.Error("overwrote a broken config without a backup")
	}
	check(path, "{")
	check(backup, "first")
	if err := os.Remove(backup); err != nil {
		t.Fatal(err)
	}
	if err := SaveAppSettings(path, settings); err != nil {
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

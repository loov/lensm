package app

import (
	"os"
	"path/filepath"
	"testing"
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

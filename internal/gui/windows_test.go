package gui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLoadBadFont(t *testing.T) {
	path := filepath.Join(t.TempDir(), "font.ttf")
	check := func() {
		t.Helper()
		if _, err := LoadFonts(path); err == nil || !strings.Contains(err.Error(), path) {
			t.Fatalf("font error = %v", err)
		}
	}
	check()
	if err := os.WriteFile(path, []byte("bad font"), 0600); err != nil {
		t.Fatal(err)
	}
	check()
}

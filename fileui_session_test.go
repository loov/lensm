package main

import (
	"image"
	"path/filepath"
	"testing"

	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/widget/material"

	"loov.dev/lensm/internal/codeview"
	"loov.dev/lensm/internal/disasm"
	"loov.dev/lensm/internal/gui"
)

// TestSessionPerBinary checks that each binary gets its own tabs back,
// with the row selected in them, and its own profile.
func TestSessionPerBinary(t *testing.T) {
	functions := []disasm.Func{navigationTestFunc("main.A"), navigationTestFunc("main.B"), navigationTestFunc("main.C")}
	ui := &FileUI{
		Theme:      gui.NewTheme(material.NewTheme(), false),
		Funcs:      gui.NewFilterList[disasm.Func](),
		Navigation: Navigation{ActiveTab: -1},
	}
	ui.Navigation.Reset()

	ui.Config.Path = "/bin/a"
	ui.SetFile(navigationTestFile{funcs: functions})
	ui.openTab(functions[0], false)
	ui.openTab(functions[1], false)
	code := &ui.activeTab().Code
	code.SelectedView, code.SelectedFile, code.SelectedLine = codeview.ViewSource, "b.go", 7
	ui.Config.ProfilePath, ui.Config.ProfileSample = "/p/a.pprof", "alloc_space bytes"

	ui.Config.Path = "/bin/b"
	if got := ui.currentPath(); got != ui.loadedPath {
		t.Fatalf("advertised %q before loading it", got)
	}
	ui.SetFile(navigationTestFile{funcs: functions})
	ui.openTab(functions[2], false)
	if ui.Config.ProfilePath != "" {
		t.Errorf("b has a's profile %q", ui.Config.ProfilePath)
	}
	// Going back to a loads its profile, which fails here for want of
	// the file, so check what was kept for it.
	want, _ := filepath.Abs("/p/a.pprof")
	if s, _ := ui.Settings.session("/bin/a"); s.Profile != want || s.ProfileSample != "alloc_space bytes" {
		t.Errorf("a's profile kept as %q %q", s.Profile, s.ProfileSample)
	}

	ui.Config.Path = "/bin/a"
	ui.SetFile(navigationTestFile{funcs: functions})
	var names []string
	for _, tab := range ui.CodeTabs {
		names = append(names, tab.Name)
	}
	if len(names) != 2 || names[0] != "main.A" || names[1] != "main.B" || ui.activeTab().Name != "main.B" {
		t.Fatalf("tabs back in a = %q, active %q", names, ui.activeTab().Name)
	}
	s, ok := ui.Settings.session("/bin/a")
	if !ok || len(s.Tabs) != 2 || s.Tabs[1].View != codeview.ViewSource || s.Tabs[1].Line != 7 {
		t.Errorf("session of a = %+v", s)
	}
	if s, _ := ui.Settings.session("/bin/b"); len(s.Tabs) == 0 || s.Tabs[len(s.Tabs)-1].Func != "main.C" {
		t.Errorf("session of b = %+v", s)
	}
}

func TestSettingsReadOldSession(t *testing.T) {
	s := AppSettings{LastPath: "/bin/a", OpenTabs: []string{"main.A", "main.A", "main.B"}, ActiveTab: "main.B"}.normalized()
	got, ok := s.session("/bin/a")
	if !ok || len(got.Tabs) != 2 || got.Active != "main.B" || s.OpenTabs != nil {
		t.Errorf("sessions = %+v, open tabs %q", s.Sessions, s.OpenTabs)
	}
}

func TestReloadAfterFailedOpenUsesVisibleFile(t *testing.T) {
	ui := FileUI{File: disasm.Share(navigationTestFile{}), loadedPath: "open", loader: &loader{requests: make(chan fileLoadRequest, 1)}}
	ui.Config.Path = "failed"
	ui.reload()
	if req := <-ui.loader.requests; req.path != "open" || ui.Config.Path != "open" {
		t.Fatalf("reload requested %q with configured path %q", req.path, ui.Config.Path)
	}
}

func TestSummaryBeforeFirstLoad(t *testing.T) {
	ui := FileUI{Theme: gui.NewTheme(material.NewTheme(), false), Panel: panelSummary}
	gtx := layout.Context{Ops: new(op.Ops), Constraints: layout.Exact(image.Pt(240, 600))}
	ui.layoutPanel(gtx)
}

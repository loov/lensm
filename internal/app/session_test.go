package app

import (
	"image"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"

	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/widget/material"

	"loov.dev/lensm/internal/codeview"
	"loov.dev/lensm/internal/comments"
	"loov.dev/lensm/internal/disasm"
	"loov.dev/lensm/internal/gui"
	"loov.dev/lensm/internal/pprof"
	"loov.dev/lensm/internal/sidebar"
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
	ui := FileUI{Document: Document{File: disasm.Share(navigationTestFile{}), loadedPath: "open"}, loader: &loader{requests: make(chan fileLoadRequest, 1)}}
	ui.Config.Path = "failed"
	ui.reload()
	if req := <-ui.loader.requests; req.path != "open" || ui.Config.Path != "open" {
		t.Fatalf("reload requested %q with configured path %q", req.path, ui.Config.Path)
	}
}

func TestFunctionSortBeforeFirstLoad(t *testing.T) {
	ui := FileUI{Theme: gui.NewTheme(material.NewTheme(), false), Funcs: gui.NewFilterList[disasm.Func]()}
	ui.side.Functions.SortKey = sidebar.SortSize
	gtx := layout.Context{Ops: new(op.Ops), Constraints: layout.Exact(image.Pt(240, 600))}
	ui.layoutPanel(gtx)
}

func TestDocumentSwitch(t *testing.T) {
	ui := FileUI{Funcs: gui.NewFilterList[disasm.Func](), loader: &loader{requests: make(chan fileLoadRequest, 1)}}
	dir := t.TempDir()
	a, b := filepath.Join(dir, "a"), filepath.Join(dir, "b")
	ui.Config.Path = a
	ui.SetFile(navigationTestFile{[]disasm.Func{navigationTestFunc("a")}})
	previous := ui.File
	store := ui.Comments
	ui.BaseProfile = &pprof.Profile{}
	ui.requestLoad(b)
	req := <-ui.loader.requests
	ui.finishLoad(fileLoadResult{generation: req.generation, err: os.ErrNotExist})
	if ui.File != previous || ui.Comments != store || ui.currentPath() != a || ui.LoadError == nil {
		t.Fatal("failed open replaced the document")
	}
	ui.requestLoad(b)
	latest := <-ui.loader.requests
	var closed atomic.Int32
	ui.finishLoad(fileLoadResult{generation: req.generation, file: loaderTestFile{&closed}})
	if closed.Load() != 1 || ui.File != previous {
		t.Fatal("stale load wasn't discarded")
	}
	ui.completed = make(chan func())
	ui.runDocumentTask(func() func() { return func() { ui.Index = &disasm.Index{} } })
	lateIndex := <-ui.completed
	ui.completed = nil
	ui.finishLoad(fileLoadResult{generation: latest.generation, file: navigationTestFile{[]disasm.Func{navigationTestFunc("b")}}})
	defer ui.File.Close()
	lateIndex()
	if ui.currentPath() != b || ui.File == previous || ui.Comments == store || ui.Index != nil || ui.BaseProfile != nil || ui.LoadError != nil {
		t.Fatal("new document kept state from the old file")
	}
}

func TestCPUSetting(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	for cpu, want := range map[string]string{"": "ADL-P", "unavailable": "ADL-P", "ZEN4": "ZEN4"} {
		previous, err := LoadAppSettings(path)
		if err != nil {
			t.Fatal(err)
		}
		settings := previous
		settings.CPU = cpu
		if err := SaveAppSettings(path, previous, settings); err != nil {
			t.Fatal(err)
		}
		got, err := LoadAppSettings(path)
		if err != nil || got.CPU != want {
			t.Fatalf("saved %q, got %q with error %v, want %q", cpu, got.CPU, err, want)
		}
	}
}

func TestCloseProfileDropsComparison(t *testing.T) {
	ui := FileUI{Document: Document{profileState: profileState{Profile: &pprof.Profile{}, BaseProfile: &pprof.Profile{}, ProfileFlat: []int64{3}}}}
	ui.loadProfile()
	if ui.Profile != nil || ui.BaseProfile != nil || ui.ProfileFlat != nil {
		t.Fatal("closed profile still contributes data")
	}
}

func TestNamesakeSession(t *testing.T) {
	ui := NewPreview()
	ui.Config.Path = filepath.Join(t.TempDir(), "binary")
	ui.SetFile(navigationTestFile{[]disasm.Func{sameNameFunc(32), sameNameFunc(16)}})
	defer ui.Close()
	ui.openTab(ui.findPC(32), false).Code.SelectedAsm = 0
	ui.saveSessionState()
	ui.openTab(ui.findPC(16), false)
	s, _ := ui.Settings.session(ui.loadedPath)
	if len(s.Tabs) != 1 || s.Tabs[0].Entry != 16 || s.Tabs[0].PC != 0 {
		t.Fatal(s.Tabs)
	}
	stale := TabSession{Entry: 16, PC: 32, View: codeview.ViewGoAsm}
	if stale.matches(sameNameFunc(16)) || stale.matches(sameNameFunc(32)) {
		t.Fatal("accepted a stale selection")
	}
}

type wasmSessionFunc struct{ navigationTestFunc }

func (wasmSessionFunc) Range() (uint64, uint64) { return 0, 0 }

func TestWasmSession(t *testing.T) {
	s := TabSession{PC: 1, View: codeview.ViewNativeAsm}
	if !s.matches(wasmSessionFunc{}) {
		t.Fatal("rejected wasm index before loading")
	}
}

func TestPendingNavigation(t *testing.T) {
	ui := NewPreview()
	defer ui.Close()
	ui.Config.Path = filepath.Join(t.TempDir(), "bin")
	ui.Settings.Sessions = []Session{{Path: ui.Config.Path, Tabs: []TabSession{{Func: "f", Entry: 16, View: codeview.ViewSource, File: "f.go", Line: 2}}}}
	ui.SetFile(navigationTestFile{[]disasm.Func{sameNameFunc(32)}})
	if got := ui.Settings.Sessions[0].Tabs[0]; got.Line != 2 || got.Entry != 32 {
		t.Fatal(got)
	}

	code := ui.activeCode()
	code.Insts = append(code.Insts, disasm.Inst{Text: "other", PC: 33})
	ui.reveal(code, comments.Coord{View: comments.ViewGoAsm, PC: 33})
	ui.Find.Open = true
	ui.Find.Editor.SetText("RET")
	ui.layoutFind(layout.Context{Ops: new(op.Ops), Constraints: layout.Exact(image.Pt(800, 200))})
	ui.saveSessionState()
	if got := ui.Settings.Sessions[0].Tabs[0]; got.PC != 33 || got.View != codeview.ViewGoAsm {
		t.Fatal(got)
	}
}

func TestWasmStaleSelection(t *testing.T) {
	tab := newCodeTab(wasmSessionFunc{"f"}, false)
	tab.Code.Code = &disasm.Code{Arch: "wasm", Insts: []disasm.Inst{{Text: "nop"}}}
	saved := TabSession{View: codeview.ViewGoAsm, PC: 100}
	if got := selectedRow(tab, saved); got.View != "" {
		t.Fatal(got)
	}
	tab.Code.Reveal(comments.Coord{View: saved.View, PC: saved.PC})
	if got := selectedRow(tab, saved); got.View != "" {
		t.Fatal(got)
	}
}

func TestRestoreEmptySession(t *testing.T) {
	ui := NewPreview()
	defer ui.Close()
	dir := t.TempDir()
	ui.Config.Path = filepath.Join(dir, "a")
	f := navigationTestFile{[]disasm.Func{navigationTestFunc("x"), navigationTestFunc("y")}}
	ui.SetFile(f)
	ui.closeTab(0)
	ui.Config.Path = filepath.Join(dir, "b")
	ui.SetFile(f)
	ui.openTab(f.funcs[1], false)
	ui.Config.Path = filepath.Join(dir, "a")
	ui.SetFile(f)
	if len(ui.CodeTabs) != 0 {
		t.Errorf("restored %d tabs after closing every tab", len(ui.CodeTabs))
	}
}

func TestReloadEmptyTabs(t *testing.T) {
	ui := NewPreview()
	defer ui.Close()
	ui.Config.Path = t.TempDir() + "/a"
	file := navigationTestFile{[]disasm.Func{sameNameFunc(16)}}
	ui.SetFile(file)
	ui.closeTab(0)
	ui.SetFile(file)
	if len(ui.CodeTabs) != 0 {
		t.Fatal("reload reopened a closed tab")
	}
}

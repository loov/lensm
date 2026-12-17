package app

import (
	"image"
	"os"
	"path/filepath"
	"testing"
	"time"

	"gioui.org/font/gofont"
	"gioui.org/io/input"
	"gioui.org/io/key"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/text"
	"gioui.org/unit"
	"gioui.org/widget/material"

	"loov.dev/lensm/internal/comments"
	"loov.dev/lensm/internal/disasm"
	"loov.dev/lensm/internal/gui"
)

func TestCommentShortcutsStayInEditor(t *testing.T) {
	base := material.NewTheme()
	base.Shaper = text.NewShaper(text.WithCollection(gofont.Collection()))
	base.TextSize = 12
	var r input.Router
	var ops op.Ops
	ui := &FileUI{Theme: gui.NewTheme(base, false), Funcs: gui.NewFilterList[disasm.Func]()}
	ui.Comment.SingleLine = true
	ui.Comment.SetText("some text")
	frame := func(focus bool) {
		ops.Reset()
		gtx := layout.Context{Ops: &ops, Source: r.Source(), Metric: unit.Metric{PxPerSp: 1, PxPerDp: 1}, Now: time.Now(), Constraints: layout.Exact(image.Pt(1000, 700))}
		ui.handleActions(gtx)
		material.Editor(base, &ui.Comment.Editor, "comment").Layout(gtx)
		if focus {
			gtx.Execute(key.FocusCmd{Tag: &ui.Comment.Editor})
		}
		r.Frame(&ops)
	}
	frame(true)
	frame(false)
	s := r.Source()
	if !s.Focused(&ui.Comment.Editor) {
		t.Fatal("setup failed")
	}
	r.Queue(key.Event{Name: key.Name("/"), Modifiers: key.ModShift, State: key.Press})
	frame(false)
	if ui.Shortcuts.Open {
		t.Error("shortcuts sheet opened while typing ?")
	}
}

func TestReloadSharesCommentsWithPendingRequest(t *testing.T) {
	bin := filepath.Join(t.TempDir(), "bin")
	ui := FileUI{}
	ui.loadCommentsForPath(bin)
	pending := ui.Comments
	external, err := comments.Open("", bin)
	if err != nil {
		t.Fatal(err)
	}
	if err := external.SetSource("f", "f.go", 1, "external"); err != nil {
		t.Fatal(err)
	}
	ui.loadCommentsForPath(bin)
	if err := pending.SetSource("f", "f.go", 2, "pending"); err != nil {
		t.Fatal(err)
	}
	if ui.Comments.ForSource("f", "f.go", 1) != "external" || ui.Comments.ForSource("f", "f.go", 2) != "pending" {
		t.Fatal(ui.Comments.All())
	}
}

func TestFailedCommentSaveSurvivesReloadAndSwitch(t *testing.T) {
	dir := t.TempDir()
	a, b := filepath.Join(dir, "a"), filepath.Join(dir, "b")
	ui := FileUI{}
	ui.loadCommentsForPath(a)
	path := ui.Comments.Path()
	c := comments.Coord{View: comments.ViewGoAsm, Function: "f", PC: 1}
	if err := ui.Comments.SetBuffered(c, "keep"); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("{"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, bin := range []string{a, b, a, b} {
		ui.loadCommentsForPath(bin)
		if (ui.Comments.Get(c) == "keep") != (bin == a) {
			t.Fatalf("wrong comments for %q", bin)
		}
	}
	if err := os.WriteFile(path, []byte("{}"), 0600); err != nil {
		t.Fatal(err)
	}
	ui.flushPending()
	saved, err := comments.Open(path, a)
	if err != nil || saved.Get(c) != "keep" || len(ui.unsavedComments) != 0 {
		t.Fatalf("retry saved %q, err %v", saved.Get(c), err)
	}
}

type commentTestFunc string

func (f commentTestFunc) Name() string { return string(f) }
func (f commentTestFunc) Load(disasm.Options) (*disasm.Code, error) {
	return &disasm.Code{Name: f.Name(), Insts: []disasm.Inst{{PC: 1, Text: "RET"}}}, nil
}
func TestCommentDeleteBeforeTabSwitch(t *testing.T) {
	ui := NewPreview()
	ui.Config.Path = t.TempDir() + "/bin"
	ui.ShowGoAsm.Value = true
	ui.SetFile(navigationTestFile{[]disasm.Func{commentTestFunc("a"), commentTestFunc("b")}})
	ui.openTab(commentTestFunc("b"), false)
	ui.activateTab(0)
	for _, tab := range ui.CodeTabs {
		tab.Code.SelectedAsm = 0
		tab.Code.SelectedView = comments.ViewGoAsm
	}
	if err := ui.Comments.SetAsm("a", comments.ViewGoAsm, 1, "saved"); err != nil {
		t.Fatal(err)
	}
	if err := ui.Comments.SetAsm("b", comments.ViewGoAsm, 1, "other"); err != nil {
		t.Fatal(err)
	}
	var r input.Router
	draw := func(focus bool) {
		gtx := layout.Context{Ops: new(op.Ops), Source: r.Source(), Metric: unit.Metric{PxPerDp: 1, PxPerSp: 1}, Now: time.Now(), Constraints: layout.Exact(image.Pt(1400, 800))}
		ui.Layout(gtx)
		if focus {
			gtx.Execute(key.FocusCmd{Tag: &ui.Comment.Editor})
		}
		r.Frame(gtx.Ops)
	}
	draw(false)
	draw(true)
	draw(false)
	s := r.Source()
	if !s.Focused(&ui.Comment.Editor) || ui.Comment.Text() != "saved" {
		t.Fatal("setup failed", ui.Comment.Text())
	}
	r.Queue(key.EditEvent{Range: key.Range{Start: 0, End: 5}, Text: ""}, key.Event{Name: key.NameTab, Modifiers: key.ModCtrl, State: key.Press})
	draw(false)
	draw(false)
	if ui.activeTab().Name != "b" {
		t.Fatal("did not switch tabs")
	}
	a := ui.Comments.ForAsm("a", comments.ViewGoAsm, 1)
	b := ui.Comments.ForAsm("b", comments.ViewGoAsm, 1)
	if a != "" || b != "other" {
		t.Errorf("want empty and other, got %q and %q", a, b)
	}
}

func TestLateSourceLookupDoesNotChangeTab(t *testing.T) {
	ui := NewPreview()
	defer ui.Close()
	f, g := navigationTestFunc("f"), navigationTestFunc("g")
	ui.SetFile(navigationTestFile{[]disasm.Func{g, f}})
	ui.completed = make(chan func())
	ui.openComment(comments.Coord{View: comments.ViewSource, Function: "f", File: "f.go", Line: 2})
	if ui.activeTab().Func != g {
		t.Fatal("lookup ran during layout")
	}
	ui.openTab(g, false)
	(<-ui.completed)()
	if ui.activeTab().Func != g {
		t.Fatal("late lookup replaced current tab")
	}
}

func TestPendingSharedCommentsKeepBinary(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "comments")
	a, b := filepath.Join(dir, "a"), filepath.Join(dir, "b")
	ui := FileUI{}
	ui.Config.CommentsPath = path
	if err := os.WriteFile(path, []byte("{"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, bin := range []string{a, b} {
		ui.loadCommentsForPath(bin)
		c := comments.Coord{View: comments.ViewGoAsm, Function: bin, PC: 1}
		if err := ui.Comments.SetBuffered(c, "note"); err != nil {
			t.Fatal(err)
		}
	}
	ui.loadCommentsForPath(a)
	if err := os.WriteFile(path, []byte("{}"), 0600); err != nil {
		t.Fatal(err)
	}
	ui.flushPending()
	records := ui.Comments.All()
	if len(records) != 2 || records[0].Binary != a || records[1].Binary != b {
		t.Fatalf("wrong binary after retry: %v", records)
	}
}

func TestCommentLoadWarningSurvivesSettingsSave(t *testing.T) {
	dir := t.TempDir()
	ui := FileUI{settingsPath: filepath.Join(dir, "config.json"), sessionDirty: true}
	bin := filepath.Join(dir, "app")
	path := comments.DefaultPath(bin)
	if err := os.WriteFile(path, []byte("{"), 0600); err != nil {
		t.Fatal(err)
	}
	ui.loadCommentsForPath(bin)
	ui.flushPending()
	if _, ok := ui.transientStatus(layout.Context{}); !ok {
		t.Error("settings save cleared the unreadable sidecar warning")
	}
	if err := os.WriteFile(path, []byte("{}"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := ui.Comments.SetBuffered(comments.Coord{View: comments.ViewGoAsm, Function: "f", PC: 1}, "note"); err != nil {
		t.Fatal(err)
	}
	ui.flushPending()
	if message, ok := ui.transientStatus(layout.Context{}); ok {
		t.Errorf("warning remains after successful retry: %s", message)
	}
}

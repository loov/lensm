package app

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"gioui.org/layout"
	"github.com/google/pprof/profile"

	"loov.dev/lensm/internal/disasm"
)

func TestWatchProfileRecovery(t *testing.T) {
	dir := t.TempDir()
	path, base := filepath.Join(dir, "main.pprof"), filepath.Join(dir, "base.pprof")
	ui := FileUI{Document: Document{loadedPath: filepath.Join(dir, "binary"), File: disasm.Share(navigationTestFile{[]disasm.Func{sameNameFunc(16)}})}}
	defer ui.File.Close()
	ui.Config.Watch = true
	ui.Config.ProfilePath, ui.Config.BaseProfilePath = path, base
	stamp := time.Now().Add(-time.Hour)
	write := func(path, name string) {
		t.Helper()
		fn := &profile.Function{ID: 1, Name: name}
		loc := &profile.Location{ID: 1, Address: 16, Line: []profile.Line{{Function: fn}}}
		p := &profile.Profile{SampleType: []*profile.ValueType{{Type: "cpu", Unit: "nanoseconds"}}, Function: []*profile.Function{fn}, Location: []*profile.Location{loc}, Sample: []*profile.Sample{{Location: []*profile.Location{loc}, Value: []int64{100}}}}
		f, err := os.Create(path)
		if err != nil {
			t.Fatal(err)
		}
		if err := p.Write(f); err != nil {
			t.Fatal(err)
		}
		if err := f.Close(); err != nil {
			t.Fatal(err)
		}
		stamp = stamp.Add(time.Second)
		if err := os.Chtimes(path, stamp, stamp); err != nil {
			t.Fatal(err)
		}
	}
	write(path, "f")
	write(base, "f")
	ui.loadProfile()
	replacement := filepath.Join(dir, "replacement")
	write(replacement, "f")
	when := ui.profileInfo.ModTime()
	if err := os.Chtimes(replacement, when, when); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(replacement, path); err != nil {
		t.Fatal(err)
	}
	if !ui.profileChanged() {
		t.Fatal("missed profile replacement with preserved time")
	}
	ui.loadProfile()
	old := ui.Profile
	if old == nil || ui.BaseProfile == nil {
		t.Fatal(ui.profileError, ui.baseError)
	}
	missing := filepath.Join(dir, "missing")
	ui.finishPick(pickerResult{kind: pickProfile, ok: true, path: missing})
	if ui.Profile != old || ui.profileError == nil || ui.Config.ProfilePath != path {
		t.Fatal("replacement changed active profile")
	}
	write(base, "f")
	if !ui.profileChanged() {
		t.Fatal("missed base after failed replacement")
	}
	ui.loadProfile()
	old = ui.Profile
	ui.finishPick(pickerResult{kind: pickBaseProfile, ok: true, path: missing})
	if ui.Config.BaseProfilePath != base || ui.baseError == nil || ui.profileChanged() {
		t.Fatal("replacement changed active base")
	}
	if err := os.WriteFile(path, []byte("partial"), 0600); err != nil {
		t.Fatal(err)
	}
	ui.loadProfile()
	if ui.Profile != old || ui.profileError == nil || ui.Config.ProfilePath != path || ui.profileChanged() {
		t.Fatal("failed to retain stale data")
	}
	write(path, "mismatch")
	if !ui.profileChanged() {
		t.Fatal("missed changed file")
	}
	ui.loadProfile()
	if ui.Profile != old || ui.profileError == nil {
		t.Fatal("mismatch replaced valid data")
	}
	ui.Profile = nil
	write(path, "f")
	if !ui.profileChanged() {
		t.Fatal("no retry after rebuild")
	}
	ui.loadProfile()
	if ui.Profile == nil || ui.profileError != nil || ui.profileChanged() {
		t.Fatal(ui.profileError)
	}
	ui.runMenuItem(layout.Context{}, menuCloseProfile)
	s, _ := ui.Settings.session(ui.loadedPath)
	if ui.Config.BaseProfilePath != "" || s.BaseProfile != "" || s.Profile != "" || ui.Profile != nil || ui.BaseProfile != nil {
		t.Fatal(s)
	}
	ui.finishPick(pickerResult{kind: pickProfile, ok: true, path: base})
	if ui.Profile == nil || ui.BaseProfile != nil {
		t.Fatal("unexpected comparison after reopen")
	}
}

func TestCompareSameProfileWithUnnamedFrame(t *testing.T) {
	path := filepath.Join(t.TempDir(), "same.pprof")
	fn := &profile.Function{ID: 1, Name: "f"}
	caller := &profile.Location{ID: 1, Address: 16, Line: []profile.Line{{Function: fn}}}
	leaf := &profile.Location{ID: 2, Address: 17}
	p := profile.Profile{
		SampleType: []*profile.ValueType{{Type: "cpu", Unit: "nanoseconds"}},
		Function:   []*profile.Function{fn},
		Location:   []*profile.Location{caller, leaf},
		Sample:     []*profile.Sample{{Location: []*profile.Location{leaf, caller}, Value: []int64{100}}},
	}
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	if err = p.Write(f); err != nil {
		t.Fatal(err)
	}
	if err = f.Close(); err != nil {
		t.Fatal(err)
	}
	ui := NewPreview()
	defer ui.Close()
	ui.File = disasm.Share(navigationTestFile{[]disasm.Func{sameNameFunc(16)}})
	ui.setProfile(path, "")
	if ui.Profile == nil {
		t.Fatal(ui.profileError)
	}
	check := func(base string) {
		t.Helper()
		ui.setBaseProfile(base)
		if ui.BaseProfile == nil {
			t.Fatal(ui.baseError)
		}
		diff, err := ui.Profile.Minus(ui.BaseProfile)
		if err != nil || diff.CallIndex().Weight("f") != 0 {
			t.Fatal(err, diff)
		}
	}
	check(path)
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path+".copy", data, 0600); err != nil {
		t.Fatal(err)
	}
	check(path + ".copy")
	if err := os.Symlink(path, path+".link"); err == nil {
		check(path + ".link")
	}
	ui.setProfile(path+".missing", "")
	if ui.profileError == nil {
		t.Fatal("missing profile opened")
	}
	check(path)
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	p.Sample[0].Value[0] = 300
	f, err = os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := p.Write(f); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(path, info.ModTime(), info.ModTime()); err != nil {
		t.Fatal(err)
	}
	ui.setBaseProfile(path)
	if ui.baseError != nil || ui.BaseProfile.Total != 300 || ui.Profile.Total != 100 {
		t.Fatalf("stale comparison: %v, %v", ui.baseError, ui.BaseProfile)
	}
}

func TestProfileLoadSuperseded(t *testing.T) {
	ui := NewPreview()
	defer ui.Close()
	ui.SetFile(navigationTestFile{[]disasm.Func{sameNameFunc(16)}})
	ui.completed = make(chan func())
	missing := filepath.Join(t.TempDir(), "missing.pprof")
	ui.setProfile(missing, "")
	if ui.profileError != nil {
		t.Fatal("load ran synchronously")
	}
	apply := <-ui.completed
	ui.runMenuItem(layout.Context{}, menuCloseProfile)
	apply()
	if ui.profileError != nil || ui.Config.ProfilePath != "" {
		t.Fatal("stale load after close")
	}
	ui.setProfile(missing, "")
	(<-ui.completed)()
	if ui.profileError == nil || ui.Config.ProfilePath != missing {
		t.Fatal("lost profile error")
	}
}

func TestGraphResolvesNamesakes(t *testing.T) {
	path := filepath.Join(t.TempDir(), "names.pprof")
	f := &profile.Function{ID: 1, Name: "f"}
	a := &profile.Location{ID: 1, Address: 17, Line: []profile.Line{{Function: f}}}
	b := &profile.Location{ID: 2, Address: 33, Line: []profile.Line{{Function: f}}}
	p := profile.Profile{
		SampleType: []*profile.ValueType{{Type: "cpu", Unit: "nanoseconds"}},
		Function:   []*profile.Function{f},
		Location:   []*profile.Location{a, b},
		Sample: []*profile.Sample{
			{Location: []*profile.Location{a, b}, Value: []int64{12}},
			{Location: []*profile.Location{b}, Value: []int64{8}},
		},
	}
	file, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := p.Write(file); err != nil {
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
	ui := NewPreview()
	defer ui.Close()
	first, second := sameNameFunc(16), sameNameFunc(32)
	ui.SetFile(navigationTestFile{[]disasm.Func{first, second}})
	ui.setProfile(path, "")
	if ui.Profile == nil {
		t.Fatal(ui.profileError)
	}
	ui.openTab(first, false)
	g := ui.graphStyle()
	edges := ui.Profile.CallIndex().In[g.Focus]
	if len(edges) != 1 || ui.Profile.Funcs[g.Focus].Flat != 12 || ui.Profile.Funcs[edges[0].Caller].Flat != 8 {
		t.Fatalf("calls for %q: %v, samples %v", g.Focus, edges, ui.Profile.Funcs)
	}
	g.Open(edges[0].Caller)
	if ui.activeTab().Func != second || ui.graphStyle().Focus != edges[0].Caller {
		t.Fatal("wrong namesake")
	}
	ui.setBaseProfile(path)
	diff, err := ui.Profile.Minus(ui.BaseProfile)
	if err != nil || ui.graphStyle().Focus != "f" || len(diff.Funcs) != 1 || diff.CallIndex().Weight("f") != 0 {
		t.Fatal("comparison by name failed", diff, err)
	}
}

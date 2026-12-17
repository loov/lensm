package app

import (
	"context"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"loov.dev/lensm/internal/disasm"
	"loov.dev/lensm/internal/fileinfo"
)

type loaderTestFile struct{ closed *atomic.Int32 }

func (f loaderTestFile) Close() error         { f.closed.Add(1); return nil }
func (f loaderTestFile) Funcs() []disasm.Func { return nil }

// TestLoaderDebouncesWrites checks that watch mode reloads once for a
// burst of writes, and only after the file has been still for a while.
func TestLoaderDebouncesWrites(t *testing.T) {
	if testing.Short() {
		t.Skip("waits for the debounce")
	}
	path := filepath.Join(t.TempDir(), "bin")
	if err := os.WriteFile(path, []byte("v1"), 0o644); err != nil {
		t.Fatal(err)
	}
	var loads, closed atomic.Int32
	l := newLoader(func(context.Context, string) (disasm.File, error) {
		loads.Add(1)
		return loaderTestFile{&closed}, nil
	}, true)
	defer l.Close()

	l.Request(fileLoadRequest{generation: 1, path: path})
	result := <-l.Results()
	if result.generation != 1 || result.err != nil {
		t.Fatalf("first load = %+v", result)
	}

	// Two writes in quick succession, with distinct mod times.
	start := time.Now()
	for i, data := range []string{"v2", "v3"} {
		if err := os.WriteFile(path, []byte(data), 0o644); err != nil {
			t.Fatal(err)
		}
		mod := start.Add(time.Duration(i+1) * time.Second)
		if err := os.Chtimes(path, mod, mod); err != nil {
			t.Fatal(err)
		}
		time.Sleep(50 * time.Millisecond)
	}

	select {
	case <-l.Results():
		if wait := time.Since(start); wait < 300*time.Millisecond {
			t.Errorf("reloaded after %v, before the debounce", wait)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("no reload after the writes")
	}
	time.Sleep(600 * time.Millisecond)
	if n := loads.Load(); n != 2 {
		t.Fatalf("%d loads, want 2", n)
	}
}

// TestLoaderWatchToggle checks that a change made while watching is off
// reloads once watching is turned on.
func TestLoaderWatchToggle(t *testing.T) {
	if testing.Short() {
		t.Skip("waits for the debounce")
	}
	path := filepath.Join(t.TempDir(), "bin")
	if err := os.WriteFile(path, []byte("v1"), 0o644); err != nil {
		t.Fatal(err)
	}
	var closed atomic.Int32
	l := newLoader(func(context.Context, string) (disasm.File, error) {
		return loaderTestFile{&closed}, nil
	}, false)
	defer l.Close()

	l.Request(fileLoadRequest{generation: 1, path: path})
	<-l.Results()

	mod := time.Now().Add(time.Second)
	if err := os.Chtimes(path, mod, mod); err != nil {
		t.Fatal(err)
	}
	select {
	case <-l.Results():
		t.Fatal("reloaded with watching off")
	case <-time.After(600 * time.Millisecond):
	}

	l.SetWatch(true)
	select {
	case <-l.Results():
	case <-time.After(5 * time.Second):
		t.Fatal("no reload after turning watching on")
	}
}

// TestLoaderWatchPackage checks that watching a package directory
// reloads when any Go file of its module changes, but not one in a
// directory the go command ignores.
func TestLoaderWatchPackage(t *testing.T) {
	if testing.Short() {
		t.Skip("waits for the debounce")
	}
	root := t.TempDir()
	pkg := filepath.Join(root, "cmd", "app")
	for path, data := range map[string]string{
		"go.mod":            "module example.com/app\n",
		"cmd/app/main.go":   "package main\nimport _ \"embed\"\n//go:embed data.gz\nvar data []byte\n",
		"cmd/app/data.gz":   "v1",
		"lib/lib.go":        "package lib\n",
		"lib/old.go":        "package lib\n",
		".hidden/hidden.go": "package hidden\n",
	} {
		path = filepath.Join(root, path)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(data), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	var closed atomic.Int32
	l := newLoader(func(context.Context, string) (disasm.File, error) {
		return loaderTestFile{&closed}, nil
	}, true)
	defer l.Close()

	l.Request(fileLoadRequest{generation: 1, path: pkg})
	<-l.Results()

	touch := func(path string, mod time.Time) {
		if err := os.Chtimes(filepath.Join(root, path), mod, mod); err != nil {
			t.Fatal(err)
		}
	}
	touch(".hidden/hidden.go", time.Now().Add(time.Second))
	select {
	case <-l.Results():
		t.Fatal("reloaded for a file in an ignored directory")
	case <-time.After(600 * time.Millisecond):
	}

	touch("cmd/app/data.gz", time.Now().Add(time.Second))
	select {
	case r := <-l.Results():
		if r.err != nil {
			t.Fatal(r.err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("no reload after an embedded asset changed")
	}

	touch("lib/lib.go", time.Now().Add(2*time.Second))
	select {
	case <-l.Results():
	case <-time.After(5 * time.Second):
		t.Fatal("no reload after a change in another package of the module")
	}

	if err := os.Remove(filepath.Join(root, "lib/old.go")); err != nil {
		t.Fatal(err)
	}
	select {
	case <-l.Results():
	case <-time.After(5 * time.Second):
		t.Fatal("no reload after deleting an older file")
	}
}

func TestWatchAfterFailedOpen(t *testing.T) {
	if testing.Short() {
		t.Skip("waits for the debounce")
	}
	for _, initial := range []bool{false, true} {
		dir := t.TempDir()
		a, b := filepath.Join(dir, "a"), filepath.Join(dir, "b")
		write := func(path, text string) {
			if err := os.WriteFile(path, []byte(text), 0600); err != nil {
				t.Fatal(err)
			}
		}
		write(a, "open")
		write(b, "partial")
		l := newLoader(func(_ context.Context, path string) (disasm.File, error) {
			data, err := os.ReadFile(path)
			if err != nil {
				return nil, err
			}
			if string(data) == "partial" {
				return nil, errors.New("partial")
			}
			return navigationTestFile{[]disasm.Func{navigationTestFunc(filepath.Base(path))}}, nil
		}, true)
		defer l.Close()
		ui := FileUI{loader: l}
		want := "b"
		if !initial {
			ui.requestLoad(a)
			r := <-l.Results()
			if r.err != nil {
				t.Fatal(r.err)
			}
			ui.Document = Document{File: disasm.Share(r.file), loadedPath: a, loadedInputs: r.inputs}
			defer ui.File.Close()
			want = "a"
		}
		ui.requestLoad(b)
		ui.finishLoad(<-l.Results())
		if ui.LoadError == nil {
			t.Fatal("expected a failed open")
		}
		for _, path := range []string{a, b} {
			write(path, "rebuilt")
			mod := time.Now().Add(time.Second)
			if err := os.Chtimes(path, mod, mod); err != nil {
				t.Fatal(err)
			}
		}
		select {
		case r := <-l.Results():
			if r.err != nil || r.generation != ui.requested.generation || r.file.Funcs()[0].Name() != want || filepath.Base(ui.requested.path) != want {
				t.Fatal(want, r, ui.requested)
			}
			r.file.Close()
		case <-time.After(5 * time.Second):
			t.Fatal("no watch result for", want)
		}
	}
}

func TestLoaderClose(t *testing.T) {
	var closed atomic.Int32
	l := newLoader(nil, false)
	l.finish(fileLoadResult{file: loaderTestFile{&closed}})
	l.Close()
	if closed.Load() != 1 || len(l.results) != 0 {
		t.Fatal("unclaimed result still open")
	}

	started := make(chan struct{})
	l = newLoader(func(ctx context.Context, _ string) (disasm.File, error) {
		close(started)
		<-ctx.Done()
		return loaderTestFile{&closed}, nil
	}, false)
	l.Request(fileLoadRequest{path: "loader_test.go"})
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		l.Close()
		t.Fatal("load never started")
	}
	l.Close()
	if closed.Load() != 2 {
		t.Fatal("late result still open")
	}
}

func TestLoaderPreservesSpaces(t *testing.T) {
	path := filepath.Join(t.TempDir(), "bin")
	for _, p := range []string{path, path + " "} {
		if err := os.WriteFile(p, []byte("v1"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	l := newLoader(func(_ context.Context, p string) (disasm.File, error) {
		if p != path+" " {
			t.Errorf("loaded %q", p)
		}
		return nil, nil
	}, false)
	defer l.Close()
	l.Request(fileLoadRequest{path: path + " "})
	if result := <-l.Results(); result.err != nil {
		t.Fatal(result.err)
	}
}

func TestWatchRestoredFile(t *testing.T) {
	if testing.Short() {
		t.Skip("waits for the debounce")
	}
	path := filepath.Join(t.TempDir(), "bin")
	if err := os.WriteFile(path, []byte("v1"), 0600); err != nil {
		t.Fatal(err)
	}
	l := newLoader(func(context.Context, string) (disasm.File, error) { return nil, nil }, true)
	defer l.Close()
	l.Request(fileLoadRequest{path: path})
	if res := <-l.Results(); res.err != nil {
		t.Fatal(res.err)
	}
	if err := os.Rename(path, path+".away"); err != nil {
		t.Fatal(err)
	}
	if res := <-l.Results(); !os.IsNotExist(res.err) {
		t.Fatalf("missing file: %+v", res)
	}
	select {
	case res := <-l.Results():
		t.Fatalf("duplicate missing file error: %v", res.err)
	case <-time.After(350 * time.Millisecond):
	}
	if err := os.Rename(path+".away", path); err != nil {
		t.Fatal(err)
	}
	timeout := time.After(5 * time.Second)
	for {
		select {
		case res := <-l.Results():
			if res.err == nil {
				return
			}
		case <-timeout:
			t.Fatal("no recovery after restoring binary")
		}
	}
}

func TestWatchInputs(t *testing.T) {
	t.Chdir(t.TempDir())
	path, err := filepath.Abs("bin")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("v1"), 0600); err != nil {
		t.Fatal(err)
	}
	before, err := watchInputs(t.Context(), "bin", nil)
	if err != nil {
		t.Fatal(err)
	}
	after, err := watchInputs(t.Context(), path, nil)
	if err != nil || !maps.EqualFunc(before, after, fileinfo.Same) {
		t.Fatal("different keys when resuming watch", err)
	}
	if err := os.WriteFile("next", []byte("v2"), 0600); err != nil {
		t.Fatal(err)
	}
	stamp := before[""].ModTime()
	if err := os.Chtimes("next", stamp, stamp); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename("next", path); err != nil {
		t.Fatal(err)
	}
	after, err = watchInputs(t.Context(), path, nil)
	if err != nil || maps.EqualFunc(before, after, fileinfo.Same) {
		t.Fatal("missed replacement", err)
	}
}

type closingIndex struct {
	navigationTestFile
	exit chan struct{}
	dir  string
}

func (f closingIndex) Index(ctx context.Context) (*disasm.Index, error) {
	<-ctx.Done()
	close(f.exit)
	return nil, ctx.Err()
}

func (f closingIndex) Close() error { return os.Remove(f.dir) }

func TestCloseWaitsForReaders(t *testing.T) {
	ui := NewPreview()
	ui.exited = make(chan struct{})
	ui.completed = make(chan func())
	dir := t.TempDir()
	ui.SetFile(closingIndex{navigationTestFile{[]disasm.Func{navigationTestFunc("f")}}, make(chan struct{}), dir})
	done := make(chan struct{})
	go func() { ui.Close(); close(done) }()
	select {
	case <-done:
		if _, err := os.Stat(dir); !os.IsNotExist(err) {
			t.Fatal("build directory still present", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("reader stuck sending after shutdown")
	}
}

func TestReloadCancelsIndex(t *testing.T) {
	ui := NewPreview()
	defer ui.Close()
	ui.completed = make(chan func())
	stopped := make(chan struct{})
	ui.SetFile(closingIndex{navigationTestFile{}, stopped, t.TempDir()})
	ui.SetFile(navigationTestFile{})
	select {
	case <-stopped:
	case <-time.After(5 * time.Second):
		t.Fatal("old index still running")
	}
	apply := <-ui.completed
	apply()
	if ui.Index != nil || ui.IndexError == nil {
		t.Fatal("unsupported index still pending")
	}
}

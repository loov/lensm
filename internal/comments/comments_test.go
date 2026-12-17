package comments

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestCommentStoreRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "comments.json")
	store, err := Open(path, "/tmp/app")
	if err != nil {
		t.Fatal(err)
	}

	if err := store.SetSource("main.add", "/tmp/main.go", 12, "source note"); err != nil {
		t.Fatal(err)
	}
	if err := store.SetAsm("main.add", ViewGoAsm, 0x1000, "go asm note"); err != nil {
		t.Fatal(err)
	}
	if err := store.SetAsm("main.add", ViewNativeAsm, 0x1000, "native asm note"); err != nil {
		t.Fatal(err)
	}

	reloaded, err := Open(path, "/tmp/app")
	if err != nil {
		t.Fatal(err)
	}
	if got := reloaded.ForSource("main.add", "/tmp/main.go", 12); got != "source note" {
		t.Fatalf("source comment = %q", got)
	}
	if got := reloaded.ForAsm("main.add", ViewGoAsm, 0x1000); got != "go asm note" {
		t.Fatalf("go asm comment = %q", got)
	}
	if got := reloaded.ForAsm("main.add", ViewNativeAsm, 0x1000); got != "native asm note" {
		t.Fatalf("native asm comment = %q", got)
	}
}

func TestCommentStoreDeletesEmptyComment(t *testing.T) {
	path := filepath.Join(t.TempDir(), "comments.json")
	store, err := Open(path, "/tmp/app")
	if err != nil {
		t.Fatal(err)
	}
	if err := store.SetAsm("main.add", ViewGoAsm, 0x1000, "note"); err != nil {
		t.Fatal(err)
	}
	if err := store.SetAsm("main.add", ViewGoAsm, 0x1000, "  "); err != nil {
		t.Fatal(err)
	}

	reloaded, err := Open(path, "/tmp/app")
	if err != nil {
		t.Fatal(err)
	}
	if got := reloaded.ForAsm("main.add", ViewGoAsm, 0x1000); got != "" {
		t.Fatalf("deleted comment = %q", got)
	}
	if got := len(reloaded.All()); got != 0 {
		t.Fatalf("comment count = %d", got)
	}
}

func TestSetPersistsCachedTextAfterExternalEdit(t *testing.T) {
	path := filepath.Join(t.TempDir(), "comments.json")
	open := func() *Store {
		t.Helper()
		s, err := Open(path, "bin")
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	c := Coord{Function: "f", View: ViewGoAsm, PC: 16}
	a := open()
	if err := a.Set(c, "old"); err != nil {
		t.Fatal(err)
	}
	b := open()
	if err := a.Set(c, "new"); err != nil {
		t.Fatal(err)
	}
	if err := b.Set(c, "old"); err != nil {
		t.Fatal(err)
	}
	if got := open().Get(c); got != "old" {
		t.Fatalf("last write lost, got %q", got)
	}
	if err := b.SetBuffered(c, "pending"); err != nil {
		t.Fatal(err)
	}
	if err := b.Set(c, "pending"); err != nil {
		t.Fatal(err)
	}
	if got := open().Get(c); got != "pending" {
		t.Fatalf("buffered value not saved, got %q", got)
	}
}

func TestCommentStoreSkipsUnchangedCommentWrite(t *testing.T) {
	path := filepath.Join(t.TempDir(), "comments.json")
	store, err := Open(path, "/tmp/app")
	if err != nil {
		t.Fatal(err)
	}
	if err := store.SetAsm("main.add", ViewGoAsm, 0x1000, "note"); err != nil {
		t.Fatal(err)
	}

	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	records := store.All()
	if len(records) != 1 {
		t.Fatalf("comment count = %d", len(records))
	}
	updatedAt := records[0].UpdatedAt

	time.Sleep(time.Millisecond)
	if err := store.SetAsm("main.add", ViewGoAsm, 0x1000, "note"); err != nil {
		t.Fatal(err)
	}
	after, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(before, after) {
		t.Fatal("unchanged comment rewrote comments file")
	}
	records = store.All()
	if len(records) != 1 {
		t.Fatalf("comment count = %d", len(records))
	}
	if !records[0].UpdatedAt.Equal(updatedAt) {
		t.Fatalf("updated_at changed from %s to %s", updatedAt, records[0].UpdatedAt)
	}
}

func TestCommentStorePreservesUnknownRecords(t *testing.T) {
	path := filepath.Join(t.TempDir(), "comments.json")
	seed := `{
  "version": 1,
  "comments": [
    {"function": "main.add", "view": "hologram", "pc": 16, "text": "from the future"},
    {"function": "main.add", "view": "go_asm", "pc_hex": "0x1000", "pc": 4096, "text": "known"}
  ]
}`
	if err := os.WriteFile(path, []byte(seed), 0o644); err != nil {
		t.Fatal(err)
	}

	store, err := Open(path, "/tmp/app")
	if err != nil {
		t.Fatal(err)
	}
	// Trigger a full rewrite of the file.
	if err := store.SetAsm("main.add", ViewGoAsm, 0x2000, "new note"); err != nil {
		t.Fatal(err)
	}

	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(data, []byte("hologram")) {
		t.Fatalf("unknown-view record dropped on save:\n%s", data)
	}
	if !bytes.Contains(data, []byte("known")) || !bytes.Contains(data, []byte("new note")) {
		t.Fatalf("known records missing after save:\n%s", data)
	}
}

func TestCommentStoreSaveKeepsFileShareable(t *testing.T) {
	path := filepath.Join(t.TempDir(), "comments.json")
	store, err := Open(path, "/tmp/app")
	if err != nil {
		t.Fatal(err)
	}
	if err := store.SetAsm("main.add", ViewGoAsm, 0x1000, "note"); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := info.Mode().Perm(); got != 0o644 {
		t.Fatalf("comments file mode = %o, want 644", got)
	}
}

func TestCommentStoreSkipsMissingCommentDelete(t *testing.T) {
	path := filepath.Join(t.TempDir(), "comments.json")
	store, err := Open(path, "/tmp/app")
	if err != nil {
		t.Fatal(err)
	}
	if err := store.SetAsm("main.add", ViewGoAsm, 0x1000, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("comments file exists after deleting missing comment: %v", err)
	}
}

func TestCommentStoreMergesConcurrentProcessWrites(t *testing.T) {
	path := filepath.Join(t.TempDir(), "comments.json")
	first, err := Open(path, "/tmp/app")
	if err != nil {
		t.Fatal(err)
	}
	second, err := Open(path, "/tmp/app")
	if err != nil {
		t.Fatal(err)
	}

	// Each store simulates a separate lensm process holding a stale
	// full-file snapshot of the same sidecar.
	if err := first.SetAsm("main.add", ViewGoAsm, 0x1000, "from first"); err != nil {
		t.Fatal(err)
	}
	if err := second.SetAsm("main.add", ViewGoAsm, 0x2000, "from second"); err != nil {
		t.Fatal(err)
	}

	reloaded, err := Open(path, "/tmp/app")
	if err != nil {
		t.Fatal(err)
	}
	if got := reloaded.ForAsm("main.add", ViewGoAsm, 0x1000); got != "from first" {
		t.Fatalf("first process's comment = %q, want it to survive the second save", got)
	}
	if got := reloaded.ForAsm("main.add", ViewGoAsm, 0x2000); got != "from second" {
		t.Fatalf("second process's comment = %q", got)
	}

	// A deletion must not be resurrected by the other process's stale copy.
	if err := first.SetAsm("main.add", ViewGoAsm, 0x2000, ""); err != nil {
		t.Fatal(err)
	}
	reloaded, err = Open(path, "/tmp/app")
	if err != nil {
		t.Fatal(err)
	}
	if got := reloaded.ForAsm("main.add", ViewGoAsm, 0x2000); got != "" {
		t.Fatalf("deleted comment resurrected: %q", got)
	}
}

func TestCommentStoreRollsBackFailedSave(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "comments.json")
	store, err := Open(path, "/tmp/app")
	if err != nil {
		t.Fatal(err)
	}
	if err := store.SetAsm("main.add", ViewGoAsm, 0x1000, "old"); err != nil {
		t.Fatal(err)
	}

	store.path = filepath.Join(dir, "missing", "comments.json")
	if err := os.WriteFile(filepath.Join(dir, "missing"), []byte("not a directory"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := store.SetAsm("main.add", ViewGoAsm, 0x1000, "new"); err == nil {
		t.Fatal("updating comment unexpectedly succeeded")
	}
	if got := store.ForAsm("main.add", ViewGoAsm, 0x1000); got != "old" {
		t.Fatalf("comment after failed update = %q, want old", got)
	}

	if err := store.SetAsm("main.add", ViewGoAsm, 0x1000, ""); err == nil {
		t.Fatal("deleting comment unexpectedly succeeded")
	}
	if got := store.ForAsm("main.add", ViewGoAsm, 0x1000); got != "old" {
		t.Fatalf("comment after failed delete = %q, want old", got)
	}
}

// TestUnreadableFileIsNotOverwritten checks that a sidecar lensm can't
// parse, damaged or from a newer version, survives a save.
func TestUnreadableFileIsNotOverwritten(t *testing.T) {
	for name, content := range map[string]string{
		"invalid": `{"version": 1, "comments": [`,
		"newer":   `{"version": 99, "comments": []}`,
	} {
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "comments.json")
			if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
				t.Fatal(err)
			}
			store, err := Open(path, "/tmp/app")
			if err == nil {
				t.Fatal("Open succeeded on an unreadable file")
			}
			if err := store.SetSource("main.main", "/tmp/main.go", 3, "note"); err == nil {
				t.Error("Set succeeded on an unreadable file")
			}
			data, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			if string(data) != content {
				t.Errorf("file overwritten with %s", data)
			}

			// Once the file is fixed, saving works again.
			if err := os.WriteFile(path, []byte(`{"version": 1, "comments": []}`), 0o644); err != nil {
				t.Fatal(err)
			}
			if err := store.SetSource("main.main", "/tmp/main.go", 3, "note"); err != nil {
				t.Fatal(err)
			}
		})
	}
}

// TestSetBufferedWritesOnFlush checks that buffered edits reach the file
// only on Flush, and that a buffered delete doesn't come back from disk.
func TestSetBufferedWritesOnFlush(t *testing.T) {
	path := filepath.Join(t.TempDir(), "comments.json")
	store, err := Open(path, "/tmp/app")
	if err != nil {
		t.Fatal(err)
	}
	coord := Coord{Function: "main.main", View: ViewGoAsm, PC: 0x10}
	if err := store.SetBuffered(coord, "note"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("SetBuffered wrote the file: %v", err)
	}
	if err := store.Flush(); err != nil {
		t.Fatal(err)
	}
	reopened, err := Open(path, "/tmp/app")
	if err != nil {
		t.Fatal(err)
	}
	if got := reopened.Get(coord); got != "note" {
		t.Fatalf("after Flush, Get = %q", got)
	}

	if err := store.SetBuffered(coord, ""); err != nil {
		t.Fatal(err)
	}
	if err := store.Flush(); err != nil {
		t.Fatal(err)
	}
	if got := store.Get(coord); got != "" {
		t.Fatalf("deleted comment came back as %q", got)
	}
	if reopened, _ := Open(path, "/tmp/app"); reopened.Get(coord) != "" {
		t.Fatal("deleted comment still on disk")
	}
}

func TestDefaultPathSurvivesPackageReopen(t *testing.T) {
	t.Chdir(t.TempDir())
	want := CleanPath(".") + ".lensm-comments.json"
	for _, dir := range []string{".", "./", CleanPath(".")} {
		if got := DefaultPath(dir); got != want {
			t.Errorf("DefaultPath(%q) = %q, want %q", dir, got, want)
		}
	}
}

func TestBufferedEditRejectsStaleDraft(t *testing.T) {
	store := NewMemory("bin")
	c := Coord{View: ViewGoAsm, Function: "f", PC: 1}
	if err := store.ReplaceBuffered(c, "", "draft"); err != nil {
		t.Fatal(err)
	}
	if err := store.Set(c, "remote"); err != nil {
		t.Fatal(err)
	}
	if err := store.ReplaceBuffered(c, "draft", ""); err == nil || store.Get(c) != "remote" {
		t.Fatalf("stale deletion: %v, text %q", err, store.Get(c))
	}
}

func TestExternalCommentChanges(t *testing.T) {
	path := filepath.Join(t.TempDir(), "notes.json")
	open := func() *Store {
		s, err := Open(path, "bin")
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	a, b := open(), open()
	set := func(s *Store, line int, entry uint64) {
		c := Coord{Function: "f", File: "f.go", View: ViewSource, Line: line, Entry: entry}
		if err := s.Set(c, "saved"); err != nil {
			t.Fatal(err)
		}
	}
	set(a, 1, 32)
	set(b, 1, 48)
	set(a, 1, 32)
	if got := open().All(); len(got) != 1 || got[0].Entry != 32 {
		t.Fatal(got)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	set(a, 2, 32)
	if got := open().All(); len(got) != 1 || got[0].Line != 2 {
		t.Fatal(got)
	}
}

func TestCleanPathSymlinkParent(t *testing.T) {
	dir := t.TempDir()
	child := filepath.Join(dir, "pkg", "child")
	if err := os.MkdirAll(child, 0755); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "link")
	if err := os.Symlink(child, link); err != nil {
		t.Skip(err)
	}
	want, err := filepath.EvalSymlinks(filepath.Dir(child))
	if err != nil {
		t.Fatal(err)
	}
	if got := DefaultPath(link + "/../bin"); got != filepath.Join(want, "bin.lensm-comments.json") {
		t.Fatal(got)
	}
}

func TestSimultaneousFlush(t *testing.T) {
	path := filepath.Join(t.TempDir(), "comments.json")
	const writers = 8
	start := make(chan struct{})
	done := make(chan error, writers)
	for i := range writers {
		store, err := Open(path, "app")
		if err != nil {
			t.Fatal(err)
		}
		if err := store.SetBuffered(Coord{Function: "f", View: ViewSource, File: "f.go", Line: i + 1}, "note"); err != nil {
			t.Fatal(err)
		}
		go func() {
			<-start
			done <- store.Flush()
		}()
	}
	close(start)
	for range writers {
		if err := <-done; err != nil {
			t.Error(err)
		}
	}
	store, err := Open(path, "app")
	if err != nil {
		t.Fatal(err)
	}
	if n := len(store.All()); n != writers {
		t.Errorf("saved %d of %d comments", n, writers)
	}
}

func TestClearRejectsChangedComments(t *testing.T) {
	store := NewMemory("bin")
	set := func(line int, text string) {
		t.Helper()
		if err := store.SetSource("f", "f.go", line, text); err != nil {
			t.Fatal(err)
		}
	}
	set(1, "keep")
	set(2, "initial")
	shown := store.All()
	set(2, "changed")
	if err := store.ClearBuffered(shown); err == nil {
		t.Fatal("cleared a stale list")
	}
	if got := store.All(); len(got) != 2 || got[1].Text != "changed" {
		t.Fatalf("lost comments on conflict: %v", got)
	}
	if err := store.ClearBuffered(store.All()); err != nil || len(store.All()) != 0 {
		t.Fatalf("clear failed: %v, %v", err, store.All())
	}
}

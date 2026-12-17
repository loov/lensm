package gobuild

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestRun(t *testing.T) {
	if testing.Short() {
		t.Skip("builds a program")
	}
	dir, _ := filepath.Abs("../../testdata/testprog")
	if !IsPackage(dir) || IsPackage(filepath.Join(dir, "main.go")) {
		t.Fatal("IsPackage")
	}
	b, err := Run(context.Background(), dir)
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()

	main := filepath.Join(dir, "main.go")
	want := map[string]int{"isInBounds": 31, "escapes": 89}
	for _, d := range b.Notes {
		if line, ok := want[d.Code]; ok && d.File == main && d.Line == line {
			if d.Code == "escapes" && (len(d.Related) == 0 || d.Related[0].File != main) {
				t.Errorf("escapes without its flow: %+v", d)
			}
			delete(want, d.Code)
		}
	}
	if len(want) > 0 {
		t.Errorf("missing %v in %+v", want, b.Notes)
	}
}

func TestRunLibrary(t *testing.T) {
	if testing.Short() {
		t.Skip("runs the go command")
	}
	if _, err := Run(context.Background(), "../disasm"); err == nil {
		t.Error("built a library package")
	}
}

func TestInputsAssembly(t *testing.T) {
	dir, err := filepath.Abs("../../testdata/testprog")
	if err != nil {
		t.Fatal(err)
	}
	var watch Watch
	files, err := watch.Inputs(t.Context(), dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := files[filepath.Join(dir, "rgb_arm64.s")]; !ok {
		t.Fatal("missing assembly input")
	}
}

func TestPackagePath(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "[pkg]")
	if err := os.Mkdir(path, 0755); err != nil {
		t.Fatal(err)
	}
	for _, file := range []string{"main.go", "go.mod"} {
		if err := os.WriteFile(filepath.Join(path, file), nil, 0600); err != nil {
			t.Fatal(err)
		}
	}
	if !IsPackage(path) {
		t.Fatal("literal package path treated as glob")
	}
	link := filepath.Join(dir, "link")
	if err := os.Symlink(path, link); err != nil {
		t.Skip(err)
	}
	var watch Watch
	files, err := watch.Inputs(t.Context(), link)
	if err != nil || len(files) != 2 {
		t.Fatal(files, err)
	}
}

func TestWorkspaceInputs(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	write := func(name, text string) {
		path := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0644); err != nil {
			t.Fatal(err)
		}
	}
	write("go.work", "go 1.24\nuse (\n ./cmd\n ./lib\n)\n")
	t.Setenv("GOWORK", filepath.Join(root, "go.work"))
	write("cmd/go.mod", "module example.com/cmd\ngo 1.24\n")
	write("cmd/main.go", "package main\nimport _ \"example.com/lib\"\nfunc main(){}\n")
	write("lib/go.mod", "module example.com/lib\ngo 1.24\n")
	write("lib/lib.go", `package lib
import "embed"
//go:embed data/*.gz
var data embed.FS
`)
	write("lib/data/table.json.gz", "first")
	dir := filepath.Join(root, "cmd")
	var watch Watch
	files, err := watch.Inputs(t.Context(), dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"go.work", "lib/go.mod", "lib/lib.go", "lib/data/table.json.gz"} {
		if files[filepath.Join(root, name)] == nil {
			t.Errorf("missing %s", name)
		}
	}
	t.Setenv("PATH", "") // A poll must not need the go command.
	write("lib/data/added.gz", "second")
	files, err = watch.Inputs(t.Context(), dir)
	if err != nil || files[filepath.Join(root, "lib/data/added.gz")] == nil {
		t.Fatalf("missed new embed match: %v", err)
	}
}

package goobj

import (
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"testing"

	"loov.dev/lensm/internal/disasm"
)

func TestLoadCode_ConcurrentCallsShareCache(t *testing.T) {
	if testing.Short() {
		t.Skip("builds a test binary")
	}

	dir := t.TempDir()
	src := filepath.Join(dir, "main.go")
	err := os.WriteFile(src, []byte(`package main

func main() { println(add(1, 2)) }

//go:noinline
func add(a, b int) int { return a + b }
`), 0o644)
	if err != nil {
		t.Fatal(err)
	}
	bin := filepath.Join(dir, "example.exe")
	if out, err := exec.Command("go", "build", "-o", bin, src).CombinedOutput(); err != nil {
		t.Fatalf("go build: %v\n%s", err, out)
	}

	file, err := Load(bin)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = file.Close() })

	funcs := file.Funcs()
	if len(funcs) > 32 {
		funcs = funcs[:32]
	}

	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			for _, fn := range funcs {
				_, _ = fn.Load(disasm.Options{Context: 1})
			}
		})
	}
	wg.Wait()
}

// TestLoadAfterTruncate checks that a binary shrinking under an open
// File, as cp onto it or a rebuild does, gives an error rather than a
// SIGBUS from the mapping.
func TestLoadAfterTruncate(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("..", "..", "testdata", "tinygo", "esp32c3.elf"))
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "prog.elf")
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
	file, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	if err := os.Truncate(path, 0); err != nil {
		t.Fatal(err)
	}
	for _, fn := range file.Funcs() {
		if fn.Name() == "main.sumInts" {
			if _, err := fn.Load(disasm.Options{}); err == nil {
				t.Fatal("loading from a truncated binary succeeded")
			}
			return
		}
	}
	t.Fatal("main.sumInts not found")
}

func TestLocalAssemblyNamesakes(t *testing.T) {
	if testing.Short() {
		t.Skip("builds a test binary")
	}
	dir := filepath.Join(t.TempDir(), "src")
	write := func(name, text string) {
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0644); err != nil {
			t.Fatal(err)
		}
	}
	write("go.mod", "module example.com\n")
	write("main.go", `package main
import ("example.com/a"; "example.com/b")
func main() { a.F(); b.F() }
`)
	for _, pkg := range []string{"a", "b"} {
		write(pkg+"/f.go", "package "+pkg+"\nfunc F()\n")
		write(pkg+"/f.s", "TEXT helper<>(SB),4,$0\n RET\nTEXT ·F(SB),4,$0\n JMP helper<>(SB)\n")
	}
	cmd := exec.Command("go", "build", "-o", "bin", ".")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GOOS=linux", "GOARCH=amd64", "CGO_ENABLED=0", "GOWORK=off")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("go build: %v\n%s", err, out)
	}
	file, err := Load(filepath.Join(dir, "bin"))
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	for _, pkg := range []string{"a", "b"} {
		fn := disasm.FindFunc(file, "example.com/"+pkg+".F.abi0")
		if fn == nil {
			t.Fatalf("missing %s.F", pkg)
		}
		code, err := fn.Load(disasm.Options{})
		if err != nil {
			t.Fatal(err)
		}
		want := pkg + ".helper"
		if target := code.Insts[0].CallTarget(); target.Name != want || disasm.ResolveExact(file, target) == nil {
			t.Errorf("%s.F calls %v, want %s", pkg, target, want)
		}
	}
}

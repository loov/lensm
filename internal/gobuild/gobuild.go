// Package gobuild builds a Go main package and collects the compiler's
// optimization diagnostics, escapes, inlining and bounds checks among
// them, for the packages of its main module. Building the binary and
// the diagnostics in one go keeps them in sync.
package gobuild

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"loov.dev/lensm/internal/disasm"
)

// Build is a built binary in a temporary directory, removed by Close.
type Build struct {
	Dir    string
	Binary string
	Notes  []disasm.Note
}

func (b *Build) Close() error { return os.RemoveAll(b.Dir) }

// IsPackage reports whether path is a directory with Go files, which
// lensm builds instead of opening as a binary.
func IsPackage(path string) bool {
	files, _ := os.ReadDir(path)
	for _, f := range files {
		if !f.IsDir() && strings.HasSuffix(f.Name(), ".go") {
			return true
		}
	}
	return false
}

// TempDir returns an absolute directory so build outputs keep the same
// paths when the go command changes its working directory.
func TempDir(pattern string) (string, error) {
	root, err := filepath.Abs(os.TempDir())
	if err != nil {
		return "", err
	}
	return os.MkdirTemp(root, pattern)
}

// Run builds the main package in dir with the go command.
func Run(ctx context.Context, dir string) (*Build, error) {
	// go build -o writes an archive for any other package, which lensm
	// can't open.
	name, err := goCommand(ctx, dir, "list", "-f", "{{.Name}}", ".")
	if err != nil {
		return nil, err
	}
	if name = strings.TrimSpace(name); name != "main" {
		return nil, fmt.Errorf("%s is package %s, open a main package", dir, name)
	}
	out, err := goCommand(ctx, dir, "list", "-m", "-f", "{{.Path}}")
	if err != nil {
		return nil, err
	}
	modules := strings.Fields(out)

	tmp, err := TempDir("lensm-build-")
	if err != nil {
		return nil, err
	}
	b := &Build{Dir: tmp, Binary: filepath.Join(tmp, "bin")}
	// A cached compile writes no diagnostics. The new directory in the
	// flags makes the module's packages recompile, and only those.
	diag := filepath.Join(tmp, "diag")
	args := []string{"build", "-o", b.Binary}
	for _, mod := range modules {
		args = append(args, "-gcflags="+mod+"/...=-json=0,"+diag)
	}
	if _, err := goCommand(ctx, dir, append(args, ".")...); err != nil {
		_ = b.Close()
		return nil, err
	}
	b.Notes, err = readNotes(diag)
	if err != nil {
		_ = b.Close()
		return nil, err
	}
	return b, nil
}

func goCommand(ctx context.Context, dir string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, "go", args...)
	cmd.Dir = dir
	cmd.WaitDelay = time.Second
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			return "", fmt.Errorf("go %s: %w", args[0], err)
		}
		return "", fmt.Errorf("go %s: %s", args[0], msg)
	}
	return stdout.String(), nil
}

// The compiler writes one file per source file, a header line and
// then a line per diagnostic in the LSP format, with lines and columns
// counted from 1.
type position struct{ Line, Character int }

type lspRange struct{ Start position }

type lspDiagnostic struct {
	File               string // header only
	Range              lspRange
	Code               string
	Message            string
	RelatedInformation []struct {
		Location struct {
			URI   string
			Range lspRange
		}
		Message string
	}
}

func readNotes(dir string) ([]disasm.Note, error) {
	var notes []disasm.Note
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if errors.Is(err, fs.ErrNotExist) && path == dir {
			return fs.SkipAll // the module had nothing to compile
		}
		if err != nil || d.IsDir() || filepath.Ext(path) != ".json" {
			return err
		}
		f, err := os.Open(path)
		if err != nil {
			return err
		}
		defer f.Close()
		dec := json.NewDecoder(f)
		var file string
		for {
			var ld lspDiagnostic
			if err := dec.Decode(&ld); err == io.EOF {
				return nil
			} else if err != nil {
				return fmt.Errorf("%s: %w", path, err)
			}
			if ld.File != "" {
				file = ld.File
				continue
			}
			note := disasm.Note{
				File:    file,
				Line:    ld.Range.Start.Line,
				Col:     ld.Range.Start.Character,
				Code:    ld.Code,
				Message: ld.Message,
			}
			for _, r := range ld.RelatedInformation {
				note.Related = append(note.Related, disasm.Note{
					File:    uriPath(r.Location.URI),
					Line:    r.Location.Range.Start.Line,
					Col:     r.Location.Range.Start.Character,
					Message: r.Message,
				})
			}
			// The escape analysis repeats a note without a message.
			if last := len(notes) - 1; note.Message == "" && last >= 0 &&
				notes[last].Code == note.Code && notes[last].Line == note.Line && notes[last].Col == note.Col {
				continue
			}
			notes = append(notes, note)
		}
	})
	return notes, err
}

func uriPath(uri string) string {
	u, err := url.Parse(uri)
	if err != nil || u.Scheme != "file" {
		return uri
	}
	path := u.Path
	if len(path) > 2 && path[2] == ':' {
		path = path[1:] // /C:/dir on Windows
	}
	return filepath.FromSlash(path)
}

// Watch caches local dependencies and embed patterns for one build.
// Inputs expands the patterns on each poll so new matches count too.
type Watch struct {
	roots map[string]bool
	embed map[string][]string
	work  string
}

func (w *Watch) discover(ctx context.Context, dir string) error {
	w.roots = make(map[string]bool)
	w.embed = make(map[string][]string)
	work, err := goCommand(ctx, dir, "env", "GOWORK")
	if err == nil && strings.TrimSpace(work) != "off" {
		w.work = strings.TrimSpace(work)
	}
	out, err := goCommand(ctx, dir, "list", "-deps", "-e", "-json=Dir,Module,EmbedPatterns", ".")
	// A broken go.mod must stay watched. The build reports the error.
	if err != nil && ctx.Err() != nil {
		return ctx.Err()
	}
	dec := json.NewDecoder(strings.NewReader(out))
	for dec.More() {
		var pkg struct {
			Dir           string
			EmbedPatterns []string
			Module        *struct {
				Dir     string
				Main    bool
				Replace *struct{ Version string }
			}
		}
		if err := dec.Decode(&pkg); err != nil {
			return err
		}
		m := pkg.Module
		if m == nil || m.Dir == "" || !m.Main && (m.Replace == nil || m.Replace.Version != "") {
			continue
		}
		w.roots[m.Dir] = true
		if pkg.Dir != "" && len(pkg.EmbedPatterns) > 0 {
			w.embed[pkg.Dir] = pkg.EmbedPatterns
		}
	}
	if len(w.roots) == 0 {
		dir, err := filepath.EvalSymlinks(dir)
		if err != nil {
			return err
		}
		dir, err = filepath.Abs(dir)
		if err != nil {
			return err
		}
		w.roots[moduleRoot(dir)] = true
	}
	return nil
}

func (w *Watch) Inputs(ctx context.Context, dir string) (map[string]os.FileInfo, error) {
	if w.roots == nil {
		if err := w.discover(ctx, dir); err != nil {
			return nil, err
		}
	}
	files := make(map[string]os.FileInfo)
	if w.work != "" {
		for _, path := range []string{w.work, w.work + ".sum"} {
			if info, err := os.Stat(path); err == nil {
				files[path] = info
			} else if !os.IsNotExist(err) {
				return nil, err
			}
		}
	}
	for root := range w.roots {
		root, err := filepath.EvalSymlinks(root)
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return nil, err
		}
		if err := collectInputs(files, root, false, false); err != nil {
			return nil, err
		}
	}
	for dir, patterns := range w.embed {
		for _, pattern := range patterns {
			pattern, all := strings.CutPrefix(pattern, "all:")
			matches, err := fs.Glob(os.DirFS(dir), pattern)
			if err != nil {
				return nil, err
			}
			for _, name := range matches {
				if err := collectInputs(files, filepath.Join(dir, name), true, all); err != nil {
					return nil, err
				}
			}
		}
	}
	return files, nil
}

func collectInputs(files map[string]os.FileInfo, root string, embed, all bool) error {
	return filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		name := d.Name()
		if embed && d.IsDir() && (name == ".git" || name == ".hg" || name == ".svn" || name == ".bzr") {
			return filepath.SkipDir
		}
		if path != root && !all && (strings.HasPrefix(name, ".") || strings.HasPrefix(name, "_")) {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if d.IsDir() {
			return nil
		}
		if !embed {
			switch filepath.Ext(name) {
			case ".go", ".s", ".S", ".sx", ".syso",
				".c", ".cc", ".cpp", ".cxx", ".C", ".m", ".h", ".hh", ".hpp", ".hxx",
				".f", ".F", ".for", ".f90", ".swig", ".swigcxx":
			default:
				if name != "go.mod" && name != "go.sum" {
					return nil
				}
			}
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		files[path] = info
		return nil
	})
}

func moduleRoot(dir string) string {
	for d := dir; ; {
		if _, err := os.Stat(filepath.Join(d, "go.mod")); err == nil {
			return d
		}
		parent := filepath.Dir(d)
		if parent == d {
			return dir
		}
		d = parent
	}
}

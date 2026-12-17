// Package goobj loads executables, object files and wasm modules as
// disasm.Files. Parsing and decoding come from objfile; this package
// lays out jumps, resolves calls and attaches the source.
package goobj

import (
	"fmt"
	"io"
	"os"
	"path"
	"regexp"
	"runtime/debug"
	"slices"
	"strings"
	"sync"

	"github.com/loov/disasm/objfile"

	"loov.dev/lensm/internal/disasm"
	"loov.dev/lensm/internal/fileinfo"
	"loov.dev/lensm/internal/source"
)

var _ disasm.File = (*File)(nil)
var _ disasm.Func = (*Func)(nil)

// File contains information about the object file.
type File struct {
	bin   *objfile.Binary
	funcs []disasm.Func

	// mu guards cache and files and serializes access to bin.
	mu    sync.Mutex
	cache map[cacheKey]cacheEntry
	files source.Files
	notes map[notePos][]disasm.Note

	// Assembly helpers in different packages can share a bare name.
	qualified map[disasm.FuncRef]string

	wasm *wasmInfo
}

type notePos struct {
	file string
	line int
}

// SetNotes attaches compiler notes to the source lines of every
// function loaded afterwards.
func (file *File) SetNotes(notes []disasm.Note) {
	file.mu.Lock()
	defer file.mu.Unlock()
	file.notes = make(map[notePos][]disasm.Note)
	for _, n := range notes {
		pos := notePos{n.File, n.Line}
		file.notes[pos] = append(file.notes[pos], n)
	}
	clear(file.cache)
}

// attachNotes fills in the notes of each source line.
func (file *File) attachNotes(sources []disasm.Source) {
	if len(file.notes) == 0 {
		return
	}
	for i := range sources {
		src := &sources[i]
		for k := range src.Blocks {
			block := &src.Blocks[k]
			block.Notes = make([][]disasm.Note, len(block.Lines))
			for off := range block.Lines {
				block.Notes[off] = file.notes[notePos{src.File, block.From + off}]
			}
		}
	}
}

// maxCached bounds the code cache, which holds source lines as well.
const maxCached = 256

// cacheKey includes the options: MCP callers choose the source context
// per call, and a cache keyed by function alone would silently serve
// whichever context happened to load first.
type cacheKey struct {
	fn      *Func
	context int
}

// cacheEntry also caches failures, so browsing back to an erroring
// function doesn't disassemble it again.
type cacheEntry struct {
	code *disasm.Code
	err  error
}

func (file *File) Funcs() []disasm.Func { return file.funcs }

// Func is one function in the file.
type Func struct {
	file *File
	fn   *objfile.Func
	name string
}

func (fn *Func) Name() string { return fn.name }

// Range is where the function's code lies. Wasm functions have no
// addresses that the code view shows, so they report none.
func (fn *Func) Range() (addr, size uint64) {
	if fn.file.bin.Arch == "wasm" {
		return 0, 0
	}
	return fn.fn.Addr, fn.fn.Size
}

// Close releases the binary. It waits for a disassembly in flight, since
// Func.Code aliases the file mapping that Close unmaps.
func (file *File) Close() error {
	file.mu.Lock()
	defer file.mu.Unlock()
	return file.bin.Close()
}

// Load opens the binary at path. objfile detects the format.
func Load(path string) (*File, error) {
	bin, wasm, err := open(path)
	if err != nil {
		return nil, err
	}

	return newFile(bin, wasm), nil
}

// Snapshot takes an in-memory copy so rebuilding in place cannot
// silently change an unopened function in the comparison.
func Snapshot(path string, original os.FileInfo) (*File, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	check := func() error {
		info, err := f.Stat()
		if err != nil {
			return err
		}
		if !fileinfo.Same(info, original) {
			return fmt.Errorf("%s changed, reload before pinning", path)
		}
		return nil
	}
	if err := check(); err != nil {
		return nil, err
	}
	data, err := io.ReadAll(f)
	if err != nil {
		return nil, err
	}
	if err := check(); err != nil {
		return nil, err
	}
	bin, err := objfile.Parse(data)
	if err != nil {
		return nil, err
	}
	var wasm *wasmInfo
	if bin.Arch == "wasm" {
		wasm = loadWasmInfo(data)
	}
	return newFile(bin, wasm), nil
}

func newFile(bin *objfile.Binary, wasm *wasmInfo) *File {
	file := &File{
		wasm:  wasm,
		bin:   bin,
		cache: make(map[cacheKey]cacheEntry),
		files: make(source.Files),
	}

	// Compute each sort key once; in the comparator the regexp ran
	// 2 million times for a binary with 66k functions.
	type keyed struct {
		key string
		fn  *Func
	}
	file.qualified = qualifyAsm(bin)
	sorted := make([]keyed, len(bin.Funcs))
	for i := range bin.Funcs {
		fn := &Func{file: file, fn: &bin.Funcs[i], name: file.qualify(bin.Funcs[i].Name, bin.Funcs[i].Addr)}
		sorted[i] = keyed{sortingName(fn.Name()), fn}
	}
	slices.SortStableFunc(sorted, func(a, b keyed) int { return strings.Compare(a.key, b.key) })
	file.funcs = make([]disasm.Func, len(sorted))
	for i, k := range sorted {
		file.funcs[i] = k.fn
	}

	return file
}

// qualifyAsm finds the package of the Go assembly functions that are
// local to their file, TEXT ·cmpbody<>(SB), which the symbol table
// names without one: cmpbody. The package is the directory of the
// source below src, as in GOROOT/src/internal/bytealg. Code outside a
// src directory keeps the bare name, since its import path is unknown.
func qualifyAsm(bin *objfile.Binary) map[disasm.FuncRef]string {
	if bin.Func("runtime.main") == nil {
		return nil
	}
	qualified := map[disasm.FuncRef]string{}
	for i := range bin.Funcs {
		fn := &bin.Funcs[i]
		name := fn.Name
		if end := strings.IndexByte(name, '['); end >= 0 {
			name = name[:end]
		}
		if strings.Contains(name[strings.LastIndexByte(name, '/')+1:], ".") {
			continue
		}
		src := bin.FuncFile(fn.Addr)
		at := strings.LastIndex(src, "/src/")
		if !strings.HasSuffix(src, ".s") || at < 0 {
			continue
		}
		qualified[disasm.FuncRef{Name: fn.Name, Entry: fn.Addr}] = path.Dir(src[at+len("/src/"):]) + "." + fn.Name
	}
	return qualified
}

// qualify is name with the package qualifyAsm found for it.
func (file *File) qualify(name string, entry uint64) string {
	if q, ok := file.qualified[disasm.FuncRef{Name: name, Entry: entry}]; ok {
		return q
	}
	return name
}

// open parses path, turning a fault from the file shrinking mid-parse
// into an error, see File.disassemble.
func open(path string) (bin *objfile.Binary, wasm *wasmInfo, err error) {
	defer debug.SetPanicOnFault(debug.SetPanicOnFault(true))
	defer func() {
		if r := recover(); r != nil {
			bin, err = nil, fmt.Errorf("reading %s: %v", path, r)
		}
	}()
	// Both wasm decoders must see the same build, even if a rebuild
	// replaces the file before the first function opens.
	f, err := os.Open(path)
	if err != nil {
		return nil, nil, err
	}
	defer f.Close()
	var magic [4]byte
	if _, err := f.ReadAt(magic[:], 0); err == nil && string(magic[:]) == "\x00asm" {
		data, err := io.ReadAll(f)
		if err != nil {
			return nil, nil, err
		}
		bin, err = objfile.Parse(data)
		if err != nil {
			return nil, nil, fmt.Errorf("%q: %w", path, err)
		}
		return bin, loadWasmInfo(data), nil
	}
	bin, err = objfile.Open(path)
	return bin, nil, err
}

func (fn *Func) Load(opts disasm.Options) (*disasm.Code, error) {
	file := fn.file
	file.mu.Lock()
	defer file.mu.Unlock()
	key := cacheKey{fn: fn, context: opts.Context}
	entry, ok := file.cache[key]
	if !ok {
		entry.code, entry.err = file.disassemble(fn, opts)
		// Clear rather than evict one by one: MCP callers can ask for
		// every function at every context, and the cache only has to
		// carry the GUI's back-and-forth browsing. Use an LRU if
		// clearing ever shows up as reloads.
		if len(file.cache) >= maxCached {
			clear(file.cache)
		}
		file.cache[key] = entry
	}
	return entry.code, entry.err
}

// disassemble turns a fault into an error. The binary is memory mapped,
// so truncating or rewriting it in place (cp onto it, a rebuild in
// -watch mode) makes reads fault with SIGBUS, which would otherwise kill
// the process.
func (file *File) disassemble(fn *Func, opts disasm.Options) (code *disasm.Code, err error) {
	defer debug.SetPanicOnFault(debug.SetPanicOnFault(true))
	defer func() {
		if r := recover(); r != nil {
			code, err = nil, fmt.Errorf("disassembling %s: %v", fn.Name(), r)
		}
	}()
	if file.bin.Arch == "wasm" {
		return disassembleWasm(file, fn, opts)
	}
	return disassemble(file.bin, fn, opts)
}

var rxCodeDelimiter = regexp.MustCompile(`[ *().]+`)

func sortingName(sym string) string {
	sym = strings.ToLower(sym)
	return rxCodeDelimiter.ReplaceAllString(sym, " ")
}

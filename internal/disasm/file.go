package disasm

import "iter"

// File represents an object file, a module or anything that contains functions.
type File interface {
	// Close closes the underlying data.
	Close() error
	// Funcs enumerates all the visualizable code blocks.
	Funcs() []Func
}

// FuncRef identifies a body within a build.
type FuncRef struct {
	Name  string
	Entry uint64
}

func Ref(fn Func) FuncRef {
	if fn == nil {
		return FuncRef{}
	}
	ref := FuncRef{Name: fn.Name()}
	if r, ok := fn.(Ranged); ok {
		ref.Entry, _ = r.Range()
	}
	return ref
}

// FindAll includes ABI wrappers and other bodies sharing the same name.
func FindAll(file File, name string) iter.Seq[Func] {
	return func(yield func(Func) bool) {
		for _, fn := range file.Funcs() {
			if fn.Name() == name && !yield(fn) {
				return
			}
		}
	}
}

// Resolve prefers the saved entry but falls back to the first namesake
// for a name alone or when a rebuild moved the function.
func Resolve(file File, ref FuncRef) Func {
	return resolve(file, ref, false)
}

// ResolveExact requires both name and entry to match, even for entry zero.
func ResolveExact(file File, ref FuncRef) Func {
	return resolve(file, ref, true)
}

func resolve(file File, ref FuncRef, exact bool) Func {
	if file == nil {
		return nil
	}
	var first Func
	for fn := range FindAll(file, ref.Name) {
		if !exact && ref.Entry == 0 || Ref(fn).Entry == ref.Entry {
			return fn
		}
		if !exact && first == nil {
			first = fn
		}
	}
	return first
}

func FindFunc(file File, name string) Func { return Resolve(file, FuncRef{Name: name}) }

// Func represents a function or method that can be independently rendered.
type Func interface {
	// Name is the name of the func.
	Name() string
	// Load loads the source code and disassembles it.
	Load(opt Options) (*Code, error)
}

// Options defines configuration for loading the func.
type Options struct {
	// Context is the number of lines that should be additionally included for context.
	// This can often contain function documentation.
	Context int
}

// Ranged is a Func that knows where its code lies.
type Ranged interface {
	// Range is the address of the function's first byte and its size.
	Range() (addr, size uint64)
}

// FindFuncAt resolves a named instruction, falling back to the first
// match for listings without address ranges, such as wasm.
func FindFuncAt(file File, name string, pc uint64) Func {
	if file == nil {
		return nil
	}
	var first Func
	for fn := range FindAll(file, name) {
		if containsPC(fn, pc) {
			return fn
		}
		if first == nil {
			first = fn
		}
	}
	return first
}

func containsPC(fn Func, pc uint64) bool {
	r, ok := fn.(Ranged)
	if !ok {
		return false
	}
	addr, size := r.Range()
	return addr <= pc && pc-addr < size
}

// FindPC returns the function whose code holds pc, or nil.
func FindPC(file File, pc uint64) Func {
	for _, fn := range file.Funcs() {
		if containsPC(fn, pc) {
			return fn
		}
	}
	return nil
}

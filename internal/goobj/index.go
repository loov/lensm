package goobj

import (
	"cmp"
	"context"
	"errors"
	"runtime/debug"
	"slices"

	"loov.dev/lensm/internal/disasm"
)

var _ disasm.Indexer = (*File)(nil)

// Index disassembles every function for its calls and costs. It holds
// the lock one function at a time, so the code view can load in
// between.
func (file *File) Index(ctx context.Context) (*disasm.Index, error) {
	index := &disasm.Index{
		Callers: map[disasm.FuncRef][]disasm.FuncRef{},
		Stats:   make([]disasm.FuncStats, len(file.funcs)),
	}
	var decoder disasm.IndexDecoder
	for i, f := range file.funcs {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		fn := f.(*Func)
		calls, stats, ok := file.scan(fn, &decoder)
		if !ok {
			return nil, errors.New("Indexing failed. The binary changed during the scan.")
		}
		index.Stats[i] = stats
		index.AddCaller(disasm.Ref(fn), calls)
	}
	for callee, callers := range index.Callers {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		slices.SortFunc(callers, func(a, b disasm.FuncRef) int {
			return cmp.Or(cmp.Compare(a.Name, b.Name), cmp.Compare(a.Entry, b.Entry))
		})
		index.Callers[callee] = slices.Compact(callers)
	}
	return index, nil
}

// scan decodes fn for the functions it calls and its stats. It
// reports false when reading the binary faults, see File.disassemble.
func (file *File) scan(fn *Func, decoder *disasm.IndexDecoder) (calls []disasm.FuncRef, stats disasm.FuncStats, ok bool) {
	file.mu.Lock()
	defer file.mu.Unlock()
	defer debug.SetPanicOnFault(debug.SetPanicOnFault(true))
	defer func() {
		if recover() != nil {
			ok = false
		}
	}()
	stats.Size = fn.fn.Size
	decoded, err := decoder.Decode(file.bin, fn.fn)
	if err != nil {
		return nil, stats, true
	}
	stack := disasm.NewStackScanner(file.bin.Arch, decoded)
	var raw []byte
	if file.bin.Arch != "wasm" {
		raw = fn.fn.Code()
	}
	for i, in := range decoded {
		var call string
		if file.bin.Arch == "wasm" {
			call = fn.wasmCall(in)
		} else {
			call = callName(file.bin, fn, in)
			var effects *disasm.Effects
			if stack.NeedsEffects(i, in.Op) {
				effects = decodeEffects(fn, raw, in)
			}
			marks := instMarks(stack.Access(i, in.Op, effects), in, call, effects)
			for k, m := range disasm.Marks {
				if marks&m != 0 {
					stats.Marks[k]++
				}
			}
		}
		if call == "" {
			continue
		}
		target := disasm.FuncRef{Name: call}
		if file.bin.Arch != "wasm" {
			if !in.Call && !disasm.IsTransfer(file.bin.Arch, in.Op) {
				continue
			}
			target.Entry = in.Ref
		}
		calls = append(calls, target)
	}
	return calls, stats, true
}

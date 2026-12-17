package goobj

import (
	"cmp"
	"runtime/debug"
	"slices"

	"github.com/loov/disasm/analysis"

	"loov.dev/lensm/internal/disasm"
)

var _ disasm.Indexer = (*File)(nil)

// Index disassembles every function for its calls and costs. It holds
// the lock one function at a time, so the code view can load in
// between.
func (file *File) Index() *disasm.Index {
	index := &disasm.Index{
		Callers: map[disasm.FuncRef][]disasm.FuncRef{},
		Stats:   make([]disasm.FuncStats, len(file.funcs)),
	}
	var decoder disasm.IndexDecoder
	for i, f := range file.funcs {
		fn := f.(*Func)
		calls, stats, ok := file.scan(fn, &decoder)
		if !ok {
			// The binary changed under the mapping.
			return nil
		}
		index.Stats[i] = stats
		index.AddCaller(disasm.Ref(fn), calls)
	}
	for callee, callers := range index.Callers {
		slices.SortFunc(callers, func(a, b disasm.FuncRef) int {
			return cmp.Or(cmp.Compare(a.Name, b.Name), cmp.Compare(a.Entry, b.Entry))
		})
		index.Callers[callee] = slices.Compact(callers)
	}
	return index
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
	var stack []analysis.StackAccess
	var raw []byte
	if file.bin.Arch != "wasm" {
		raw = fn.fn.Code()
		stack = disasm.StackAccesses(file.bin.Arch, fn.fn.Addr, raw, decoded)
	}
	for i, in := range decoded {
		var call string
		if stack == nil {
			call = fn.wasmCall(in)
		} else {
			call = callName(file.bin, fn, in)
			var effects *disasm.Effects
			if stack[i].Regs > 0 && !plainMove(in.Op) {
				effects = decodeEffects(fn, raw, in)
			}
			marks := instMarks(stack[i], in, call, effects)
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
		if stack != nil {
			if !in.Call && in.Op != "JMP" && in.Op != "B" && in.Op != "JAL" && in.Op != "J" {
				continue
			}
			target.Entry = in.Ref
		}
		calls = append(calls, target)
	}
	return calls, stats, true
}

// For ordinary moves the stack scan already has the direction from
// Go operand order. Only more complex accesses need full effects.
func plainMove(op string) bool {
	switch op {
	case "MOV", "MOVSX", "MOVSXD", "MOVZX", "MOVSS", "MOVSD_XMM", "MOVUPS", "MOVAPS",
		"LDR", "LDRB", "LDRH", "LDRSB", "LDRSH", "LDRSW", "LDUR", "LDP",
		"STR", "STRB", "STRH", "STUR", "STURB", "STURH", "STP":
		return true
	}
	return false
}

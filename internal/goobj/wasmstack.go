package goobj

import "slices"

// wasmStack tracks operands and their dependencies independently of
// the spelling of an instruction. Each row inherits the reads it pops.
type wasmStack struct {
	stack []expr
	// row is the instruction being spelled. operandReads gathers what
	// its operands read and selfReads what it reads itself, which
	// pushExpr gives the value it pushes.
	row                     int
	operandReads, selfReads reads
}

func (w *wasmStack) begin(row int) {
	w.row, w.operandReads, w.selfReads = row, reads{}, reads{}
}

// reads is what an expression's value depends on.
type reads struct {
	locals, globals    []uint32
	memory, call, trap bool
}

func (r *reads) add(o reads) {
	r.locals = append(r.locals, o.locals...)
	r.globals = append(r.globals, o.globals...)
	r.memory = r.memory || o.memory
	r.call = r.call || o.call
	r.trap = r.trap || o.trap
}

// What a statement about to run changes, for settle.
func readsLocal(n uint32) func(reads) bool {
	return func(r reads) bool { return slices.Contains(r.locals, n) }
}

func readsGlobal(n uint32) func(reads) bool {
	return func(r reads) bool { return mustEvaluate(r) || slices.Contains(r.globals, n) }
}

// A call or trap matters even when its result goes unused.
func mustEvaluate(r reads) bool { return r.call || r.trap }

func readsCall(r reads) bool   { return r.call }
func readsMemory(r reads) bool { return r.memory || mustEvaluate(r) }
func readsAny(r reads) bool    { return readsMemory(r) || len(r.globals) > 0 }

func (w *wasmStack) pop() expr {
	if len(w.stack) == 0 {
		return expr{text: "?", prec: precAtom}
	}
	e := w.stack[len(w.stack)-1]
	w.stack = w.stack[:len(w.stack)-1]
	w.operandReads.add(e.reads)
	return e
}

// popN pops n values, in the order they were pushed.
func (w *wasmStack) popN(n int) []string {
	args := make([]string, n)
	for i := n - 1; i >= 0; i-- {
		args[i] = w.pop().text
	}
	return args
}

// pushExpr pushes the row's value, which reads what the row's
// operands and the row itself read.
func (w *wasmStack) pushExpr(e expr) {
	e.row, e.reads = w.row, w.operandReads
	e.reads.add(w.selfReads)
	w.stack = append(w.stack, e)
}

func (w *wasmStack) push(text string, prec int) { w.pushExpr(expr{text: text, prec: prec}) }

// peek spells the top n values, in the order they were pushed.
func (w *wasmStack) peek(n int) []string {
	var texts []string
	for _, e := range w.stack[len(w.stack)-n:] {
		texts = append(texts, e.text)
	}
	return texts
}

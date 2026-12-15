// Package analysis derives instruction and function statistics without a UI.
package analysis

import (
	"loov.dev/lensm/internal/disasm"
	"loov.dev/lensm/internal/pprof"
)

// Function caches results for one immutable disassembly. It belongs to
// its caller and is not shared between goroutines.
type Function struct {
	code    *disasm.Code
	profile *pprof.Profile
	samples Samples
}

func New(code *disasm.Code) *Function  { return &Function{code: code} }
func (f *Function) Code() *disasm.Code { return f.code }

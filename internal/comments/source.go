package comments

import "loov.dev/lensm/internal/disasm"

// SourceBody prefers a referenced line over a nearby context line in
// another body. Entry, when supplied, restricts the search to that body.
func SourceBody(file disasm.File, c Coord, opts disasm.Options) (disasm.Func, error) {
	var context disasm.Func
	var loadErr error
	for fn := range disasm.FindAll(file, c.Function) {
		if c.Entry != 0 && disasm.Ref(fn).Entry != c.Entry {
			continue
		}
		code, err := fn.Load(opts)
		if err != nil {
			loadErr = err
			continue
		}
		if !sourceLineExists(code, c.File, c.Line) {
			continue
		}
		if context == nil {
			context = fn
		}
		for _, ix := range code.Insts {
			if ix.Line == c.Line && (ix.File == c.File || CleanPath(ix.File) == CleanPath(c.File)) {
				return fn, nil
			}
		}
	}
	if context != nil {
		return context, nil
	}
	return nil, loadErr
}

func sourceLineExists(code *disasm.Code, file string, line int) bool {
	if code == nil || file == "" || line <= 0 {
		return false
	}
	for _, src := range code.Source {
		if src.File != file && CleanPath(src.File) != CleanPath(file) {
			continue
		}
		for _, block := range src.Blocks {
			if block.From <= line && line < block.From+len(block.Lines) {
				return true
			}
		}
	}
	return false
}

// HasRow reports whether this assembly column can hold a comment.
// An empty Wasm statement can still have an instruction on its row.
func (v View) HasRow(ix disasm.Inst) bool {
	switch v {
	case ViewGoAsm:
		return ix.Text != ""
	case ViewNativeAsm:
		return !ix.IsSpacer()
	}
	return false
}

// AssemblyRow locates a saved comment or a stack trace address. Wasm
// PCs are instruction indices, while native PCs can be inside an instruction.
func (v View) AssemblyRow(code *disasm.Code, pc uint64) int {
	if code == nil {
		return -1
	}
	at := -1
	for i, ix := range code.Insts {
		if !v.HasRow(ix) || ix.PC > pc {
			continue
		}
		if ix.PC == pc {
			return i
		}
		if code.Arch != "wasm" && (ix.Size == 0 || pc-ix.PC < uint64(ix.Size)) {
			at = i
		}
	}
	return at
}

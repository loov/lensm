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

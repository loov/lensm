package app

// startIndex scans the loaded file for callers and stats.
func (ui *FileUI) startIndex() {
	file, ctx := ui.File, ui.ctx
	ui.runDocumentTask(func() func() {
		index, err := file.Index(ctx)
		return func() { ui.Index, ui.IndexError = index, err }
	})
}

package codeview

import (
	"image"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"gioui.org/f32"
	"gioui.org/gesture"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"

	"loov.dev/lensm/internal/analysis"
	"loov.dev/lensm/internal/comments"
	"loov.dev/lensm/internal/disasm"
	"loov.dev/lensm/internal/gui"
	"loov.dev/lensm/internal/pprof"
	"loov.dev/lensm/internal/syntax"
)

type UI struct {
	*disasm.Code
	analysis *analysis.Function
	scale    costScale

	jumps jumpLayout
	asm   scrollRegion
	src   scrollRegion

	hl highlightCache

	stats        selectionStats
	timelineDrag gesture.Drag

	mousePosition f32.Point
	SelectedAsm   int
	SelectedView  View
	SelectedFile  string
	SelectedLine  int
	Selection     TextSelection

	selecting        bool
	selectionPointer pointer.ID
	selectionStart   f32.Point
	selectionMoved   bool

	// A double click pins an instruction or opens the comment editor.
	lastClickRow string
	lastClickAt  time.Time

	// keyboardRow says the selected row moved from the keyboard, so it
	// highlights its relations until the pointer moves.
	keyboardRow bool
	// jumpBack are the rows of the jumps followed with →, for ←.
	jumpBack []int

	// reveal is the row to scroll to on the next layout.
	reveal    *comments.Coord
	restorePC *uint64

	// Notes are the kinds of compiler notes shown below source lines.
	Notes   disasm.NoteKind
	noteKey notePlaceKey
	placed  noteLayout
	anchors []scrollAnchor
}

func (ui *UI) noteRows() noteLayout {
	if ui.noteKey.code == ui.Code && ui.placed.places != nil {
		return ui.placed
	}
	return noteLayout{kinds: ui.Notes}
}

// SelectedText is the selected rows as text.
func (ui *UI) SelectedText() string {
	return ui.Selection.Text(ui.Code, ui.noteRows())
}

// highlightCache holds the syntax highlight spans for a Code. Layout
// runs every frame; highlighting is a pure function of the immutable
// code and the palette, so it is rebuilt only when either changes —
// re-highlighting per frame allocates a go/scanner per source line.
type highlightCache struct {
	code   *disasm.Code
	syntax syntax.Palette

	asm        [][]syntax.Span
	nativeText []string
	native     [][]syntax.Span
	// source is indexed by source file, block, and line within the block.
	source [][][][]syntax.Span
	// lineMarks counts the marks of the instructions of each source line.
	lineMarks map[sourcePos]*lineMarks
	widths    markWidths
	// widest are the likely widest rows of the Go asm, native asm and
	// source columns, by their characters, for sizing the columns.
	widest [3]widestRow
}

// widestRow is a row's text and its indent level.
type widestRow struct {
	text   string
	indent int
}

// consider keeps the row if it has more characters, counting an indent
// level as two and a tab as four.
func (w *widestRow) consider(text string, indent int) {
	size := func(text string, indent int) int {
		return utf8.RuneCountInString(text) + 3*strings.Count(text, "\t") + 2*indent
	}
	if size(text, indent) > size(w.text, w.indent) {
		*w = widestRow{text, indent}
	}
}

// lineMarks are the marks found on one source line.
type lineMarks struct {
	marks  disasm.Mark
	counts markCounts
}

// markCounts counts each mark, in disasm.Marks order.
type markCounts [len(disasm.Marks)]int

type sourcePos struct {
	file string
	line int
}

// The disassembler appends resolved symbols as " <name+offset>".
// Uppercase the instruction but preserve the spelling of those symbols.
func formatNativeAsm(line string) string {
	if i := strings.Index(line, " <"); i >= 0 {
		return strings.ToUpper(line[:i]) + line[i:]
	}
	return strings.ToUpper(line)
}

func (hl *highlightCache) update(code *disasm.Code, palette syntax.Palette) {
	if hl.code == code && hl.syntax == palette {
		return
	}
	hl.code = code
	hl.syntax = palette

	hl.asm = make([][]syntax.Span, len(code.Insts))
	hl.nativeText = make([]string, len(code.Insts))
	hl.native = make([][]syntax.Span, len(code.Insts))
	for i := range code.Insts {
		ix := &code.Insts[i]
		hl.asm[i] = syntax.HighlightAsm(ix.Text, ix.Call, palette)
		if code.Statements {
			hl.nativeText[i] = ix.NativeText
			hl.native[i] = syntax.HighlightGo(ix.NativeText, palette)
			continue
		}
		hl.nativeText[i] = formatNativeAsm(ix.NativeText)
		hl.native[i] = syntax.HighlightAsm(hl.nativeText[i], "", palette)
	}

	hl.widest = [3]widestRow{}
	for i, ix := range code.Insts {
		hl.widest[0].consider(ix.Text, ix.Indent)
		indent := 0
		if code.Statements {
			indent = ix.Indent
		}
		hl.widest[1].consider(hl.nativeText[i], indent)
	}
	for _, src := range code.Source {
		// Each file starts with its path as a comment.
		hl.widest[2].consider("// "+src.File, 0)
		for _, block := range src.Blocks {
			for _, line := range block.Lines {
				hl.widest[2].consider(line, 0)
			}
		}
	}

	hl.widths = markWidths{}
	hl.lineMarks = map[sourcePos]*lineMarks{}
	for _, ix := range code.Insts {
		if ix.Marks == 0 {
			continue
		}
		pos := sourcePos{ix.File, ix.Line}
		line := hl.lineMarks[pos]
		if line == nil {
			line = &lineMarks{}
			hl.lineMarks[pos] = line
		}
		line.marks |= ix.Marks
		counted := ix.CountedMarks()
		for i, m := range disasm.Marks {
			if counted&m != 0 {
				line.counts[i]++
			}
		}
	}

	hl.source = make([][][][]syntax.Span, len(code.Source))
	for i, src := range code.Source {
		blocks := make([][][]syntax.Span, len(src.Blocks))
		for j, block := range src.Blocks {
			lines := make([][]syntax.Span, len(block.Lines))
			for k, line := range block.Lines {
				lines[k] = syntax.HighlightSource(block.From+k, line, palette)
			}
			blocks[j] = lines
		}
		hl.source[i] = blocks
	}
}

func (ui *UI) Loaded() bool {
	return ui.Code != nil
}

func (ui *UI) ResetScroll() {
	ui.asm.Offset = 100000
	ui.src.Offset = 100000
}

// KeepView carries the scroll positions and selected row over from
// prev, the same function before the binary was reloaded.
func (ui *UI) KeepView(prev *UI, sameBody bool) {
	ui.asm.Offset, ui.src.Offset = prev.asm.Offset, prev.src.Offset
	ui.SelectedAsm, ui.SelectedView = -1, prev.SelectedView
	ui.SelectedFile, ui.SelectedLine = prev.SelectedFile, prev.SelectedLine
	if prev.reveal != nil && (sameBody || prev.reveal.View == ViewSource) {
		ui.Reveal(*prev.reveal)
	} else if sameBody && prev.SelectedView != ViewSource {
		ui.restorePC = prev.restorePC
		if i := prev.SelectedAsm; prev.Code != nil && i >= 0 && i < len(prev.Insts) {
			pc := prev.Insts[i].PC
			ui.restorePC = &pc
		}
	}
}

// SetCode restores a selection by instruction address without recentering.
func (ui *UI) SetCode(code *disasm.Code) {
	ui.Code = code
	if pc := ui.restorePC; pc != nil {
		ui.restorePC = nil
		if i := ui.SelectedView.AssemblyRow(code, *pc); i >= 0 && code.Insts[i].PC == *pc {
			ui.SelectedAsm = i
		}
	}
}

// Reveal selects the row at c and scrolls it to the middle of the view
// on the next layout, which may come after the code finishes loading.
func (ui *UI) Reveal(c comments.Coord) {
	ui.reveal = &c
}

// PendingReveal is the row requested before the listing has been laid out.
func (ui *UI) PendingReveal() (comments.Coord, bool) {
	if ui.reveal == nil {
		return comments.Coord{}, false
	}
	return *ui.reveal, true
}

// includeSourceLine adds a missing context line to this view only.
// Return the debug path so highlights and row selection agree.
func (ui *UI) includeSourceLine(file string, line int) string {
	for i, src := range ui.Source {
		if src.File != file && comments.CleanPath(src.File) != comments.CleanPath(file) {
			continue
		}
		if line < 1 || line > len(src.Lines) {
			return src.File
		}
		at := 0
		for _, b := range src.Blocks {
			if line < b.From {
				break
			}
			if line < b.From+len(b.Lines) {
				return src.File
			}
			at++
		}
		block := disasm.SourceBlock{LineRange: disasm.LineRange{From: line, To: line + 1}, Lines: src.Lines[line-1 : line : line]}
		code := *ui.Code
		code.Source = slices.Clone(code.Source)
		code.Source[i].Blocks = slices.Insert(slices.Clone(src.Blocks), at, block)
		ui.Code = &code
		ui.Selection.Clear()
		return src.File
	}
	return file
}

func (ui *UI) applyReveal(gtx layout.Context, lineHeight int) {
	c := ui.reveal
	ui.reveal = nil
	middle := func(region *scrollRegion, row, rows int) {
		region.Anim.Stop()
		region.Offset = float32(gtx.Constraints.Max.Y/2 - row*lineHeight - lineHeight/2)
		region.Clamp(gtx, 0, float32(rows*lineHeight))
	}
	if c.View == ViewSource {
		if row := ui.sourceLineRow(c.File, c.Line); row >= 0 {
			rows := sourceRowCount(ui.Code, ui.noteRows())
			ui.SelectedAsm, ui.SelectedView = -1, ViewSource
			ui.SelectedFile, ui.SelectedLine = c.File, c.Line
			middle(&ui.src, row, rows)
		}
		return
	}
	at := c.View.AssemblyRow(ui.Code, c.PC)
	if at >= 0 {
		ui.SelectedAsm, ui.SelectedView = at, c.View
		middle(&ui.asm, at, len(ui.Code.Insts))
		if c.File != "" && c.Line > 0 {
			if row := ui.sourceLineRow(c.File, c.Line); row >= 0 {
				middle(&ui.src, row, sourceRowCount(ui.Code, ui.noteRows()))
			}
		}
	}
}

type Style struct {
	*UI
	Entry uint64 // selected function entry for source comment navigation

	// Inspector receives assembly hovers and double clicks while visible.
	Inspector *Inspector

	// CPU selects the reference measurements for x86 instructions.
	CPU string
	// Cost chooses an optional instruction metric next to the profile.
	Cost string

	// Open receives a call target for the window to follow after layout.
	Open     *disasm.FuncRef
	CopyText func(gtx layout.Context, text string)
	// OnInteract fires on a primary press in the content, used to keep a
	// preview tab open once the user acts on it.
	OnInteract func()

	// The editor buffers writes in its own store. OnComment reports
	// the result so the window can schedule a flush or display an error.
	Comments      *comments.Store
	OnComment     func(error)
	CommentEditor *CommentEditor
	Theme         *gui.Theme
	Syntax        syntax.Palette

	// ShowGo, ShowNative and ShowSource pick the columns to draw.
	ShowGo           bool
	ShowNative       bool
	ShowSource       bool
	ShowHelp         bool
	ShowDependencies bool
	// TimelineWidth shares the preferred column width across tabs. Nil hides it.
	TimelineWidth *unit.Dp
	// SyncScroll scrolls the assembly and the source together.
	SyncScroll bool
	// Marks picks the run time cost marks to show next to the assembly.
	Marks disasm.Mark
	// HoverLinksOnly draws only the hovered line's band between source
	// and assembly.
	HoverLinksOnly bool
	TextHeight     unit.Sp
	Profile        *pprof.Profile
	LoopTrace      *LoopTrace
	// LoopInfo looks up a backward jump. Request details on hover or selection.
	LoopInfo func(header, branch int, details bool) LoopInfo
	// SidebarWidth is the space in pixels to the left of the code view
	// that a loop tooltip can cover.
	SidebarWidth int
}

func (ui Style) Layout(gtx layout.Context) layout.Dimensions {
	gtx.Constraints = layout.Exact(gtx.Constraints.Max)
	if ui.Code == nil {
		return layout.Dimensions{Size: gtx.Constraints.Max}
	}
	// The inspector was drawn before the code handled this frame's input.
	row, view := ui.SelectedAsm, ui.SelectedView
	defer func() {
		if row != ui.SelectedAsm || view != ui.SelectedView {
			gtx.Execute(op.InvalidateCmd{})
		}
	}()
	if c := ui.reveal; c != nil && c.View == ViewSource {
		c.File = ui.includeSourceLine(c.File, c.Line)
	} else if ui.hl.code != ui.Code && ui.SelectedView == ViewSource {
		ui.SelectedFile = ui.includeSourceLine(ui.SelectedFile, ui.SelectedLine)
	}
	if ui.hl.code != ui.Code {

		ui.stats = selectionStats{}
	}
	ui.UI.hl.update(ui.Code, ui.Syntax)
	ui.ShowDependencies = ui.ShowDependencies && (ui.ShowGo || ui.ShowNative) && disasm.SupportsEffects(ui.Arch)

	paint.FillShape(gtx.Ops, ui.Theme.Colors.Background, clip.Rect{Max: gtx.Constraints.Max}.Op())
	defer clip.Rect{Max: gtx.Constraints.Max}.Push(gtx.Ops).Pop()

	// A jump longer than the view could not show both its ends, so it
	// is drawn as stubs.
	ui.jumps.update(ui.Code, max(gtx.Constraints.Max.Y/codeLineHeightPx(gtx, ui.TextHeight)-1, 8))
	c := ui.columns(gtx)
	ui.placeNotes(gtx, c)
	if ui.reveal != nil {
		ui.applyReveal(gtx, c.lineHeight)
	}
	mouseClicked := ui.handleInput(gtx, c)

	// draw gutter
	paint.FillShape(gtx.Ops, ui.Theme.Colors.Gutter, clip.Rect{
		Min: image.Pt(int(c.gutter.Min), 0),
		Max: image.Pt(int(c.gutter.Max), gtx.Constraints.Max.Y),
	}.Op())
	if scroll, ok := ui.asm.Anim.Update(gtx); ok {
		ui.asm.Offset = scroll
		if ui.asm.Anim.follow {
			lh := float32(c.lineHeight)
			ui.asm.Clamp(gtx, -lh, float32(len(ui.Code.Insts)+1)*lh)
			ui.syncScroll(gtx, c, true)
		}
	}
	if scroll, ok := ui.src.Anim.Update(gtx); ok {
		ui.src.Offset = scroll
	}

	hover := ui.resolveHover(gtx, c, mouseClicked)
	if ui.updateSelectionStats() && (ui.Inspector != nil || ui.TimelineWidth != nil) {
		// Both Inspect and the column widths use the previous selection.
		gtx.Execute(op.InvalidateCmd{})
	}
	var highlightRanges []disasm.LineRange
	if ui.ShowSource && (ui.ShowGo || ui.ShowNative) {
		highlightRanges = ui.layoutRelations(gtx, c, hover)
	}
	var tip loopTip
	if ui.ShowGo || ui.ShowNative {
		tip = ui.layoutAssembly(gtx, c, hover, highlightRanges)
	}
	sourceContentHeight := 0
	if ui.ShowSource {
		sourceContentHeight = ui.layoutSource(gtx, c, hover, mouseClicked)
	}
	ui.layoutScrollbars(gtx, c, sourceContentHeight)
	if ui.Inspector == nil || !ui.stats.multiple() {
		ui.layoutSelectionPerf(gtx, c)
	}
	if c.timeline.Contains(hover.position.X) && !ui.keyboardRow {
		ui.layoutTimingTip(gtx, c, hover)
	} else if tip.text != "" {
		ui.layoutLoopTip(gtx, tip)
	} else {
		ui.layoutHelp(gtx, c, hover)
	}

	return layout.Dimensions{Size: gtx.Constraints.Max}
}

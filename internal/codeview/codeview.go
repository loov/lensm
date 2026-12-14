package codeview

import (
	"time"

	"image"
	"slices"
	"sort"
	"strings"
	"unicode/utf8"

	"gioui.org/f32"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"

	"loov.dev/lensm/internal/asmhelp"
	"loov.dev/lensm/internal/comments"
	"loov.dev/lensm/internal/disasm"
	"loov.dev/lensm/internal/gui"
	"loov.dev/lensm/internal/pprof"
	"loov.dev/lensm/internal/syntax"
)

type UI struct {
	*disasm.Code

	asm scrollRegion
	src scrollRegion

	hl     highlightCache
	inputs [][]disasm.Dependency

	path          criticalPath
	pathSelection TextSelection
	pathCPU       string

	idiomCode *disasm.Code
	idioms    []disasm.Idiom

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
	reveal *comments.Coord

	// Notes are the kinds of compiler notes shown below source lines.
	Notes disasm.NoteKind
	// notePlaces caches where the shown notes go for noteKey.
	notePlaces map[*disasm.Note]notePlace
	noteKey    notePlaceKey
}

// The inspector and hover tooltip can run in either order. Scan once on
// demand and match either row of a comparison and branch.
func (ui *UI) idiomAt(row int) (*disasm.Idiom, string) {
	if ui.Insts[row].Effects == nil {
		return nil, ""
	}
	if ui.idiomCode != ui.Code {
		ui.idiomCode = ui.Code
		ui.idioms = disasm.Idioms(ui.Insts)
	}
	i := sort.Search(len(ui.idioms), func(i int) bool { return ui.idioms[i].Last >= row })
	if i == len(ui.idioms) || ui.idioms[i].First > row {
		return nil, ""
	}
	m := &ui.idioms[i]
	if m.First == m.Last {
		return m, ""
	}
	return m, ui.Insts[m.First].Mnemonic + " + " + ui.Insts[m.Last].Mnemonic
}

func (ui *UI) noteRows() noteLayout {
	return noteLayout{kinds: ui.Notes, places: ui.notePlaces}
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
	cpu    string

	asm        [][]syntax.Span
	nativeText []string
	native     [][]syntax.Span
	// perf is the per-instruction uops.info measurement; ok is false when
	// there is no data for the instruction (always on non-x86).
	perf []instPerf
	// source is indexed by source file, block, and line within the block.
	source [][][][]syntax.Span
	// lineMarks counts the marks of the instructions of each source line.
	lineMarks map[sourcePos]*lineMarks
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

type instPerf struct {
	asmhelp.Perf
	ok bool
}

// The disassembler appends resolved symbols as " <name+offset>".
// Uppercase the instruction but preserve the spelling of those symbols.
func formatNativeAsm(line string) string {
	if i := strings.Index(line, " <"); i >= 0 {
		return strings.ToUpper(line[:i]) + line[i:]
	}
	return strings.ToUpper(line)
}

func (hl *highlightCache) update(code *disasm.Code, palette syntax.Palette, cpu string) {
	if hl.code != code || hl.cpu != cpu {
		hl.cpu = cpu
		hl.perf = make([]instPerf, len(code.Insts))
		for i := range code.Insts {
			ix := &code.Insts[i]
			if !code.Statements && ix.NativeText != "" {
				p, ok := asmhelp.Measure(cpu, code.Arch, *ix)
				hl.perf[i] = instPerf{p, ok}
			}
		}
	}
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
func (ui *UI) KeepView(prev *UI) {
	ui.asm.Offset, ui.src.Offset = prev.asm.Offset, prev.src.Offset
	ui.SelectedAsm, ui.SelectedView = prev.SelectedAsm, prev.SelectedView
	ui.SelectedFile, ui.SelectedLine = prev.SelectedFile, prev.SelectedLine
}

// Reveal selects the row at c and scrolls it to the middle of the view
// on the next layout, which may come after the code finishes loading.
func (ui *UI) Reveal(c comments.Coord) {
	ui.reveal = &c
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
	// The instruction that holds the PC: a return address from a stack
	// trace points past the start of the call's successor.
	at := -1
	for i, ix := range ui.Code.Insts {
		if ix.Text != "" && ix.PC <= c.PC {
			at = i
		}
	}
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
	// SyncScroll scrolls the assembly and the source together.
	SyncScroll bool
	// Marks picks the run time cost marks to show next to the assembly.
	Marks disasm.Mark
	// HoverLinksOnly draws only the hovered line's band between source
	// and assembly.
	HoverLinksOnly bool
	TextHeight     unit.Sp
	// Profile, when set, weighs each instruction by the samples at its
	// PC, shown as a share of ProfileTotal.
	Profile      map[uint64]int64
	ProfileTotal int64
	// LoopInfo returns the flat samples for a backward jump and, on
	// hover, a description of its loop. Non-loop jumps return zero and "".
	LoopInfo func(header, branch int, hovered bool) (int64, string)
	// SidebarWidth is the space in pixels to the left of the code view
	// that a loop tooltip can cover.
	SidebarWidth int
	// ProfileCalls are the samples passing through each call, sorted
	// by the address inside the call that the stacks hold.
	ProfileCalls []pprof.Sample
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
		ui.inputs = nil
		ui.pathSelection = TextSelection{}
		ui.path = criticalPath{}
	}
	ui.UI.hl.update(ui.Code, ui.Syntax, ui.CPU)
	ui.ShowDependencies = ui.ShowDependencies && (ui.ShowGo || ui.ShowNative) && disasm.SupportsEffects(ui.Arch)
	if ui.ShowDependencies && ui.inputs == nil {
		ui.inputs = disasm.Dependencies(ui.Insts)
	}

	paint.FillShape(gtx.Ops, ui.Theme.Colors.Background, clip.Rect{Max: gtx.Constraints.Max}.Op())
	defer clip.Rect{Max: gtx.Constraints.Max}.Push(gtx.Ops).Pop()

	// A jump longer than the view could not show both its ends, so it
	// is drawn as stubs.
	ui.Code.LayoutJumps(max(gtx.Constraints.Max.Y/codeLineHeightPx(gtx, ui.TextHeight)-1, 8))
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
	}
	if scroll, ok := ui.src.Anim.Update(gtx); ok {
		ui.src.Offset = scroll
	}

	hover := ui.resolveHover(gtx, c, mouseClicked)
	if ui.ShowDependencies && (ui.pathSelection != ui.Selection || ui.pathCPU != ui.CPU) {
		ui.pathSelection, ui.pathCPU = ui.Selection, ui.CPU
		ui.path = criticalPath{}
		if a, b, ok := ui.Selection.Range(); ok && b > a && ui.Selection.View != ViewSource {
			ui.path = estimate(ui.Insts, ui.inputs, ui.hl.perf, a, b)
		}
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
	ui.layoutSelectionPerf(gtx, c)
	if tip.text != "" {
		ui.layoutLoopTip(gtx, tip)
	} else {
		ui.layoutHelp(gtx, c, hover)
	}

	return layout.Dimensions{Size: gtx.Constraints.Max}
}

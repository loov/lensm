package codeview

import (
	"image"
	"slices"
	"strings"
	"testing"
	"time"

	"gioui.org/f32"
	"gioui.org/font/gofont"
	"gioui.org/io/input"
	"gioui.org/io/key"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/text"
	"gioui.org/unit"
	"gioui.org/widget/material"

	"loov.dev/lensm/internal/analysis"
	"loov.dev/lensm/internal/asmhelp"
	"loov.dev/lensm/internal/comments"
	"loov.dev/lensm/internal/cpucost"
	"loov.dev/lensm/internal/disasm"
	"loov.dev/lensm/internal/gui"
	"loov.dev/lensm/internal/syntax"
)

func TestInspectEffects(t *testing.T) {
	for _, tc := range []struct {
		arch                  string
		bytes                 []byte
		instruction, mnemonic string
		want                  []string
	}{
		{"amd64", []byte{0x48, 0x8d, 0x04, 0xcb}, "LEAQ 0(BX)(CX*8), AX", "LEA", []string{"AX := BX + CX * 8", "RBX", "RCX", "RAX", "64 bits", "No data access"}},
		{"amd64", []byte{0xe8, 0, 0, 0, 0}, "CALL f", "CALL", []string{"RSP", "Write", "call"}},
		{"amd64", []byte{0x31, 0xc0}, "XORL AX, AX", "XOR", []string{"RAX", "Writes ZF", "Undefined AF", "0000"}},
		{"arm64", []byte{0x3f, 0, 2, 0xeb}, "CMP R2, R1", "CMP", []string{"X1", "X2", "Writes NZCV", "compare(R1, R2)"}},
		{"amd64", []byte{0x48, 0xd3, 0xea}, "SHRQ CL, DX", "SHR", []string{"shift count is unknown", "Unknown CF"}},
		{"arm64", nil, "UNKNOWN", "", []string{"unavailable", "Dependency tracking stops here"}},
	} {
		code := &disasm.Code{Arch: tc.arch, Insts: []disasm.Inst{{Text: tc.instruction, Mnemonic: tc.mnemonic, Effects: disasm.DecodeEffects(tc.arch, tc.bytes)}}}
		sel := new(Inspector).inspected(Style{UI: &UI{Code: code}, ShowGo: true})
		// Exercise the standalone example even when a sequence also matches.
		sel.Idiom = nil
		var lines []string
		for _, row := range sel.details("") {
			lines = append(lines, row.value, row.reg.String())
		}
		for _, want := range tc.want {
			if !strings.Contains(strings.Join(lines, "\n"), want) {
				t.Errorf("%s missing %q in %v", tc.instruction, want, lines)
			}
		}
	}
}

func TestInspectorFollowsKeyboard(t *testing.T) {
	base := material.NewTheme()
	base.Shaper = text.NewShaper(text.WithCollection(gofont.Collection()))
	th := gui.NewTheme(base, false)
	view := Style{UI: &UI{Code: &disasm.Code{Arch: "amd64", Insts: []disasm.Inst{
		{Text: "ADDQ AX, BX", NativeText: "add %rax,%rbx", Mnemonic: "ADD"}, {}, {Text: "RET", NativeText: "ret", Mnemonic: "RET"},
	}}, SelectedView: ViewNativeAsm}, Theme: th, ShowNative: true, ShowGo: true, TextHeight: 12, Syntax: syntax.PaletteFor(syntax.StyleGoLand, SyntaxColors(th.Colors))}
	var s Inspector
	var router input.Router
	draw := func() {
		gtx := layout.Context{Source: router.Source(), Ops: new(op.Ops), Now: time.Now(), Metric: unit.Metric{PxPerDp: 1, PxPerSp: 1}, Constraints: layout.Exact(image.Pt(500, 350))}
		s.Layout(gtx, view)
		view.Layout(gtx)
		gtx.Execute(key.FocusCmd{Tag: view.UI})
		router.Frame(gtx.Ops)
	}
	draw()
	draw()
	if s.rows[0].value != "add %rax,%rbx" {
		t.Fatal(s.rows)
	}
	s.pin.Value = true
	view.CPU = "SKL"
	router.Queue(key.Event{Name: key.NameDownArrow})
	draw()
	draw()
	if view.SelectedAsm != 2 || s.shown.Inst != &view.Code.Insts[0] || s.cpu != "SKL" {
		t.Fatal("pin failed to keep the instruction while changing rows and CPU")
	}
	s.pin.Value = false
	draw()
	if s.rows[0].value != "ret" {
		t.Fatal(s.rows)
	}
	view.SelectedAsm = 30
	draw()
	if len(s.rows) != 0 {
		t.Fatal("stale instruction after reload")
	}
}

func TestInspectorHoverAndDoubleClick(t *testing.T) {
	base := material.NewTheme()
	base.Shaper = text.NewShaper(text.WithCollection(gofont.Collection()))
	code := &disasm.Code{Arch: "amd64", Insts: []disasm.Inst{
		{PC: 1, Text: "JMP 0x4", NativeText: "jmp 0x4", RefOffset: 2, Effects: disasm.DecodeEffects("amd64", []byte{0xeb, 0x01})},
		{},
		{PC: 4, Text: "RET", NativeText: "ret"},
	}}
	var s Inspector
	ui := Style{
		UI: &UI{Code: code, SelectedAsm: -1}, Inspector: &s,
		ShowGo: true, ShowNative: true, Theme: gui.NewTheme(base, false), TextHeight: 12,
		Comments: comments.NewMemory("test"), CommentEditor: new(CommentEditor), OnComment: func(error) {},
	}
	var router input.Router
	gtx := layout.Context{Now: time.Now(), Metric: unit.Metric{PxPerDp: 1, PxPerSp: 1}, Constraints: layout.Exact(image.Pt(900, 400))}
	draw := func() {
		gtx.Now = gtx.Now.Add(16 * time.Millisecond)
		gtx.Source, gtx.Ops = router.Source(), new(op.Ops)
		s.Layout(gtx, ui)
		ui.Layout(gtx)
		router.Frame(gtx.Ops)
	}
	draw()
	draw()
	c := ui.columns(gtx)
	point := func(x float32, row int) f32.Point {
		return f32.Pt(x+5, ui.asm.Offset+float32(row*c.lineHeight+c.lineHeight/2))
	}
	move := func(p f32.Point) {
		router.Queue(pointer.Event{Source: pointer.Mouse, Kind: pointer.Move, Position: p})
		draw()
		draw()
	}
	click := func(p f32.Point) {
		router.Queue(pointer.Event{Source: pointer.Mouse, Kind: pointer.Press, Buttons: pointer.ButtonPrimary, Position: p},
			pointer.Event{Source: pointer.Mouse, Kind: pointer.Release, Position: p})
		draw()
	}
	jump, ret := point(c.native.Min, 0), point(c.asm.Min, 2)
	move(ret)
	if s.shown.Inst != &code.Insts[2] || s.shown.native || ui.SelectedAsm != -1 || ui.Selection.Active {
		t.Fatal("hover must inspect the Go row without selecting it")
	}
	move(jump)
	move(point(c.asm.Min, 1))
	move(f32.Pt(-1, -1))
	if s.shown.Inst != &code.Insts[0] || !s.shown.native {
		t.Fatal("the native instruction should stay visible across spacers and pointer leave")
	}
	click(jump)
	if s.pin.Value {
		t.Fatal("a single click pinned the instruction")
	}
	click(jump)
	move(ret)
	if !s.pin.Value || s.shown.Inst != &code.Insts[0] || gtx.Focused(&ui.CommentEditor.Editor) || ui.asm.Anim.active {
		t.Fatal("double click should pin without editing or following the jump")
	}
	router.Queue(pointer.Event{Source: pointer.Mouse, Kind: pointer.Press, Buttons: pointer.ButtonPrimary, Position: ret},
		pointer.Event{Source: pointer.Mouse, Kind: pointer.Move, Buttons: pointer.ButtonPrimary, Position: jump},
		pointer.Event{Source: pointer.Mouse, Kind: pointer.Release, Position: jump})
	draw()
	draw()
	if !s.pin.Value || s.shown.Inst != &code.Insts[0] || len(s.selection) < 2 || s.selection[0].label != "Selection · "+code.Name {
		t.Fatalf("selection should appear above the pinned jump: %+v", s.selection)
	}
	if !strings.Contains(s.selection[1].label, "first block only") {
		t.Fatalf("selection crosses a jump: %+v", s.selection)
	}
	click(ret)
	draw()
	if len(s.selection) != 0 || !s.pin.Value || s.shown.Inst != &code.Insts[0] {
		t.Fatal("a single click should clear the range and keep the pin")
	}
	click(ret)
	move(jump)
	if !s.pin.Value || s.shown.Inst != &code.Insts[2] || s.shown.native {
		t.Fatal("double click did not move the pin")
	}
	s.pin.Value = false
	draw()
	if s.shown.Inst != &code.Insts[0] || !s.shown.native {
		t.Fatal("unpin did not resume hover")
	}
	router.Queue(key.Event{Name: key.NameReturn, State: key.Press})
	draw()
	draw()
	if !gtx.Focused(&ui.CommentEditor.Editor) || ui.CommentEditor.coord.PC != 4 {
		t.Fatal("Enter should edit the selected instruction while hovering another one")
	}
	router.Queue(key.Event{Name: key.NameEscape, State: key.Press})
	draw()
	draw()
	ui.Inspector = nil
	click(ret)
	click(ret)
	draw()
	if !gtx.Focused(&ui.CommentEditor.Editor) {
		t.Fatal("double click should edit the comment when Inspect is closed")
	}
}

func TestInspectorIdioms(t *testing.T) {
	base := material.NewTheme()
	base.Shaper = text.NewShaper(text.WithCollection(gofont.Collection()))
	code := &disasm.Code{Arch: "amd64", Insts: []disasm.Inst{
		{PC: 1, Text: "TESTQ AX, AX", Mnemonic: "TEST", Effects: disasm.DecodeEffects("amd64", []byte{0x48, 0x85, 0xc0})},
		{PC: 4, Text: "JE 0x10", Mnemonic: "JE", TargetPC: 16, Effects: disasm.DecodeEffects("amd64", []byte{0x74, 0x0a})},
	}}
	ui := Style{UI: &UI{Code: code}, ShowGo: true, Theme: gui.NewTheme(base, false)}
	var s Inspector
	var router input.Router
	draw := func() {
		gtx := layout.Context{Source: router.Source(), Ops: new(op.Ops), Now: time.Now(), Metric: unit.Metric{PxPerDp: 1, PxPerSp: 1}, Constraints: layout.Exact(image.Pt(220, 600))}
		s.Layout(gtx, ui)
		router.Frame(gtx.Ops)
	}
	for _, row := range []int{0, 1} {
		ui.SelectedAsm = row
		draw()
		if s.shown.Idiom == nil || s.rows[1].value != "if RAX == 0 goto 0x10" {
			t.Fatal(s.rows)
		}
	}
	s.pin.Value = true
	ui.Code = &disasm.Code{Arch: "amd64", Insts: []disasm.Inst{
		{Text: "XORL AX, AX", NativeText: "xor %eax,%eax", Mnemonic: "XOR", Effects: disasm.DecodeEffects("amd64", []byte{0x31, 0xc0})},
	}}
	draw()
	h, ok := ui.helpForRow(0, true)
	if !ok || h.idiom != "Clear register" || h.statement != "EAX = 0" || h.instruction != "XOR %EAX,%EAX" || h.Explanation != "%eax := %eax ^ %eax" {
		t.Fatalf("new function: %+v", h)
	}
	draw()
	if s.rows[1].value != "if RAX == 0 goto 0x10" {
		t.Fatal("hover replaced the pinned interpretation")
	}
}

func TestHoverIdioms(t *testing.T) {
	ui := Style{UI: &UI{SelectedAsm: 2, Code: &disasm.Code{Arch: "amd64", Insts: []disasm.Inst{
		{Text: "TESTQ AX, AX", NativeText: "test %rax,%rax", Mnemonic: "TEST", Effects: disasm.DecodeEffects("amd64", []byte{0x48, 0x85, 0xc0})},
		{Text: "JE 0x10", NativeText: "je 0x10", Mnemonic: "JE", TargetPC: 16, Effects: disasm.DecodeEffects("amd64", []byte{0x74, 0x0a})},
		{Text: "RET", NativeText: "ret", Mnemonic: "RET", Effects: disasm.DecodeEffects("amd64", []byte{0xc3})},
	}}}}
	for _, native := range []bool{false, true} {
		for _, row := range []int{0, 1} {
			h, ok := ui.helpForRow(row, native)
			if !ok || h.idiom != "Zero test · TEST + JE" || h.statement != "if RAX == 0 goto 0x10" || ui.SelectedAsm != 2 {
				t.Errorf("row %d, native %t: %+v", row, native, h)
			}
			inst := ui.Insts[row]
			want := inst.Text
			if native {
				want = formatNativeAsm(inst.NativeText)
			}
			original, _ := asmhelp.ForDecoded(ui.Arch, inst, native)
			if h.instruction != want || h.Description != original.Description || h.Explanation != original.Explanation {
				t.Errorf("lost %q or its effect %q: %+v", want, original.Explanation, h)
			}
		}
		if h, ok := ui.helpForRow(2, native); !ok || h.idiom != "" || h.Mnemonic != "RET" {
			t.Errorf("ordinary help: %+v", h)
		}
	}
}

func TestRegisterDiagram(t *testing.T) {
	for _, tc := range []struct {
		arch string
		reg  disasm.Register
		data []byte
		want string
	}{
		{"amd64", disasm.RAX, []byte{0xb4, 1}, "8–15"},
		{"amd64", disasm.RAX, []byte{0x31, 0xc0}, "0–63"},
		{"386", disasm.EAX, []byte{0x31, 0xc0}, "0–31"},
		{"amd64", disasm.X0, []byte{0xf3, 0x0f, 0x10, 0xc1}, "0–31"},
		{"amd64", disasm.X0, []byte{0xc5, 0xf8, 0x57, 0xc0}, "0–511"},
		{"arm64", disasm.X0, []byte{0x20, 0, 2, 0x8b}, "0–63"},
	} {
		e := disasm.DecodeEffects(tc.arch, tc.data)
		if got := bitRanges(e.WriteMask(tc.reg), registerBytes(tc.arch, tc.reg)); got != tc.want {
			t.Errorf("%s %x: %s", tc.reg, tc.data, got)
		}
	}
	if got := bitRanges(0x33, 8); got != "0–15, 32–47" {
		t.Fatal(got)
	}
	base := material.NewTheme()
	base.Shaper = text.NewShaper(text.WithCollection(gofont.Collection()))
	ui := Style{Theme: gui.NewTheme(base, false), ShowGo: true, UI: &UI{Code: &disasm.Code{Arch: "amd64", Insts: []disasm.Inst{
		{Text: "ADDQ AX, BX", Mnemonic: "ADD", Effects: disasm.DecodeEffects("amd64", []byte{0x48, 1, 0xc3})},
		{Text: "MOVB $1, AH", Mnemonic: "MOV", Effects: disasm.DecodeEffects("amd64", []byte{0xb4, 1})},
	}}}}
	var s Inspector
	draw := func() {
		s.Layout(layout.Context{Ops: new(op.Ops), Constraints: layout.Exact(image.Pt(270, 1100)), Metric: unit.Metric{PxPerDp: 1, PxPerSp: 1}}, ui)
	}
	draw()
	if got := registerRows(s.rows); !slices.Equal(got, []disasm.Register{disasm.RBX, disasm.RAX}) {
		t.Fatalf("ADDQ register rows %v", got)
	}
	ui.SelectedAsm = 1
	draw()
	if got := registerRows(s.rows); !slices.Equal(got, []disasm.Register{disasm.RAX}) {
		t.Fatalf("MOVB register rows %v", got)
	}
}

func registerRows(rows []detail) []disasm.Register {
	var regs []disasm.Register
	for _, row := range rows {
		if row.reg != disasm.NoRegister {
			regs = append(regs, row.reg)
		}
	}
	return regs
}

func TestCostExplanation(t *testing.T) {
	m := analysis.Measurement{Known: true, Perf: cpucost.Perf{Latency: 9, HasLatency: true, Upper: true, TP: 3}}
	ix := disasm.Inst{Mnemonic: "DIV"}
	got := costExplanation(&ix, m)
	for _, want := range []string{"upper bound", "divider", "3 cycles"} {
		if !strings.Contains(got, want) {
			t.Fatal(got)
		}
	}
	m.HasLatency = false
	if costExplanation(&ix, m) != "" {
		t.Fatal("explained missing latency")
	}
}

func TestPinBeforeReveal(t *testing.T) {
	ui := Style{ShowNative: true, ShowGo: true, UI: &UI{keyboardRow: true, Code: &disasm.Code{Arch: "amd64", Insts: []disasm.Inst{{Text: "NOP"}, {Text: "RET", NativeText: "ret"}}}}}
	var s Inspector
	s.Pin(ui, 1, ViewNativeAsm)
	if !s.pin.Value || s.shown.row != 1 || !s.shown.native || ui.SelectedAsm != 0 {
		t.Fatal("pinned the old selection")
	}
}

func TestInspectLaneFlow(t *testing.T) {
	ix := disasm.Inst{Text: "VLD3", Mnemonic: "LD3", Effects: disasm.DecodeEffects("arm64", []byte{0x6b, 0x4b, 0x40, 0x4c})}
	code := &disasm.Code{Arch: "arm64", Insts: []disasm.Inst{ix}}
	var inspector Inspector
	item := inspector.inspected(Style{UI: &UI{Code: code}, ShowGo: true})
	inspector.show(item, "")
	var flow *analysis.LaneFlow
	for _, row := range inspector.rows {
		if row.flow != nil {
			flow = row.flow
		}
	}
	want := []disasm.Register{disasm.X0 + 27, disasm.V0 + 11, disasm.V0 + 12, disasm.V0 + 13}
	if regs := registerRows(inspector.rows); flow == nil || len(flow.Outputs) != 3 || !slices.Equal(regs, want) {
		t.Fatalf("flow %+v, registers %v", flow, regs)
	}
	base := material.NewTheme()
	base.Shaper = text.NewShaper(text.WithCollection(gofont.Collection()))
	for _, dark := range []bool{false, true} {
		th := gui.NewTheme(base, dark)
		gtx := layout.Context{Ops: new(op.Ops), Constraints: layout.Exact(image.Pt(185, 800)), Metric: unit.Metric{PxPerDp: 1, PxPerSp: 1}}
		gtx.Constraints.Min.Y = 0
		if size := layoutLaneFlow(gtx, th, flow).Size; size.X != 185 || size.Y <= 0 || size.Y > 220 {
			t.Fatal(size)
		}
	}
}

func TestLaneAddressWraps(t *testing.T) {
	base := material.NewTheme()
	base.Shaper = text.NewShaper(text.WithCollection(gofont.Collection()))
	th := gui.NewTheme(base, false)
	height := func(addr string) int {
		gtx := layout.Context{Ops: new(op.Ops), Constraints: layout.Constraints{Max: image.Pt(185, 800)}, Metric: unit.Metric{PxPerDp: 1, PxPerSp: 1}}
		return laneNames(gtx, th, []analysis.LaneGroup{{Name: "X0"}, {Name: addr}}).Size.Y
	}
	if height("[RAX + 8 * RCX - 0x12345678]") <= height("[RAX]") {
		t.Fatal("long address did not wrap")
	}
}

func TestArm64LaneLabelsFollowView(t *testing.T) {
	for _, tc := range []struct {
		data                []byte
		op                  string
		text                string
		goIn, goOut         string
		nativeIn, nativeOut string
	}{
		{[]byte{0x20, 0x60, 0, 0x0c}, "ST1", "VST1 [V0.B8, V1.B8, V2.B8], (R1)", "V0", "(R1)", "V0", "[X1]"},
		{[]byte{0xe0, 7, 0x40, 0xf9}, "LDR", "MOVD 8(RSP), R0", "8(RSP)", "R0", "[SP + 8]", "X0"},
		{[]byte{0x7f, 0xa4, 0xdf, 0x4c}, "LD1", "VLD1.P 32(R3), [V31.H8, V0.H8]", "(R3)", "V31", "[X3]", "V31"},
	} {
		ix := disasm.Inst{Text: tc.text, Mnemonic: tc.op, NativeText: tc.op, Effects: disasm.DecodeEffects("arm64", tc.data)}
		code := &disasm.Code{Arch: "arm64", Insts: []disasm.Inst{ix}}
		ui := Style{UI: &UI{Code: code}, ShowGo: true, ShowNative: true}
		for _, native := range []bool{false, true} {
			view := ViewGoAsm
			input, output := tc.goIn, tc.goOut
			if native {
				view = ViewNativeAsm
				input, output = tc.nativeIn, tc.nativeOut
			}
			flow := inspectedRow(ui, 0, view).laneFlow()
			if flow.Inputs[0].Name != input || flow.Outputs[0].Name != output {
				t.Errorf("%s native=%v: %+v", tc.op, native, flow)
			}
		}
	}
}

func TestPinnedARM64CPU(t *testing.T) {
	ix := disasm.Inst{Text: "MUL R2, R1, R0", NativeText: "mul x0, x1, x2", Mnemonic: "MUL", Size: 4, Effects: disasm.DecodeEffects("arm64", []byte{0x20, 0x7c, 2, 0x9b})}
	base := material.NewTheme()
	base.Shaper = text.NewShaper(text.WithCollection(gofont.Collection()))
	ui := Style{UI: &UI{Code: &disasm.Code{Arch: "arm64", Insts: []disasm.Inst{ix}}}, Theme: gui.NewTheme(base, false), ShowNative: true, TextHeight: 12, CPU: cpucost.Firestorm}
	var s Inspector
	s.Pin(ui, 0, ViewNativeAsm)
	for _, tt := range []struct {
		cpu     string
		cycles  float64
		hasUops bool
	}{{"AWS Graviton2", 4, false}, {"AWS Graviton3", 2, false}, {cpucost.Firestorm, 3, true}} {
		ui.CPU = tt.cpu
		gtx := layout.Context{Ops: new(op.Ops), Metric: unit.Metric{PxPerDp: 1, PxPerSp: 1}, Constraints: layout.Exact(image.Pt(500, 350))}
		s.Layout(gtx, ui)
		ui.Cost = "latency"
		value, ok := ui.cost(0)
		if !ok || value != tt.cycles || !s.pin.Value || !slices.ContainsFunc(s.rows, func(d detail) bool { return d.label == ui.CPU }) {
			t.Errorf("%s: pinned instruction or latency did not update", ui.CPU)
		}
		ui.Cost = "uops"
		_, ok = ui.cost(0)
		summary := selectionSummary(ui.Analysis().Selection(ui.CPU, 0, 0))
		if ok != tt.hasUops || strings.Contains(summary, "uop") != tt.hasUops || !strings.Contains(summary, ui.CPU) {
			t.Errorf("%s: uops visible %v, summary %s", ui.CPU, ok, summary)
		}
	}
}

func TestHoverKeepsSummaryPosition(t *testing.T) {
	code := &disasm.Code{Arch: "amd64", Insts: []disasm.Inst{{Text: "INCQ AX"}, {Text: "INCQ BX"}}}
	ui := Style{UI: &UI{Code: code}, ShowGo: true}
	var s Inspector
	s.show(inspectedRow(ui, 0, ViewGoAsm), "")
	s.selection = make([]detail, 3)
	s.list.Position = layout.Position{First: 1, Offset: 10}
	s.show(inspectedRow(ui, 1, ViewGoAsm), "")
	if s.list.Position.First != 1 || s.list.Position.Offset != 10 {
		t.Fatal(s.list.Position)
	}
}

func TestTimelineColumn(t *testing.T) {
	base := material.NewTheme()
	base.Shaper = text.NewShaper(text.WithCollection(gofont.Collection()))
	add := disasm.Inst{Text: "ADDQ AX, BX", NativeText: "add %rax,%rbx", Mnemonic: "ADD", Size: 3, Effects: disasm.DecodeEffects("amd64", []byte{0x48, 0x01, 0xc3})}
	code := &disasm.Code{Arch: "amd64", Insts: slices.Repeat([]disasm.Inst{add}, 48)}
	code.Insts[1] = disasm.Inst{Text: "JMP loop", RefOffset: 20, Effects: disasm.DecodeEffects("amd64", []byte{0xeb, 0x07})}
	code.Insts[21] = disasm.Inst{Text: "CMPQ BX, CX", Effects: disasm.DecodeEffects("amd64", []byte{0x48, 0x39, 0xcb})}
	code.Insts[22] = disasm.Inst{Text: "JL body", RefOffset: -20, Effects: disasm.DecodeEffects("amd64", []byte{0x7c, 0xf4})}
	var width unit.Dp
	var inspector Inspector
	ui := Style{UI: &UI{Code: code, SelectedAsm: -1}, ShowNative: true, ShowSource: true, CPU: "SKL", TextHeight: 12, Theme: gui.NewTheme(base, false), TimelineWidth: &width}
	var router input.Router
	gtx := layout.Context{Metric: unit.Metric{PxPerDp: 1, PxPerSp: 1}, Constraints: layout.Exact(image.Pt(1000, 360))}
	draw := func(events ...pointer.Event) {
		for _, e := range events {
			router.Queue(e)
		}
		gtx.Ops, gtx.Source = new(op.Ops), router.Source()
		ui.Layout(gtx)
		router.Frame(gtx.Ops)
	}
	draw()
	if ui.columns(gtx).timeline.Width() != 0 {
		t.Fatal("empty selection took space")
	}
	ui.Selection.Begin(ViewNativeAsm, 20, false)
	ui.Selection.Extend(ViewNativeAsm, 2)
	draw()
	draw()
	c := ui.columns(gtx)
	if c.timeline.Width() <= 0 || c.timeline.Min < c.native.Max || c.timeline.Max > c.source.Min {
		t.Fatal("timeline outside assembly and source", c.timeline)
	}
	if total, unit := timingScale(ui.stats.path); total != 19 || unit != "est. cycles" {
		t.Fatal(total, unit)
	}
	ui.Inspector = &inspector
	pos := f32.Pt(c.timeline.Lerp(.5), float32(4*c.lineHeight+2))
	draw(pointer.Event{Source: pointer.Mouse, Kind: pointer.Move, Position: pos})
	if inspector.hoverRow != 4 || inspector.hoverView != ViewNativeAsm {
		t.Fatal("timeline hover did not follow row", inspector.hoverRow)
	}
	draw(pointer.Event{Source: pointer.Mouse, Kind: pointer.Scroll, Position: pos, Scroll: f32.Pt(0, float32(c.lineHeight))})
	if inspector.hoverRow != 5 || ui.asm.Offset != -float32(c.lineHeight) {
		t.Fatalf("hover %d offset %v", inspector.hoverRow, ui.asm.Offset)
	}
	pos.X = c.timeline.Min
	draw(pointer.Event{Source: pointer.Mouse, Kind: pointer.Press, Position: pos, Buttons: pointer.ButtonPrimary})
	pos.X -= 40
	draw(
		pointer.Event{Source: pointer.Mouse, Kind: pointer.Move, Position: pos.Add(f32.Pt(20, 0)), Buttons: pointer.ButtonPrimary},
		pointer.Event{Source: pointer.Mouse, Kind: pointer.Move, Position: pos, Buttons: pointer.ButtonPrimary},
	)
	draw(pointer.Event{Source: pointer.Mouse, Kind: pointer.Release, Position: pos})
	after := ui.columns(gtx)
	if after.timeline.Width() != c.timeline.Width()+40 || after.source != c.source || !ui.Selection.Active {
		t.Fatalf("resize %v to %v, source %v to %v", c.timeline, after.timeline, c.source, after.source)
	}
	ui.TimelineWidth = nil
	if ui.columns(gtx).timeline.Width() != 0 {
		t.Fatal("disabled timeline took space")
	}
	ui.TimelineWidth = &width
	ui.CPU = "unknown"
	draw()
	if total, unit := timingScale(ui.stats.path); total != 19 || unit != "steps" {
		t.Fatal(total, unit)
	}
	// The loop test is a jump target on entry and falls through from the body.
	ui.Selection.Begin(ViewNativeAsm, 2, false)
	ui.Selection.Extend(ViewNativeAsm, 22)
	draw()
	draw()
	if ui.columns(gtx).timeline != after.timeline || len(ui.stats.path.Timeline) != 21 || !slices.ContainsFunc(router.AppendSemantics(nil), func(n input.SemanticNode) bool {
		return strings.Contains(n.Desc.Label, "loop continues")
	}) {
		t.Fatal("expected the loop test and assumption in the same timeline column")
	}
	if _, _, needs := ui.timingLabels(19); !strings.Contains(needs, "Needs RBX from row 19") {
		t.Fatal(needs)
	}
	if _, _, needs := ui.timingLabels(20); !strings.Contains(needs, "from row 20") {
		t.Fatal(needs)
	}
	ui.Selection.Begin(ViewNativeAsm, 21, false)
	ui.Selection.Extend(ViewNativeAsm, 22)
	draw()
	if len(ui.stats.path.Timeline) != 2 {
		t.Fatal("CMP and JL alone should have a timeline")
	}
	gtx.Constraints = layout.Exact(image.Pt(240, 360))
	draw()
	if ui.columns(gtx).timeline.Width() != 0 {
		t.Fatal("narrow window squeezed instructions")
	}
}

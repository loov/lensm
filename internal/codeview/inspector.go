package codeview

import (
	"fmt"
	"iter"
	"slices"
	"strings"

	"gioui.org/font"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/widget"
	"gioui.org/widget/material"

	"loov.dev/lensm/internal/analysis"
	"loov.dev/lensm/internal/disasm"
	"loov.dev/lensm/internal/gui"
)

// Inspector follows the pointer or keyboard, or holds a pinned instruction.
type Inspector struct {
	pin         widget.Bool
	list        widget.List
	shown       inspected
	cpu         string
	rows        []detail
	selection   []detail
	timelineEnd int

	// Keep the last instruction while the pointer crosses into the panel.
	hoverCode *disasm.Code
	hoverRow  int
	hoverView View
}

type inspected struct {
	analysis.Instruction
	native bool
	fn     *analysis.Function
	row    int
}

type detail struct {
	label, value string
	mono         bool
	flow         *analysis.LaneFlow
	reg          disasm.Register
}

func (s *Inspector) follow(gtx layout.Context, ui Style, row int, view View, pin bool) {
	if !pin && s.hoverCode == ui.Code && s.hoverRow == row && s.hoverView == view {
		return
	}
	s.hoverCode, s.hoverRow, s.hoverView = ui.Code, row, view
	if pin {
		// The panel has already drawn. Pin the clicked row even when both
		// clicks arrived before it could show the new hover.
		s.Pin(ui, row, view)
	}
	if pin || !s.pin.Value {
		gtx.Execute(op.InvalidateCmd{})
	}
}

func (s *Inspector) inspected(ui Style) inspected {
	if ui.UI == nil || ui.Code == nil {
		return inspected{}
	}
	row, view := ui.SelectedAsm, ui.SelectedView
	if s.hoverCode == ui.Code && !ui.keyboardRow {
		row, view = s.hoverRow, s.hoverView
	}
	return inspectedRow(ui, row, view)
}

// Pin uses the requested row even if a pending reveal has not scrolled yet.
func (s *Inspector) Pin(ui Style, row int, view View) {
	item := inspectedRow(ui, row, view)
	if item.Inst == nil {
		return
	}
	s.hoverCode, s.hoverRow, s.hoverView = ui.Code, row, view
	s.pin.Value = true
	s.show(item, ui.CPU)
}

func inspectedRow(ui Style, row int, view View) inspected {
	if ui.UI == nil || ui.Code == nil || view == ViewSource || row < 0 || row >= len(ui.Insts) {
		return inspected{}
	}
	ix := &ui.Insts[row]
	if ix.Text == "" {
		return inspected{}
	}
	native := ui.ShowNative && (!ui.ShowGo || view == ViewNativeAsm) && ix.NativeText != "" && !ui.Code.Statements
	fn := ui.Analysis()
	return inspected{Instruction: fn.Instruction(row), native: native, fn: fn, row: row}
}

func (s *Inspector) show(item inspected, cpu string) {
	if item != s.shown || s.cpu != cpu {
		if s.shown.fn != item.fn || s.cpu != cpu || s.list.Position.First >= s.timelineEnd {
			s.list.Position = layout.Position{}
		}
		s.shown, s.cpu = item, cpu
		s.rows = item.details(cpu)
	}
}

func (s *Inspector) Layout(gtx layout.Context, ui Style) layout.Dimensions {
	th := ui.Theme
	s.pin.Update(gtx)
	if ui.UI == nil || ui.Code != s.hoverCode || ui.keyboardRow {
		s.hoverCode = nil
	}
	if s.pin.Value {
		s.show(s.shown, ui.CPU)
	} else {
		s.show(s.inspected(ui), ui.CPU)
	}
	panel := gui.PanelFrame{Theme: th, Title: "INSPECT"}
	if s.shown.Inst != nil {
		panel.Action = gui.Checkbox{Theme: th, Value: &s.pin, Label: "Pin"}.Layout
	}
	var selection []detail
	var timeline []analysis.Timing
	if ui.UI != nil && ui.Code != nil && ui.hl.code == ui.Code && ui.stats.selection == ui.Selection && ui.stats.cpu == ui.CPU {
		selection = ui.stats.rows
		if len(selection) > 0 && ui.stats.path != nil {
			timeline = ui.stats.path.Timeline
		}
	}
	s.timelineEnd = len(selection) + len(timeline)
	if !slices.Equal(s.selection, selection) {
		s.selection = selection
		s.list.Position = layout.Position{}
	}
	return panel.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		if s.shown.Inst == nil && len(selection) == 0 {
			return gui.PanelNote(th, "Hover over an instruction to inspect it. Double-click to pin it. Use ↑ and ↓ to step through the assembly.")(gtx)
		}
		s.list.Axis = layout.Vertical
		list := material.List(th.Theme, &s.list)
		th.StyleScrollbar(&list.ScrollbarStyle)
		list.AnchorStrategy = material.Overlay
		offset := s.timelineEnd
		return list.Layout(gtx, offset+len(s.rows), func(gtx layout.Context, i int) layout.Dimensions {
			if i >= len(selection) && i < offset {
				return ui.layoutTiming(gtx, i-len(selection), s.shown.Inst)
			}
			var row detail
			if i < len(selection) {
				row = selection[i]
			} else {
				row = s.rows[i-offset]
			}
			return layout.Inset{Left: 16, Right: 12, Bottom: 12}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				if row.flow != nil {
					return layoutLaneFlow(gtx, th, row.flow)
				}
				if row.reg != disasm.NoRegister {
					return layoutRegister(gtx, th, s.shown.Arch, s.shown.Inst.Effects, row.reg)
				}
				if row.value == "" {
					return th.Muted(row.label, 0.8).Layout(gtx)
				}
				label := th.Muted(row.label, 0.84)
				label.Font.Weight = font.SemiBold
				body := th.Label(row.value, 0.97)
				if row.mono {
					body.Font.Typeface = gui.Monospace
				}
				if i == offset || i == 0 {
					body.Color = th.Colors.Accent
					body.Font.Weight = font.SemiBold
				}
				return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						if i == 0 || i != offset {
							return layout.Dimensions{}
						}
						return layout.Inset{Bottom: 12}.Layout(gtx, gui.HorizontalLine{Height: 1, Color: th.Colors.Divider}.Layout)
					}),
					layout.Rigid(label.Layout), layout.Rigid(layout.Spacer{Height: 3}.Layout), layout.Rigid(body.Layout))
			})
		})
	})
}

// A pin holds the instruction, while the selection always belongs to
// the active tab. Name the function so the two can be told apart.
func (s selectionStats) details(function string) []detail {
	if s.summary == "" {
		s.summary = "No measurements available."
	}
	rows := []detail{{label: "Selection · " + function, value: s.summary}}
	if s.path != nil {
		title, value := chain(*s.path)
		rows = append(rows, detail{label: title, value: value})
		if ports := portDemand(*s.path); ports != "" {
			rows = append(rows, detail{label: "Port demand", value: ports})
		}
		if len(s.path.Timeline) > 0 {
			label := "Dependency timeline"
			if s.path.Count != s.path.Timed {
				label = "Dependency steps · untimed"
			}
			first, _, _ := s.selection.Range()
			var chain []string
			for i, row := range s.path.Rows {
				if i == 6 && len(s.path.Rows) > 7 {
					chain = append(chain, "…", fmt.Sprint(s.path.Rows[len(s.path.Rows)-1]-first+1))
					break
				}
				chain = append(chain, fmt.Sprint(row-first+1))
			}
			rows = append(rows, detail{label: label, value: "Longest chain (blue) · " + strings.Join(chain, " → ") + "\nGreen bars show other work. Bars can overlap. Dots lead up to a required input."})
		}
	}
	return rows
}

func (sel inspected) details(cpu string) []detail {
	ix := sel.Inst
	if ix == nil {
		return nil
	}
	text := ix.Text
	if sel.native {
		text = ix.NativeText
	}
	where := fmt.Sprintf("%s · %#x", sel.Function, ix.PC)
	if ix.Size > 0 {
		where += fmt.Sprintf(" · %d B", ix.Size)
	}
	rows := []detail{{label: where, value: text, mono: true}}
	add := func(label, value string, mono bool) {
		if value != "" {
			rows = append(rows, detail{label: label, value: value, mono: mono})
		}
	}
	if m := sel.Idiom; m != nil {
		add(m.Title, m.Statement, true)
		label := sel.Sequence
		if label == "" {
			label = "How it works"
		}
		add(label, m.Explanation, false)
	}
	if sel.Arch == "wasm" {
		add("Stack before · top first", strings.Join(ix.Stack, "\n"), true)
		add("Statement", ix.NativeText, true)
		return rows
	}
	if h, ok := sel.Help(cpu, sel.native); ok && h.Note == "" {
		add("Operation", h.Description, false)
		add("Effect", h.Explanation, true)
	}
	if e := ix.Effects; e != nil {
		add("Dependencies · partial", e.Partial, false)
		flow := sel.laneFlow()
		if len(flow.Outputs) > 0 {
			rows = append(rows, detail{flow: &flow})
		}
		if example := sel.WorkedExample(); example != "" {
			add("Example", example, true)
		} else if flow.RGB && len(flow.Outputs) == 3 {
			add("Example", fmt.Sprintf("For RGB pixels, %s takes red, %s green and %s blue. Each register gets every third element.", flow.Outputs[0].Name, flow.Outputs[1].Name, flow.Outputs[2].Name), false)
		} else if sel.Idiom == nil && len(flow.Outputs) == 0 {
			add("Example", instructionExample(ix), false)
		}
		var operands []string
		for _, operand := range e.Operands {
			op := operand.Text
			if operand.Bits > 0 {
				op += fmt.Sprintf(" · %d bits", operand.Bits)
			}
			operands = append(operands, op)
		}
		if hint := sel.fn.OptimizationHint(cpu, sel.row); hint.Title != "" {
			add("Check · "+hint.Title, hint.Check, false)
		}
		add("Operands · decoder order", strings.Join(operands, "\n"), true)
		var flags []string
		firstRegister := len(rows)
		for i, each := range []iter.Seq[disasm.Register]{e.ReadRegisters, e.WriteRegisters} {
			var bits []string
			for reg := range each {
				if reg.IsFlag() {
					bits = append(bits, reg.String())
				} else if i == 0 || !e.Reads.Has(reg) {
					rows = append(rows, detail{reg: reg})
				}
			}
			if len(bits) > 0 {
				action := []string{"Reads", "Writes"}[i]
				flags = append(flags, action+" "+strings.Join(bits, ", "))
			}
		}
		if len(rows) > firstRegister {
			rows = append(rows, detail{label: "One byte per cell · low bits on right"})
		}
		if !e.Undefined.Empty() {
			label := "Undefined "
			if e.Partial != "" {
				label = "Unknown "
			}
			var undefined []string
			for reg := range e.Undefined.All {
				undefined = append(undefined, reg.String())
			}
			flags = append(flags, label+strings.Join(undefined, ", "))
		}
		add("Condition flags", strings.Join(flags, "\n"), false)
		memory := "No data access"
		switch {
		case e.Load && e.Store:
			memory = "Read and write"
		case e.Load:
			memory = "Read"
		case e.Store:
			memory = "Write"
		}
		add("Memory", memory, false)
		if e.Flow != "" {
			add("Control flow", strings.TrimSpace(string(e.Flow)+" "+ix.Call), false)
		}

	} else {
		add("Effects", "Register and memory effects are unavailable for this instruction. Dependency tracking stops here.", false)
	}
	if p := sel.fn.Costs(cpu)[sel.row]; p.Known {
		lines := []string{p.Form}
		if !p.NoUops {
			lines = append(lines, uopsLabel(p.Uops))
		}
		if p.HasLatency {
			lines = append(lines, "Latency "+latencyLabel(p.Perf)+" cycles")
		}
		if !p.NoTP {
			lines = append(lines, fmt.Sprintf("Reciprocal throughput\n%.3g cycles/instruction", p.TP))
		}
		source := "uops.info · " + p.Arch
		if sel.Arch == "arm64" {
			source = p.Arch
		}
		add(source, strings.Join(lines, "\n"), false)
		add("Reading the cost", costExplanation(ix, p), false)
		add("Execution ports", p.Ports, true)
	}
	return rows
}

// Examples illustrate the operation, independent of the program's values.
func instructionExample(ix *disasm.Inst) string {
	switch ix.Operation() {
	case disasm.OpAddress:
		return "An index of 3 with scale 4 and a base of 1000 gives 1012. A compiler can use this for either indexing or arithmetic."
	case disasm.OpAdd:
		return "A running total of 7 becomes 10 after adding 3. The next update needs this result."
	case disasm.OpSubtract:
		return "A remaining count of 7 falls to 4 after subtracting 3."
	case disasm.OpMultiply:
		return "In a dot product, a pair of elements 3 and 4 contributes 12 to the sum."
	case disasm.OpAnd:
		return "Masking 13 (1101) with 3 (0011) keeps the low two bits, giving 1."
	case disasm.OpXor:
		return "XOR sets bits where the inputs differ. Combining 1010 with 1010 gives 0000, a common way to clear a register."
	case disasm.OpCompare:
		return "Comparing 7 with 7 sets the zero flag. A following equality branch can test that flag."
	case disasm.OpTest:
		return "Testing 6 (110) against 1 (001) sets the zero flag because the low bit is clear."
	case disasm.OpCall:
		return "A call saves a return address so execution can resume at the next instruction when the callee returns."
	case disasm.OpLeftShift:
		return "Shifting 5 (101) left by two places gives 20 (10100). This can replace multiplication by four."
	}
	if ix.Effects.Load && ix.Effects.Flow == "" && !ix.Effects.Store {
		return "Following a pointer reads the value at its address. If that value is another address, a second load may have to wait for it."
	}
	return ""
}

func costExplanation(ix *disasm.Inst, p analysis.Measurement) string {
	if !p.HasLatency {
		return ""
	}
	var lines []string
	if p.Upper {
		lines = append(lines, "The latency is a measured upper bound.")
	}
	switch {
	case ix.Operation() == disasm.OpDivide:
		lines = append(lines, "A dependent instruction waits for division to finish. The operands can affect how long the divider takes.")
	case ix.Effects != nil && ix.Effects.Load && ix.Effects.Address != nil:
		lines = append(lines, "The address must be ready before the load can supply a value. A cache miss can add more delay.")
	case p.Latency == 0:
		lines = append(lines, "This form adds no measured delay to the dependency chain. It still uses front-end capacity.")
	}
	if !p.NoTP && p.TP > 0 && float64(p.Latency) > p.TP {
		lines = append(lines, fmt.Sprintf("Independent copies can overlap, averaging %.3g cycles each. A dependent chain has to wait for each result.", p.TP))
	}
	return strings.Join(lines, " ")
}

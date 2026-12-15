package codeview

import (
	"fmt"
	"slices"
	"strings"

	"gioui.org/font"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/widget"
	"gioui.org/widget/material"

	"loov.dev/lensm/internal/asmhelp"
	"loov.dev/lensm/internal/disasm"
	"loov.dev/lensm/internal/gui"
)

// Inspector follows the pointer or keyboard, or holds a pinned instruction.
type Inspector struct {
	pin       widget.Bool
	list      widget.List
	shown     inspected
	cpu       string
	rows      []detail
	selection []detail

	// Keep the last instruction while the pointer crosses into the panel.
	hoverCode *disasm.Code
	hoverRow  int
	hoverView View
}

type inspected struct {
	inst           *disasm.Inst
	arch, function string
	native         bool
	idiom          *disasm.Idiom
	sequence       string
}

type detail struct {
	label, value string
	mono         bool
}

func (s *Inspector) follow(gtx layout.Context, ui Style, row int, view View, pin bool) {
	if !pin && s.hoverCode == ui.Code && s.hoverRow == row && s.hoverView == view {
		return
	}
	s.hoverCode, s.hoverRow, s.hoverView = ui.Code, row, view
	if pin {
		// The panel has already drawn. Pin the clicked row even when both
		// clicks arrived before it could show the new hover.
		s.pin.Value = true
		s.show(s.inspected(ui), ui.CPU)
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
	if view == ViewSource || row < 0 || row >= len(ui.Insts) {
		return inspected{}
	}
	ix := &ui.Insts[row]
	if ix.Text == "" {
		return inspected{}
	}
	native := ui.ShowNative && (!ui.ShowGo || view == ViewNativeAsm) && ix.NativeText != "" && !ui.Code.Statements
	m, sequence := ui.idiomAt(row)
	return inspected{inst: ix, arch: ui.Code.Arch, function: ui.Code.Name, native: native, idiom: m, sequence: sequence}
}

func (s *Inspector) show(item inspected, cpu string) {
	if item != s.shown || s.cpu != cpu {
		s.shown, s.cpu = item, cpu
		s.rows = item.details(cpu)
		s.list.Position = layout.Position{}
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
	if s.shown.inst != nil {
		panel.Action = gui.Checkbox{Theme: th, Value: &s.pin, Label: "Pin"}.Layout
	}
	var selection []detail
	if ui.UI != nil && ui.Code != nil && ui.hl.code == ui.Code && ui.stats.selection == ui.Selection && ui.stats.cpu == ui.CPU {
		selection = ui.stats.rows
	}
	if !slices.Equal(s.selection, selection) {
		s.selection = selection
		s.list.Position = layout.Position{}
	}
	return panel.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		if s.shown.inst == nil && len(selection) == 0 {
			return gui.PanelNote(th, "Hover over an instruction to inspect it. Double-click to pin it. Use ↑ and ↓ to step through the assembly.")(gtx)
		}
		s.list.Axis = layout.Vertical
		list := material.List(th.Theme, &s.list)
		th.StyleScrollbar(&list.ScrollbarStyle)
		list.AnchorStrategy = material.Overlay
		return list.Layout(gtx, len(selection)+len(s.rows), func(gtx layout.Context, i int) layout.Dimensions {
			var row detail
			if i < len(selection) {
				row = selection[i]
			} else {
				row = s.rows[i-len(selection)]
			}
			return layout.Inset{Left: 16, Right: 12, Bottom: 12}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				label := th.Muted(row.label, 0.84)
				label.Font.Weight = font.SemiBold
				body := th.Label(row.value, 0.97)
				if row.mono {
					body.Font.Typeface = gui.Monospace
				}
				if i == len(selection) || i == 0 {
					body.Color = th.Colors.Accent
					body.Font.Weight = font.SemiBold
				}
				return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						if i == 0 || i != len(selection) {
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
func (s selectionStats) details(function, arch string) []detail {
	if s.summary == "" {
		s.summary = "No measurements available."
	}
	rows := []detail{{"Selection · " + function, s.summary, false}}
	if s.dependencies {
		title, value := s.path.chain()
		rows = append(rows, detail{title, value, false})
		if ports := s.path.portDemand(); ports != "" {
			rows = append(rows, detail{"Port demand", ports, false})
		}
	} else if disasm.SupportsEffects(arch) {
		rows = append(rows, detail{"Critical path", "Turn on Dependencies to analyze the selection.", false})
	}
	return rows
}

func (sel inspected) details(cpu string) []detail {
	ix := sel.inst
	if ix == nil {
		return nil
	}
	text := ix.Text
	if sel.native {
		text = ix.NativeText
	}
	where := fmt.Sprintf("%s · %#x", sel.function, ix.PC)
	if ix.Size > 0 {
		where += fmt.Sprintf(" · %d B", ix.Size)
	}
	rows := []detail{{where, text, true}}
	add := func(label, value string, mono bool) {
		if value != "" {
			rows = append(rows, detail{label, value, mono})
		}
	}
	if m := sel.idiom; m != nil {
		add(m.Title, m.Statement, true)
		label := sel.sequence
		if label == "" {
			label = "How it works"
		}
		add(label, m.Explanation, false)
	}
	if sel.arch == "wasm" {
		add("Stack before · top first", strings.Join(ix.Stack, "\n"), true)
		add("Statement", ix.NativeText, true)
		return rows
	}
	if h, ok := asmhelp.ForDecoded(cpu, sel.arch, *ix, sel.native); ok && h.Note == "" {
		add("Operation", h.Description, false)
		add("Effect", h.Explanation, true)
	}
	if e := ix.Effects; e != nil {
		var operands []string
		for _, operand := range e.Operands {
			op := operand.Text
			if operand.Bits > 0 {
				op += fmt.Sprintf(" · %d bits", operand.Bits)
			}
			operands = append(operands, op)
		}
		add("Operands · decoder order", strings.Join(operands, "\n"), true)
		var flags []string
		for i, names := range [][]string{e.Reads, e.Writes} {
			var registers, bits []string
			for _, name := range names {
				switch name {
				case "ZF", "SF", "OF", "CF", "AF", "PF", "NZCV":
					bits = append(bits, name)
				default:
					registers = append(registers, name)
				}
			}
			action := []string{"Reads", "Writes"}[i]
			add(action, strings.Join(registers, ", "), true)
			if len(bits) > 0 {
				flags = append(flags, action+" "+strings.Join(bits, ", "))
			}
		}
		if len(e.Undefined) > 0 {
			flags = append(flags, "Undefined "+strings.Join(e.Undefined, ", "))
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
		if sel.idiom == nil {
			add("Example", instructionExample(ix), false)
		}
	} else {
		add("Effects", "Register and memory effects are unavailable for this instruction.", false)
	}
	if p, ok := asmhelp.Measure(cpu, sel.arch, *ix); ok {
		lines := []string{p.Form, uopsLabel(p.Uops)}
		if p.Latency > 0 {
			lines = append(lines, fmt.Sprintf("Latency %d cycles", p.Latency))
		}
		lines = append(lines, fmt.Sprintf("Reciprocal throughput\n%g cycles/instruction", p.TP))
		add("uops.info · "+p.Arch, strings.Join(lines, "\n"), false)
		add("Execution ports", p.Ports, true)
	}
	return rows
}

// Examples illustrate the operation, independent of the program's values.
func instructionExample(ix *disasm.Inst) string {
	switch ix.Mnemonic {
	case "LEA":
		return "An index of 3 with scale 4 and a base of 1000 gives 1012. A compiler can use this for either indexing or arithmetic."
	case "ADD", "ADDS", "ADDSS", "ADDSD", "FADD":
		return "A running total of 7 becomes 10 after adding 3. The next update needs this result."
	case "SUB", "SUBS", "SUBSS", "SUBSD", "FSUB":
		return "A remaining count of 7 falls to 4 after subtracting 3."
	case "MUL", "IMUL", "MULSD", "MULSS", "FMUL":
		return "In a dot product, a pair of elements 3 and 4 contributes 12 to the sum."
	case "AND", "ANDS":
		return "Masking 13 (1101) with 3 (0011) keeps the low two bits, giving 1."
	case "XOR", "EOR", "PXOR", "XORPS", "XORPD":
		return "XOR sets bits where the inputs differ. Combining 1010 with 1010 gives 0000, a common way to clear a register."
	case "CMP":
		return "Comparing 7 with 7 sets the zero flag. A following equality branch can test that flag."
	case "TEST", "TST":
		return "Testing 6 (110) against 1 (001) sets the zero flag because the low bit is clear."
	case "CALL", "BL", "BLR":
		return "A call saves a return address so execution can resume at the next instruction when the callee returns."
	case "SHL", "LSL":
		return "Shifting 5 (101) left by two places gives 20 (10100). This can replace multiplication by four."
	}
	if ix.Effects.Load && ix.Effects.Flow == "" && !ix.Effects.Store {
		return "Following a pointer reads the value at its address. If that value is another address, a second load may have to wait for it."
	}
	return ""
}

package asmhelp

import (
	"strconv"
	"strings"

	"loov.dev/lensm/internal/asmref"
	"loov.dev/lensm/internal/disasm"
)

// ForDecoded keeps the display mnemonic but uses the decoder's operand
// order for effects that the printed syntax alone cannot describe.
func ForDecoded(cpu, arch string, ix disasm.Inst, native bool) (Help, bool) {
	if arch == "arm64" && ix.Mnemonic == "MSR" && strings.HasPrefix(ix.NativeText, "msr dit, #") {
		return Help{Mnemonic: "MSR", Description: "Set the data-independent timing flag.", Explanation: "DIT := " + strings.TrimPrefix(ix.NativeText, "msr dit, #")}, true
	}
	var h Help
	var ok bool
	if native || ix.Text == ix.NativeText {
		h, ok = ForNativeCPU(cpu, arch, ix.Mnemonic, ix.NativeText)
		if !ok {
			if h, ok = ForInstructionCPU(cpu, arch, ix.Mnemonic, ix.Text); ok {
				h.Mnemonic, _ = asmref.SplitInstruction(ix.NativeText)
				h.Explanation = ""
			}
		}
	} else {
		h, ok = ForInstructionCPU(cpu, arch, ix.Mnemonic, ix.Text)
	}
	if ix.Effects == nil {
		return h, ok
	}
	a := ix.Effects.Operands
	if arch == "arm64" && ix.Effects.Load && ix.Effects.Address == nil && len(a) == 2 && a[1].Kind == disasm.OperandMemory {
		dst := a[0].Text
		if !native {
			if _, args := asmref.SplitInstruction(ix.Text); len(args) == 2 {
				dst = args[1]
			}
		}
		offset := a[1].Immediate
		op := " + "
		if offset < 0 {
			offset = -offset
			op = " - "
		}
		value := "memory[PC" + op + strconv.FormatInt(offset, 10) + "]"
		if ix.Mnemonic == "LDRSW" {
			value = "signExtend32(" + value + ")"
		}
		h.Explanation = dst + " := " + value
		if a[0].Register == disasm.NoRegister {
			h.Explanation = "Read " + value + " and discard the result."
		}
		h.Note = ""
		return h, ok
	}
	if arch == "arm64" && ix.Effects.Load && ix.Effects.Store && len(a) == 3 && a[2].Kind == disasm.OperandMemory {
		if explanation := atomicEffect(ix.Mnemonic, a); explanation != "" {
			if h.Mnemonic == "" {
				h.Mnemonic = ix.Mnemonic
			}
			h.Description = "Atomic read-modify-write of " + strconv.Itoa(a[2].Bits) + " bits."
			h.Explanation, h.Note = explanation, ""
			return h, true
		}
	}
	if len(a) == 2 && asmref.IsX86(arch) {
		dst, src := a[0].Text, a[1].Text
		switch ix.Mnemonic {
		case "MOVSS", "MOVSD_XMM":
			width := strconv.Itoa(disasm.ScalarMoveBits(ix.Mnemonic))
			h.Description = "Move the low " + width + " bits of a scalar floating-point value."
			h.Explanation = dst + " := low" + width + "(" + src + ")"
			switch {
			case a[0].Kind == disasm.OperandRegister && a[1].Kind == disasm.OperandRegister:
				h.Description += " Keep the upper bits of the destination."
				h.Explanation = "low" + width + "(" + dst + ") := low" + width + "(" + src + ")"
			case ix.Effects.Load:
				h.Description += " Clear the upper bits of the XMM register."
				h.Explanation = dst + " := zeroExtend(" + src + ")"
			}
			h.Note, ok = "", true
		case "ADC":
			h.Explanation = dst + " := " + dst + " + " + src + " + CF"
		case "SBB":
			h.Explanation = dst + " := " + dst + " - " + src + " - CF"
		default:
			if op := operators[ix.Operation()]; op != "" && a[0].Bits <= 64 && a[0].Kind == disasm.OperandRegister && a[1].Kind == disasm.OperandRegister {
				if native {
					dst, src = "%"+strings.ToLower(dst), "%"+strings.ToLower(src)
				} else if _, names := asmref.SplitInstruction(ix.Text); len(names) == 2 {
					src, dst = names[0], names[1]
				}
				h.Explanation = dst + " := " + dst + " " + op + " " + src
			}
			if strings.HasPrefix(ix.Mnemonic, "CMOV") && ix.Effects.Condition != "" {
				h.Explanation = "if " + ix.Effects.Condition + " then " + dst + " := " + src
			}
		}
	}
	// Shared mnemonics can have a scalar or indexed brief in the reference.
	if arch == "arm64" && len(a) >= 2 && a[0].RegisterCount > 0 {
		var desc string
		if ix.Mnemonic == "MOV" {
			desc = "Copy the selected value into the vector register."
		} else if len(a) == 3 && a[2].LaneBits != 0 {
			desc = vectorBrief[ix.Mnemonic]
		}
		if desc != "" {
			h.Description, h.Explanation, h.Note = desc, "", ""
			return h, true
		}
	}
	if arch == "arm64" && len(a) == 3 {
		dst, x, y := a[0].Text, a[1].Text, a[2].Text
		switch ix.Mnemonic {
		case "ADC":
			h.Explanation = dst + " := " + x + " + " + y + " + C"
		case "SBC":
			h.Explanation = dst + " := " + x + " - " + y + " - (1 - C)"
		default:
			if op := operators[ix.Operation()]; op != "" && a[0].IsScalarRegister() {
				if reg, shift, found := strings.Cut(y, ", "); found {
					y = "(" + armShift(reg, shift) + ")"
				}
				h.Explanation = dst + " := " + x + " " + op + " " + y
			}
		}
	}
	if addr := ix.Effects.Address; arch == "arm64" && addr != nil && addr.Writeback && len(a) >= 2 && (ix.Operation() == disasm.OpMove || ix.Mnemonic == "LDP" || ix.Mnemonic == "STP") {
		regs := a[0].Text
		if len(a) == 3 {
			regs += ", " + a[1].Text
		}
		base, offset := addr.Base.String(), addr.Index.String()
		if addr.Index == disasm.NoRegister {
			offset = strconv.FormatInt(addr.Disp, 10)
		}
		h.Explanation = accessEffect(regs, ix.Effects.Store, len(a) == 3, base, addNativeOffset(base, offset), !addr.PostIndex, addr.PostIndex)
	}
	return h, ok
}

var operators = map[disasm.Operation]string{
	disasm.OpAdd: "+", disasm.OpSubtract: "-", disasm.OpAnd: "&", disasm.OpOr: "|", disasm.OpXor: "^",
}

var vectorBrief = map[string]string{
	"ADD":   "Add corresponding lanes.",
	"FADD":  "Add corresponding floating-point lanes.",
	"SUB":   "Subtract corresponding lanes.",
	"FSUB":  "Subtract corresponding floating-point lanes.",
	"ADDP":  "Add adjacent pairs from each input vector.",
	"FADDP": "Add adjacent floating-point pairs from each input vector.",
	"ORR":   "Compute the bitwise OR in each lane.",
	"MUL":   "Multiply corresponding integer lanes.",
	"FMUL":  "Multiply corresponding floating-point lanes.",
	"FMLA":  "Multiply corresponding lanes and add to the accumulator.",
	"FMLS":  "Subtract the product of corresponding lanes from the accumulator.",
}

func atomicEffect(op string, a []disasm.Operand) string {
	mem := "memory" + a[2].Text
	input := func(reg string) string {
		if a[2].Bits < 32 {
			return "low" + strconv.Itoa(a[2].Bits) + "(" + reg + ")"
		}
		return reg
	}
	src, dst := input(a[0].Text), a[1].Text
	result := "old := " + mem + "; "
	switch {
	case strings.HasPrefix(op, "CAS"):
		result += "if old == " + src + " then " + mem + " := " + input(dst)
		dst = a[0].Text
	case strings.HasPrefix(op, "SWP"):
		result += mem + " := " + src
	default:
		symbol := ""
		switch {
		case strings.HasPrefix(op, "LDADD"):
			symbol = "+"
		case strings.HasPrefix(op, "LDCLR"):
			symbol = "&^"
		case strings.HasPrefix(op, "LDEOR"):
			symbol = "^"
		case strings.HasPrefix(op, "LDSET"):
			symbol = "|"
		default:
			return ""
		}
		result += mem + " := old " + symbol + " " + src
	}
	if !strings.HasSuffix(dst, "ZR") {
		if a[2].Bits < 32 {
			result += "; " + dst + " := zeroExtend(old)"
		} else {
			result += "; " + dst + " := old"
		}
	}
	return result
}

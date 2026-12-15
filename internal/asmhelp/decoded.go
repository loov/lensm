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
	if len(a) == 2 && asmref.IsX86(arch) {
		dst, src := a[0].Text, a[1].Text
		switch ix.Mnemonic {
		case "MOVSS", "MOVSD_XMM":
			width := "64"
			if ix.Mnemonic == "MOVSS" {
				width = "32"
			}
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

package asmhelp

import (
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
			if strings.HasPrefix(ix.Mnemonic, "CMOV") && ix.Effects.Condition != "" {
				h.Explanation = "if " + ix.Effects.Condition + " then " + dst + " := " + src
			}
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
			if reg, shift, found := strings.Cut(y, ", "); found {
				op := armOperators[ix.Mnemonic]
				if op != "" {
					h.Explanation = dst + " := " + x + " " + op + " (" + reg + " " + shift + ")"
				}
			}
		}
	}
	return h, ok
}

var armOperators = map[string]string{
	"ADD": "+", "ADDS": "+", "SUB": "-", "SUBS": "-", "AND": "&", "ANDS": "&", "ORR": "|", "EOR": "^",
}

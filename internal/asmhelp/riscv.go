package asmhelp

import "strings"

func riscvHelp(op string, a []string, native bool) (Help, bool) {
	h := Help{Mnemonic: op}
	branch := strings.TrimSuffix(op, "Z")
	if cmp := riscvBranches[branch]; cmp != "" {
		h.Description = "Compare two values and branch if the condition holds."
		if branch == "BLT" || branch == "BGE" || branch == "BGT" || branch == "BLE" {
			h.Description = "Compare signed values and branch if the condition holds."
		}
		if strings.HasSuffix(branch, "U") {
			h.Description = "Compare unsigned values and branch if the condition holds."
		}
		if len(a) == 3 || len(a) == 2 && branch != op {
			rhs := a[1]
			if len(a) == 2 {
				rhs = "0"
			}
			h.Explanation = "if " + a[0] + " " + cmp + " " + rhs + ", PC := " + a[len(a)-1]
		}
		return h, true
	}
	switch op {
	case "JAL", "JALR", "J", "JR", "JMP":
		h.Description = "Jump to the target address."
		if len(a) == 0 {
			break
		}
		link := "x1"
		if len(a) > 1 {
			link = a[0]
		}
		if op == "J" || op == "JR" || op == "JMP" || strings.EqualFold(link, "x0") || link == "zero" {
			link = ""
		}
		target := a[len(a)-1]
		if op == "JALR" || op == "JR" {
			if len(a) == 3 {
				target = a[1] + " + " + a[2]
			} else {
				target = formatAddress(target)
			}
			target = "(" + target + ") & ~1"
		}
		h.Explanation = "PC := " + target
		if link != "" {
			h.Description = "Jump and save the return address in " + link + "."
			h.Explanation += ", " + link + " := return address"
		}
	case "ADDI", "ANDI", "ORI", "XORI", "SLLI", "SRLI", "SRAI", "SLL", "SRL", "SRA":
		operator := map[string]string{"ADDI": "+", "ANDI": "&", "ORI": "|", "XORI": "^", "SLLI": "<<", "SLL": "<<", "SRL": ">>", "SRLI": ">>", "SRA": ">>", "SRAI": ">>"}[op]
		h.Description = "Apply the immediate operand to the register value."
		if op == "ADDI" {
			h.Description = "Add a signed immediate to a register."
		}
		if operator == "<<" {
			h.Description = "Shift left, filling with zeroes."
		}
		if operator == ">>" {
			h.Description = "Shift right, filling with zeroes."
			if strings.HasPrefix(op, "SRA") {
				h.Description = "Shift right, preserving the sign."
			}
		}
		if len(a) == 3 {
			dst, y := a[0], a[2]
			if !native {
				dst, y = a[2], strings.TrimPrefix(a[0], "$")
			}
			h.Explanation = dst + " := " + a[1] + " " + operator + " " + y
		}
	case "AUIPC", "LUI":
		h.Description = "Load the sign-extended upper immediate."
		if op == "AUIPC" {
			h.Description = "Add the sign-extended upper immediate to the instruction address."
		}
	case "FENCE":
		h.Description = "Order memory accesses before and after the fence."
	case "UNIMP":
		h.Description = "Raise an illegal instruction exception."
	default:
		return Help{}, false
	}
	return h, true
}

var riscvBranches = map[string]string{"BEQ": "==", "BNE": "!=", "BLT": "<", "BGE": ">=", "BLE": "<=", "BGT": ">", "BLTU": "<", "BGEU": ">=", "BLEU": "<=", "BGTU": ">"}

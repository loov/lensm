package asmhelp

import "strings"

func riscvHelp(op, canonical string, a []string, native bool) (Help, bool) {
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
		if canonical == "" {
			canonical = op
		}
		h.Description = riscvDescription(op, canonical)
		if h.Description == "" {
			return Help{}, false
		}
	}
	return h, true
}

var riscvBranches = map[string]string{"BEQ": "==", "BNE": "!=", "BLT": "<", "BGE": ">=", "BLE": "<=", "BGT": ">", "BLTU": "<", "BGEU": ">=", "BLEU": "<=", "BGTU": ">"}

// Use the decoded operation for extensions whose Go spelling elides
// the size separator and memory-order suffix.
func riscvDescription(op, canonical string) string {
	switch op {
	case "SNEZ":
		return "Set the destination to 1 if the source is nonzero, otherwise 0."
	case "SEQZ":
		return "Set the destination to 1 if the source is zero, otherwise 0."
	case "RDTIME":
		return "Read the time counter."
	case "FNEG.D", "FNEG.S", "FNESD", "FNESS":
		return "Negate the floating-point value by flipping its sign bit."
	}
	switch canonical {
	case "FCVT.D.L":
		return "Convert a signed 64-bit integer to double precision."
	case "FCVT.L.D":
		return "Round a double-precision value to a signed 64-bit integer."
	}
	base, _, _ := strings.Cut(canonical, ".")
	switch base {
	case "ADDIW", "ADDW":
		return "Add the operands and sign-extend the low 32 bits of the sum."
	case "SRLIW", "SRLW":
		return "Shift the low word right with zero fill and sign-extend the result."
	case "SRAIW", "SRAW":
		return "Shift the signed low word right and sign-extend the result."
	case "SLLIW", "SLLW":
		return "Shift the low word left and sign-extend the low 32 bits."
	case "SLTI", "SLT":
		return "Set the destination to 1 if the first value is smaller in signed order, otherwise 0."
	case "SLTIU", "SLTU":
		return "Set the destination to 1 if the first value is smaller in unsigned order, otherwise 0."
	case "MULHU":
		return "Return the upper half of the unsigned product."
	case "REM", "REMW":
		return "Compute the signed remainder."
	case "REMU", "REMUW":
		return "Compute the unsigned remainder."
	case "DIVU", "DIVUW":
		return "Divide unsigned integers and discard the remainder."
	case "CPOP":
		return "Count the set bits in the source register."
	case "ECALL":
		return "Request a service from the execution environment."
	case "EBREAK":
		return "Raise a breakpoint exception."
	case "LR":
		return "Load a value and reserve its address for a conditional store."
	case "SC":
		return "Store if the reservation is valid. Write zero on success or a nonzero status on failure."
	case "AMOSWAP":
		return "Atomically exchange the register value with memory and return the old memory value."
	case "AMOADD", "AMOAND", "AMOOR", "AMOXOR":
		return "Atomically apply " + strings.TrimPrefix(base, "AMO") + " to memory and return the old value."
	case "FLW":
		return "Load a single-precision floating-point value."
	case "FSW":
		return "Store a single-precision floating-point value."
	case "FEQ":
		return "Write 1 for equal floating-point values and 0 otherwise, including unordered comparisons."
	case "FLT":
		return "Write 1 if the first floating-point value is less than the second and 0 otherwise."
	case "FSGNJN":
		return "Combine the first magnitude with the inverted sign of the second value."
	case "FMV":
		return "Copy the bit pattern between integer and floating-point registers without converting the value."
	case "VXOR":
		return "Compute the bitwise exclusive OR for each active vector element."
	case "VADD":
		return "Add integers in each active vector element, wrapping at the element width."
	case "VSRL":
		return "Shift each active element right with zero fill."
	case "VSLL":
		return "Shift each active element left with zero fill."
	case "VSE8":
		return "Store active bytes at consecutive addresses."
	case "VSE32":
		return "Store active 32-bit elements at consecutive addresses."
	case "VLE8":
		return "Load consecutive bytes into active vector elements."
	case "VSETVLI", "VSETIVLI":
		return "Configure vector length and element layout and return the selected length."
	case "VFIRST":
		return "Find the first active set bit in the mask, or return -1 if there is none."
	case "VMV4R":
		return "Copy four whole vector registers."
	case "VMSNE":
		return "Set mask bits for unequal active elements."
	case "VMSEQ":
		return "Set mask bits for equal active elements."
	case "VID":
		return "Fill each active vector element with its index."
	case "VLSSEG8E32", "VLSSEG4E32":
		return "Load strided groups of 32-bit elements into separate vector registers."
	case "CSRRS":
		return "Read a control and status register and set the bits selected by the source mask."
	}
	return ""
}

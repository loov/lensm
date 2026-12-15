package analysis

import (
	"fmt"
	"strconv"
	"strings"

	"loov.dev/lensm/internal/disasm"
)

// Idiom describes the effect of one or more adjacent instructions.
// First and Last are inclusive listing rows.
type Idiom struct {
	First, Last                   int
	Title, Statement, Explanation string
}

// Idioms returns non-overlapping patterns in program order. Use the
// decoded operands so changing the display syntax cannot change a match.
func Idioms(insts []disasm.Inst) []Idiom {
	return findIdioms(insts, Dependencies(insts))
}

func findIdioms(insts []disasm.Inst, inputs [][]Dependency) []Idiom {
	matches := []Idiom{}
	for i, ix := range insts {
		e := ix.Effects
		if e == nil {
			continue
		}
		if e.Flow == disasm.FlowBranch && i > 0 && len(inputs[i]) > 0 && inputs[i][0].From == i-1 {
			if pair, ok := compareBranch(insts[i-1], ix); ok {
				pair.First, pair.Last = i-1, i
				matches = append(matches, pair)
				continue
			}
		}
		if m := singleIdiom(ix); m.Title != "" {
			m.First, m.Last = i, i
			matches = append(matches, m)
		}
	}
	return matches
}

func singleIdiom(ix disasm.Inst) Idiom {
	e := ix.Effects
	a := e.Operands
	switch ix.Mnemonic {
	case "XOR", "SUB", "PXOR", "XORPS", "XORPD", "EOR", "VXORPS", "VXORPD", "VPXOR", "VPXORD", "VPXORQ":
		if e.Partial != "" {
			break
		}
		if len(a) < 2 || a[0].Kind != disasm.OperandRegister || !a[0].Write || a[0].Text == "XZR" || a[0].Text == "WZR" {
			break
		}
		x, y := a[len(a)-2], a[len(a)-1]
		if x.Kind == disasm.OperandRegister && y.Kind == disasm.OperandRegister && x.Text == y.Text {
			return Idiom{Title: "Clear register", Statement: a[0].Text + " = 0", Explanation: "Both inputs are identical, so the result is zero regardless of their previous value."}
		}
	case "LEA":
		if e.Multiplier > 1 && len(a) == 2 && len(e.Reads) == 1 {
			return Idiom{Title: "Scaled arithmetic", Statement: fmt.Sprintf("%s = %s * %d", a[0].Text, e.Reads[0], e.Multiplier), Explanation: "The base and scaled index use the same register. This computes a small constant product without reading memory or changing flags."}
		}
	case "CBZ", "CBNZ":
		if len(a) == 2 && ix.TargetPC != 0 {
			op := "=="
			if ix.Mnemonic == "CBNZ" {
				op = "!="
			}
			return Idiom{Title: "Zero test", Statement: fmt.Sprintf("if %s %s 0 goto %#x", a[0].Text, op, ix.TargetPC), Explanation: "This single instruction tests a register and branches without changing the condition flags."}
		}
	}
	if ix.Call != "" && e.Flow == disasm.FlowCall {
		switch {
		case ix.Marks&disasm.MarkBoundsCheck != 0:
			return Idiom{Title: "Bounds failure", Statement: "panic(bounds)", Explanation: "This is the failure path. Find the branch marked B that enters it to see which condition failed."}
		case ix.Marks&disasm.MarkWriteBarrier != 0:
			return Idiom{Title: "Write barrier", Statement: ix.Call + "()", Explanation: "Go records pointer changes during garbage collection. Look for the branch that skips this helper when the barrier is off."}
		case ix.Marks&disasm.MarkAlloc != 0:
			return Idiom{Title: "Heap allocation", Statement: ix.Call + "()", Explanation: "This path asks the Go runtime for storage. Check whether it runs on every iteration or only when capacity runs out."}
		case strings.HasPrefix(ix.Call, "runtime.morestack"):
			return Idiom{Title: "Stack growth", Statement: ix.Call + "()", Explanation: "Go can grow a goroutine's stack. Look for the stack guard near the entry and the jump back after this helper."}
		}
	}
	return Idiom{}
}

type comparison struct {
	op    string
	order string
}

var comparisons = map[string]comparison{
	"JE": {"==", ""}, "EQ": {"==", ""}, "JNE": {"!=", ""}, "NE": {"!=", ""},
	"JL": {"<", "signed"}, "LT": {"<", "signed"}, "JLE": {"<=", "signed"}, "LE": {"<=", "signed"},
	"JG": {">", "signed"}, "GT": {">", "signed"}, "JGE": {">=", "signed"}, "GE": {">=", "signed"},
	"JB": {"<", "unsigned"}, "CC": {"<", "unsigned"}, "JBE": {"<=", "unsigned"}, "LS": {"<=", "unsigned"},
	"JA": {">", "unsigned"}, "HI": {">", "unsigned"}, "JAE": {">=", "unsigned"}, "CS": {">=", "unsigned"},
}

func (c comparison) operand(a disasm.Operand, bits int) string {
	if a.Kind == disasm.OperandMemory && a.Bits > 0 {
		typ := "uint"
		if c.order == "signed" {
			typ = "int"
		}
		return fmt.Sprintf("%s%d(%s)", typ, a.Bits, a.Text)
	}
	if a.Kind != disasm.OperandImmediate || bits <= 0 || bits > 64 {
		return a.Text
	}
	// Interpret the same bit pattern in the width of the comparison.
	shift := 64 - bits
	if c.order == "signed" {
		return strconv.FormatInt(a.Immediate<<shift>>shift, 10)
	}
	return strconv.FormatUint(uint64(a.Immediate)<<shift>>shift, 10)
}

// The first operand of a decoded CMP is the left side on both x86
// and arm64. The displayed Go and GNU instructions may reverse them.
func compareBranch(test, branch disasm.Inst) (Idiom, bool) {
	a := test.Effects.Operands
	if len(a) != 2 || strings.Contains(a[1].Text, ",") {
		return Idiom{}, false
	}
	cond := branch.Mnemonic
	if cond == "B" && len(branch.Effects.Operands) > 0 {
		cond = branch.Effects.Operands[0].Text
	}
	cmp := comparisons[cond]
	op := cmp.op
	if op == "" {
		return Idiom{}, false
	}
	title := "Compare and branch"
	why := "The comparison sets flags. The following branch reads them to decide whether to jump."
	left, right := a[0].Text, a[1].Text
	switch test.Mnemonic {
	case "CMP":
		if test.Effects.X86.Opcode != 0 {
			left, right = cmp.operand(a[0], a[0].Bits), cmp.operand(a[1], a[0].Bits)
		}
		switch cmp.order {
		case "unsigned":
			title = "Unsigned comparison"
			why = "The branch interprets the operands as unsigned. A negative signed index looks large in this comparison."
		case "signed":
			title = "Signed comparison"
			why = "The branch interprets the operands as signed. Its condition accounts for overflow in the comparison."
		}
	case "TEST", "TST":
		if op != "==" && op != "!=" {
			return Idiom{}, false
		}
		title = "Bit test"
		why = "The test sets flags from a bitwise AND and discards the result. The branch checks whether any masked bits were set."
		if left == right {
			title = "Zero test"
			why = "AND of a register with itself preserves every bit. The branch reads the zero flag without changing the register."
		} else {
			left = "(" + left + " & " + right + ")"
		}
		right = "0"
	default:
		return Idiom{}, false
	}
	action := fmt.Sprintf("goto %#x", branch.TargetPC)
	if branch.Marks&disasm.MarkBoundsCheck != 0 {
		why = "The taken branch leads to a Go bounds panic. " + why
		title = "Bounds check"
		action = "panic(bounds)"
	} else if branch.TargetPC == 0 {
		return Idiom{}, false
	}
	return Idiom{Title: title, Statement: "if " + left + " " + op + " " + right + " " + action, Explanation: why}, true
}

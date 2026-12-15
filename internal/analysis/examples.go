package analysis

import (
	"fmt"
	"strconv"
	"strings"

	"loov.dev/lensm/internal/disasm"
)

// WorkedExample uses illustrative inputs and the decoded operand width.
func (i Instruction) WorkedExample() string {
	e := i.Inst.Effects
	if e == nil || e.Partial != "" || len(e.Operands) < 2 || len(e.Operands) > 3 {
		return ""
	}
	a := e.Operands
	dst, src := a[0], a[len(a)-1]
	if !dst.Write || !dst.IsScalarRegister() || dst.Bits == 0 || dst.Register == disasm.NoRegister || dst.Register >= disasm.V0 {
		return ""
	}
	mask := uint64(1)<<dst.Bits - 1
	if e.Zero {
		return fmt.Sprintf("%s = 0x%0*x", dst.Text, dst.Bits/4, 0)
	}
	if i.Inst.Mnemonic == "MOV" && src.Kind == disasm.OperandImmediate && dst.Bits == 8 && i.Arch != "arm64" {
		shift := 0
		if e.WriteMask(dst.Register) == 2 {
			shift = 8
		}
		value := uint64(src.Immediate) & mask
		result := uint64(0x1234)&^(mask<<shift) | value<<shift
		return fmt.Sprintf("%s = 0x1234\n%s ← %#x\n%s = %#x", dst.Register, dst.Text, value, dst.Register, result)
	}
	if i.Inst.Mnemonic == "MOV" && len(a) == 2 && src.IsScalarRegister() && src.Register != disasm.NoRegister && src.Bits == dst.Bits {
		if dst.Bits == 32 && (i.Arch == "amd64" || i.Arch == "arm64") {
			return fmt.Sprintf("%s = 0x1234\n%s ← 0x1234\n%s = 0x0000000000001234", src.Text, dst.Text, dst.Register)
		}
		return fmt.Sprintf("%s = 42\n%s ← 42", src.Text, dst.Text)
	}
	if i.Inst.Operation() == disasm.OpAddress {
		addr := e.Address
		if addr != nil && addr.Base != disasm.NoRegister && addr.Index != disasm.NoRegister && addr.Base != addr.Index {
			result := uint64(1000+3*int64(addr.Scale)+addr.Disp) & mask
			return fmt.Sprintf("%s = 1000, %s = 3\n%s = %d", addr.Base, addr.Index, dst.Text, result)
		}
		return ""
	}
	x := a[len(a)-2]
	if x.Register == disasm.NoRegister || x.Bits != dst.Bits || strings.Contains(src.Text, ",") {
		return ""
	}
	lhs, rhs := uint64(7), uint64(3)
	inputs := x.Text + " = 7"
	switch src.Kind {
	case disasm.OperandImmediate:
		rhs = uint64(src.Immediate) & mask
		if i.Arch == "arm64" {
			n, err := strconv.ParseUint(strings.TrimPrefix(src.Text, "#"), 0, 64)
			if err != nil {
				return ""
			}
			rhs = n & mask
		}
	case disasm.OperandRegister:
		if src.Register == disasm.NoRegister || src.Bits != dst.Bits {
			return ""
		}
		if x.Text == src.Text {
			rhs = lhs
		} else {
			inputs += ", " + src.Text + " = 3"
		}
	default:
		return ""
	}
	var op string
	var value uint64
	switch i.Inst.Operation() {
	case disasm.OpAdd:
		op, value = "+", lhs+rhs
	case disasm.OpSubtract:
		op, value = "-", lhs-rhs
	case disasm.OpXor:
		op, value = "^", lhs^rhs
	case disasm.OpAnd:
		op, value = "&", lhs&rhs
	case disasm.OpOr:
		op, value = "|", lhs|rhs
	default:
		return ""
	}
	if value > mask || op == "-" && lhs < rhs || op == "+" && value < lhs {
		return fmt.Sprintf("%s\n%d %s %d wraps to %d in %s", inputs, lhs, op, rhs, value&mask, dst.Text)
	}
	return fmt.Sprintf("%s\n%s = %d %s %d = %d", inputs, dst.Text, lhs, op, rhs, value)
}

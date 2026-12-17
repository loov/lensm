package analysis

import (
	"fmt"
	"strings"

	"loov.dev/lensm/internal/disasm"
)

type Hint struct {
	Title string
	Check string
}

// OptimizationHint returns a question to investigate, never a rewrite.
func (f *Function) OptimizationHint(cpu string, row int) Hint {
	if !disasm.SupportsEffects(f.code.Arch) {
		return Hint{}
	}
	if f.hints != nil && f.cpu == cpu {
		return f.hints[row]
	}
	f.Costs(cpu)
	f.hints = make(map[int]Hint)
	inputs := f.Dependencies()
	for i, ix := range f.code.Insts {
		e := ix.Effects
		if e == nil || e.Partial != "" || ix.Text == "" {
			continue
		}
		if ix.Mnemonic == "MOV" && len(e.Operands) == 2 {
			dst, src := e.Operands[0], e.Operands[1]
			// A 32-bit copy may clear the upper half. AH and AL share RAX.
			if dst.IsScalarRegister() && dst.Register != disasm.NoRegister && dst.Text == src.Text && dst.Register == src.Register && (dst.Bits == 64 || e.ReadMask(src.Register) == e.WriteMask(dst.Register)) {
				f.hints[i] = Hint{"Self-copy", "The source and destination cover the same bytes. Check whether this move only serves as padding."}
			}
		}
		for _, in := range inputs[i] {
			prev := f.code.Insts[in.From]
			if prev.Effects == nil || prev.Effects.Partial != "" {
				continue
			}
			if in.Register == disasm.NoRegister && ix.Operation() == disasm.OpMove && prev.Operation() == disasm.OpMove {
				f.hints[i] = Hint{"Stack round trip", fmt.Sprintf("This load reads the bytes stored at %#x. Check whether the value could stay in a register.", prev.PC)}
			}
			if in.Register != disasm.NoRegister && multiplyAddPair(prev, ix, in) {
				f.hints[i] = Hint{"Multiply then add", fmt.Sprintf("Product from %#x. Consider a fused multiply-add if one rounding is acceptable.", prev.PC)}
			}
		}
	}
	for _, span := range f.Loops() {
		stats := f.LoopStats(cpu, span)
		t := stats.Throughput
		if t.Recurrence <= 1 || t.Recurrence < t.Cycles() {
			continue
		}
		for _, v := range stats.Carried {
			// Multi-pass cycles have a representative writer but no one-pass path.
			if v.Register.IsFlag() || !(v.Limiting(t) || v.Writer == t.Writer && v.Register == t.Register) {
				continue
			}
			i := span.From + v.Writer
			h := f.hints[i]
			name := v.Register.NameForBytes(v.Dependency(span.From).Mask)
			if v.Register == disasm.NoRegister {
				name = "The stack slot"
			}
			check := fmt.Sprintf("%s carries a chain estimated at %.3g cycles per iteration on %s.", name, t.Recurrence, t.CPU)
			if v.Role == LoopAccumulator {
				check += " Try independent accumulators where reordering is valid."
			}
			if h.Title == "" {
				h = Hint{"Loop dependency", check}
			} else {
				h.Check += "\n\n" + check
			}
			f.hints[i] = h
		}
	}
	return f.hints[row]
}

// A product added to itself still needs the original multiplication.
// The same restriction applies when splitting a sum into accumulators.
func singleInput(ops []disasm.Operand, reg disasm.Register, mask disasm.ByteMask) bool {
	count := 0
	for _, op := range ops {
		if op.Register == reg && op.Read && (op.ReadMask == 0 || op.ReadMask&mask != 0) {
			count++
		}
	}
	return count == 1
}

func multiplyAddPair(mul, add disasm.Inst, in Dependency) bool {
	a, b := mul.Effects.Operands, add.Effects.Operands
	if len(a) == 0 || len(b) == 0 || a[0].Register != in.Register || a[0].Bits != b[0].Bits || a[0].LaneBits != b[0].LaneBits {
		return false
	}
	// A surviving fragment of the product is not a multiply-add. Scalar
	// SSE and AVX arithmetic only consumes the low element.
	width := a[0].Bits
	switch mul.Mnemonic {
	case "MULSD", "VMULSD":
		width = 64
	case "MULSS", "VMULSS":
		width = 32
	}
	product := disasm.ByteMask(1)<<(width/8) - 1
	if product == 0 || in.Mask&product != product || !singleInput(b, in.Register, product) {
		return false
	}
	switch mul.Mnemonic {
	case "MULSD", "MULSS", "MULPS", "MULPD", "VMULSD", "VMULSS", "VMULPS", "VMULPD":
		return add.Mnemonic == strings.Replace(mul.Mnemonic, "MUL", "ADD", 1)
	case "FMUL":
		return add.Mnemonic == "FADD"
	}
	return false
}

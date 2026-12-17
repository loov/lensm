// Package cpucost matches decoded instructions to measured CPU costs.
package cpucost

import (
	"fmt"
	"slices"
	"strings"

	"loov.dev/lensm/internal/asmref"
	"loov.dev/lensm/internal/disasm"
)

// Perf is the measurement for one instruction on the reference
// microarchitecture, matched to the instruction's actual operand form
// (register vs memory forms of the same mnemonic differ several-fold).
type Perf struct {
	inputs     *asmref.ArchPerf
	Arch       string // microarchitecture the numbers were measured on
	Form       string // matched operand form, e.g. "ADD (R64, I8)"
	Uops       int    // fused-domain micro-ops
	Latency    int    // worst applicable dependency-chain cycles
	HasLatency bool
	Upper      bool
	NoTP       bool
	NoUops     bool
	TP         float64 // reciprocal throughput, cycles per instruction
	Ports      string  // execution-port usage in uops.info notation
}

// SerialCycles is the instruction's contribution to a serial dependency
// chain: the measured latency, or the reciprocal throughput as a floor when
// latency was not measured.
func (p Perf) SerialCycles() float64 {
	if p.HasLatency {
		return float64(p.Latency)
	}
	return p.TP
}

// PerfForNative returns the measurement for an x86 instruction in native
// (GNU/AT&T) syntax, picking the operand form that best matches the actual
// operands. ok is false when there is no data or no form fits.
func PerfForNative(arch, canonical, nativeText string) (Perf, bool) {
	return PerfForCPU(asmref.DefaultCPU, arch, canonical, nativeText)
}

// PerfForCPU matches the instruction to a measurement on cpu. An empty
// CPU selects asmref.DefaultCPU. Missing measurements stay missing.
func PerfForCPU(cpu, arch, canonical, nativeText string) (Perf, bool) {
	if !asmref.IsX86(arch) {
		return Perf{}, false
	}
	mnemonic, rawOperands := asmref.SplitInstruction(nativeText)
	if mnemonic == "LOCK" {
		_, rest, _ := strings.Cut(strings.TrimSpace(nativeText), " ")
		mnemonic, rawOperands = asmref.SplitInstruction(rest)
		canonical, mnemonic = "LOCK "+canonical, "LOCK "+mnemonic
	}
	// AT&T orders operands source-first; the forms are Intel-ordered
	// (destination-first), so match positionally against the reversal.
	operands := make([]operandClass, 0, len(rawOperands))
	var addr addressing
	for _, rawOperand := range slices.Backward(rawOperands) {
		if inside, ok := strings.CutPrefix(rawOperand, "%"); ok {
			addr.register(inside)
		}
		if _, mem, ok := strings.Cut(rawOperand, "("); ok {
			addr.base = strings.HasPrefix(mem, "%") && !strings.HasPrefix(mem, "%rip") && !strings.HasPrefix(mem, "%eip")
			addr.index = strings.Contains(mem, ",")
		}
		operands = append(operands, classifyNativeOperand(rawOperand))
	}
	return matchPerf(cpu, arch, canonical, mnemonic, operands, gnuSuffixWidth(mnemonic), "", addr)
}

// Measure uses the same decoded operands as the inspector. Fall back to
// GNU syntax for instructions whose effects we don't model yet.
func Measure(cpu, arch string, ix disasm.Inst) (Perf, bool) {
	if arch == "arm64" {
		return measureARM(cpu, ix)
	}
	if !asmref.IsX86(arch) || ix.Effects == nil {
		return PerfForCPU(cpu, arch, ix.Mnemonic, ix.NativeText)
	}
	// A repeated string operation has no fixed cost per instruction.
	if e := ix.Effects; e.Store && len(e.Operands) == 0 && e.Partial != "" {
		return Perf{}, false
	}
	var operands []operandClass
	var addr addressing
	width := 0
	for _, a := range ix.Effects.Operands {
		op := operandClass{width: a.Bits}
		switch a.Kind {
		case disasm.OperandRegister:
			op.kind, op.name = 'R', strings.ToLower(a.Text)
			if strings.HasPrefix(a.Text, "K") {
				op.kind = 'K'
			} else if a.Bits >= 128 {
				op.kind = 'V'
				op.name = map[int]string{128: "xmm", 256: "ymm", 512: "zmm"}[a.Bits]
			}
		case disasm.OperandMemory, disasm.OperandOffset:
			op.kind, op.name, width = 'M', string(a.Kind), a.Bits
		case disasm.OperandRelative:
			op.kind = 'L'
		case disasm.OperandImmediate:
			op.kind = 'I'
			op.value = a.Immediate
		}
		operands = append(operands, op)
	}
	mnemonic, _, _ := strings.Cut(ix.NativeText, " ")
	canonical := ix.Mnemonic
	enc := ix.Effects.X86
	addr.same = enc.SameRegister
	addr.zeroing = enc.Zeroing
	// The group opcodes use ModR/M even when the operand is AL or RAX.
	switch enc.Opcode >> 24 {
	case 0x80, 0x81, 0x82, 0x83, 0xf6, 0xf7:
		if len(operands) == 2 && operands[1].kind == 'I' {
			operands[0].generic = true
		}
	}
	if a := ix.Effects.Address; a != nil {
		addr.base, addr.index = a.Base != disasm.NoRegister, a.Index != disasm.NoRegister
	}
	if enc.Locked {
		canonical, mnemonic = "LOCK "+canonical, ""
	}
	form := ""
	if canonical == "LEA" && len(operands) == 2 && enc.Opcode != 0 {
		form = leaForm(enc, ix.Effects.Address)
		operands = operands[:1]
	} else if len(operands) == 2 && operands[0].kind == 'R' && operands[1].kind == 'R' {
		form = fmt.Sprintf("%s_%02X", canonical, enc.Opcode>>24)
	} else if canonical == "MOVSD_XMM" || canonical == "MOVSS" {
		form = fmt.Sprintf("%s_%04X", canonical, enc.Opcode>>16)
	}
	return matchPerf(cpu, arch, canonical, strings.ToUpper(mnemonic), operands, width, form, addr)
}

var (
	gpr8  = map[string]bool{"al": true, "bl": true, "cl": true, "dl": true, "ah": true, "bh": true, "ch": true, "dh": true, "sil": true, "dil": true, "spl": true, "bpl": true}
	gpr16 = map[string]bool{"ax": true, "bx": true, "cx": true, "dx": true, "si": true, "di": true, "sp": true, "bp": true}
)

// InputLatency follows a particular data or address input. When the
// measurement combines inputs, keep the conservative instruction cost.
func (p Perf) InputLatency(e *disasm.Effects, reg disasm.Register, mask disasm.ByteMask) (int, bool, bool) {
	m := p.inputs
	if m == nil || e.X86.SameRegister && m.Same != nil {
		return p.Latency, p.Upper, false
	}
	if e.ReadsImplicitly(reg, mask) {
		// In MUL (BX), the aggregate register latency covers AX but
		// excludes the independent memory and address inputs.
		if a := e.Address; a != nil && a.Base != reg && a.Index != reg && len(e.Operands) == 1 && m.Latency != nil {
			return m.Latency.Cycles, m.Latency.Upper, false
		}
		return p.Latency, p.Upper, false
	}
	// A memory input has no register, just like an absent base or index.
	if reg == disasm.NoRegister {
		if e.Address == nil || m.Memory == nil {
			return p.Latency, p.Upper, false
		}
		return m.Memory.Cycles, m.Memory.Upper, true
	}
	var timing *asmref.Timing
	if a := e.Address; a != nil {
		if a.Base == reg {
			if m.Base == nil {
				return p.Latency, p.Upper, false
			}
			timing = asmref.Worst(timing, m.Base)
		}
		if a.Index == reg {
			if m.Index == nil {
				return p.Latency, p.Upper, false
			}
			timing = asmref.Worst(timing, m.Index)
		}
	}
	for i, op := range e.Operands {
		if op.Register == reg && op.ReadMask&mask != 0 {
			if len(m.Inputs) != len(e.Operands) || m.Inputs[i] == nil {
				return p.Latency, p.Upper, false
			}
			timing = asmref.Worst(timing, m.Inputs[i])
		}
	}
	if timing == nil {
		return p.Latency, p.Upper, false
	}
	return timing.Cycles, timing.Upper, true
}

package cpucost

import (
	"slices"
	"strconv"
	"strings"

	"loov.dev/lensm/internal/disasm"
)

// ARM64CPUs lists the processors with embedded benchmark results.
func ARM64CPUs() []string { return slices.Clone(armCPUs[:]) }

type armRate struct {
	latency  int // -1 when only throughput was measured
	perCycle float64
}

func measureARM(cpu string, ix disasm.Inst) (Perf, bool) {
	if cpu == "" {
		cpu = Firestorm
	}
	i := slices.Index(armCPUs[:], cpu)
	if i < 0 || ix.Effects == nil || ix.Effects.Partial != "" {
		return Perf{}, false
	}
	if cpu == Firestorm {
		// Firestorm has more specific forms, upper bounds and micro-op counts.
		if p, ok := firestorm(ix); ok {
			// Some load forms only have a latency in the second M1 dataset.
			if !p.HasLatency && ix.Effects.Load {
				rate := armRates[armForm(ix.Mnemonic, ix.Effects)][i]
				if rate.latency > 0 {
					p.HasLatency, p.Latency = true, rate.latency
				}
			}
			return p, true
		}
	}
	form := armForm(ix.Mnemonic, ix.Effects)
	sample := armRates[form][i]
	if sample == (armRate{}) {
		return Perf{}, false
	}
	if ix.Mnemonic == "CMP" || ix.Mnemonic == "CMN" {
		_, kind, _ := strings.Cut(form, " ")
		form = ix.Mnemonic + " " + kind
	}
	p := Perf{
		Arch: cpu, Form: form, NoUops: true,
		HasLatency: sample.latency >= 0, Latency: max(sample.latency, 0),
		NoTP: sample.perCycle == 0,
	}
	if !p.NoTP {
		p.TP = 1 / sample.perCycle
	}
	return p, true
}

func armForm(op string, e *disasm.Effects) string {
	a := e.Operands
	if len(a) == 0 {
		return op
	}
	dst, last := a[0], a[len(a)-1]
	if e.Load || e.Store {
		return armMemoryForm(op, dst, e.Address)
	}
	if dst.Register >= disasm.V0 {
		if strings.HasPrefix(op, "AES") {
			return op
		}
		if dst.LaneBits != 0 {
			if dst.Bits != 128 || last.Kind != disasm.OperandRegister || last.LaneBits == 0 {
				return ""
			}
			if op == "MOV" {
				return "MOV vector"
			}
			name := op + armSuffix(int(dst.LaneBits))
			switch op {
			case "CMEQ", "CMGE", "CMGT", "CMHI", "CMHS", "CMTST", "SSHL", "USHL":
				return name + " register"
			case "MUL", "MLA", "MLS":
				return name + " vector"
			}
			if strings.HasPrefix(op, "F") {
				return name + " vector"
			}
			return name
		}
		if op == "ADDV" && last.Bits == 128 {
			return op + armSuffix(int(last.LaneBits))
		}
		if !strings.HasPrefix(op, "F") || last.Kind != disasm.OperandRegister {
			return ""
		}
		name := op + armSuffix(dst.Bits)
		switch op {
		case "FCMP":
			return name + " register"
		case "FMADD", "FMSUB":
			return name
		}
		return name + " scalar"
	}
	switch op {
	case "CMP":
		op = "SUBS"
	case "CMN":
		op = "ADDS"
	case "MOV":
		if dst.Bits == 64 && last.Kind == disasm.OperandRegister && dst.Register != disasm.SP && last.Register != disasm.SP {
			return "MOV register"
		}
		return ""
	case "REV", "UDIV", "SDIV", "MUL", "MADD", "MSUB":
		if dst.Bits != 64 {
			return ""
		}
	}
	switch op {
	case "ADD", "ADDS", "SUB", "SUBS", "NEG", "NEGS", "MVN", "AND", "ANDS", "TST",
		"BIC", "ORR", "ORN", "EOR", "EON", "LSL", "LSR", "ASR", "ROR":
		if last.Kind == disasm.OperandImmediate {
			return op + " immediate"
		}
		if _, shift, ok := strings.Cut(last.Text, ", "); ok {
			return op + " " + shift
		}
		return op + " register"
	}
	return op
}

func armMemoryForm(op string, reg disasm.Operand, addr *disasm.Address) string {
	if addr == nil {
		return ""
	}
	if reg.RegisterCount > 0 {
		if reg.LaneBits == 0 || reg.Bits != 128 || addr.Writeback {
			return ""
		}
		name := op + armSuffix(int(reg.LaneBits))
		if op == "LD1" {
			if reg.RegisterCount == 1 {
				return name + " 1 register"
			}
			return name + " " + strconv.Itoa(int(reg.RegisterCount)) + " registers"
		}
		if op == "ST1" && reg.RegisterCount != 1 {
			return ""
		}
		return name + " multiple"
	}
	if reg.Register >= disasm.V0 {
		if reg.Bits != 128 {
			return ""
		}
		op += ".Q"
	} else if reg.Bits != 64 && (op == "LDR" || op == "STR" || op == "LDUR" || op == "STUR" || op == "STP") {
		return ""
	}
	switch {
	case addr.PostIndex:
		return op + " post-index"
	case addr.Writeback:
		return op + " pre-index"
	case addr.Index == disasm.NoRegister:
		return op + " offset"
	case addr.Scale == 8:
		return op + " scaled index"
	case addr.Scale <= 1:
		return op + " register"
	}
	return ""
}

func armSuffix(bits int) string {
	switch bits {
	case 8:
		return ".B"
	case 16:
		return ".H"
	case 32:
		return ".S"
	case 64:
		return ".D"
	}
	return ""
}

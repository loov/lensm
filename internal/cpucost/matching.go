package cpucost

import (
	"cmp"
	"slices"
	"strconv"
	"strings"

	"loov.dev/lensm/internal/asmref"
	"loov.dev/lensm/internal/disasm"
)

func leaForm(enc disasm.X86Encoding, addr *disasm.Address) string {
	name := "LEA"
	if enc.PCRelative {
		name += "_R"
	} else if addr != nil && addr.Base != disasm.NoRegister {
		name += "_B"
	}
	if addr != nil && addr.Index != disasm.NoRegister {
		name += "_I"
		if addr.Scale > 1 {
			name += "S"
		}
	}
	if enc.DispBits != 0 {
		name += "_D" + strconv.Itoa(enc.DispBits)
	}
	return name
}

type addressing struct {
	base, index, same bool
	zeroing           bool
	reg               string
}

// AT&T lists the sources first. The decoder lists the destination first.
func (a *addressing) register(name string) {
	a.same = a.reg == name
	a.reg = name
}

func (a addressing) selectMetrics(p asmref.ArchPerf) asmref.Metrics {
	m := p.Metrics
	if a.index && p.Indexed != nil {
		m = *p.Indexed
		m.Latency = p.Latency
	}
	if a.same && p.Same != nil {
		m = *p.Same
	}
	m.Latency = asmref.Worst(m.Latency, p.Memory)
	if a.base {
		m.Latency = asmref.Worst(m.Latency, p.Base)
	}
	if a.index {
		m.Latency = asmref.Worst(m.Latency, p.Index)
	}
	return m
}

func matchPerf(cpu, arch, canonical, mnemonic string, operands []operandClass, widthHint int, form string, addr addressing) (Perf, bool) {
	cpu = cmp.Or(cpu, asmref.DefaultCPU)
	best := Perf{}
	bestScore := 0
	// The table merges ARM and x86 under one key, and an ARM entry without
	// x86 variants can shadow the spelling we need (SETE), so every
	// candidate mnemonic is scanned rather than the first table hit.
	for _, candidate := range asmref.Candidates(arch, canonical, mnemonic) {
		ref, ok := asmref.Lookup(arch, candidate)
		if !ok {
			continue
		}
		for _, v := range ref.Variants {
			// A CPU missing the best form must not borrow a weaker match.
			name, _, _ := strings.Cut(v.Form, " ")
			if strings.HasSuffix(name, "_Z") != addr.zeroing {
				continue
			}
			if form != "" && strings.HasPrefix(name, canonical+"_") && name != form {
				continue
			}
			score := scoreForm(v.Form, operands, widthHint)
			if score <= 0 || score < bestScore {
				continue
			}
			if score > bestScore {
				bestScore, best = score, Perf{}
			}
			i := slices.IndexFunc(v.Perf, func(p asmref.ArchPerf) bool { return p.Arch == cpu })
			if i < 0 {
				continue
			}
			perf := addr.selectMetrics(v.Perf[i])
			// Ties go to the slower variant, so ambiguity reads conservative.
			if best.Arch == "" || perf.TP > best.TP {
				best = Perf{
					inputs: &v.Perf[i],
					Arch:   cpu,
					Form:   v.Form,
					Uops:   perf.Uops,
					NoTP:   perf.NoTP, NoUops: perf.NoUops,
					TP:    perf.TP,
					Ports: perf.Ports,
				}
				if l := perf.Latency; l != nil {
					best.Latency, best.Upper, best.HasLatency = l.Cycles, l.Upper, true
				}
			}
		}
	}
	return best, best.Arch != ""
}

// operandClass is a coarse classification of one operand for form matching.
type operandClass struct {
	kind    byte   // 'I' imm, 'R' gp reg, 'V' vector reg, 'M' memory, 'K' mask, 'S' segment, 'L' label, 'O' other
	width   int    // register width in bits; 0 = unknown/any
	name    string // canonical register name (lowercase), for AL/CL/RAX-style tokens
	value   int64  // immediate value; -1 = unknown
	generic bool   // register encoded by ModR/M, not the opcode
}

// scoreForm scores how well a form like "ADD (M64, R32)" fits the classified
// operands. Positive means plausible; higher is a better fit. A count
// mismatch is a penalty rather than a rejection because some forms encode an
// operand in the name instead of the list (LEA_B (R64)).
func scoreForm(form string, operands []operandClass, widthHint int) int {
	var tokens []string
	if _, args, ok := strings.Cut(form, "("); ok {
		for t := range strings.SplitSeq(strings.TrimSuffix(strings.TrimSpace(args), ")"), ",") {
			tokens = append(tokens, strings.TrimSpace(t))
		}
	}
	score := 1 // base, so zero-operand forms can match
	for i := 0; i < max(len(operands), len(tokens)); i++ {
		if i >= len(operands) || i >= len(tokens) {
			score -= 2
			continue
		}
		points := scoreOperand(operands[i], tokens[i], widthHint)
		if points < 0 {
			return 0
		}
		score += points
	}
	return score
}

func scoreOperand(op operandClass, token string, widthHint int) int {
	const mismatch = -4
	switch {
	case token == "0", token == "1":
		// The table uses 1 for implicit shifts and 0 for byte immediates.
		if op.kind == 'I' && (op.width == 0 || token == "0" && op.width == 8) && op.value == int64(token[0]-'0') {
			return 3
		}
		return mismatch
	case token == "I8", token == "I16", token == "I32", token == "I64":
		if op.kind == 'I' && (op.width == 0 || token == "I"+strconv.Itoa(op.width)) {
			return 2
		}
		return mismatch
	case token == "AL", token == "AX", token == "EAX", token == "RAX", token == "CL", token == "DX":
		if op.kind == 'R' && !op.generic && op.name == strings.ToLower(token) {
			return 4
		}
		return mismatch
	case token == "R", token == "R8h", token == "R8l", token == "R8",
		token == "R16", token == "R32", token == "R64":
		if op.kind != 'R' {
			return mismatch
		}
		width := 0
		switch token {
		case "R8h", "R8l", "R8":
			high := op.name == "ah" || op.name == "bh" || op.name == "ch" || op.name == "dh"
			if token != "R8" && (token == "R8h") != high {
				return mismatch
			}
			width = 8
		case "R16":
			width = 16
		case "R32":
			width = 32
		case "R64":
			width = 64
		}
		if width == 0 || width == op.width {
			return 3
		}
		return mismatch
	case token == "XMM", token == "YMM", token == "ZMM":
		if op.kind == 'V' && op.name == strings.ToLower(token) {
			return 3
		}
		return mismatch
	case token == "K":
		if op.kind == 'K' {
			return 3
		}
		return mismatch
	case token == "SEG", token == "FS", token == "GS":
		if op.kind == 'S' {
			return 2
		}
		return mismatch
	case token == "Rel8", token == "Rel32":
		if op.kind == 'L' {
			if op.width != 0 && token != "Rel"+strconv.Itoa(op.width) {
				return mismatch
			}
			return 2
		}
		return mismatch
	case strings.HasPrefix(token, "M"), strings.HasPrefix(token, "VSIB"):
		if token == "MM" {
			if op.kind == 'O' && op.name == "mm" {
				return 3
			}
			return mismatch
		}
		// A bare absolute displacement (vmovdqu64 0xc2d38,%zmm1) has no
		// parens and classifies as a label; accept it weakly as memory so
		// branch targets still prefer their Rel forms.
		if op.kind == 'L' {
			return 1
		}
		if op.kind != 'M' {
			return mismatch
		}
		// The accumulator also has an absolute-address encoding. A
		// regular store of RAX through a base register cannot use it.
		if strings.HasPrefix(token, "Moffs") {
			if op.name != "moffs" {
				return mismatch
			}
			return 4
		}
		if op.name == "moffs" {
			return mismatch
		}
		// The GNU mnemonic suffix (addq -> 64) disambiguates M8..M64 forms.
		if w, err := strconv.Atoi(strings.TrimPrefix(token, "M")); err == nil && widthHint != 0 {
			if w != widthHint {
				return mismatch
			}
			return 4
		}
		return 3
	default:
		// ST, BND, TMM, CR, DR, ...: match loosely by name.
		if op.kind == 'O' && strings.HasPrefix(op.name, strings.ToLower(token)) {
			return 2
		}
		return mismatch
	}
}

func classifyNativeOperand(op string) operandClass {
	op = strings.TrimSpace(op)
	op = strings.TrimPrefix(op, "*") // AT&T indirect call/jump marker
	switch {
	case strings.HasPrefix(op, "$"):
		value, err := strconv.ParseInt(strings.TrimPrefix(op, "$"), 0, 64)
		if err != nil {
			value = -1
		}
		return operandClass{kind: 'I', value: value}
	case strings.ContainsAny(op, "(:"):
		return operandClass{kind: 'M'}
	case strings.HasPrefix(op, "%"):
		return classifyRegister(strings.ToLower(strings.TrimPrefix(op, "%")))
	default:
		// Bare address or symbol: a jump/call target.
		return operandClass{kind: 'L'}
	}
}

func classifyRegister(name string) operandClass {
	switch {
	case strings.HasPrefix(name, "xmm"):
		return operandClass{kind: 'V', name: "xmm", width: 128}
	case strings.HasPrefix(name, "ymm"):
		return operandClass{kind: 'V', name: "ymm", width: 256}
	case strings.HasPrefix(name, "zmm"):
		return operandClass{kind: 'V', name: "zmm", width: 512}
	case len(name) == 2 && name[0] == 'k' && '0' <= name[1] && name[1] <= '7':
		return operandClass{kind: 'K', name: name}
	case name == "cs" || name == "ds" || name == "es" || name == "fs" || name == "gs" || name == "ss":
		return operandClass{kind: 'S', name: name}
	case gpr8[name]:
		return operandClass{kind: 'R', name: name, width: 8}
	case gpr16[name]:
		return operandClass{kind: 'R', name: name, width: 16}
	case len(name) == 3 && name[0] == 'e' && gpr16[name[1:]]:
		return operandClass{kind: 'R', name: name, width: 32}
	case len(name) == 3 && name[0] == 'r' && gpr16[name[1:]], name == "rip":
		return operandClass{kind: 'R', name: name, width: 64}
	case len(name) >= 2 && name[0] == 'r' && '0' <= name[1] && name[1] <= '9':
		width := 64
		switch name[len(name)-1] {
		case 'd':
			width = 32
		case 'w':
			width = 16
		case 'b':
			width = 8
		}
		return operandClass{kind: 'R', name: name, width: width}
	case strings.HasPrefix(name, "st"):
		return operandClass{kind: 'O', name: "st"}
	case strings.HasPrefix(name, "mm"):
		return operandClass{kind: 'O', name: "mm"}
	default:
		return operandClass{kind: 'O', name: name}
	}
}

// gnuSuffixWidth maps a GNU integer-op size suffix (addq, movl, incw) to its
// operand width in bits; 0 when the mnemonic has no recognizable suffix.
func gnuSuffixWidth(mnemonic string) int {
	if len(mnemonic) < 3 {
		return 0
	}
	switch mnemonic[len(mnemonic)-1] {
	case 'B':
		return 8
	case 'W':
		return 16
	case 'L':
		return 32
	case 'Q':
		return 64
	}
	return 0
}

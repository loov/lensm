package asmhelp

import (
	"cmp"
	"regexp"
	"slices"
	"strings"

	"loov.dev/lensm/internal/asmref"
)

type Help struct {
	Mnemonic    string
	Description string
	Explanation string
	// Ports lists execution-port usage (uops.info notation) for x86 mnemonics,
	// sourced from the generated reference. Empty for other architectures.
	Ports []string
	// Note flags that the tooltip has no real reference data for this mnemonic;
	// the Description is a generic placeholder. Empty when reference data exists.
	Note string
}

type asmInstructionRule struct {
	Prefixes    []string
	Description string
	Explain     func([]string) string
	// ExplainArch is used instead of Explain when the operand meaning
	// depends on the architecture.
	ExplainArch func(arch string, operands []string) string
}

// asmInstructionRules is intentionally data-driven: add a prefix and, when
// useful, a small operand rewrite to extend the built-in reference.
var asmInstructionRules = []asmInstructionRule{
	{Prefixes: []string{"ADDSS", "ADDSD"}, Description: "Add scalar floating-point values in the low lane.", Explain: explainBinary("+")},
	{Prefixes: []string{"SUBSS", "SUBSD"}, Description: "Subtract scalar floating-point values in the low lane.", Explain: explainBinary("-")},
	{Prefixes: []string{"MULSS", "MULSD"}, Description: "Multiply scalar floating-point values in the low lane.", Explain: explainBinary("*")},
	{Prefixes: []string{"DIVSS", "DIVSD"}, Description: "Divide scalar floating-point values in the low lane.", Explain: explainBinary("/")},
	{Prefixes: []string{"MOVZX", "MOVSX", "MOVSXD"}, Description: "Move a value while extending it to a wider size.", Explain: explainMove},
	{Prefixes: []string{"MOV"}, Description: "Move or copy data between registers and memory.", Explain: explainMove},
	{Prefixes: []string{"LEA"}, Description: "Load an effective address without reading memory.", Explain: explainLEA},
	{Prefixes: []string{"ADD", "ADC"}, Description: "Add values; ADC also includes the carry flag.", Explain: explainBinary("+")},
	{Prefixes: []string{"SUB", "SBB"}, Description: "Subtract values; SBB also includes the borrow flag.", Explain: explainBinary("-")},
	{Prefixes: []string{"MUL", "IMUL"}, Description: "Multiply values (IMUL is signed multiplication).", Explain: explainBinary("*")},
	{Prefixes: []string{"MADD"}, Description: "Multiply two values and add a third.", Explain: explainMADD},
	{Prefixes: []string{"MSUB"}, Description: "Multiply two values and subtract the product from a third.", Explain: explainMSUB},
	{Prefixes: []string{"DIV", "IDIV", "SDIV", "UDIV"}, Description: "Divide values (signed or unsigned according to the mnemonic).", Explain: explainBinary("/")},
	{Prefixes: []string{"CQO", "CDQ", "CWD", "CBW"}, Description: "Sign-extend the accumulator for a wider signed operation."},
	{Prefixes: []string{"AND"}, Description: "Compute a bitwise AND.", Explain: explainBinary("&")},
	{Prefixes: []string{"OR", "ORR"}, Description: "Compute a bitwise OR.", Explain: explainBinary("|")},
	{Prefixes: []string{"BIC"}, Description: "Clear selected bits of a value.", Explain: explainBinary("&^")},
	{Prefixes: []string{"XOR", "EOR"}, Description: "Compute a bitwise exclusive OR.", Explain: explainBinary("^")},
	{Prefixes: []string{"SHL", "SAL", "LSL"}, Description: "Shift bits left.", Explain: explainBinary("<<")},
	{Prefixes: []string{"SHR", "LSR"}, Description: "Shift bits right, filling with zeroes.", Explain: explainBinary(">>")},
	{Prefixes: []string{"SAR", "ASR"}, Description: "Arithmetic right shift, preserving the sign.", Explain: explainBinary(">>")},
	{Prefixes: []string{"INC"}, Description: "Increment a value by one.", Explain: explainUnaryDelta("+", "1")},
	{Prefixes: []string{"DEC"}, Description: "Decrement a value by one.", Explain: explainUnaryDelta("-", "1")},
	{Prefixes: []string{"NEG"}, Description: "Negate a signed value.", Explain: explainUnaryPrefix("-")},
	{Prefixes: []string{"NOT", "MVN"}, Description: "Invert every bit in a value.", Explain: explainUnaryPrefix("^")},
	{Prefixes: []string{"CMP"}, Description: "Compare values and update condition flags.", ExplainArch: explainCompare},
	{Prefixes: []string{"CMOV"}, Description: "Conditionally move a value when the selected flags match.", Explain: explainMove},
	{Prefixes: []string{"SET"}, Description: "Set a byte to 0 or 1 according to condition flags."},
	{Prefixes: []string{"CSEL", "CSET"}, Description: "Select or set a value according to condition flags."},
	{Prefixes: []string{"TEST", "TST"}, Description: "Test bits and update condition flags without storing a result.", Explain: explainTest},
	{Prefixes: []string{"FMADD"}, Description: "Fused floating-point multiply-add with one rounding step.", Explain: explainFMADD},
	{Prefixes: []string{"FADD"}, Description: "Add floating-point values.", Explain: explainBinary("+")},
	{Prefixes: []string{"FSUB"}, Description: "Subtract floating-point values.", Explain: explainBinary("-")},
	{Prefixes: []string{"FMUL"}, Description: "Multiply floating-point values.", Explain: explainBinary("*")},
	{Prefixes: []string{"FMOV"}, Description: "Move a floating-point value.", Explain: explainMove},
	{Prefixes: []string{"LDR", "LDUR", "LOAD"}, Description: "Load a value from memory into a register.", Explain: explainLoad},
	{Prefixes: []string{"STR", "STUR", "STORE"}, Description: "Store a register value in memory.", Explain: explainStore},
	{Prefixes: []string{"ADR", "ADRP"}, Description: "Form a PC-relative address."},
	{Prefixes: []string{"LDP"}, Description: "Load a pair of registers from memory."},
	{Prefixes: []string{"STP"}, Description: "Store a pair of registers to memory."},
	{Prefixes: []string{"XCHG", "SWAP"}, Description: "Exchange two values."},
	{Prefixes: []string{"BSWAP", "REV"}, Description: "Reverse the byte order of a value."},
	{Prefixes: []string{"BSF", "BSR"}, Description: "Scan for the position of the first or last set bit."},
	{Prefixes: []string{"CLZ", "CTZ"}, Description: "Count leading or trailing zero bits."},
	{Prefixes: []string{"POPCNT"}, Description: "Count the one bits in a value."},
	{Prefixes: []string{"PUSH"}, Description: "Push a value onto the stack."},
	{Prefixes: []string{"POP"}, Description: "Pop the top stack value."},
	{Prefixes: []string{"CALL", "BL", "BLR", "JAL", "JALR"}, Description: "Call a function and save a return address."},
	{Prefixes: []string{"LOCK"}, Description: "Make the following read-modify-write instruction atomic."},
	{Prefixes: []string{"FS", "GS"}, Description: "Segment override prefix for the following memory access."},
	{Prefixes: []string{"SYSCALL", "SVC"}, Description: "Enter the operating system or supervisor."},
	{Prefixes: []string{"INT"}, Description: "Raise a software interrupt."},
	{Prefixes: []string{"ICEBP"}, Description: "Raise a debug exception (undocumented INT1)."},
	{Prefixes: []string{"RET", "LRET"}, Description: "Return to the caller."},
	{Prefixes: []string{"JMP", "B", "BR"}, Description: "Jump to another instruction."},
	{Prefixes: []string{"JE", "JZ", "BEQ"}, Description: "Jump when values are equal (zero flag set)."},
	{Prefixes: []string{"JNE", "JNZ", "BNE"}, Description: "Jump when values are not equal."},
	{Prefixes: []string{"JG", "JGE", "JL", "JLE", "BGT", "BGE", "BLT", "BLE"}, Description: "Conditional jump after a signed comparison."},
	{Prefixes: []string{"JA", "JAE", "JB", "JBE", "BHI", "BHS", "BLO", "BLS", "BCS", "BCC"}, Description: "Conditional jump after an unsigned comparison."},
	{Prefixes: []string{"BMI", "BPL", "BVS", "BVC"}, Description: "Conditional jump testing the sign or overflow flag."},
	{Prefixes: []string{"CBZ"}, Description: "Jump when a register is zero."},
	{Prefixes: []string{"CBNZ"}, Description: "Jump when a register is not zero."},
	{Prefixes: []string{"TBZ"}, Description: "Jump when a selected bit is zero."},
	{Prefixes: []string{"TBNZ"}, Description: "Jump when a selected bit is not zero."},
	{Prefixes: []string{"NOP", "NOOP"}, Description: "Do nothing for one instruction slot."},
	{Prefixes: []string{"HLT", "WFI"}, Description: "Stop or wait for an external event."},
	{Prefixes: []string{"PAUSE", "YIELD"}, Description: "Hint that the processor is in a spin-wait loop."},
	{Prefixes: []string{"MFENCE", "LFENCE", "SFENCE", "DMB", "DSB", "ISB"}, Description: "Order memory or instruction accesses across this barrier."},
}

// ForNative returns reference text and a syntax-correct
// effect for the native (GNU) spelling of an instruction. GNU x86/AT&T uses
// source-first operands while ARM-family GNU syntax uses destination-first.
func ForNative(arch, canonical, text string) (Help, bool) {
	return ForNativeCPU(asmref.DefaultCPU, arch, canonical, text)
}

// ForNativeCPU uses the selected CPU for x86 port usage.
func ForNativeCPU(cpu, arch, canonical, text string) (Help, bool) {
	mnemonic, operands := asmref.SplitInstruction(text)
	if arch == "riscv64" {
		if h, ok := riscvHelp(mnemonic, canonical, operands, true); ok {
			return h, true
		}
	}
	lookup := canonicalNativeMnemonic(mnemonic)
	// Arch is irrelevant here: only the description is kept, the
	// explanation is replaced with a native-syntax rewrite below.
	help, ok := knownAssemblyInstructionHelp("", lookup, nil)
	if !ok {
		return Help{}, false
	}
	help.Mnemonic = mnemonic
	help.Explanation = explainNativeInstruction(lookup, operands)
	if help.Explanation == "" {
		help.Explanation = explainNativeEffect(lookup, operands)
	}
	if ref, ok := referenceEntry(arch, canonical, mnemonic); ok && asmref.IsX86(arch) {
		help.Ports = referencePorts(cpu, ref)
	}
	return help, true
}

// ForInstruction returns help for a Go-assembly instruction. canonical is the
// decoder's mnemonic (e.g. "LD1" for the Go spelling "VLD1"); pass "" when it is
// unavailable and the mnemonic is recovered from text instead.
func ForInstruction(arch, canonical, text string) (Help, bool) {
	return ForInstructionCPU(asmref.DefaultCPU, arch, canonical, text)
}

// ForInstructionCPU uses the selected CPU for x86 port usage.
func ForInstructionCPU(cpu, arch, canonical, text string) (Help, bool) {
	display, operands := asmref.SplitInstruction(text)
	if arch == "riscv64" {
		if h, ok := riscvHelp(display, canonical, operands, false); ok {
			return h, true
		}
	}
	if display == "" {
		return Help{}, false
	}
	// Strip the Go assembler's .P/.W index marker before matching, so post- and
	// pre-index forms (MOVBU.P, FLDPQ.P) resolve like their base mnemonic.
	mnemonic := display
	if i := strings.IndexByte(mnemonic, '.'); i > 0 {
		mnemonic = mnemonic[:i]
	}
	ref, hasRef := referenceEntry(arch, canonical, mnemonic)

	help, ok := knownAssemblyInstructionHelp(arch, mnemonic, operands)
	switch {
	case ok:
		// Curated rules own the bespoke Explanation semantics; keep them.
	case hasRef:
		// For mnemonics the rules don't cover, fall back to the generated
		// reference so the tooltip shows real ARM/x86 text.
		help, ok = Help{Description: referenceBrief(ref)}, true
	case plausibleMnemonic(mnemonic):
		help = Help{
			Description: "Execute the " + mnemonic + " instruction.",
			Note:        noReferenceNote,
		}
	default:
		return Help{}, false
	}
	// Ports are x86-only in the reference; the table merges ARM and x86 under
	// one mnemonic key, so gate by arch to avoid showing x86 ports for arm64.
	if hasRef && asmref.IsX86(arch) {
		help.Ports = referencePorts(cpu, ref)
	}
	if arch == "arm64" && (strings.HasSuffix(display, ".P") || strings.HasSuffix(display, ".W")) {
		help.Explanation = writeback(operands, strings.HasSuffix(display, ".W"))
	}
	help.Mnemonic = display
	return help, true
}

// referencePorts returns the distinct port usages measured for the reference
// microarchitecture across the mnemonic's operand forms.
func referencePorts(cpu string, ref asmref.Entry) []string {
	var out []string
	for _, p := range ref.PerfFor(cmp.Or(cpu, asmref.DefaultCPU)) {
		if p.Ports != "" && !slices.Contains(out, p.Ports) {
			out = append(out, p.Ports)
		}
	}
	return out
}

// noReferenceNote is shown on tooltips that have no real reference data — the
// Description is only a generic placeholder.
const noReferenceNote = "No reference information available for this instruction."

// referenceEntry looks up the generated reference for an instruction. It tries
// the canonical decoder mnemonic first (authoritative), then falls back to
// spellings recovered from the displayed text: the table is keyed by base
// mnemonic (ADD, LD1, CRC32) while the disassembly shows ADDQ, CRC32Q (x86 size
// suffixes) or VLD1.P, VMOV (arm64 SIMD V-prefix and .P post-index marker).
func referenceEntry(arch, canonical, textMnemonic string) (asmref.Entry, bool) {
	for _, candidate := range asmref.Candidates(arch, canonical, textMnemonic) {
		if e, ok := asmref.Lookup(arch, candidate); ok {
			return e, true
		}
	}
	return asmref.Entry{}, false
}

// referenceBrief returns a short human description for an entry, preferring the
// brief title over the full first paragraph.
func referenceBrief(ref asmref.Entry) string {
	if ref.Brief != "" {
		return ref.Brief
	}
	return ref.Description
}

// plausibleMnemonic reports whether a token looks like an instruction
// mnemonic. Undecodable bytes render as "?", which must not get an
// authoritative-sounding "Execute the ? instruction." fallback.
func plausibleMnemonic(mnemonic string) bool {
	if r := mnemonic[0]; r < 'A' || r > 'Z' {
		return false
	}
	for _, r := range mnemonic {
		switch {
		case 'A' <= r && r <= 'Z', '0' <= r && r <= '9', r == '.', r == '_':
		default:
			return false
		}
	}
	return true
}

func knownAssemblyInstructionHelp(arch, mnemonic string, operands []string) (Help, bool) {
	// Resolve exact mnemonics first. Otherwise BLS can be mistaken for BL with
	// an S size suffix, and similar prefix collisions produce wrong semantics.
	for _, rule := range asmInstructionRules {
		if slices.Contains(rule.Prefixes, mnemonic) {
			return assemblyHelpFromRule(arch, mnemonic, operands, rule), true
		}
	}
	for _, rule := range asmInstructionRules {
		for _, prefix := range rule.Prefixes {
			if mnemonicMatches(mnemonic, prefix) {
				return assemblyHelpFromRule(arch, mnemonic, operands, rule), true
			}
		}
	}
	return Help{}, false
}

func assemblyHelpFromRule(arch, mnemonic string, operands []string, rule asmInstructionRule) Help {
	help := Help{Mnemonic: mnemonic, Description: rule.Description}
	switch {
	case rule.ExplainArch != nil:
		help.Explanation = rule.ExplainArch(arch, operands)
	case rule.Explain != nil:
		help.Explanation = rule.Explain(operands)
	}
	return help
}

func mnemonicMatches(mnemonic, prefix string) bool {
	if mnemonic == prefix {
		return true
	}
	if !strings.HasPrefix(mnemonic, prefix) {
		return false
	}
	suffix := strings.TrimPrefix(mnemonic, prefix)
	// CMOV/SET take an x86 condition-code suffix (CMOVNE, SETA) rather than a
	// size suffix.
	if conditionFamilies[prefix] {
		return x86ConditionCodes[suffix]
	}
	return nativeSizeSuffixes(prefix)[suffix]
}

// conditionFamilies are mnemonics whose suffix is a condition code, not a size.
var conditionFamilies = map[string]bool{"CMOV": true, "SET": true}

var x86ConditionCodes = map[string]bool{
	"E": true, "NE": true, "Z": true, "NZ": true, "A": true, "AE": true,
	"B": true, "BE": true, "G": true, "GE": true, "L": true, "LE": true,
	"O": true, "NO": true, "S": true, "NS": true, "P": true, "PE": true,
	"NP": true, "PO": true, "C": true, "NC": true,
}

// Suffix sets are package-level: nativeSizeSuffixes runs in the per-frame
// hover lookup and must not allocate.
var (
	x86IntegerSuffixes    = map[string]bool{"B": true, "W": true, "L": true, "Q": true}
	floatOrVectorSuffixes = map[string]bool{"S": true, "D": true}
	// arm64 Go assembly sizes moves with D/H/W/B plus zero-extending
	// BU/HU/WU: MOVD, MOVWU, ... The x86 sizes stay valid alongside.
	movSuffixes = map[string]bool{
		"B": true, "W": true, "L": true, "Q": true,
		"D": true, "H": true, "BU": true, "HU": true, "WU": true,
	}
	// arm64 32-bit register variants: SDIVW, MADDW, LSLW, ...
	arm64WordSuffixes = map[string]bool{"W": true}
)

func nativeSizeSuffixes(mnemonic string) map[string]bool {
	switch mnemonic {
	case "MOV":
		return movSuffixes
	case "FMOV":
		return floatOrVectorSuffixes
	case "LEA", "ADD", "ADC", "SUB", "SBB", "MUL", "IMUL", "DIV", "IDIV",
		"AND", "OR", "XOR", "SHL", "SAL", "SHR", "SAR", "INC", "DEC", "NEG", "NOT",
		"CMP", "TEST", "PUSH", "POP", "CALL", "RET", "XCHG", "BSWAP", "POPCNT":
		return x86IntegerSuffixes
	case "SDIV", "UDIV", "MADD", "MSUB", "ORR", "EOR", "LSL", "LSR", "ASR", "BIC", "MVN":
		return arm64WordSuffixes
	case "FADD", "FSUB", "FMUL", "FMADD":
		return floatOrVectorSuffixes
	default:
		return nil
	}
}

func explainMove(operands []string) string {
	if len(operands) < 2 {
		return ""
	}
	return formatDestination(operands[len(operands)-1]) + " := " + formatValue(operands[0])
}

func explainLEA(operands []string) string {
	if len(operands) < 2 {
		return ""
	}
	return formatDestination(operands[len(operands)-1]) + " := " + formatAddress(operands[0])
}

func explainBinary(operator string) func([]string) string {
	return func(operands []string) string {
		if len(operands) < 2 {
			return ""
		}
		destination := formatDestination(operands[len(operands)-1])
		if len(operands) == 2 {
			return destination + " := " + destination + " " + operator + " " + formatValue(operands[0])
		}
		// Three-operand Go assembly computes dst := second op first:
		// SUB R1, R5, R3 is R3 = R5 - R1, LSL $3, R5, R3 is R3 = R5 << 3.
		return destination + " := " + formatValue(operands[len(operands)-2]) + " " + operator + " " + formatValue(operands[0])
	}
}

func explainUnaryDelta(operator, amount string) func([]string) string {
	return func(operands []string) string {
		if len(operands) == 0 {
			return ""
		}
		destination := formatDestination(operands[len(operands)-1])
		return destination + " := " + destination + " " + operator + " " + amount
	}
}

func explainUnaryPrefix(operator string) func([]string) string {
	return func(operands []string) string {
		if len(operands) == 0 {
			return ""
		}
		destination := formatDestination(operands[len(operands)-1])
		source := formatValue(operands[0])
		if strings.ContainsAny(source, "<>@") {
			source = "(" + source + ")"
		}
		return destination + " := " + operator + source
	}
}

func explainCompare(arch string, operands []string) string {
	if len(operands) < 2 {
		return ""
	}
	// Go assembly for x86 deliberately keeps CMP operands in natural
	// left-to-right order (CMPQ AX, BX sets flags from AX-BX; see
	// go.dev/issue/60920), while arm64 and the other ports use
	// source-first order (CMP R1, R4 sets flags from R4-R1).
	if arch == "386" || arch == "amd64" {
		return "flags := compare(" + formatValue(operands[0]) + ", " + formatValue(operands[1]) + ")"
	}
	return "flags := compare(" + formatValue(operands[1]) + ", " + formatValue(operands[0]) + ")"
}

func explainTest(operands []string) string {
	if len(operands) < 2 {
		return ""
	}
	return "flags := " + formatValue(operands[1]) + " & " + formatValue(operands[0])
}

func explainFMADD(operands []string) string {
	if len(operands) < 4 {
		return ""
	}
	destination := formatDestination(operands[3])
	return destination + " := " + formatValue(operands[0]) + " * " + formatValue(operands[2]) + " + " + formatValue(operands[1])
}

// Go arm64 assembly orders MADD/MSUB as "Rm, Ra, Rn, Rd":
// MADD R2, R3, R1, R0 computes R0 = R1*R2 + R3.
func explainMADD(operands []string) string {
	if len(operands) < 4 {
		return ""
	}
	destination := formatDestination(operands[3])
	return destination + " := " + formatValue(operands[2]) + " * " + formatValue(operands[0]) + " + " + formatValue(operands[1])
}

func explainMSUB(operands []string) string {
	if len(operands) < 4 {
		return ""
	}
	destination := formatDestination(operands[3])
	return destination + " := " + formatValue(operands[1]) + " - " + formatValue(operands[2]) + " * " + formatValue(operands[0])
}

func explainLoad(operands []string) string {
	if len(operands) < 2 {
		return ""
	}
	return formatDestination(operands[len(operands)-1]) + " := " + formatValue(operands[0])
}

func explainStore(operands []string) string {
	if len(operands) < 2 {
		return ""
	}
	return "memory[" + formatAddress(operands[len(operands)-1]) + "] := " + formatValue(operands[0])
}

var plan9Address = regexp.MustCompile(`^([^()]*)\(([^)]+)\)(?:\(([^)]+)\))?$`)

func formatValue(operand string) string {
	operand = strings.TrimSpace(operand)
	if after, ok := strings.CutPrefix(operand, "$"); ok {
		return after
	}
	if plan9Address.MatchString(operand) {
		return "memory[" + formatAddress(operand) + "]"
	}
	return operand
}

func formatDestination(operand string) string {
	operand = strings.TrimSpace(operand)
	if plan9Address.MatchString(operand) {
		return "memory[" + formatAddress(operand) + "]"
	}
	return operand
}

func formatAddress(operand string) string {
	operand = strings.TrimSpace(strings.TrimPrefix(operand, "$"))
	match := plan9Address.FindStringSubmatch(operand)
	if len(match) == 0 {
		return operand
	}
	displacement := strings.TrimSpace(match[1])
	base := strings.TrimSpace(match[2])
	index := strings.TrimSpace(match[3])

	// AT&T puts the index and scale inside the base parentheses,
	// where Go assembly uses a separate (index*scale) group.
	if b, rest, ok := strings.Cut(base, ","); ok && index == "" && strings.Contains(rest, "%") {
		reg, scale, _ := strings.Cut(rest, ",")
		base, index = strings.TrimSpace(b), strings.TrimSpace(reg)
		if scale = strings.TrimSpace(scale); scale != "" && scale != "1" {
			index += "*" + scale
		}
	}

	var terms []string
	if base != "" && base != "SB" {
		terms = append(terms, base)
	}
	if index != "" {
		if reg, n, ok := strings.Cut(index, "<<"); ok {
			index = armShift(reg, "LSL "+n)
		} else {
			index = strings.ReplaceAll(index, "*", " * ")
		}
		terms = append(terms, index)
	}
	if displacement != "" && displacement != "0" {
		terms = append(terms, displacement)
	}
	if len(terms) == 0 {
		return displacement
	}
	return strings.Join(terms, " + ")
}

package asmref

import (
	"slices"
	"strings"
)

func IsX86(arch string) bool {
	return arch == "386" || arch == "amd64"
}

// DefaultCPU is the reference core when no x86 CPU has been selected.
const DefaultCPU = "ADL-P"

// Candidates returns the table keys to try for an instruction, from
// the canonical mnemonic first, without repeats.
func Candidates(arch, canonical, textMnemonic string) []string {
	var out []string
	for _, m := range []string{canonical, textMnemonic} {
		if m == "" {
			continue
		}
		for _, c := range mnemonicCandidates(arch, m) {
			if !slices.Contains(out, c) {
				out = append(out, c)
			}
		}
	}
	return out
}

// mnemonicCandidates returns the base mnemonics to try, most specific first.
func mnemonicCandidates(arch, mnemonic string) []string {
	candidates := []string{mnemonic}
	base := mnemonic
	// Go assembler dot-suffixes mark writeback/post-index (VLD1.P -> VLD1).
	if i := strings.IndexByte(base, '.'); i > 0 {
		base = base[:i]
		candidates = append(candidates, base)
	}
	if IsX86(arch) {
		// Go disambiguates some SSE ops with a _XMM tag (MOVSD_XMM -> MOVSD).
		if i := strings.IndexByte(base, '_'); i > 0 {
			base = base[:i]
			candidates = append(candidates, base)
		}
		if alias := x86ConditionAlias(base); alias != "" {
			candidates = append(candidates, alias)
		}
		if s := trimGoAsmSuffix(base); s != base {
			candidates = append(candidates, s)
		}
		return candidates
	}
	// arm64: expand the Go spelling into candidate ARM base mnemonics. Only
	// table hits are used, so over-eager candidates that match nothing are
	// harmless; rule-covered mnemonics (e.g. branches) never reach here.
	forms := []string{base}
	// Go spells SIMD ops with a leading V (VLD1 -> LD1, VMOV -> MOV).
	if strings.HasPrefix(base, "V") && len(base) > 1 {
		forms = append(forms, base[1:])
	}
	for _, f := range append([]string(nil), forms...) {
		// Trailing type/width suffixes: W (32-bit), B/H/S/D/Q (element size),
		// and two-letter combos on converts (FCVTZSDW -> FCVTZS).
		for n := 1; n <= 2; n++ {
			if len(f) > n && isArmSizeSuffix(f[len(f)-n:]) {
				forms = append(forms, f[:len(f)-n])
			}
		}
		// "2" upper-half variants (PMULL2, UMLAL2) are documented under the base.
		if strings.HasSuffix(f, "2") && len(f) > 1 {
			forms = append(forms, f[:len(f)-1])
		}
		// SIMD&FP register-pair load/store: FLDP/FSTP -> LDP/STP.
		if strings.HasPrefix(f, "FLDP") {
			forms = append(forms, "LDP")
		} else if strings.HasPrefix(f, "FSTP") {
			forms = append(forms, "STP")
		}
	}
	return append(candidates, forms...)
}

// x86ConditionAlias maps an Intel condition-code spelling (JNE, SETA,
// CMOVGE) to the XED spelling used by the uops.info table (JNZ, SETNBE,
// CMOVNL). Empty when the mnemonic is not an aliased conditional.
func x86ConditionAlias(mnemonic string) string {
	for _, prefix := range []string{"CMOV", "SET", "J"} {
		if cc, ok := strings.CutPrefix(mnemonic, prefix); ok {
			if alias, ok := x86ConditionXED[cc]; ok {
				return prefix + alias
			}
			return ""
		}
	}
	return ""
}

func isArmSizeSuffix(s string) bool {
	return strings.Trim(s, "BHWSDQ") == ""
}

// trimGoAsmSuffix removes a single trailing Go-assembler operand-size suffix.
// Longer suffixes (BU/HU/WU) are tried before single letters. Only used after
// an exact lookup misses, so stripping a genuine trailing letter is harmless.
func trimGoAsmSuffix(mnemonic string) string {
	for _, suffix := range []string{"BU", "HU", "WU", "B", "W", "L", "Q", "D", "H", "S"} {
		if len(mnemonic) > len(suffix) && strings.HasSuffix(mnemonic, suffix) {
			return mnemonic[:len(mnemonic)-len(suffix)]
		}
	}
	return mnemonic
}

var x86ConditionXED = map[string]string{
	"E": "Z", "NE": "NZ",
	"A": "NBE", "AE": "NB", "NA": "BE", "NAE": "B",
	"G": "NLE", "GE": "NL", "NG": "LE", "NGE": "L",
	"C": "B", "NC": "NB",
	"PE": "P", "PO": "NP",
}

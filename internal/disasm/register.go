package disasm

import (
	"strings"

	x86 "golang.org/x/arch/x86/x86asm"
)

// RegisterName maps a register printed in Go or native syntax to the
// name used by Effects. The caller supplies an uppercase token.
func RegisterName(arch, token string) string {
	if arch == "arm64" {
		switch token {
		case "RSP", "SP", "WSP":
			return "SP"
		case "FP":
			return "X29"
		case "LR":
			return "X30"
		}
		if strings.HasPrefix(token, "V") {
			token, _, _ = strings.Cut(token, ".")
		}
		if len(token) < 2 || strings.Trim(token[1:], "0123456789") != "" {
			return ""
		}
		switch token[0] {
		case 'R', 'W', 'X':
			return "X" + token[1:]
		case 'F', 'B', 'H', 'S', 'D', 'Q', 'V':
			return "V" + token[1:]
		}
		return ""
	}
	name := x86Names[strings.TrimPrefix(token, "%")]
	if arch == "386" && strings.HasPrefix(name, "R") {
		return "E" + name[1:]
	}
	return name
}

// RegisterByte identifies explicit byte operands in instructions like
// CMPB AH, AL. Go spells wider aliases alike, so leave those unrestricted.
func RegisterByte(token string) uint64 {
	switch strings.TrimPrefix(token, "%") {
	case "AH", "BH", "CH", "DH":
		return 2
	case "AL", "BL", "CL", "DL":
		return 1
	}
	return allBytes
}

// Go drops the width suffix on general registers. GNU uses XMM0
// where Go and the decoder use X0.
var x86Names = func() map[string]string {
	names := make(map[string]string)
	for r := x86.AL; r <= x86.K7; r++ {
		name, bits := x86Reg(r, 64)
		if bits == 0 {
			continue
		}
		word := r.String()
		names[word] = name
		if bits >= 128 {
			names[word[:1]+"MM"+word[1:]] = name
		}
		if bits == 32 && strings.HasPrefix(word, "R") {
			names[strings.TrimSuffix(word, "L")+"D"] = name
		}
	}
	for _, reg := range []string{"SP", "BP", "SI", "DI"} {
		names[reg+"L"] = names[reg]
	}
	return names
}()

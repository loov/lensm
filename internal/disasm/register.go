package disasm

import (
	"strconv"
	"strings"

	x86 "golang.org/x/arch/x86/x86asm"
)

// ParseRegister maps an uppercase Go or native spelling to its
// containing register. NoRegister also covers ARM64's zero register.
func ParseRegister(arch, token string) Register {
	if arch == "arm64" {
		return armName(token)
	}
	r := x86Names[strings.TrimPrefix(token, "%")]
	if arch == "386" && r >= RAX && r <= RDI {
		return EAX + (r - RAX)
	}
	return r
}

func armName(token string) Register {
	switch token {
	case "RSP", "SP", "WSP":
		return SP
	case "FP":
		return X0 + 29
	case "LR":
		return X0 + 30
	}
	if strings.HasPrefix(token, "V") {
		token, _, _ = strings.Cut(token, ".")
	}
	if len(token) < 2 || token[1] < '0' || token[1] > '9' {
		return NoRegister
	}
	n, err := strconv.ParseUint(token[1:], 10, 5)
	if err != nil {
		return NoRegister
	}
	switch token[0] {
	case 'R', 'W', 'X':
		return X0 + Register(n)
	case 'F', 'B', 'H', 'S', 'D', 'Q', 'V':
		return V0 + Register(n)
	}
	return NoRegister
}

// NameForBytes gives an implicit result its byte alias when the
// consumer reads exactly one of the separately named x86 bytes.
func (r Register) NameForBytes(mask ByteMask) string {
	if mask == 1 || mask == 2 {
		base := x86.AL
		if mask == 2 {
			base = x86.AH
		}
		switch {
		case r >= RAX && r <= RBX:
			return (base + x86.Reg(r-RAX)).String()
		case r >= EAX && r <= EBX:
			return (base + x86.Reg(r-EAX)).String()
		}
	}
	return r.String()
}

// RegisterByte identifies explicit byte operands in instructions like
// CMPB AH, AL. Go spells wider aliases alike, so leave those unrestricted.
func RegisterByte(token string) ByteMask {
	switch strings.TrimPrefix(token, "%") {
	case "AH", "BH", "CH", "DH":
		return 2
	case "AL", "BL", "CL", "DL":
		return 1
	}
	return AllBytes
}

// Go drops the width suffix on general registers. GNU uses XMM0
// where Go and the decoder use X0.
var x86Names = func() map[string]Register {
	names := make(map[string]Register)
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

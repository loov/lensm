package asmref

import (
	"strings"
)

func SplitInstruction(text string) (string, []string) {
	text = strings.TrimSpace(text)
	if text == "" {
		return "", nil
	}
	if index := strings.Index(text, "\t"); index >= 0 {
		text = text[:index]
	}
	fields := strings.Fields(text)
	if len(fields) == 0 {
		return "", nil
	}
	mnemonic := strings.ToUpper(strings.TrimSpace(fields[0]))
	rest := strings.TrimSpace(strings.TrimPrefix(text, fields[0]))
	if rest == "" {
		return mnemonic, nil
	}
	parts := SplitOperands(rest)
	operands := make([]string, 0, len(parts))
	for _, part := range parts {
		operands = append(operands, strings.TrimSpace(part))
	}
	return mnemonic, operands
}

func SplitOperands(text string) []string {
	var parts []string
	start, depth := 0, 0
	for index, char := range text {
		switch char {
		case '(', '[':
			depth++
		case ')', ']':
			if depth > 0 {
				depth--
			}
		case ',':
			if depth == 0 {
				parts = append(parts, text[start:index])
				start = index + 1
			}
		}
	}
	return append(parts, text[start:])
}

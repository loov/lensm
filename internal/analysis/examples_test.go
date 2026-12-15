package analysis

import (
	"strings"
	"testing"

	"loov.dev/lensm/internal/disasm"
)

func TestWorkedExample(t *testing.T) {
	for _, tc := range []struct{ arch, hex, op, want string }{
		{"amd64", "b4ff", "MOV", "RAX = 0xff34"},
		{"amd64", "b001", "MOV", "RAX = 0x1201"},
		{"amd64", "488d44cb08", "LEA", "RAX = 1032"},
		{"amd64", "4801c0", "ADD", "RAX = 7 + 7 = 14"},
		{"amd64", "0480", "ADD", "AL = 7 + 128 = 135"},
		{"amd64", "2c08", "SUB", "7 - 8 wraps to 255 in AL"},
		{"arm64", "20140091", "ADD", "X0 = 7 + 5 = 12"},
		{"arm64", "2000028b", "ADD", "X0 = 7 + 3 = 10"},
		{"arm64", "200c028b", "ADD", ""},
	} {
		rows := decodedRows(t, tc.arch, tc.hex)
		rows[0].Mnemonic = tc.op
		got := New(&disasm.Code{Arch: tc.arch, Insts: rows}).Instruction(0).WorkedExample()
		if tc.want == "" && got != "" || !strings.Contains(got, tc.want) {
			t.Errorf("%s: %q, want %q", tc.hex, got, tc.want)
		}
	}
}

package asmdiff

import (
	"math/rand/v2"
	"strings"
	"testing"

	"loov.dev/lensm/internal/disasm"
)

func TestDiff(t *testing.T) {
	old := []string{"MOVD 16(R28), R16", "CMP R16, RSP", "CALL runtime.panicIndex(SB)", "RET"}
	new := []string{"MOVD 16(R28), R16", "CMP R16, RSP", "ADD $1, R0", "RET"}
	got := Diff(old, new)
	var b strings.Builder
	for _, r := range got {
		b.WriteString([]string{"=", "-", "+"}[r.Op])
	}
	if b.String() != "==-+=" && b.String() != "==+-=" {
		t.Errorf("ops = %s", b.String())
	}
	for _, r := range got {
		if r.Op == Same && old[r.Old] != new[r.New] {
			t.Errorf("same row pairs %q with %q", old[r.Old], new[r.New])
		}
	}
	if len(Diff(nil, new)) != 4 || len(Diff(old, nil)) != 4 || len(Diff(nil, nil)) != 0 {
		t.Error("diff against nothing")
	}
}

func TestDiffCallTargets(t *testing.T) {
	old := []string{"bl 0x10001034 <runtime.nilPanic>"}
	moved := []string{"bl 0x10002034 <runtime.nilPanic>"}
	changed := []string{"bl 0x100001b8 <__aeabi_uldivmod>"}
	if rows := Diff(old, moved); len(rows) != 1 || rows[0].Op != Same {
		t.Errorf("relocated call: %v", rows)
	}
	if rows := Diff(old, changed); len(rows) != 2 {
		t.Errorf("changed call: %v", rows)
	}
}

func TestNormalize(t *testing.T) {
	for _, c := range [][2]string{
		{"ADRP 1159168(PC), R27", "ADRP #, R27"},
		{"LEAQ 0x959cc(IP), BX", "LEAQ #, BX"},
		{"MOVQ -0xffa(IP), AX", "MOVQ #, AX"},
		{"ldr r2, 0x10000bd0 <(*internal/task.Queue).Pop+0x28>", "ldr r2, #"},
		{"ldr r2, [r3, #0x20]", "ldr r2, [r3, #0x20]"},
		{"MOVQ 0x959cc(AX), BX", "MOVQ 0x959cc(AX), BX"},
		{"JMP 0x41c709", "JMP #"},
		{"LOOPE 0x402d78", "LOOPE #"},
		{"loopnz 0x1245", "loopnz #"},
		{"adr r1, 0x100004d8 <__udivmoddi4+0x24c>", "adr r1, #"},
		{"adr.w r2, 0x1234", "adr.w r2, #"},
		{"adr r1, #12", "adr r1, #12"},
		{"BYTE 0x02fcfbc8", "BYTE 0x02fcfbc8"},
		{"BIC R0, 0x123456", "BIC R0, 0x123456"},
		{"B.NE 0x41c709", "B.NE #"},
		{"bl 0x10000bd0", "bl #"},
		{"call4 0x40080110 <tinygo_task_exit>", "call4 # <tinygo_task_exit>"},
		{"call 0xa8a <__mulsi3>", "call # <__mulsi3>"},
		{"bnez.n a2, 0x40080c00", "bnez.n a2, #"},
		{"brne 0x400", "brne #"},
		{"cbz r1, 0x42 <f+0x2>", "cbz r1, #"},
		{"MOVQ $0x123456, AX", "MOVQ $0x123456, AX"},
		{"ADD $123456, R0", "ADD $123456, R0"},
		{"CALL f<int>(SB)", "CALL f<int>(SB)"},
		{"B .+0X14 <MAIN.SPIN+0X60>", "B .#"},
		{"BLS 24(PC)", "BLS #"},
		{"BHI -7(PC)", "BHI #"},
		{"MOVD 16(R28), R16", "MOVD 16(R28), R16"},
		{"CALL runtime.morestack(SB)", "CALL runtime.morestack(SB)"},
	} {
		if got := Normalize(c[0]); got != c[1] {
			t.Errorf("Normalize(%q) = %q, want %q", c[0], got, c[1])
		}
	}
}

// TestDiffRandom checks that the rows cover both sides in order and pair
// only equal rows.
func TestDiffRandom(t *testing.T) {
	r := rand.New(rand.NewPCG(1, 2))
	for range 200 {
		gen := func() []string {
			s := make([]string, r.IntN(30))
			for i := range s {
				s[i] = string(rune('A' + r.IntN(4)))
			}
			return s
		}
		a, b := gen(), gen()
		i, j := 0, 0
		for _, row := range Diff(a, b) {
			switch row.Op {
			case Same:
				if row.Old != i || row.New != j || a[i] != b[j] {
					t.Fatalf("%q %q: bad same row %+v at %d,%d", a, b, row, i, j)
				}
				i, j = i+1, j+1
			case Removed:
				if row.Old != i {
					t.Fatalf("%q %q: bad removed row %+v at %d", a, b, row, i)
				}
				i++
			case Added:
				if row.New != j {
					t.Fatalf("%q %q: bad added row %+v at %d", a, b, row, j)
				}
				j++
			}
		}
		if i != len(a) || j != len(b) {
			t.Fatalf("%q %q: rows end at %d,%d", a, b, i, j)
		}
		same := 0
		for _, row := range Diff(a, b) {
			if row.Op == Same {
				same++
			}
		}
		if want := lcs(a, b); same != want {
			t.Fatalf("%q %q: %d same rows, longest common is %d", a, b, same, want)
		}
	}
}

// lcs is the length of the longest common subsequence, by table.
func lcs(a, b []string) int {
	t := make([][]int, len(a)+1)
	for i := range t {
		t[i] = make([]int, len(b)+1)
	}
	for i := len(a) - 1; i >= 0; i-- {
		for j := len(b) - 1; j >= 0; j-- {
			if a[i] == b[j] {
				t[i][j] = t[i+1][j+1] + 1
			} else {
				t[i][j] = max(t[i+1][j], t[i][j+1])
			}
		}
	}
	return t[0][0]
}

func TestDiffKeepsLargeConstants(t *testing.T) {
	rows := Diff([]string{"i32.const 10000"}, []string{"i32.const 99999"})
	if len(rows) != 2 || rows[0].Op == Same || rows[1].Op == Same {
		t.Fatalf("changed constant compared equal: %v", rows)
	}
}

func TestDiffInsts(t *testing.T) {
	old := []disasm.Inst{{}, {Text: "branch r3, 0x10", TargetPC: 16, Call: "f"}}
	for _, tc := range []struct {
		text, call string
		pc         uint64
		same       bool
	}{
		{"branch r3, 0x0020 <f>", "f", 32, true},
		{"branch r3, 0x10", "g", 16, false},
		{"branch r4, 0x20", "f", 32, false},
		{"branch r3, 0x20", "f", 48, false},
	} {
		rows := DiffInsts(old, []disasm.Inst{{Text: tc.text, TargetPC: tc.pc, Call: tc.call}})
		if tc.same {
			if len(rows) != 1 || rows[0] != (Row{Same, 1, 0}) {
				t.Errorf("%+v: %v", tc, rows)
			}
		} else if len(rows) != 2 {
			t.Errorf("%+v: %v", tc, rows)
		}
	}
}

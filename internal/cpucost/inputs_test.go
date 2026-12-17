package cpucost

import (
	"testing"

	"loov.dev/lensm/internal/asmref"
	"loov.dev/lensm/internal/disasm"
)

func TestInputLatency(t *testing.T) {
	e := disasm.DecodeEffects("amd64", []byte{0x48, 0x03, 0x04, 0xcb})
	p := Perf{Latency: 9, inputs: &asmref.ArchPerf{
		Inputs: []*asmref.Timing{{Cycles: 2}, nil},
		Base:   &asmref.Timing{Cycles: 5}, Index: &asmref.Timing{Cycles: 9, Upper: true}, Memory: &asmref.Timing{Cycles: 3},
	}}
	for reg, want := range map[disasm.Register]int{disasm.RAX: 2, disasm.RBX: 5, disasm.RCX: 9, disasm.NoRegister: 3, disasm.CF: 9} {
		got, upper, known := p.InputLatency(e, reg, disasm.AllBytes)
		if got != want || upper != (reg == disasm.RCX) || known != (reg != disasm.CF) {
			t.Errorf("%s: %d %v %v", reg, got, upper, known)
		}
	}
	e.Address.Base = disasm.RAX
	if got, _, _ := p.InputLatency(e, disasm.RAX, disasm.AllBytes); got != 5 {
		t.Fatal(got)
	}
}

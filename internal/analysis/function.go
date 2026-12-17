// Package analysis derives instruction and function statistics without a UI.
package analysis

import (
	"sort"

	"loov.dev/lensm/internal/asmhelp"
	"loov.dev/lensm/internal/disasm"
	"loov.dev/lensm/internal/pprof"
)

// Function caches results for one immutable disassembly. It belongs to
// its caller and is not shared between goroutines.
type Function struct {
	code      *disasm.Code
	profile   *pprof.Profile
	samples   Samples
	loops     []disasm.LineRange
	loopRows  []int
	loopStats map[disasm.LineRange]LoopStats
	stats     *Stats
	graph     dependencyGraph
	idioms    []Idiom
	cpu       string
	costs     []Measurement
	hints     map[int]Hint
}

func New(code *disasm.Code) *Function  { return &Function{code: code} }
func (f *Function) Code() *disasm.Code { return f.code }

// Dependencies returns the input edges indexed by destination row.
func (f *Function) Dependencies() [][]Dependency {
	return f.dependencies().inputs
}

func (f *Function) dependencies() dependencyGraph {
	if f.graph.inputs == nil {
		f.graph = buildGraph(f.code.Insts)
	}
	return f.graph
}

// Instruction keeps the interpretation of a sequence separate from
// the description of the individual instruction under the pointer.
type Instruction struct {
	Inst           *disasm.Inst
	Idiom          *Idiom
	Sequence       string
	Arch, Function string
}

func (f *Function) Instruction(row int) Instruction {
	inst := &f.code.Insts[row]
	info := Instruction{Inst: inst, Arch: f.code.Arch, Function: f.code.Name}
	if inst.Effects == nil {
		return info
	}
	if f.idioms == nil {
		f.idioms = findIdioms(f.code.Insts, f.Dependencies())
	}
	i := sort.Search(len(f.idioms), func(i int) bool { return f.idioms[i].Last >= row })
	if i < len(f.idioms) && f.idioms[i].First <= row {
		m := &f.idioms[i]
		info.Idiom = m
		if m.First != m.Last {
			info.Sequence = f.code.Insts[m.First].Mnemonic + " + " + f.code.Insts[m.Last].Mnemonic
		}
	}
	return info
}

func (i Instruction) Help(cpu string, native bool) (asmhelp.Help, bool) {
	return asmhelp.ForDecoded(cpu, i.Arch, *i.Inst, native)
}

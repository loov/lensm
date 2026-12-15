package goobj_test

import (
	"cmp"
	"fmt"
	"maps"
	"math"
	"slices"
	"strings"
	"testing"

	"loov.dev/lensm/internal/analysis"
	"loov.dev/lensm/internal/asmref"
	"loov.dev/lensm/internal/cpucost"
	"loov.dev/lensm/internal/disasm"
)

type gapCounts map[string]map[string]int

func (g gapCounts) add(reason string, ix disasm.Inst) {
	if g[reason] == nil {
		g[reason] = map[string]int{}
	}
	g[reason][cmp.Or(ix.Mnemonic, "undecoded")]++
}

func (g gapCounts) report(t *testing.T) {
	for _, reason := range slices.Sorted(maps.Keys(g)) {
		t.Logf("%s: %s", reason, topGaps(g[reason]))
	}
}

func topGaps(counts map[string]int) string {
	names := slices.Collect(maps.Keys(counts))
	slices.SortFunc(names, func(a, b string) int { return cmp.Or(cmp.Compare(counts[b], counts[a]), strings.Compare(a, b)) })
	var entries []string
	for _, op := range names[:min(len(names), 5)] {
		entries = append(entries, fmt.Sprintf("%s %d", op, counts[op]))
	}
	return strings.Join(entries, ", ")
}

type cpuAudit struct {
	cpu              string
	forms, latency   int
	throughput, uops int
	chains, timed    int
	missing, untimed map[string]int
}

func auditCPUs(arch string) []cpuAudit {
	var ids []string
	switch arch {
	case "386", "amd64":
		ids = asmref.CPUs()
	case "arm64":
		ids = cpucost.ARM64CPUs()
	}
	var out []cpuAudit
	for _, cpu := range ids {
		out = append(out, cpuAudit{cpu: cpu, missing: map[string]int{}, untimed: map[string]int{}})
	}
	return out
}

func (p *cpuAudit) count(t *testing.T, f *analysis.Function) {
	costs := f.Costs(p.cpu)
	for i, ix := range f.Code().Insts {
		if ix.Text == "" {
			continue
		}
		m := costs[i]
		op := cmp.Or(ix.Mnemonic, "undecoded")
		if m.Known {
			if m.Arch != p.cpu || m.Form == "" || m.Latency < 0 || m.Uops < 0 || m.TP < 0 || math.IsNaN(m.TP) || math.IsInf(m.TP, 0) {
				t.Fatalf("%s %s: invalid measurement %+v", p.cpu, ix.Text, m)
			}
			p.forms++
			if m.HasLatency {
				p.latency++
			}
			if !m.NoTP {
				p.throughput++
			}
			if !m.NoUops {
				p.uops++
			}
		} else {
			p.missing[op]++
		}
		// Separate data-dependent results from branches, stores and constants.
		e := ix.Effects
		if e != nil && e.Partial == "" && e.Flow == "" && !e.Reads.Empty() && !e.Writes.Empty() {
			p.chains++
			if m.Known && m.HasLatency {
				p.timed++
			} else {
				p.untimed[op]++
			}
		}
	}
}

func (p cpuAudit) report(t *testing.T, rows int) {
	pct := func(n int) float64 { return 100 * float64(n) / float64(rows) }
	t.Logf("%s | forms %.1f%% latency %.1f%% throughput %.1f%% uops %.1f%% | read/write latency %d/%d | missing forms: %s | missing read/write latency: %s",
		p.cpu, pct(p.forms), pct(p.latency), pct(p.throughput), pct(p.uops), p.timed, p.chains, topGaps(p.missing), topGaps(p.untimed))
}

// Independently walk backwards to the most recent writer of each byte.
// Bytes live at block entry have no local source.
func checkInputs(t *testing.T, code *disasm.Code, inputs [][]analysis.Dependency) {
	targets := map[int]bool{}
	for i, ix := range code.Insts {
		if ix.RefOffset != 0 {
			targets[i+ix.RefOffset] = true
		}
	}
	start := 0
	for i, ix := range code.Insts {
		e := ix.Effects
		if e == nil {
			start = i + 1
			continue
		}
		if targets[i] {
			start = i
		}
		var want []analysis.Dependency
		for reg := range e.Reads.All {
			mask := e.ReadMask(reg)
			for j := i - 1; j >= start && mask != 0; j-- {
				prev := code.Insts[j].Effects
				if written := mask & prev.WriteMask(reg); written != 0 {
					want = append(want, analysis.Dependency{From: j, Register: reg, Mask: written})
					mask &^= written
				}
				if prev.Undefined.Has(reg) {
					break
				}
			}
		}
		for _, in := range inputs[i] {
			if in.Register == disasm.NoRegister {
				continue
			}
			j := slices.Index(want, in)
			if j < 0 {
				t.Fatalf("%s %#x %s: unexpected input %+v", code.Name, ix.PC, ix.Text, in)
			}
			want = slices.Delete(want, j, j+1)
		}
		if len(want) > 0 {
			t.Fatalf("%s %#x %s: missing inputs %+v", code.Name, ix.PC, ix.Text, want)
		}
		if e.Flow != "" {
			start = i + 1
		}
	}
}

// Package asmref holds a generated, flattened instruction reference used for
// hover tooltips. The table is produced by ./gen from CPU ISA XML (ARM's
// official AArch64 release and the uops.info XED-derived dump) and embedded as
// gzip-compressed JSON — see README.md for how to regenerate.
//
// asmref is deliberately just reference text (brief, description, syntax,
// operand meanings) plus x86 performance data. The bespoke Go-pseudocode
// effects live in internal/asmhelp; nothing here overwrites them.
package asmref

import (
	"bytes"
	"compress/gzip"
	_ "embed"
	"encoding/json"
	"maps"
	"slices"
	"strings"
	"sync"
)

// Entry is the flattened reference for a single mnemonic. It matches the JSON
// schema written by the generator; both gen and runtime share this type.
type Entry struct {
	Brief       string            `json:"brief,omitempty"`
	Description string            `json:"description,omitempty"`
	Syntax      []string          `json:"syntax,omitempty"`
	Operands    map[string]string `json:"operands,omitempty"`
	// Variants holds x86 per-operand-form performance data across all measured
	// microarchitectures. Empty for ARM.
	Variants []Variant `json:"variants,omitempty"`
}

// Variant is one x86 operand form (e.g. "ADD (R32, R32)") and its measured
// performance on each microarchitecture.
type Variant struct {
	Form string     `json:"form"`
	Perf []ArchPerf `json:"perf,omitempty"`
}

// ArchPerf is the uops.info measurement for one microarchitecture.
type ArchPerf struct {
	Arch string `json:"arch"`
	Metrics
	Same                *Metrics  `json:"same,omitempty"`
	Indexed             *Metrics  `json:"indexed,omitempty"`
	Inputs              []*Timing `json:"inputs,omitempty"` // visible operand order, destination first
	Base, Index, Memory *Timing   `json:",omitempty"`
}

type Metrics struct {
	Uops    int     `json:"uops,omitempty"`
	NoUops  bool    `json:"noUops,omitempty"`
	Ports   string  `json:"ports,omitempty"`
	TP      float64 `json:"tp,omitempty"`
	NoTP    bool    `json:"noTP,omitempty"`
	Latency *Timing `json:"lat,omitempty"`
}

type Timing struct {
	Cycles int  `json:"c"`
	Upper  bool `json:"u,omitempty"`
}

// Worst keeps the longest applicable input latency, including measured zero.
func Worst(a, b *Timing) *Timing {
	if a == nil || b != nil && (b.Cycles > a.Cycles || b.Cycles == a.Cycles && b.Upper) {
		return b
	}
	return a
}

// PerfFor returns the per-variant measurements for one microarchitecture.
func (e Entry) PerfFor(arch string) []ArchPerf {
	var out []ArchPerf
	for _, v := range e.Variants {
		for _, p := range v.Perf {
			if p.Arch == arch {
				out = append(out, p)
			}
		}
	}
	return out
}

// Regenerating needs the real ISA dumps under data/ (run data/download.sh
// first). The ARM directory name tracks the pinned release; bump both here and
// in data/download.sh when updating.
//go:generate go run ./gen -arm ../../data/arm64/ISA_A64_xml_A_profile-2025-12 -x86 ../../data/x86/instructions.xml -out table.json.gz -simd ../disasm/simd_generated.go

//go:embed table.json.gz
var tableGz []byte

// table decodes the embed on first use. A malformed embed reads as "no
// data" rather than a panic in the UI hover path; the generator is what
// guarantees validity.
var table = sync.OnceValue(func() map[string]Entry {
	m := map[string]Entry{}
	if r, err := gzip.NewReader(bytes.NewReader(tableGz)); err == nil {
		_ = json.NewDecoder(r).Decode(&m)
	}
	return m
})

// Lookup returns the reference for a mnemonic on the given architecture.
func Lookup(arch, mnemonic string) (Entry, bool) {
	if IsX86(arch) {
		arch = "x86"
	}
	e, ok := table()[arch+"/"+strings.ToUpper(strings.TrimSpace(mnemonic))]
	return e, ok
}

var cpus = sync.OnceValue(func() []string {
	names := make(map[string]bool)
	for _, entry := range table() {
		for _, v := range entry.Variants {
			for _, p := range v.Perf {
				names[p.Arch] = true
			}
		}
	}
	return slices.Sorted(maps.Keys(names))
})

// CPUs lists the x86 microarchitectures measured in the embedded table.
func CPUs() []string { return slices.Clone(cpus()) }

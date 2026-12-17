// Package pprof reads a pprof profile and places its samples on the
// instructions of the binary it was taken from.
package pprof

import (
	"cmp"
	"crypto/sha256"
	"errors"
	"fmt"
	"math"
	"os"
	"slices"
	"strings"

	"github.com/google/pprof/profile"

	"loov.dev/lensm/internal/disasm"
)

// Profile is the samples that landed on each instruction.
type Profile struct {
	// Flat is the sample value of the instructions the samples were in,
	// sorted by their address in the binary.
	Flat []Sample
	// Total is the value of every sample, the whole for percentages.
	Total int64
	// Type names the value, such as "cpu nanoseconds".
	Type string
	// Types names every value the samples carry; Type is one of them.
	Types []string
	// Calls are the samples whose stacks pass through each call, by the
	// address the stack holds, which lies inside the call instruction.
	// They are sorted by PC.
	Calls []Sample
	// Edges are the samples in which a function called another, by
	// their labels. Namesakes in a binary have distinct labels.
	Edges map[Edge]int64
	// Funcs are the samples of each function, by label.
	Funcs map[string]FuncSamples
	// Stacks are the functions of each sample, leaf first, which Filter
	// sums again.
	Stacks []Stack
	// Diff says Funcs and Edges are the change from a base profile, see
	// Minus; they can be negative.
	Diff bool

	labels map[disasm.FuncRef]string
	bodies map[string]disasm.FuncRef
	// aliases maps local assembly names to the binary's qualified names.
	aliases map[string]string
	digest  [sha256.Size]byte
}

// LabelFor distinguishes bodies that share a name in the sampled binary.
func (p *Profile) LabelFor(ref disasm.FuncRef) string {
	return cmp.Or(p.labels[ref], ref.Name)
}

// Body maps a graph label back to its function in the sampled binary.
func (p *Profile) Body(label string) disasm.FuncRef {
	if ref, ok := p.bodies[label]; ok {
		return ref
	}
	return disasm.FuncRef{Name: label}
}

// Stack is the functions one sample was in, the one running first, and
// the sample's value. Load preserves unresolved frames as "[unknown]".
type Stack struct {
	Funcs []string
	Value int64
}

// FuncSamples are the samples in one function: Flat in its own code,
// Cum also in what it called, counted once per sample.
type FuncSamples struct{ Flat, Cum int64 }

// Sample is the value of the samples at one address.
type Sample struct {
	ID    int // one per stack, shared across flat and call locations
	PC    uint64
	Value int64
}

// Edge is a call from one function to another.
type Edge struct{ Caller, Callee string }

// InRange returns samples in [lo, hi) from a PC-sorted list.
func InRange(s []Sample, lo, hi uint64) []Sample {
	i, _ := slices.BinarySearchFunc(s, lo, func(x Sample, pc uint64) int { return cmp.Compare(x.PC, pc) })
	j := i
	for j < len(s) && s[j].PC < hi {
		j++
	}
	return s[i:j]
}

// Lookup finds the code of a function in the binary by name.
type Lookup map[string][]Range

// Range describes one function body.
type Range struct{ Addr, Size uint64 }

// NameAt names the function whose code holds pc, in the binary's own
// addresses; empty when none does.
type NameAt func(pc uint64) string

// Load reads the profile at path. Without lookup it reads only the
// names of the functions, for a profile of another build, and its
// addresses mean nothing. Its addresses are where the code ran,
// which for a position independent binary is shifted from the binary's
// own addresses, so Load works the shift out from the functions the
// samples name. A function the binary names differently than the
// profile, such as Go assembly local to its file, which the profile
// leaves without a package, takes the binary's name from nameAt.
//
// sample names one of Types. Otherwise use the profile's default.
func Load(path, sample string, lookup Lookup, nameAt NameAt) (*Profile, error) {
	return load(path, sample, lookup, nameAt, nil)
}

// LoadBase reads a possibly different build without interpreting its PCs
// against the current executable. An identical copy can reuse the resolved
// frames even when the profile contains no names for them.
func (prof *Profile) LoadBase(path string) (*Profile, error) {
	return load(path, prof.Type, nil, nil, prof)
}

func load(path, sample string, lookup Lookup, nameAt NameAt, current *Profile) (*Profile, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	digest := sha256.Sum256(data)
	if current != nil && current.digest == digest {
		return current, nil
	}
	p, err := profile.ParseData(data)
	if err != nil {
		return nil, err
	}
	if len(p.SampleType) == 0 {
		return nil, errors.New("profile has no sample types")
	}
	var types []string
	for _, st := range p.SampleType {
		types = append(types, st.Type+" "+st.Unit)
	}
	value := slices.Index(types, sample)
	if value < 0 {
		value, err = p.SampleIndexByName("")
		if err != nil {
			return nil, err
		}
	}

	prof := &Profile{Type: types[value], Types: types, digest: digest}
	var shift int64
	type frame struct {
		loc    *profile.Location
		caller bool
	}
	type resolved struct {
		name string
		pc   uint64
	}
	var frames map[frame]resolved
	if lookup != nil {
		var ok bool
		callerOnly := map[*profile.Location]bool{}
		for _, s := range p.Sample {
			for i, loc := range s.Location {
				if _, seen := callerOnly[loc]; !seen || i == 0 {
					callerOnly[loc] = i > 0
				}
			}
		}
		shift, ok = profileShift(p.Location, lookup, callerOnly)
		if !ok {
			return nil, fmt.Errorf("%s was not taken from this binary", path)
		}

		prof.labels = make(map[disasm.FuncRef]string)
		prof.bodies = make(map[string]disasm.FuncRef)
		for name, bodies := range lookup {
			if len(bodies) < 2 {
				continue
			}
			for _, b := range bodies {
				ref := disasm.FuncRef{Name: name, Entry: b.Addr}
				label := fmt.Sprintf("%s [%#x]", name, b.Addr)
				for len(lookup[label]) > 0 {
					label += "#"
				}
				prof.labels[ref], prof.bodies[label] = label, ref
			}
		}
		prof.aliases = make(map[string]string)
		frames = make(map[frame]resolved, len(p.Location))
	}

	// A recursive stack passes a call more than once; each sample counts
	// once for each.
	seenCalls := map[uint64]bool{}
	for id, s := range p.Sample {
		v := s.Value[value]
		prof.Total += v
		if len(s.Location) == 0 {
			continue
		}
		clear(seenCalls)
		stack := Stack{Value: v, Funcs: make([]string, len(s.Location))}
		for i, loc := range s.Location {
			key := frame{loc, i > 0}
			r, ok := frames[key]
			if !ok {
				r = resolved{physical(loc), uint64(int64(loc.Address) - shift)}
				if frames != nil {
					if key.caller && loc.Address != 0 && len(lookup[r.name]) > 0 {
						r.pc = callerPC(r.pc, lookup[r.name])
					} else if loc.Address != 0 && nameAt != nil && len(lookup[r.name]) == 0 {
						r.name, r.pc = prof.resolveName(r.name, r.pc, key.caller, nameAt)
					}
					if bodies := lookup[r.name]; loc.Address != 0 && len(bodies) > 1 {
						for _, b := range bodies {
							if r.pc-b.Addr < b.Size {
								r.name = prof.LabelFor(disasm.FuncRef{Name: r.name, Entry: b.Addr})
								break
							}
						}
					}
					frames[key] = r
				}
			}
			name, pc := r.name, r.pc
			// Preserve the frame even if there is no symbol or address.
			stack.Funcs[i] = cmp.Or(name, "[unknown]")
			if loc.Address == 0 {
				continue
			}
			sample := Sample{ID: id + 1, PC: pc, Value: v}
			if i == 0 {
				prof.Flat = append(prof.Flat, sample)
			} else if !seenCalls[pc] {
				seenCalls[pc] = true
				prof.Calls = append(prof.Calls, sample)
			}
		}
		prof.Stacks = append(prof.Stacks, stack)
	}
	prof.Funcs, prof.Edges = aggregate(prof.Stacks)
	byPC := func(a, b Sample) int { return cmp.Compare(a.PC, b.PC) }
	slices.SortFunc(prof.Flat, byPC)
	slices.SortFunc(prof.Calls, byPC)
	return prof, nil
}

// physical names the function the code at loc is in. Its lines list
// the functions inlined there first and that function last.
func physical(loc *profile.Location) string {
	if len(loc.Line) == 0 || loc.Line[len(loc.Line)-1].Function == nil {
		return ""
	}
	return loc.Line[len(loc.Line)-1].Function.Name
}

// Keep a PC already inside a matching body. Otherwise a return
// address immediately after the body belongs to its final byte.
func callerPC(pc uint64, bodies []Range) uint64 {
	for _, b := range bodies {
		if pc-b.Addr < b.Size {
			return pc
		}
	}
	return pc - 1
}

// A caller's return address can be the next function's entry. A local
// assembly symbol may match the qualified name on the preceding byte.
func (prof *Profile) resolveName(name string, pc uint64, caller bool, nameAt NameAt) (string, uint64) {
	if name == "" {
		return nameAt(pc), pc
	}
	for _, at := range []uint64{pc, pc - 1} {
		if at != pc && (!caller || pc == 0) {
			break
		}
		if n := nameAt(at); n == name || strings.HasSuffix(n, "."+name) {
			if prev, ok := prof.aliases[name]; ok && prev != n {
				prof.aliases[name] = "" // ambiguous without the original binary
			} else {
				prof.aliases[name] = n
			}
			return n, at
		}
	}
	return name, pc
}

// aggregate sums the samples of stacks per function and per call
// between two functions.
func aggregate(stacks []Stack) (map[string]FuncSamples, map[Edge]int64) {
	funcs, edges := map[string]FuncSamples{}, map[Edge]int64{}
	// A recursive stack passes a function or an edge more than once;
	// each sample counts once for each.
	seenFuncs, seenEdges := map[string]bool{}, map[Edge]bool{}
	var frames []string
	for _, s := range stacks {
		frames = frames[:0]
		for _, name := range s.Funcs {
			if name != "" {
				frames = append(frames, name)
			}
		}
		if len(frames) == 0 {
			continue
		}
		clear(seenFuncs)
		clear(seenEdges)
		f := funcs[frames[0]]
		f.Flat += s.Value
		funcs[frames[0]] = f
		for i, name := range frames {
			if !seenFuncs[name] {
				seenFuncs[name] = true
				f := funcs[name]
				f.Cum += s.Value
				funcs[name] = f
			}
			if i+1 < len(frames) {
				e := Edge{Caller: frames[i+1], Callee: name}
				if !seenEdges[e] {
					seenEdges[e] = true
					edges[e] += s.Value
				}
			}
		}
	}
	return funcs, edges
}

// Filter is p with only the samples whose stacks pass through focus,
// when it is set, and with the functions hide matches left out of the
// stacks, as pprof's focus and hide options do. Total stays, so shares
// are still of the whole profile. Flat and Calls are p's.
func (p *Profile) Filter(focus string, hide func(string) bool) *Profile {
	q := *p
	q.Stacks = nil
	for _, s := range p.Stacks {
		if focus != "" && !slices.Contains(s.Funcs, focus) {
			continue
		}
		if hide != nil {
			s.Funcs = slices.DeleteFunc(slices.Clone(s.Funcs), hide)
		}
		q.Stacks = append(q.Stacks, s)
	}
	q.Funcs, q.Edges = aggregate(q.Stacks)
	return &q
}

// Minus is p's functions and calls less base's, as pprof's -diff_base
// shows them, matched by name since base can come from another build.
// Total stays p's, so shares are of p.
func (p *Profile) Minus(base *Profile) (*Profile, error) {
	if base.Type != p.Type {
		return nil, fmt.Errorf("the base profile has %s, not %s", base.Type, p.Type)
	}
	q := *p
	q.labels, q.bodies = nil, nil
	q.Stacks = make([]Stack, 0, len(p.Stacks)+len(base.Stacks))
	appendStacks := func(src *Profile, sign int64, aliases map[string]string) {
		for _, s := range src.Stacks {
			if len(src.bodies) > 0 || len(aliases) > 0 {
				changed := false
				for k, label := range s.Funcs {
					name := src.Body(label).Name
					name = cmp.Or(aliases[name], name)
					if name != label {
						if !changed {
							s.Funcs = slices.Clone(s.Funcs)
							changed = true
						}
						s.Funcs[k] = name
					}
				}
			}
			s.Value *= sign
			q.Stacks = append(q.Stacks, s)
		}
	}
	appendStacks(p, 1, nil)
	appendStacks(base, -1, p.aliases)
	q.Funcs, q.Edges = aggregate(q.Stacks)
	q.Diff = true
	return &q, nil
}

// Each location must land in one of the bodies with its name. Keep
// disjoint intervals until the other locations resolve the ambiguity.
func profileShift(locs []*profile.Location, lookup Lookup, callerOnly map[*profile.Location]bool) (int64, bool) {
	type interval struct{ lo, hi int64 }
	possible := []interval{{math.MinInt64, math.MaxInt64}}
	var next []interval
	known := false
	for _, loc := range locs {
		name := physical(loc)
		if loc.Address == 0 || name == "" || len(lookup[name]) == 0 {
			continue
		}
		next = next[:0]
		for _, r := range lookup[name] {
			if r.Size == 0 {
				continue
			}
			hi := int64(loc.Address) - int64(r.Addr)
			lo := hi - int64(r.Size) + 1
			if callerOnly[loc] {
				lo--
			}
			for _, p := range possible {
				x := interval{max(lo, p.lo), min(hi, p.hi)}
				if x.lo <= x.hi {
					next = append(next, x)
				}
			}
		}
		if len(next) == 0 {
			return 0, false
		}
		known = true
		possible, next = next, possible
		if len(possible) > 1 {
			slices.SortFunc(possible, func(a, b interval) int { return cmp.Compare(a.lo, b.lo) })
			merged := possible[:1]
			for _, p := range possible[1:] {
				last := &merged[len(merged)-1]
				if p.lo <= last.hi {
					last.hi = max(last.hi, p.hi)
				} else {
					merged = append(merged, p)
				}
			}
			possible = merged
		}
	}
	if !known {
		return 0, false
	}
	// Prefer an exact match for a binary loaded at its linked address.
	for _, p := range possible {
		if p.lo <= 0 && 0 <= p.hi {
			return 0, true
		}
	}
	// Without a unique page-aligned slide the instruction is ambiguous.
	const page = 0x1000
	var shift int64
	found := false
	for _, p := range possible {
		s := (p.lo + page - 1) &^ (page - 1)
		if s < p.lo || s > p.hi {
			continue
		}
		if found || p.hi-s >= page {
			return 0, false
		}
		shift, found = s, true
	}
	return shift, found
}

// IsRuntime reports whether name is in the Go runtime, which Hide
// runtime leaves out so its time goes to the code that called it.
func IsRuntime(name string) bool {
	for _, prefix := range []string{"runtime.", "runtime/", "internal/runtime/"} {
		if strings.HasPrefix(name, prefix) {
			return true
		}
	}
	return false
}

package goobj_test

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/google/pprof/profile"

	"loov.dev/lensm/internal/analysis"
	"loov.dev/lensm/internal/asmhelp"
	"loov.dev/lensm/internal/cpucost"
	"loov.dev/lensm/internal/disasm"
	"loov.dev/lensm/internal/goobj"
)

// The compiler changes the instruction mix. Compare shares, and keep
// individual operand and alias regressions in the decoder tests.
func TestInstructionCoverage(t *testing.T) {
	arches := strings.Fields(os.Getenv("LENSM_COVERAGE"))
	if len(arches) == 0 {
		t.Skip("run make coverage to build the fixtures")
	}
	for _, arch := range arches {
		t.Run(arch, func(t *testing.T) {
			file, err := goobj.Load("../../tmp/testprog_" + arch + ".exe")
			if err != nil {
				t.Fatal(err)
			}
			defer file.Close()
			index, err := file.Index(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			entries := map[uint64]bool{}
			bodies := map[disasm.FuncRef]disasm.Func{}
			for _, fn := range file.Funcs() {
				bodies[disasm.Ref(fn)] = fn
				entries[disasm.Ref(fn).Entry] = true
			}
			// Count from native operands so missing effect decoders count as gaps too.
			var vector *regexp.Regexp
			switch arch {
			case "amd64", "386":
				vector = regexp.MustCompile(`(?i)%[xyz]mm[0-9]+|^vzero(all|upper)\b`)
			case "arm64":
				vector = regexp.MustCompile(`(?i)[ {,][vq][0-9]+\b`)
			}
			var vectors, diagrams int
			cpu := "ADL-P"
			if arch == "arm64" {
				cpu = cpucost.Firestorm
			}
			audit := os.Getenv("LENSM_AUDIT") != ""
			gaps := gapCounts{}
			var processors []cpuAudit
			if audit {
				processors = auditCPUs(arch)
			}
			var rows, goHelp, nativeHelp int
			var complete, links, targets int
			var forms, latencies int
			for pos, fn := range file.Funcs() {
				code, err := fn.Load(disasm.Options{})
				if err != nil {
					t.Fatalf("%s: %v", fn.Name(), err)
				}
				if code.Arch != arch {
					t.Fatalf("fixture is %s", code.Arch)
				}
				// The index skips display work. Check every function
				// against the complete decoder used for the listing.
				var marks [len(disasm.Marks)]int
				f := analysis.New(code)
				costs := f.Costs(cpu)
				inputs := f.Dependencies()
				if audit && disasm.SupportsEffects(arch) {
					checkInputs(t, code, inputs)
					for j := range processors {
						processors[j].count(t, f)
					}
				}
				for i, ix := range code.Insts {
					if ix.Text == "" {
						continue
					}
					rows++
					if vector != nil && vector.MatchString(ix.NativeText) {
						vectors++
						if flow := f.Instruction(i).LaneFlow(); len(flow.Outputs) > 0 {
							diagrams++
							checkLaneSources(t, ix.Text, flow)
						} else if audit {
							gaps.add("diagram", ix)
						}
					}
					for k, m := range disasm.Marks {
						if ix.CountedMarks()&m != 0 {
							marks[k]++
						}
					}
					for _, native := range []bool{false, true} {
						h, ok := asmhelp.ForDecoded(cpu, arch, ix, native)
						if ok && h.Description != "" && h.Note == "" {
							if native {
								nativeHelp++
							} else {
								goHelp++
							}
						} else if audit {
							if native {
								gaps.add("native help", ix)
							} else {
								gaps.add("Go help", ix)
							}
						}
					}
					if audit && disasm.SupportsEffects(arch) {
						if ix.Effects == nil {
							gaps.add("unknown effects", ix)
						} else if ix.Effects.Partial != "" {
							gaps.add("partial effects", ix)
						}
					}
					if e := ix.Effects; e != nil {
						if e.Partial == "" {
							complete++
						}
						if ix.Marks&disasm.MarkSpill != 0 && !e.Store || ix.Marks&disasm.MarkReload != 0 && !e.Load {
							t.Fatalf("%s: inconsistent stack access %s", fn.Name(), ix.Text)
						}
					}
					links += len(inputs[i])
					if m := costs[i]; m.Known {
						forms++
						if m.HasLatency {
							latencies++
						}
					}
					if ix.RefOffset != 0 {
						to := i + ix.RefOffset
						if to < 0 || to >= len(code.Insts) || code.Insts[to].Text == "" || code.Insts[to].PC != ix.RefPC {
							t.Fatalf("%s: bad jump %s", fn.Name(), ix.Text)
						}
					}
					if ix.Call == "" {
						continue
					}
					ref := ix.CallTarget()
					if !entries[ref.Entry] {
						continue
					} // References can also name data.
					if e := ix.Effects; e != nil &&
						(e.Flow == disasm.FlowCall || e.Flow == disasm.FlowJump || e.Flow == disasm.FlowBranch) &&
						ref != disasm.Ref(fn) && !slices.Contains(index.Callers[ref], disasm.Ref(fn)) {
						t.Fatalf("%s: missing caller for %s", fn.Name(), ix.Text)
					}
					targets++
					if disasm.Ref(disasm.Resolve(file, ref)) != ref {
						t.Fatalf("%s: wrong target for %s", fn.Name(), ix.Text)
					}
				}
				if got := index.Stats[pos].Marks; got != marks {
					t.Fatalf("%s: index marks %v, listing %v", fn.Name(), got, marks)
				}
			}
			if rows == 0 || targets == 0 {
				t.Fatal("empty fixture or no resolved calls")
			}
			for target, callers := range index.Callers {
				for _, caller := range callers {
					if bodies[caller] == nil || caller == target {
						t.Fatalf("invalid call %v -> %v", caller, target)
					}
				}
			}
			t.Logf("%d rows, %d targets", rows, targets)
			if vector != nil {
				if vectors == 0 || diagrams == 0 {
					t.Fatal("no vector diagrams")
				}
				t.Logf("vector diagrams %d/%d (%.1f%%)", diagrams, vectors, 100*float64(diagrams)/float64(vectors))
			}
			type floors struct{ help, effects, links, forms, latency float64 }
			min, ok := map[string]floors{
				"amd64":   {99.8, 99, 40, 99, 62},
				"386":     {99.8, 99, 55, 99, 72},
				"arm64":   {99.8, 99, 40, 94, 41},
				"arm":     {help: 95},
				"riscv64": {help: 99.9},
			}[arch]
			if !ok {
				t.Fatalf("no coverage expectations for %s", arch)
			}
			check := func(name string, n int, floor float64) {
				if floor == 0 {
					return
				}
				rate := 100 * float64(n) / float64(rows)
				t.Logf("%-14s %7d %7.2f per 100 rows", name, n, rate)
				if rate < floor {
					t.Errorf("%s %.2f below %.2f per 100 rows", name, rate, floor)
				}
			}
			check("Go help", goHelp, min.help)
			check("native help", nativeHelp, min.help)
			check("full effects", complete, min.effects)
			check("links", links, min.links)
			check(cpu+" forms", forms, min.forms)
			check("latencies", latencies, min.latency)
			if audit {
				gaps.report(t)
				for _, p := range processors {
					p.report(t, rows)
				}
			}
			if arch == "amd64" {
				checkAttribution(t, file)
			}
		})
	}
}

func checkLaneSources(t *testing.T, text string, f analysis.LaneFlow) {
	t.Helper()
	inputs := map[analysis.Lane]bool{}
	for _, g := range f.Inputs {
		for _, lane := range g.Lanes {
			inputs[lane] = true
		}
	}
	for _, g := range f.Outputs {
		if len(g.Lanes) == 0 || len(f.Results) > 0 && len(f.Results) != len(g.Lanes) {
			t.Fatalf("%s: incomplete diagram %+v", text, f)
		}
		for i, lane := range g.Lanes {
			sources := []analysis.Lane{lane}
			if len(f.Results) > 0 {
				sources = f.Results[i].Sources
			}
			for _, src := range sources {
				if !inputs[src] {
					t.Fatalf("%s: missing source %v in %+v", text, src, f)
				}
			}
		}
	}
}

// A fixed profile keeps sampling noise and host addresses out of CI.
func checkAttribution(t *testing.T, file *goobj.File) {
	t.Helper()
	fn := disasm.FindFunc(file, "main.dot")
	if fn == nil {
		t.Fatal("main.dot missing")
	}
	code, err := fn.Load(disasm.Options{})
	if err != nil {
		t.Fatal(err)
	}
	var ix disasm.Inst
	for _, row := range code.Insts {
		if row.Size > 1 && row.File != "" && row.Line > 0 {
			ix = row
			break
		}
	}
	if ix.Size == 0 {
		t.Fatal("missing multi-byte instruction with source")
	}
	symbol := &profile.Function{ID: 1, Name: fn.Name()}
	location := func(id, pc uint64) *profile.Location {
		return &profile.Location{ID: id, Address: pc, Line: []profile.Line{{Function: symbol, Line: int64(ix.Line)}}}
	}
	leaf, caller := location(1, ix.PC+uint64(ix.Size)-1), location(2, ix.PC)
	p := profile.Profile{SampleType: []*profile.ValueType{{Type: "samples", Unit: "count"}}, Function: []*profile.Function{symbol}, Location: []*profile.Location{leaf, caller},
		Sample: []*profile.Sample{{Location: []*profile.Location{leaf, caller}, Value: []int64{7}}, {Location: []*profile.Location{caller}, Value: []int64{3}}}}
	path := filepath.Join(t.TempDir(), "sample.pprof")
	out, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := p.Write(out); err != nil {
		t.Fatal(err)
	}
	if err := out.Close(); err != nil {
		t.Fatal(err)
	}
	prof, flat, err := analysis.LoadProfile(file.Funcs(), path, "")
	if err != nil {
		t.Fatal(err)
	}
	s := analysis.New(code).Samples(prof)
	var funcs, rows int64
	for _, v := range flat {
		funcs += v
	}
	for _, v := range s.Flat {
		rows += v
	}
	if line := s.Line(ix.File, ix.Line); prof.Total != 10 || funcs != 10 || rows != 10 || line != 10 {
		t.Fatalf("profile %d, functions %d, instructions %d, line %d", prof.Total, funcs, rows, line)
	}
}

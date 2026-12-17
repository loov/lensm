package main

import (
	"bufio"
	"encoding/xml"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"

	"loov.dev/lensm/internal/asmref"
)

// ParseX86File parses a uops.info instructions.xml and feeds every instruction
// into the builder, keyed by its base mnemonic (the asm attribute).
//
// uops.info is a benchmark dataset, not an ISA manual: there are no <syntax> or
// <description> elements. The usable "API" lives in attributes — summary (a
// human title, the brief) and string (the operand-form). The <operand> children
// supply read/write roles for SIMD decoding.
//
// Performance data is captured per operand form across every measured
// microarchitecture: for each <architecture> the first <measurement> yields
// uops, ports, throughput and worst-case latency. <IACA> estimate nodes are
// skipped in favour of the real measurements. The file is ~140MB, so this is a
// streaming token walk.
func ParseX86File(b *Builder, path string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()

	dec := xml.NewDecoder(bufio.NewReaderSize(f, 1<<20))
	var (
		cur      *x86Inst
		curArch  string
		took     bool // a measurement was already taken for curArch
		building bool // inside the measurement we are keeping
		m        asmref.ArchPerf
	)
	for {
		tok, err := dec.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return fmt.Errorf("%s: %w", path, err)
		}
		switch t := tok.(type) {
		case xml.StartElement:
			switch t.Name.Local {
			case "instruction":
				cur = &x86Inst{asm: attr(t, "asm"), summary: attr(t, "summary"), form: attr(t, "string")}
				vector := strings.Contains(cur.form, "XMM") || strings.Contains(cur.form, "YMM") || strings.Contains(cur.form, "ZMM")
				if attr(t, "mask") != "1" && (vector || attr(t, "category") == "KMASK") {
					cur.simd = attr(t, "iclass")
				}
			case "operand":
				if cur != nil && attr(t, "suppressed") != "1" {
					cur.visible = append(cur.visible, attr(t, "idx"))
				}
				if cur != nil && cur.simd != "" {
					cur.addOperand(t)
				}
			case "architecture":
				curArch, took = attr(t, "name"), false
			case "IACA":
				_ = dec.Skip() // estimate, not a measurement
			case "measurement":
				if cur == nil || curArch == "" || took {
					_ = dec.Skip()
					break
				}
				building = true
				m = asmref.ArchPerf{Arch: curArch}
				m.Metrics = *metrics(t, "", asmref.Metrics{})
				m.Same = metrics(t, "_same_reg", m.Metrics)
				m.Indexed = metrics(t, "_indexed", m.Metrics)
			case "latency":
				if building {
					normal := timing(t, "cycles")
					previous := m.Metrics
					m.Latency = asmref.Worst(m.Latency, normal)
					if normal != nil {
						start := attr(t, "start_op")
						for i, idx := range cur.visible {
							if idx != "" && idx == start {
								if m.Inputs == nil {
									m.Inputs = make([]*asmref.Timing, len(cur.visible))
								}
								m.Inputs[i] = asmref.Worst(m.Inputs[i], normal)
							}
						}
					}
					m.Base = asmref.Worst(m.Base, timing(t, "cycles_addr"))
					m.Index = asmref.Worst(m.Index, timing(t, "cycles_addr_index"))
					m.Memory = asmref.Worst(m.Memory, timing(t, "cycles_mem"))
					same := timing(t, "cycles_same_reg")
					if same != nil && m.Same == nil {
						m.Same = &previous
					}
					if m.Same != nil {
						if same == nil {
							same = normal
						}
						m.Same.Latency = asmref.Worst(m.Same.Latency, same)
					}
				}
			}
		case xml.EndElement:
			switch t.Name.Local {
			case "measurement":
				if building {
					cur.perf = append(cur.perf, m)
					building, took = false, true
				}
			case "instruction":
				if cur != nil {
					addX86(b, cur)
					if cur.simd != "" {
						b.simd[cur.simd] |= cur.role
					}
					cur = nil
				}
			}
		}
	}
	return nil
}

type x86Inst struct {
	simd    string
	role    destRole
	asm     string
	summary string
	form    string
	perf    []asmref.ArchPerf
	visible []string
}

func addX86(b *Builder, inst *x86Inst) {
	asm := strings.TrimSpace(inst.asm)
	// The asm attribute can carry a XED annotation: {load}/{store}/{disp32}
	// mark an encoding preference for an otherwise plain instruction (strip
	// it), while {evex}/{nf}/{vex} force an alternate re-encoding whose plain
	// form is measured separately (skip it).
	if strings.HasPrefix(asm, "{") {
		annotation, rest, ok := strings.Cut(asm[1:], "}")
		if !ok {
			return
		}
		switch strings.ToLower(annotation) {
		case "load", "store", "disp32":
			asm = strings.TrimSpace(rest)
		default:
			return
		}
	}
	mnemonic := strings.ToUpper(asm)
	if mnemonic == "" {
		return
	}
	form := strings.TrimSpace(inst.form)
	var syntax []string
	var variants []asmref.Variant
	if form != "" {
		syntax = []string{form}
		if len(inst.perf) > 0 {
			variants = []asmref.Variant{{Form: form, Perf: inst.perf}}
		}
	}
	// summary is the only human text; it serves as the brief.
	b.Add("x86", mnemonic, inst.summary, "", syntax, variants, nil)
}

func timing(t xml.StartElement, key string) *asmref.Timing {
	for _, name := range []string{key, "max_" + key} {
		if v := attr(t, name); v != "" {
			return &asmref.Timing{Cycles: atoi(v), Upper: attr(t, name+"_is_upper_bound") == "1"}
		}
	}
	return nil
}

func metrics(t xml.StartElement, suffix string, base asmref.Metrics) *asmref.Metrics {
	m := base
	u, p := attr(t, "uops"+suffix), strings.TrimSpace(attr(t, "ports"+suffix))
	if u != "" || suffix == "" {
		m.Uops, m.NoUops = atoi(u), u == ""
		if m.Uops != base.Uops {
			m.Ports = ""
		}
	}
	if p != "" {
		m.Ports = p
	}
	if suffix == "" {
		m.NoTP = true
	}
	for _, key := range []string{"TP_loop", "TP_unrolled", "TP"} {
		if v, err := strconv.ParseFloat(attr(t, key+suffix), 64); err == nil {
			m.TP, m.NoTP = v, false
			break
		}
	}
	if suffix != "" && m == base {
		return nil
	}
	return &m
}

func atoi(s string) int {
	n, _ := strconv.Atoi(strings.TrimSpace(s))
	return n
}

package app

import (
	"bytes"
	"context"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"

	"golang.org/x/perf/benchfmt"

	"loov.dev/lensm/internal/analysis"
	"loov.dev/lensm/internal/disasm"
	"loov.dev/lensm/internal/goobj"
	"loov.dev/lensm/internal/gui"
	"loov.dev/lensm/testdata"
)

var sumCases = [...]struct{ bench, fn string }{
	{"one", "sumInts"}, {"two", "sumPairs"}, {"four", "sumQuads"},
}

type loopComparison struct {
	model, host string
	cycles, ns  [len(sumCases)]float64
	partial     bool
}

func (c loopComparison) String() string {
	header := fmt.Sprintf("Model %s · Host %s · median of 3 runs", c.model, c.host)
	if c.partial {
		header += " · partial model"
	}
	lines := []string{header}
	for i, tc := range sumCases {
		lines = append(lines, fmt.Sprintf("%s · %.3g c/element (%.2f×) · %.3g ns/element (%.2f×)",
			gui.Plural(len(sumVariables[tc.fn]), "accumulator"), c.cycles[i], c.cycles[0]/c.cycles[i], c.ns[i], c.ns[0]/c.ns[i]))
	}
	return strings.Join(lines, "\n")
}

// Only the bundled benchmark runs. Analyze the exact host executable it used.
func benchmarkLoops(ctx context.Context, cpu, duration string) (loopComparison, error) {
	var c loopComparison
	dir, err := os.MkdirTemp("", "lensm-sums-")
	if err != nil {
		return c, err
	}
	defer os.RemoveAll(dir)
	for name, data := range map[string][]byte{"main.go": testdata.ExampleSource, "main_test.go": testdata.ExampleBenchmarks} {
		if err := os.WriteFile(filepath.Join(dir, name), data, 0600); err != nil {
			return c, err
		}
	}
	path := filepath.Join(dir, "sums.test.exe")
	build := exec.CommandContext(ctx, "go", "test", "-c", "-o", path, "main.go", "main_test.go")
	build.Dir = dir
	build.Env = append(os.Environ(), "GOOS="+runtime.GOOS, "GOARCH="+runtime.GOARCH, "CGO_ENABLED=0", "GOWORK=off", "GOFLAGS=", "GOTOOLCHAIN=local")
	if out, err := build.CombinedOutput(); err != nil {
		return c, fmt.Errorf("building benchmarks: %w\n%s", err, out)
	}
	run := exec.CommandContext(ctx, path, "-test.run=^TestAccumulatorSums$", "-test.bench=^BenchmarkAccumulators$", "-test.benchtime="+duration, "-test.count=3")
	run.Dir = dir
	out, err := run.CombinedOutput()
	if err != nil {
		return c, fmt.Errorf("running benchmarks: %w\n%s", err, out)
	}
	if err := c.readTimes(out); err != nil {
		return c, err
	}
	file, err := goobj.Load(path)
	if err != nil {
		return c, err
	}
	defer file.Close()
	for i, tc := range sumCases {
		fn := disasm.FindFunc(file, "command-line-arguments."+tc.fn)
		if fn == nil {
			return c, fmt.Errorf("missing benchmark function %s", tc.fn)
		}
		code, err := fn.Load(disasm.Options{})
		if err != nil {
			return c, err
		}
		f := analysis.New(code)
		if len(f.Loops()) == 0 {
			return c, fmt.Errorf("no loop in %s", tc.fn)
		}
		s := f.LoopStats(cpu, f.Loops()[0])
		n := 0
		for _, v := range s.Carried {
			if v.Role == analysis.LoopAccumulator {
				n++
			}
		}
		if n != len(sumVariables[tc.fn]) || s.Throughput.Cycles() <= 0 {
			return c, fmt.Errorf("cannot estimate the %s loop on %s", tc.fn, cpu)
		}
		c.model = s.Throughput.CPU
		c.partial = c.partial || s.Throughput.Incomplete
		c.cycles[i] = s.Throughput.Cycles() / float64(n)
	}
	return c, nil
}

func (c *loopComparison) readTimes(data []byte) error {
	samples := map[string][]float64{}
	r := benchfmt.NewReader(bytes.NewReader(data), "accumulators")
	for r.Scan() {
		switch b := r.Result().(type) {
		case *benchfmt.SyntaxError:
			return b
		case *benchfmt.Result:
			name, _, _ := strings.Cut(b.Name.String(), "-")
			sec, _ := b.Value("sec/op")
			n, _ := b.Value("elements/op")
			ns := sec * 1e9 / n
			if !(ns > 0) || math.IsInf(ns, 0) || n <= 0 {
				return fmt.Errorf("invalid timing for %s", name)
			}
			c.host = b.GetConfig("cpu")
			samples[name] = append(samples[name], ns)
		}
	}
	if err := r.Err(); err != nil {
		return err
	}
	if c.host == "" {
		c.host = runtime.GOOS + "/" + runtime.GOARCH
	}
	for i, tc := range sumCases {
		runs := samples["Accumulators/"+tc.bench]
		if len(runs) != 3 {
			return fmt.Errorf("expected three runs for %s, got %d", tc.fn, len(runs))
		}
		slices.Sort(runs)
		c.ns[i] = runs[1]
	}
	return nil
}

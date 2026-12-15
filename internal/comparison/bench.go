package comparison

import (
	"fmt"
	"io"
	"math"
	"path/filepath"
	"slices"

	"gioui.org/layout"
	"gioui.org/widget"
	"golang.org/x/perf/benchfmt"

	"loov.dev/lensm/internal/gui"
)

type BenchmarkSet struct {
	file    string
	medians map[string]float64
}

// Keep each sub-benchmark and GOMAXPROCS suffix separate. The Go
// benchmark reader normalizes ns/op and similar units to sec/op.
func ReadBenchmarks(r io.Reader, path string) (BenchmarkSet, error) {
	samples := map[string][]float64{}
	reader := benchfmt.NewReader(r, path)
	for reader.Scan() {
		switch rec := reader.Result().(type) {
		case *benchfmt.SyntaxError:
			return BenchmarkSet{}, rec
		case *benchfmt.Result:
			value, ok := rec.Value("sec/op")
			ns := value * 1e9
			if !ok || ns <= 0 || math.IsNaN(ns) || math.IsInf(ns, 0) {
				continue
			}
			name := "Benchmark" + rec.Name.String()
			if pkg := rec.GetConfig("pkg"); pkg != "" {
				name = pkg + "." + name
			}
			// One file can contain runs from multiple machines. Include
			// the environment in both the median key and its display.
			for _, key := range []string{"goos", "goarch", "cpu"} {
				if v := rec.GetConfig(key); v != "" {
					name += "  " + key + "=" + v
				}
			}
			samples[name] = append(samples[name], ns)
		}
	}
	if err := reader.Err(); err != nil {
		return BenchmarkSet{}, err
	}
	if len(samples) == 0 {
		return BenchmarkSet{}, fmt.Errorf("%s has no positive benchmark times", filepath.Base(path))
	}
	set := BenchmarkSet{file: filepath.Base(path), medians: map[string]float64{}}
	for name, values := range samples {
		slices.Sort(values)
		l, r := values[(len(values)-1)/2], values[len(values)/2]
		set.medians[name] = l + (r-l)/2
	}
	return set, nil
}

type benchmarkView struct {
	before, after               BenchmarkSet
	openBefore, openAfter, next widget.Clickable
	matches                     []string
	current                     int
	err                         error
}

// Timings imported for the open binary expire on the next build.
func (b *benchmarkView) ClearAfter() {
	b.after, b.matches, b.current, b.err = BenchmarkSet{}, nil, 0, nil
}

func (b *benchmarkView) Set(before bool, set BenchmarkSet, err error) {
	b.err = err
	if err != nil || set.file == "" {
		return
	}
	if before {
		b.before = set
	} else {
		b.after = set
	}
	b.current = 0
	b.matches = nil
	for name := range b.before.medians {
		if _, ok := b.after.medians[name]; ok {
			b.matches = append(b.matches, name)
		}
	}
	slices.Sort(b.matches)
}

func (b *benchmarkView) summary() string {
	if b.err != nil {
		return b.err.Error()
	}
	if b.before.file == "" && b.after.file == "" {
		return "Go benchmarks"
	}
	files := b.before.file + " → " + b.after.file
	if b.before.file == "" {
		return "After   " + b.after.file
	}
	if b.after.file == "" {
		return "Before   " + b.before.file
	}
	if len(b.matches) == 0 {
		return files + "   ·   No matching benchmarks"
	}
	name := b.matches[b.current]
	before, after := b.before.medians[name], b.after.medians[name]
	return fmt.Sprintf("%s   ·   %s\nMedian %.5g → %.5g ns/op   (%+.1f%%)", files, name, before, after, 100*(after/before-1))
}

func (b *benchmarkView) layout(gtx layout.Context, th *gui.Theme, pick func(before bool)) layout.Dimensions {
	for b.openBefore.Clicked(gtx) {
		pick(true)
	}
	for b.openAfter.Clicked(gtx) {
		pick(false)
	}
	for b.next.Clicked(gtx) {
		if len(b.matches) > 0 {
			b.current = (b.current + 1) % len(b.matches)
		}
	}
	button := func(click *widget.Clickable, text string) layout.FlexChild {
		return layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Left: 6}.Layout(gtx, gui.Button{Theme: th, Clickable: click, Text: text}.Layout)
		})
	}
	return layout.Inset{Left: 14, Right: 14, Bottom: 6}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		children := []layout.FlexChild{
			layout.Flexed(1, th.Label(b.summary(), 0.9).Layout),
			button(&b.openBefore, "Before…"),
			button(&b.openAfter, "After…"),
		}
		if n := len(b.matches); n > 1 {
			children = append(children, button(&b.next, fmt.Sprintf("Next  %d/%d", b.current+1, n)))
		}
		return layout.Flex{Alignment: layout.Middle}.Layout(gtx, children...)
	})
}

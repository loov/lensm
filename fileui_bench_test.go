package main

import (
	"strings"
	"testing"
)

func TestBenchmarkComparison(t *testing.T) {
	var b benchmarkView
	load := func(kind pickKind, data string) {
		set, err := readBenchmarks(strings.NewReader(data), "test.txt")
		if err != nil {
			t.Fatal(err)
		}
		b.set(pickerResult{kind: kind, ok: true, bench: set})
	}
	load(pickBefore, "pkg: p\nBenchmarkDot-2 100 8 ns/op\nBenchmarkDot-2 100 12 ns/op\nBenchmarkDot-4 100 20 ns/op\n")
	load(pickAfter, "pkg: p\nBenchmarkDot-2 100 9 ns/op\nBenchmarkDot-2 100 5 ns/op\nBenchmarkDot-2 100 8 ns/op\n")
	if got := b.summary(); len(b.matches) != 1 || !strings.Contains(got, "10 → 8 ns/op   (-20.0%)") {
		t.Errorf("got %q", got)
	}
	b.clearAfter()
	if len(b.matches) != 0 || b.before.file == "" || b.after.file != "" {
		t.Fatal("reload should retain only baseline measurements")
	}
	load(pickAfter, "pkg: q\nBenchmarkDot-2 100 20 ns/op\n")
	if len(b.matches) != 0 {
		t.Fatal("matched a different package")
	}
	for _, input := range []string{"", "BenchmarkDot 2 0 ns/op", "BenchmarkDot 1 NaN ns/op", "BenchmarkDot 10 1 B/op", "BenchmarkDot broken"} {
		if _, err := readBenchmarks(strings.NewReader(input), "bad"); err == nil {
			t.Errorf("accepted %q", input)
		}
	}
}

func TestBenchmarkEnvironmentsStaySeparate(t *testing.T) {
	const result = "BenchmarkDot-8 1 10 ns/op\n"
	for _, key := range []string{"goarch", "goos", "cpu"} {
		t.Run(key, func(t *testing.T) {
			first := key + ": a\n" + result
			second := key + ": b\nBenchmarkDot-8 1 100 ns/op\n"
			before, err := readBenchmarks(strings.NewReader(first+second), "before.txt")
			if err != nil {
				t.Fatal(err)
			}
			after, err := readBenchmarks(strings.NewReader(first), "after.txt")
			if err != nil {
				t.Fatal(err)
			}
			b := benchmarkView{before: before}
			b.set(pickerResult{kind: pickAfter, ok: true, bench: after})
			if len(before.medians) != 2 || len(b.matches) != 1 || !strings.Contains(b.summary(), "10 → 10 ns/op") {
				t.Fatal(b.summary())
			}
		})
	}
}

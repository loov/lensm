package main

import "testing"

// Run the same functions as the standalone fixture long enough for the
// CPU profiler to sample their instructions. Use -bench to isolate one.
func BenchmarkDot(b *testing.B) {
	var x, y [1024]float64
	for i := range x {
		x[i] = float64(i + 1)
		y[i] = 1 / x[i]
	}
	for b.Loop() {
		dot(x[:], y[:])
	}
}

func BenchmarkMat4Mul(b *testing.B) {
	var x, y [16]float64
	for i := range x {
		x[i] = float64(i)
		y[i] = float64(15 - i)
	}
	for b.Loop() {
		mat4Mul(&x, &y)
	}
}

func BenchmarkPopcountAll(b *testing.B) {
	var words [1024]uint64
	for i := range words {
		words[i] = uint64(i+1) * 0x9e3779b97f4a7c15
	}
	for b.Loop() {
		popcountAll(words[:])
	}
}

func BenchmarkCollatzSteps(b *testing.B) {
	for b.Loop() {
		for n := 1; n <= 256; n++ {
			collatzSteps(n)
		}
	}
}

func TestNewBox(t *testing.T) {
	newBox(3)
	first := boxed
	newBox(7)
	if *first != 3 || *boxed != 7 {
		t.Fatal("each call must preserve its own value")
	}
}

func TestAccumulatorSums(t *testing.T) {
	xs := []int{3, -1, 4, 1, 5, -9, 2, 6, 5, 3, -5}
	for n := 0; n <= len(xs); n++ {
		part := xs[:n]
		want := sumInts(part)
		if a, b := sumPairs(part), sumQuads(part); a != want || b != want {
			t.Errorf("length %d: pairs %d, quads %d, want %d", n, a, b, want)
		}
	}
}

func BenchmarkAccumulators(b *testing.B) {
	var xs [1024]int
	for i := range xs {
		xs[i] = i + 1
	}
	for _, tc := range []struct {
		name string
		sum  func([]int) int
	}{{"one", sumInts}, {"two", sumPairs}, {"four", sumQuads}} {
		b.Run(tc.name, func(b *testing.B) {
			for b.Loop() {
				tc.sum(xs[:])
			}
			b.ReportMetric(float64(len(xs)), "elements/op")
		})
	}
}

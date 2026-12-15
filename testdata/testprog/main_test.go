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

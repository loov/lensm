// Command testprog is a small dependency-free fixture for exercising the
// disassembler and code view by hand or from tests. It cross-compiles to any
// Go target, e.g.:
//
//	GOOS=linux GOARCH=amd64 go build -o testprog_amd64.exe ./testdata/testprog
//	GOOS=linux GOARCH=arm64 go build -o testprog_arm64.exe ./testdata/testprog
//
// The functions are noinline and their results printed, so each survives as a
// distinct symbol with a varied instruction mix: integer and floating-point
// arithmetic, memory traffic, bit tricks, branches, and calls.
package main

import (
	"math"
	"math/bits"
)

//go:noinline
func sumInts(xs []int) int {
	total := 0
	for _, x := range xs {
		total += x
	}
	return total
}

//go:noinline
func dot(a, b []float64) float64 {
	total := 0.0
	for i := range a {
		total += a[i] * b[i]
	}
	return total
}

//go:noinline
func popcountAll(xs []uint64) int {
	total := 0
	for _, x := range xs {
		total += bits.OnesCount64(x)
	}
	return total
}

//go:noinline
func collatzSteps(n int) int {
	steps := 0
	for n != 1 {
		if n%2 == 0 {
			n /= 2
		} else {
			n = 3*n + 1
		}
		steps++
	}
	return steps
}

//go:noinline
func mat4Mul(a, b *[16]float64) [16]float64 {
	var out [16]float64
	for row := range 4 {
		for col := range 4 {
			for k := range 4 {
				out[row*4+col] += a[row*4+k] * b[k*4+col]
			}
		}
	}
	return out
}

//go:noinline
func normalize(v []float64) {
	length := 0.0
	for _, x := range v {
		length += x * x
	}
	length = math.Sqrt(length)
	for i := range v {
		v[i] /= length
	}
}

// boxed is a package level pointer, so the value newBox allocates
// escapes to the heap.
var boxed *int

//go:noinline
func newBox(n int) {
	boxed = &n
}

func main() {
	ints := []int{3, 1, 4, 1, 5, 9, 2, 6}
	floats := []float64{2.7, 1.8, 2.8, 1.8}
	words := []uint64{0xdeadbeef, 0xcafebabe, 0x0ddba11}

	var a, b [16]float64
	for i := range a {
		a[i] = float64(i)
		b[i] = float64(15 - i)
	}
	m := mat4Mul(&a, &b)
	normalize(floats)
	newBox(len(ints))

	println(sumInts(ints), dot(floats, floats), popcountAll(words), collatzSteps(27), m[5])
	println(tens(words[0]), weighted(1, 2, 3), sumPairs(ints), sumQuads(ints), inlineSquare(7))
	println(sliceParts(ints))
}

//go:noinline
func timesFive(x int) int {
	return x * 5
}

//go:noinline
func tens(x uint64) uint64 {
	return x / 10
}

//go:noinline
func sliceParts(a []int) (int, int, int) {
	return a[0], len(a), cap(a)
}

//go:noinline
func weighted(x, y, z int) int {
	return x + 2*y + 4*z
}

//go:noinline
func sumPairs(xs []int) int {
	a, b := 0, 0
	i := 0
	for ; i < len(xs)-1; i += 2 {
		a += xs[i]
		b += xs[i+1]
	}
	if i < len(xs) {
		a += xs[i]
	}
	return a + b
}

//go:noinline
func sumQuads(xs []int) int {
	a, b := 0, 0
	c, d := 0, 0
	i := 0
	for ; i < len(xs)-3; i += 4 {
		a += xs[i]
		b += xs[i+1]
		c += xs[i+2]
		d += xs[i+3]
	}
	for ; i < len(xs); i++ {
		a += xs[i]
	}
	return (a + b) + (c + d)
}

func square(x int) int { return x * x }

//go:noinline
func inlineSquare(x int) int {
	return square(x) + timesFive(x)
}

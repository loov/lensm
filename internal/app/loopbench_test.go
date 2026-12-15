package app

import (
	"fmt"
	"math"
	"os"
	"strings"
	"testing"
)

func TestLoopTimes(t *testing.T) {
	var out strings.Builder
	out.WriteString("cpu: Test CPU\n")
	for i, tc := range sumCases {
		for _, n := range []int{4, 2, 100} {
			fmt.Fprintf(&out, "BenchmarkAccumulators/%s-12  10  %d ns/op  4 elements/op\n", tc.bench, n*(i+1))
		}
	}
	var c loopComparison
	if err := c.readTimes([]byte(out.String())); err != nil || c.host != "Test CPU" || c.ns[0] != 1 || c.ns[1] != 2 || math.Abs(c.ns[2]-3) > 1e-9 {
		t.Fatal(err, c.ns, c.host)
	}
	if err := c.readTimes(nil); err == nil {
		t.Fatal("missing samples accepted")
	}
}

func TestValidateLoops(t *testing.T) {
	duration := os.Getenv("LENSM_LOOP_TIME")
	if duration == "" || testing.Short() {
		t.Skip("run make validate/loops")
	}
	c, err := benchmarkLoops(t.Context(), os.Getenv("LENSM_LOOP_CPU"), duration)
	if err != nil {
		t.Fatal(err)
	}
	t.Log("\n" + c.String())
}

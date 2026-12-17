package app

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"loov.dev/lensm/internal/analysis"
	"loov.dev/lensm/internal/disasm"
	"loov.dev/lensm/internal/gobuild"
	"loov.dev/lensm/internal/goobj"
	"loov.dev/lensm/internal/sidebar"
	"loov.dev/lensm/testdata"
)

var sumVariables = map[string][]string{
	"sumInts":  {"total"},
	"sumPairs": {"a", "b"},
	"sumQuads": {"a", "b", "c", "d"},
}

var examples = []struct{ name, title, guide string }{
	{"timesFive", "Multiply by five", "Try x = 7. A scaled addition computes 7 + 4×7 = 35. Look for an address calculation on amd64 or a shifted operand on arm64. Neither needs a memory read."},
	{"tens", "Divide by ten", "Look for a large constant and the high half of a product. Multiplying by a scaled reciprocal and shifting can give the exact integer quotient without a divide instruction."},
	{"weighted", "Arguments and results", "Trace the three incoming registers through the scaled additions. Which register carries the result back to the caller? Try x = 1, y = 2 and z = 3. The answer is 17."},
	{"sliceParts", "Inside a slice", "A slice carries a pointer, a length and a capacity. Find the check for an empty slice and the load through the pointer. The length and capacity are already available."},
	{"sumInts", "One accumulator", "Sum the integers 1 through 8. Each addition needs the previous total, so all eight additions form one chain. Follow the backward jump to see where the next pass starts."},
	{"sumPairs", "Two accumulators", "Sum 1 through 8 in pairs. One sum takes the odd numbers and the other takes the even numbers. Their additions can overlap. Find the final addition that combines 16 and 20 into 36."},
	{"sumQuads", "Four accumulators", "Sum 1 through 8 in two passes of four integers each. Find the four independent updates and the final additions that combine 6, 8, 10 and 12 into 36. The short loop handles leftovers."},
	{"dot", "Bounds checks", "The loop stays inside a, but b might be shorter. Follow the branch to the panic call. Compare with One accumulator, where the loop itself guarantees a valid index."},
	{"inlineSquare", "Inlining and calls", "Look for a multiply from square and a call to timesFive. The compiler can inline square, while a noinline directive keeps timesFive separate. Which values must survive the call?"},
	{"popcountAll", "Counting bits", "Count the set bits in 13 (1101). The answer is three. Look for a dedicated instruction, vector byte counts or a fallback call. Switch architectures to compare."},
	{"collatzSteps", "Odd and even", "Follow the low bit of n to the choice between halving and multiplying by three plus one. The compiler may use a conditional select instead of branching."},
	{"normalize", "Floating point", "Find the square root between the two loops. Then find the division that uses that same length for every element. Which work happens only once?"},
	{"newBox", "Escaping to the heap", "The global pointer must stay valid after the function returns. Look for the allocation and the conditional write barrier that helps the garbage collector track the new pointer."},
}

// Both the listings and the host benchmark build bundled sources.
// Empty GOFLAGS alone still picks up flags saved by go env -w.
func exampleBuild(ctx context.Context, dir, osName, arch string, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, "go", args...)
	cmd.Dir = dir
	// A killed go process can leave its work directory and child pipes open.
	cmd.WaitDelay = time.Second
	cmd.Env = append(cmd.Environ(), "GOTMPDIR="+dir, "GOOS="+osName, "GOARCH="+arch,
		"CGO_ENABLED=0", "GOWORK=off", "GOENV=off", "GOFLAGS=", "GOTOOLCHAIN=local")
	return cmd
}

// buildExamples retains only the listings. The examples never run.
func buildExamples(ctx context.Context, arch string) ([]*disasm.Code, error) {
	dir, err := gobuild.TempDir("lensm-examples-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	if err := os.WriteFile(filepath.Join(dir, "main.go"), testdata.ExampleSource, 0600); err != nil {
		return nil, err
	}
	cmd := exampleBuild(ctx, dir, "linux", arch, "build", "-o", "examples", "main.go")
	if out, err := cmd.CombinedOutput(); err != nil {
		return nil, fmt.Errorf("building examples requires Go on PATH (%w)\n%s", err, out)
	}
	file, err := goobj.Load(filepath.Join(dir, "examples"))
	if err != nil {
		return nil, err
	}
	defer file.Close()
	listings := make([]*disasm.Code, len(examples))
	for i, example := range examples {
		fn := disasm.FindFunc(file, "main."+example.name)
		if fn == nil {
			return nil, fmt.Errorf("missing example %s", example.name)
		}
		code, err := fn.Load(disasm.Options{Context: 2})
		if err != nil {
			return nil, err
		}
		// Hide the temporary build directory in source headers.
		code.File = filepath.Base(code.File)
		for j := range code.Source {
			code.Source[j].File = filepath.Base(code.Source[j].File)
		}
		for j := range code.Insts {
			if file := code.Insts[j].File; file != "" {
				code.Insts[j].File = filepath.Base(file)
			}
		}
		listings[i] = code
	}
	return listings, nil
}

// Match updates by source line once when opening an example. Register
// allocation and instruction order can differ between architectures.
func exampleSums(f *analysis.Function, cpu string, names []string) []sidebar.Accumulator {
	if len(names) == 0 || len(f.Loops()) == 0 {
		return nil
	}
	span := f.Loops()[0]
	lines := strings.Split(string(testdata.ExampleSource), "\n")
	sums := make([]sidebar.Accumulator, len(names))
	for j, v := range f.LoopStats(cpu, span).Carried {
		if v.Role != analysis.LoopAccumulator {
			continue
		}
		ix := f.Code().Insts[span.From+v.Writer]
		if ix.File != "main.go" || ix.Line <= 0 || ix.Line > len(lines) {
			return nil
		}
		lhs, _, ok := strings.Cut(lines[ix.Line-1], "+=")
		i := slices.Index(names, strings.TrimSpace(lhs))
		if !ok || i < 0 || sums[i].Name != "" {
			return nil
		}
		flow, total := "0", 0
		for x := i + 1; x <= 8; x += len(names) {
			total += x
			flow += " → " + strconv.Itoa(total)
		}
		sums[i] = sidebar.Accumulator{Value: j, Name: names[i], Flow: flow}
	}
	for _, s := range sums {
		if s.Name == "" {
			return nil
		}
	}
	return sums
}

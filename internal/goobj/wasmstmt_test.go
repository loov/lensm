package goobj

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/eliben/watgo"

	"loov.dev/lensm/internal/disasm"
)

// TestWasmStatements checks the statements spelled for $f in small
// modules, leaving out the rows without one.
func TestWasmStatements(t *testing.T) {
	tests := []struct {
		name   string
		module string
		want   []string
	}{{
		name:   "nested unary minus",
		module: `(func $f (param f32) (result f32) local.get 0 f32.neg f32.neg)`,
		want:   []string{"return -(-p0)"},
	}, {
		name: "precedence",
		module: `(func $f (param i32 i32) (result i32)
			local.get 0 local.get 1 local.get 0 i32.sub i32.sub
			local.get 0 local.get 1 i32.add i32.const 2 i32.mul
			i32.mul)`,
		want: []string{"return (p0 - (p1 - p0)) * ((p0 + p1) * 2)"},
	}, {
		name: "and and shift inside arithmetic",
		module: `(func $f (param i32) (result i32)
			local.get 0 i32.const 3 i32.and i32.const 1 i32.sub
			local.get 0 i32.const 2 i32.shl
			i32.add)`,
		want: []string{"return (p0 & 3) - 1 + (p0 << 2)"},
	}, {
		name: "unsigned and negated comparisons",
		module: `(func $f (param i32 i32) (result i32)
			local.get 0 local.get 1 i32.lt_u i32.eqz)`,
		want: []string{"return p0 >=u p1"},
	}, {
		name: "a float comparison is not turned around",
		module: `(func $f (param f64) (result i32)
			local.get 0 local.get 0 f64.lt i32.eqz)`,
		want: []string{"return (p0 < p0) == 0"},
	}, {
		name: "widened comparison and wrapped extension",
		module: `(func $f (param i32) (result i32)
			local.get 0 i32.eqz i64.extend_i32_u i64.eqz
			local.get 0 i64.extend_i32_u i32.wrap_i64
			i32.add)`,
		want: []string{"return (p0 != 0) + p0"},
	}, {
		name:   "return discards earlier stack values",
		module: `(func $f (param i32) (result i32) i32.const 9 local.get 0 return)`,
		want:   []string{"return p0"},
	}, {
		name: "return keeps a discarded call",
		module: `(func $g (result i32) i32.const 5)
		(func $f (result i32) call $g i32.const 7 return)`,
		want: []string{"t1 = g()", "return 7"},
	}, {
		name: "return keeps a discarded division",
		module: `(func $f (param i32) (result i32)
			i32.const 9 local.get 0 i32.div_s i32.const 7 return)`,
		want: []string{"t1 = 9 / p0", "return 7"},
	}, {
		name: "drop keeps a remainder and a load",
		module: `(memory 1) (func $f (param i32)
			i32.const 9 local.get 0 i32.rem_s drop local.get 0 i32.load drop)`,
		want: []string{"9 % p0", "i32[p0]"},
	}, {
		name: "a conditional branch evaluates its value even when not taken",
		module: `(func $f (param i32) (result i32)
			(block (result i32) i32.const 9 local.get 0 i32.div_s
			local.get 0 br_if 0 drop i32.const 7))`,
		want: []string{"block L1 {", "t1 = 9 / p0", "if (p0) { L1 = t1; break L1 }", "L1 = 7; } return L1"},
	}, {
		name: "select runs the call even when the other value wins",
		module: `(func $g (result i32) i32.const 5)
		(func $f (param i32) (result i32) call $g i32.const 7 local.get 0 select)`,
		want: []string{"t1 = g()", "return p0 ? t1 : 7"},
	}, {
		name: "select evaluates a division before choosing its result",
		module: `(func $f (param i32) (result i32)
			i32.const 5 local.get 0 i32.div_s i32.const 7 local.get 0 select)`,
		want: []string{"t1 = 5 / p0", "return p0 ? t1 : 7"},
	}, {
		name: "select",
		module: `(func $f (param i32 i32) (result i32)
			local.get 0 local.get 1 local.get 0 i32.eqz select)`,
		want: []string{"return p0 == 0 ? p0 : p1"},
	}, {
		name: "a value read before its local changes",
		module: `(func $f (param i32 i32) (result i32)
			local.get 1 local.get 0 local.set 1 local.get 1 i32.add)`,
		want: []string{"t1 = p1", "p1 = p0", "return t1 + p1"},
	}, {
		name: "a load before a store",
		module: `(memory 1)
		(func $f (param i32) (result i32)
			local.get 0 i32.load offset=4
			local.get 0 i32.const 1 i32.store8
			local.get 0 i32.load8_u i32.add)`,
		want: []string{"t1 = i32[p0 + 4]", "i8[p0] = 1", "return t1 + u8[p0]"},
	}, {
		name: "a call before what reads after it",
		module: `(global (mut i32) (i32.const 0))
		(func $g (result i32) global.get 0 i32.const 1 i32.add global.set 0 i32.const 5)
		(func $f (result i32) call $g global.get 0 i32.add)`,
		want: []string{"t1 = g()", "return t1 + g0"},
	}, {
		name: "a dropped call shows, a dropped constant doesn't",
		module: `(func $g (result i32) i32.const 5)
		(func $f call $g drop i32.const 1 drop)`,
		want: []string{"g()"},
	}, {
		name: "a block's value",
		module: `(func $f (param i32) (result i32)
			(block (result i32) i32.const 1 local.get 0 br_if 0 drop i32.const 2))`,
		want: []string{"block L1 {", "if (p0) { L1 = 1; break L1 }", "L1 = 2; } return L1"},
	}, {
		name: "a loop temporary skips the parameter name",
		module: `(func $f (param $t1 i32) (result i32) i32.const 9
			(loop (param i32) (result i32)
			i32.const 1 i32.sub local.get 0 i32.add local.get 0 br_if 0))`,
		want: []string{"loop L1(t2 = 9) {", "if (t1) continue L1(t2 - 1 + t1)", "L1 = t2 - 1 + t1; } return L1"},
	}, {
		name: "a loop counts down using its next parameter",
		module: `(func $f (param i32) (result i32) i32.const 9
			(loop (param i32) (result i32)
			i32.const 1 i32.sub local.tee 0 local.get 0 br_if 0))`,
		want: []string{"loop L1(t1 = 9) {", "p0 = t1 - 1", "if (p0) continue L1(p0)", "L1 = p0; } return L1"},
	}, {
		name:   "unreachable loop branch has no argument on the stack",
		module: `(func $f i32.const 1 (loop (param i32) unreachable br 0))`,
		want:   []string{"loop L1(t1 = 1) {", "unreachable", "continue L1(?)", "}"},
	}, {
		name: "a loop takes two values and leaves none",
		module: `(func $f i32.const 1 i32.const 2
			(loop (param i32 i32) drop drop i32.const 3 i32.const 4 br 0))`,
		want: []string{"loop L1(t1 = 1, t2 = 2) {", "continue L1(3, 4)", "}"},
	}, {
		name: "loop",
		module: `(func $f (param i32) (result i32) (local i32)
			(loop
				local.get 1 local.get 0 i32.add local.set 1
				local.get 0 i32.const 1 i32.sub local.tee 0
				br_if 0)
			local.get 1)`,
		want: []string{"loop L1 {", "l1 = l1 + p0", "p0 = p0 - 1", "if (p0) continue L1", "}", "return l1"},
	}, {
		name: "switch",
		module: `(func $f (param i32) (result i32)
			(block (block (block local.get 0 br_table 0 1 2)
				i32.const 10 return)
				i32.const 20 return)
			i32.const 30)`,
		want: []string{"switch (p0)", "case 0:", "return 10", "case 1:", "return 20", "default:", "return 30"},
	}, {
		name: "goto case",
		module: `(func $f (param i32) (result i32)
			(loop (block (block local.get 0 br_table 0 1 1)
				i32.const 1 local.set 0 br 1)
				i32.const 7 return)
			i32.const 0)`,
		// Outside Go the selector may be read again, so its write shows.
		want: []string{"loop L1 {", "switch (p0)", "case 0:", "p0 = 1", "goto case 1", "case 1, default:", "return 7", "}", "return 0"},
	}, {
		name: "goto a value past the table",
		module: `(func $f (param i32) (result i32)
			(loop (block (block local.get 0 br_table 0 1)
				i32.const 5 local.set 0 br 1)
				i32.const 7 return)
			i32.const 0)`,
		want: []string{"loop L1 {", "switch (p0)", "case 0:", "p0 = 5", "goto default", "default:", "return 7", "}", "return 0"},
	}, {
		name: "a trap in a block keeps the values before it",
		module: `(func $f (param i32 i32) (result i32)
			local.get 0 local.get 1 (if (then unreachable)) i32.const 1 i32.add)`,
		want: []string{"if (p1) {", "unreachable", "}", "return p0 + 1"},
	}, {
		name: "a call runs before the block after it",
		module: `(func $g (result i32) i32.const 5)
		(func $f (param i32) (result i32)
			call $g local.get 0 (if (then unreachable)))`,
		want: []string{"t1 = g()", "if (p0) {", "unreachable", "} return t1"},
	}, {
		name: "a branch out of the function returns its value",
		module: `(func $f (param i32) (result i32)
			local.get 0 local.get 0 br_if 0 drop local.get 0 br 0)`,
		want: []string{"if (p0) return p0", "return p0"},
	}, {
		name: "an if names its label",
		module: `(func $f (param i32) (result i32)
			(if (result i32) (local.get 0)
				(then i32.const 1 local.get 0 br_if 0 drop i32.const 2)
				(else i32.const 3)))`,
		want: []string{"if L1 (p0) {", "if (p0) { L1 = 1; break L1 }", "L1 = 2; } else {", "L1 = 3; } return L1"},
	}, {
		name: "a br_table carries its value",
		module: `(func $f (param i32) (result i32)
			(block (result i32) i32.const 4 local.get 0 br_table 0 0))`,
		want: []string{"block L1 {", "L1 = 4; switch (p0) L1 else L1", "} return L1"},
	}, {
		name:   "a dropped memory.grow shows",
		module: `(memory 1) (func $f i32.const 1 memory.grow drop)`,
		want:   []string{"memory_grow(1)"},
	}, {
		name: "an address's base binds as a sum",
		module: `(memory 1) (func $f (param i32 i32 i32) (result i32)
			local.get 0 local.get 1 local.get 2 select i32.load offset=8
			local.get 0 i32.const 3 i32.and i32.load offset=4
			i32.add)`,
		want: []string{"return i32[(p2 ? p0 : p1) + 8] + i32[(p0 & 3) + 4]"},
	}, {
		name: "bitwise operators in a comparison",
		module: `(func $f (param i32 i32) (result i32)
			local.get 0 local.get 1 i32.and i32.eqz
			local.get 0 local.get 1 i32.or i32.const 4 i32.lt_s
			i32.and)`,
		want: []string{"return ((p0 & p1) == 0) & ((p0 | p1) < 4)"},
	}, {
		name: "a long value gets a name",
		module: `(func $f (param i32) (result i32)
			local.get 0 ` + strings.Repeat("i32.const 1234567 i32.add ", 20) + `)`,
		want: []string{"t1 = p0" + strings.Repeat(" + 1234567", 20) + " return t1"},
	}, {
		name: "an if without else passes its parameters through",
		module: `(func $f (param i32) (result i32) i32.const 9 local.get 0
			(if (param i32) (result i32) (then i32.const 1 i32.add)))`,
		want: []string{"if L1 (p0) {", "L1 = 9 + 1; } else { L1 = 9; } return L1"},
	}, {
		name: "an if's parameters, for either branch",
		module: `(func $f (param i32 i32) (result i32)
			local.get 0 local.get 1
			(if (param i32) (result i32) (then i32.const 1 i32.add) (else i32.const 2 i32.mul)))`,
		want: []string{"if L1 (p1) {", "L1 = p0 + 1; } else {", "L1 = p0 * 2; } return L1"},
	}, {
		name: "several values from a block",
		module: `(func $f (result i32)
			(block (result i32 i32) i32.const 1 i32.const 2) i32.add)`,
		want: []string{"block L1 {", "L1.0, L1.1 = 1, 2; }", "return L1.0 + L1.1"},
	}, {
		name: "several values from a call",
		module: `(func $g (result i32 i32) i32.const 1 i32.const 2)
		(func $f (result i32) call $g i32.add)`,
		want: []string{"t1, t2 = g()", "return t1 + t2"},
	}, {
		name: "a br_table that isn't a switch",
		module: `(func $f (param i32)
			(block (block local.get 0 i32.const 1 i32.add local.set 0 local.get 0 br_table 0 1)))`,
		want: []string{"block L1 {", "block L2 {", "p0 = p0 + 1", "switch (p0) L2 else L1", "}", "}"},
	}}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got := wasmStatementsOf(t, "(module "+test.module+")")
			if !slices.Equal(got, test.want) {
				t.Errorf("got:\n\t%s\nwant:\n\t%s", strings.Join(got, "\n\t"), strings.Join(test.want, "\n\t"))
			}
		})
	}
}

// wasmStatementsOf compiles a module and spells $f in it.
func wasmStatementsOf(t *testing.T, module string) []string {
	t.Helper()
	bin, err := watgo.CompileWATToWASM([]byte(module))
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "m.wasm")
	if err := os.WriteFile(path, bin, 0o644); err != nil {
		t.Fatal(err)
	}
	file, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	fn := disasm.FindFunc(file, "f")
	if fn == nil {
		t.Fatal("no $f")
	}
	code, err := fn.Load(disasm.Options{})
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, in := range code.Insts {
		if in.NativeText != "" {
			got = append(got, in.NativeText)
		}
	}
	return got
}

func TestWasmStatementsUseOpenedBuild(t *testing.T) {
	dir := t.TempDir()
	write := func(name, arg string) string {
		t.Helper()
		data, err := watgo.CompileWATToWASM([]byte("(module (func $f (param i32 i32) (result i32) local.get " + arg + "))"))
		if err != nil {
			t.Fatal(err)
		}
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, data, 0600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	path := write("m", "0")
	file, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	if err := os.Rename(write("next", "1"), path); err != nil {
		t.Fatal(err)
	}
	code, err := disasm.FindFunc(file, "f").Load(disasm.Options{})
	if err != nil {
		t.Fatal(err)
	}
	if in := code.Insts[0]; in.Text != "local.get 0" || in.NativeText != "return p0" {
		t.Fatalf("got %q beside %q", in.Text, in.NativeText)
	}
}

func TestWasmTailCall(t *testing.T) {
	b, err := watgo.CompileWATToWASM([]byte(`(module (func $double (export "double") (param i32) (result i32) local.get 0 local.get 0 i32.add)
 (func $tail (export "tail") (param i32) (result i32) local.get 0 return_call $double))`))
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "tail.wasm")
	if err := os.WriteFile(path, b, 0600); err != nil {
		t.Fatal(err)
	}
	f, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	tail := disasm.FindFunc(f, "tail")
	code, err := tail.Load(disasm.Options{})
	if err != nil {
		t.Fatal(err)
	}
	if ix := code.Insts[1]; ix.Call != "double" || ix.NativeText != "return double(p0)" {
		t.Fatal(ix)
	}
	index, err := f.Index(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if callers := index.Callers[disasm.FuncRef{Name: "double"}]; !slices.Equal(callers, []disasm.FuncRef{disasm.Ref(tail)}) {
		t.Fatal(callers)
	}
}

func TestComponentTailCalls(t *testing.T) {
	b, err := watgo.CompileWATToWASM([]byte(`(module (func $target) (func $tail return_call $target))`))
	if err != nil {
		t.Fatal(err)
	}
	component := []byte("\x00asm\x0d\x00\x01\x00")
	for range 2 {
		component = appendUleb(append(component, 1), uint64(len(b)))
		component = append(component, b...)
	}
	path := filepath.Join(t.TempDir(), "component.wasm")
	if err := os.WriteFile(path, component, 0600); err != nil {
		t.Fatal(err)
	}
	f, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	index, err := f.Index(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	for _, prefix := range []string{"module0/", "module1/"} {
		tail := disasm.FindFunc(f, prefix+"tail")
		if tail == nil {
			t.Fatal("missing", prefix)
		}
		code, err := tail.Load(disasm.Options{})
		if err != nil {
			t.Fatal(err)
		}
		target := prefix + "target"
		if code.Insts[0].Call != target || !slices.Equal(index.Callers[disasm.FuncRef{Name: target}], []disasm.FuncRef{disasm.Ref(tail)}) {
			t.Fatal(code.Insts, index.Callers)
		}
	}
}

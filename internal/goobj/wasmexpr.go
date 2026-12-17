package goobj

import (
	"strconv"
	"strings"
)

// How tightly an expression binds, as in Go.
const (
	precCond = 1 // c ? a : b
	precCmp  = 3 // == != < <= > >=
	precAdd  = 4 // + - | ^
	precMul  = 5 // * / % << >> &
	precAtom = 9 // anything that needs no parentheses
)

// expr is an expression on the wasm value stack.
type expr struct {
	text string
	prec int
	// not is the comparison's negation, for eqz to use.
	not string
	// bitwise marks a shift or a bitwise operator, which Go and C bind
	// differently against arithmetic and comparisons, so it gets
	// parentheses inside those either way.
	bitwise bool
	// narrow is the 32-bit value an extension widened, which wrapping
	// gives back.
	narrow string
	// konst is set for a constant, val.
	konst bool
	val   int64
	// sp marks an address on Go's stack, spOff bytes from where SP was
	// when the function started; spGlobal marks the SP global itself.
	sp       bool
	spOff    int64
	spGlobal bool
	// row is the instruction that completed it, -1 for a temporary,
	// and reads what its value depends on, so a statement that changes
	// that first can give the value a name on its own row.
	row   int
	reads reads
}

// Expression construction has no access to the operand stack or output rows.
func selectExpr(cond, a, b expr) expr {
	return expr{text: wrap(cond, precCmp) + " ? " + wrap(a, precCond+1) + " : " + wrap(b, precCond+1), prec: precCond}
}

func binaryExpr(typ, short string, a, b expr) expr {
	o := binaryOps[short]

	if o.fn {
		return expr{text: short + "(" + a.text + ", " + b.text + ")", prec: precAtom}
	}
	e := expr{
		text:    wrap(a, o.prec) + " " + o.text + " " + wrap(b, o.prec+1),
		prec:    o.prec,
		bitwise: strings.HasPrefix(short, "sh") || short == "and" || short == "or" || short == "xor",
	}
	// An address on Go's stack stays one past an offset.
	switch {
	case short == "add" && a.sp && b.konst:
		e.sp, e.spOff = true, a.spOff+b.val
	case short == "add" && b.sp && a.konst:
		e.sp, e.spOff = true, b.spOff+a.val
	case short == "sub" && a.sp && b.konst:
		e.sp, e.spOff = true, a.spOff-b.val
	}
	// A float comparison is false either way for NaN, so only an
	// integer one turns around.
	if not, ok := negations[o.text]; ok && typ[0] == 'i' {
		e.not = wrap(a, o.prec) + " " + not + " " + wrap(b, o.prec+1)
	}
	return e
}

func unaryExpr(typ, short string, a expr) expr {
	widen := strings.HasPrefix(short, "extend_i32")
	switch {
	case short == "eqz":
		if a.not != "" {
			return expr{text: a.not, prec: precCmp, not: a.text}
		}
		return expr{text: wrap(a, precAtom) + " == 0", prec: precCmp, not: wrap(a, precAtom) + " != 0"}
	case short == "neg":
		text := wrap(a, precAtom)
		if strings.HasPrefix(text, "-") {
			text = "(" + text + ")"
		}
		return expr{text: "-" + text, prec: precAtom}
	case a.not != "" && widen:
		// A comparison is 0 or 1 at any width.
		return expr{text: a.text, prec: a.prec, not: a.not}
	case short == "wrap_i64" && a.narrow != "":
		return expr{text: a.narrow, prec: precAtom, sp: a.sp, spOff: a.spOff}
	}
	e := expr{text: convert(typ, short) + "(" + a.text + ")", prec: precAtom}
	if short == "wrap_i64" || widen {
		e.sp, e.spOff = a.sp, a.spOff
	}
	if widen {
		e.narrow = wrap(a, precAtom)
	}
	return e
}

// wrap puts e in parentheses when it binds looser than prec.
func wrap(e expr, prec int) string {
	if e.prec < prec || e.bitwise && prec >= precCmp && prec <= precMul {
		return "(" + e.text + ")"
	}
	return e.text
}

// negations are the comparisons' opposites.
var negations = map[string]string{
	"==": "!=", "!=": "==",
	"<": ">=", ">=": "<", ">": "<=", "<=": ">",
	"<u": ">=u", ">=u": "<u", ">u": "<=u", "<=u": ">u",
}

type binaryOp struct {
	text string
	prec int
	fn   bool // spelled as a call: min(a, b)
}

// binaryOps are the operators of the instructions taking two values,
// by the name after the type. Unsigned operators end in u.
var binaryOps = map[string]binaryOp{
	"add": {"+", precAdd, false}, "sub": {"-", precAdd, false}, "mul": {"*", precMul, false},
	"div": {"/", precMul, false}, "div_s": {"/", precMul, false}, "div_u": {"/u", precMul, false},
	"rem_s": {"%", precMul, false}, "rem_u": {"%u", precMul, false},
	"and": {"&", precMul, false}, "or": {"|", precAdd, false}, "xor": {"^", precAdd, false},
	"shl": {"<<", precMul, false}, "shr_s": {">>", precMul, false}, "shr_u": {">>u", precMul, false},
	"rotl": {"", precAtom, true}, "rotr": {"", precAtom, true},
	"eq": {"==", precCmp, false}, "ne": {"!=", precCmp, false},
	"lt": {"<", precCmp, false}, "lt_s": {"<", precCmp, false}, "lt_u": {"<u", precCmp, false},
	"gt": {">", precCmp, false}, "gt_s": {">", precCmp, false}, "gt_u": {">u", precCmp, false},
	"le": {"<=", precCmp, false}, "le_s": {"<=", precCmp, false}, "le_u": {"<=u", precCmp, false},
	"ge": {">=", precCmp, false}, "ge_s": {">=", precCmp, false}, "ge_u": {">=u", precCmp, false},
	"min": {"", precAtom, true}, "max": {"", precAtom, true}, "copysign": {"", precAtom, true},
}

// isUnary reports whether the instruction takes one value and gives
// one: arithmetic such as clz and sqrt, and the conversions.
func isUnary(short string) bool {
	switch short {
	case "clz", "ctz", "popcnt", "abs", "sqrt", "ceil", "floor", "trunc", "nearest",
		"extend8_s", "extend16_s", "extend32_s", "demote_f64", "promote_f32":
		return true
	}
	for _, prefix := range []string{"wrap_", "extend_", "trunc_", "convert_", "reinterpret_"} {
		if strings.HasPrefix(short, prefix) {
			return true
		}
	}
	return false
}

// convert spells a one value instruction as a function: a conversion as
// the type it gives, u for unsigned, and anything else by its name.
func convert(typ, short string) string {
	switch {
	case strings.HasPrefix(short, "reinterpret_"), strings.HasPrefix(short, "extend") && !strings.HasPrefix(short, "extend_"):
		return short
	case strings.HasPrefix(short, "wrap_"), strings.HasPrefix(short, "extend_"),
		strings.HasPrefix(short, "trunc_"), strings.HasPrefix(short, "convert_"),
		short == "demote_f64", short == "promote_f32":
		if strings.HasSuffix(short, "_u") {
			if typ[0] == 'i' {
				return "u" + typ[1:]
			}
			return typ + "u"
		}
		return typ
	}
	return short
}

// memType is the type of memory a load or store reads or writes:
// i32[a] for i32.load, u8[a] for i32.load8_u, i16[a] for i64.store16.
func memType(typ, short string) string {
	bits, load := strings.CutPrefix(short, "load")
	if !load {
		bits = strings.TrimPrefix(short, "store")
	}
	if bits == "" {
		return typ
	}
	size, sign, _ := strings.Cut(bits, "_")
	if sign == "u" {
		return "u" + size
	}
	return "i" + size
}

// address spells a memory address, base plus the instruction's offset.
func address(base expr, offset uint64) string {
	switch {
	case offset == 0:
		return base.text
	case base.text == "0":
		return strconv.FormatUint(offset, 10)
	}
	text := base.text
	if base.prec < precAdd || base.bitwise {
		text = "(" + text + ")"
	}
	return text + " + " + strconv.FormatUint(offset, 10)
}

package disasm

import (
	"slices"
	"strings"
	"sync"

	"github.com/loov/disasm/objfile"

	arm "golang.org/x/arch/arm64/arm64asm"
	x86 "golang.org/x/arch/x86/x86asm"
)

type Flow string

const (
	FlowBranch Flow = "branch"
	FlowJump   Flow = "jump"
	FlowCall   Flow = "call"
	FlowReturn Flow = "return"
)

type OperandKind string

const (
	OperandRegister  OperandKind = "reg"
	OperandMemory    OperandKind = "mem"
	OperandOffset    OperandKind = "moffs"
	OperandImmediate OperandKind = "imm"
	OperandRelative  OperandKind = "rel"
	OperandCondition OperandKind = "cond"
)

// SupportsEffects reports whether the decoder models this architecture.
func SupportsEffects(arch string) bool {
	return arch == "amd64" || arch == "386" || arch == "arm64"
}

// Effects describes architectural data flow. Reads and Writes include
// implicit registers, address inputs and flags. Aliases use their full
// register name. Operands keep the decoder's spelling and order.
type Effects struct {
	Condition     string // flag test for conditional x86 instructions
	X86           X86Encoding
	Operands      []Operand
	Reads, Writes []string
	// Undefined flags stop a dependency without producing a usable value.
	Undefined   []string
	Load, Store bool
	Flow        Flow
	// Multiplier is nonzero for LEA of the form base + scale*base.
	Multiplier uint8
}

// X86Encoding keeps distinctions lost when printing the operands.
// Opcode is left aligned, as in x86asm. LEA has no memory access,
// but the encoded address still determines its cost.
type X86Encoding struct {
	Opcode                  uint32
	Locked                  bool
	Base, Index, PCRelative bool
	Scale                   uint8
	DispBits                int
}

type Operand struct {
	Immediate   int64 // numeric x86 immediate before applying the operation width
	Kind        OperandKind
	Text        string
	Bits        int // zero when unspecified
	Read, Write bool
}

// The ARM64 decoder writes to a package-wide coverage array. objfile
// serializes its own calls, but it doesn't know about DecodeEffects.
var armDecodeMu sync.Mutex

// DecodeFunction shares the ARM64 decoder lock with DecodeEffects even
// when the indexer and the code view have separate files open.
func DecodeFunction(bin *objfile.Binary, fn *objfile.Func) ([]objfile.Inst, error) {
	if bin.Arch == "arm64" {
		armDecodeMu.Lock()
		defer armDecodeMu.Unlock()
	}
	return bin.Disassemble(fn)
}

// DecodeEffects uses the original bytes because objfile only exports
// formatted operands. Unknown operations must break dependency chains.
func DecodeEffects(arch string, data []byte) *Effects {
	switch arch {
	case "amd64", "386":
		mode := 64
		if arch == "386" {
			mode = 32
		}
		inst, err := x86.Decode(data, mode)
		if err == nil && inst.Op != 0 && inst.Len == len(data) {
			return x86Effects(inst)
		}
	case "arm64":
		if len(data) != 4 {
			return nil
		}
		armDecodeMu.Lock()
		defer armDecodeMu.Unlock()
		inst, err := arm.Decode(data)
		if err == nil {
			return armEffects(inst)
		}
	}
	return nil
}

func (e *Effects) access(name string, read, write bool) {
	if name == "" || name == "XZR" || name == "WZR" {
		return
	}
	if read && !slices.Contains(e.Reads, name) {
		e.Reads = append(e.Reads, name)
	}
	if write && !slices.Contains(e.Writes, name) {
		e.Writes = append(e.Writes, name)
	}
}

// x86Reg returns the register containing r and the operand width.
func x86Reg(r x86.Reg, mode int) (string, int) {
	base := x86.RAX
	if mode == 32 {
		base = x86.EAX
	}
	switch {
	case r >= x86.AL && r <= x86.BH:
		return (base + (r-x86.AL)%4).String(), 8
	case r >= x86.SPB && r <= x86.R15B:
		return (base + 4 + (r - x86.SPB)).String(), 8
	case r >= x86.AX && r <= x86.R15W:
		return (base + (r - x86.AX)).String(), 16
	case r >= x86.EAX && r <= x86.R15L:
		return (base + (r - x86.EAX)).String(), 32
	case r >= x86.RAX && r <= x86.R15:
		return r.String(), 64
	case r >= x86.X0 && r <= x86.X31:
		return r.String(), 128
	case r >= x86.Y0 && r <= x86.Y31:
		return (x86.X0 + (r - x86.Y0)).String(), 256
	case r >= x86.Z0 && r <= x86.Z31:
		return (x86.X0 + (r - x86.Z0)).String(), 512
	}
	return "", 0
}

var x86Conditions = map[string]struct {
	test  string
	flags []string
}{
	"E":  {"ZF == 1", []string{"ZF"}},
	"NE": {"ZF == 0", []string{"ZF"}},
	"B":  {"CF == 1", []string{"CF"}},
	"AE": {"CF == 0", []string{"CF"}},
	"BE": {"CF == 1 or ZF == 1", []string{"CF", "ZF"}},
	"A":  {"CF == 0 and ZF == 0", []string{"CF", "ZF"}},
	"L":  {"SF != OF", []string{"SF", "OF"}},
	"GE": {"SF == OF", []string{"SF", "OF"}},
	"LE": {"ZF == 1 or SF != OF", []string{"ZF", "SF", "OF"}},
	"G":  {"ZF == 0 and SF == OF", []string{"ZF", "SF", "OF"}},
	"S":  {"SF == 1", []string{"SF"}},
	"NS": {"SF == 0", []string{"SF"}},
	"O":  {"OF == 1", []string{"OF"}},
	"NO": {"OF == 0", []string{"OF"}},
	"P":  {"PF == 1", []string{"PF"}},
	"NP": {"PF == 0", []string{"PF"}},
}

func x86Effects(in x86.Inst) *Effects {
	e := new(Effects)
	op := in.Op.String()
	e.X86.Opcode = in.Opcode
	prefixes := 0
	for _, p := range in.Prefix {
		// VEX and EVEX payload bytes can look like legacy prefixes.
		if p == 0 || p.IsVEX() || p.IsEVEX() {
			break
		}
		prefixes++
		if p&0xff == x86.PrefixLOCK {
			e.X86.Locked = true
		}
	}
	// The first operand is the destination in Intel order.
	read, write := true, false
	flags := false
	stack, acc, high := "RSP", "RAX", "RDX"
	if in.Mode == 32 {
		stack, acc, high = "ESP", "EAX", "EDX"
	}
	switch op {
	case "NOP":
		return e
	case "MOV", "MOVZX", "MOVSX", "MOVSXD", "LEA", "MOVUPS", "MOVAPS", "MOVDQU", "MOVDQA", "MOVQ", "MOVD", "MOVAPD", "MOVUPD", "VMOVUPS", "VMOVAPS", "VMOVDQU", "VMOVDQA", "VMOVAPD", "VMOVUPD":
		read, write = false, true
	case "MOVSS", "MOVSD_XMM":
		// Only a register-to-register move merges the scalar with the
		// old destination. A memory load clears the high lanes.
		_, dstReg := in.Args[0].(x86.Reg)
		_, srcReg := in.Args[1].(x86.Reg)
		read, write = dstReg && srcReg, true
	case "ADD", "SUB", "AND", "OR", "XOR", "ADC", "SBB", "INC", "DEC", "NEG", "SHL", "SHR", "SAR":
		write, flags = true, true
		if op == "ADC" || op == "SBB" {
			e.access("CF", true, false)
		}
	case "CMP", "TEST", "UCOMISD", "UCOMISS", "COMISD", "COMISS":
		flags = true
	case "NOT", "BSWAP", "ADDSS", "ADDSD", "SUBSS", "SUBSD", "MULSS", "MULSD", "DIVSS", "DIVSD", "XORPS", "XORPD", "PXOR", "ANDPS", "ANDPD", "ORPS", "ORPD":
		write = true
	case "VADDPS", "VADDPD", "VADDSS", "VADDSD", "VSUBPS", "VSUBPD", "VSUBSS", "VSUBSD", "VMULPS", "VMULPD", "VMULSS", "VMULSD", "VXORPS", "VXORPD", "VPXOR":
		read, write = false, true
	case "IMUL", "MUL", "IDIV", "DIV":
		e.Undefined = []string{"ZF", "SF", "PF", "AF"}
		div := op == "DIV" || op == "IDIV"
		if div {
			e.Undefined = append(e.Undefined, "CF", "OF")
		} else {
			e.Writes = []string{"CF", "OF"}
		}
		if in.Args[1] == nil {
			e.access(acc, true, true)
			r, _ := in.Args[0].(x86.Reg)
			_, bits := x86Reg(r, in.Mode)
			if bits != 8 && in.MemBytes != 1 {
				e.access(high, div, true)
			}
		} else {
			read, write = in.Args[2] == nil, true
		}
	case "CDQ", "CQO":
		e.access(acc, true, false)
		e.access(high, false, true)
	case "CALL", "RET", "PUSH", "POP":
		e.access(stack, true, true)
		e.Load = op == "POP" || op == "RET"
		e.Store = !e.Load
		if op == "CALL" {
			e.Flow = FlowCall
		}
		if op == "RET" {
			e.Flow = FlowReturn
		}
		if op == "POP" {
			read, write = false, true
		}
	case "JMP":
		e.Flow = FlowJump
	default:
		cond := ""
		switch {
		case strings.HasPrefix(op, "J"):
			e.Flow = FlowBranch
			cond = op[1:]
		case strings.HasPrefix(op, "CMOV"):
			write = true
			cond = op[4:]
		case strings.HasPrefix(op, "SET"):
			read, write = false, true
			cond = op[3:]
		}
		condition, ok := x86Conditions[cond]
		if !ok {
			return nil
		}
		e.Condition = condition.test
		e.Reads = slices.Clone(condition.flags)
	}
	if flags {
		e.Writes = append(e.Writes, "ZF", "SF", "PF")
		switch op {
		case "AND", "OR", "TEST", "XOR":
			e.Undefined = []string{"AF"}
			e.Writes = append(e.Writes, "OF")
		case "SHL", "SHR", "SAR":
			// A zero count leaves flags intact. With a variable
			// count we cannot tell which instruction supplied them.
			n, ok := in.Args[1].(x86.Imm)
			if !ok {
				return nil
			}
			mask := x86.Imm(31)
			if in.DataSize == 64 {
				mask = 63
			}
			n &= mask
			if n == 0 {
				e.Writes = nil
				flags = false
				break
			}
			e.Undefined = []string{"AF"}
			if n == 1 {
				e.Writes = append(e.Writes, "OF")
			} else {
				e.Undefined = append(e.Undefined, "OF")
			}
		default:
			e.Writes = append(e.Writes, "OF", "AF")
		}
		if flags && op != "INC" && op != "DEC" {
			e.Writes = append(e.Writes, "CF")
		}
	}
	zero := (op == "XOR" || op == "SUB" || op == "PXOR" || op == "XORPS" || op == "XORPD") && in.Args[0] == in.Args[1]
	if op == "VXORPS" || op == "VXORPD" || op == "VPXOR" {
		zero = in.Args[1] == in.Args[2]
	}
	for i, arg := range in.Args {
		if arg == nil {
			break
		}
		a := Operand{Text: arg.String(), Read: (i > 0 || read) && !zero, Write: i == 0 && write}
		switch v := arg.(type) {
		case x86.Reg:
			name, bits := x86Reg(v, in.Mode)
			if bits == 0 {
				return nil
			}
			a.Kind, a.Bits = OperandRegister, bits
			// An 8- or 16-bit write preserves the rest of the register.
			e.access(name, a.Read || a.Write && bits < 32, a.Write)
		case x86.Mem:
			// A SIB byte can encode a scale without an index.
			if v.Index == 0 {
				v.Scale = 0
				a.Text = v.String()
			}
			a.Kind, a.Bits = OperandMemory, in.MemBytes*8
			if opcode := in.Opcode >> 24; opcode >= 0xa0 && opcode <= 0xa3 {
				a.Kind = OperandOffset
			}
			for _, reg := range []x86.Reg{v.Base, v.Index, v.Segment} {
				if reg == 0 || reg == x86.RIP || reg == x86.EIP {
					continue
				}
				name, _ := x86Reg(reg, in.Mode)
				if name == "" {
					name = reg.String()
				}
				e.access(name, true, false)
			}
			if op == "LEA" {
				if v.Index != 0 && v.Index == v.Base && v.Disp == 0 && in.AddrSize == in.DataSize {
					e.Multiplier = 1 + v.Scale
				}
				enc := &e.X86
				enc.Base, enc.Index = v.Base != 0, v.Index != 0
				enc.PCRelative = v.Base == x86.RIP || v.Base == x86.EIP
				enc.Scale = v.Scale
				// Subtract the opcode, ModR/M and optional SIB bytes.
				n := in.Len - prefixes - 2
				if in.AddrSize != 16 && (in.Opcode>>16)&7 == 4 {
					n--
				}
				enc.DispBits = n * 8
			} else {
				e.Load = e.Load || a.Read
				e.Store = e.Store || a.Write
			}
		case x86.Imm:
			a.Kind = OperandImmediate
			a.Bits = immediateBits(in)
			a.Immediate = int64(v)
		case x86.Rel:
			a.Kind = OperandRelative
			a.Bits = in.PCRel * 8
		default:
			return nil
		}
		e.Operands = append(e.Operands, a)
	}
	return e
}

// immediateBits distinguishes short sign-extended immediates from
// full-width ones even when the value fits in either encoding.
func immediateBits(in x86.Inst) int {
	op := byte(in.Opcode >> 24)
	switch {
	case op <= 0x3f && op&7 == 4, op >= 0xb0 && op <= 0xb7:
		return 8
	case op >= 0xb8 && op <= 0xbf:
		return in.DataSize
	}
	switch op {
	case 0x6a, 0x6b, 0x80, 0x82, 0x83, 0xa8, 0xc0, 0xc1, 0xc6, 0xf6:
		return 8
	case 0xc2, 0xca:
		return 16
	case 0xd0, 0xd1:
		return 0 // implicit shift by one
	}
	return min(in.DataSize, 32)
}

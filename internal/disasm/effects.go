package disasm

import (
	"encoding/binary"
	"fmt"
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
// register ID. Operands keep the decoder's spelling and order.
type Effects struct {
	// Zero means equal inputs cancel without a data dependency.
	Zero bool
	// Implicit inputs precede explicit operands in dependency order.
	implicit, implicitSecond Register
	secondOutputOnly         bool
	implicitReadMask         ByteMask
	// Address describes the explicit memory operand, including LEA.
	Address *Address
	// Partial explains which inputs or outputs depend on runtime values.
	Partial       string
	Condition     string // flag test for conditional x86 instructions
	X86           X86Encoding
	Operands      []Operand
	Reads, Writes RegisterSet
	parts         []registerPart
	// Undefined flags stop a dependency without producing a usable value.
	Undefined   RegisterSet
	Load, Store bool
	Flow        Flow
	// Multiplier is nonzero for LEA of the form base + scale*base.
	Multiplier uint8
}

// X86Encoding keeps distinctions lost when printing the operands.
// Opcode is left aligned, as in x86asm. LEA has no memory access,
// but the encoded address still determines its cost.
type X86Encoding struct {
	Opcode       uint32
	Locked       bool
	Zeroing      bool
	PCRelative   bool
	ShortAddress bool
	SameRegister bool
	DispBits     int
}

// Address retains the register IDs used in Reads. Only fixed
// displacements have no index, segment, or writeback.
type Address struct {
	Base, Index, Segment Register
	Disp                 int64
	Scale                uint8
	Writeback, PostIndex bool
}

type Operand struct {
	Register      Register // first containing register for a register operand
	RegisterCount uint8    // for ARM64 vector lists
	LaneBits      uint8    // element width of a full ARM64 vector arrangement
	Immediate     int64    // integer immediate or PC-relative byte displacement
	Kind          OperandKind
	Text          string
	Bits          int // zero when unspecified
	Read, Write   bool
	ReadMask      ByteMask // x86 register bytes consumed by this operand
}

// IsScalarRegister excludes ARM64 vector arrangements and register lists.
func (a Operand) IsScalarRegister() bool {
	return a.Kind == OperandRegister && a.RegisterCount == 0 && a.Bits <= 64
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
	rows, err := bin.Disassemble(fn)
	if err == nil && bin.Arch == "arm64" {
		data := fn.Code()
		for i, row := range rows {
			if row.Op != "" || row.Len != 4 || row.Addr-fn.Addr >= uint64(len(data)) {
				continue
			}
			raw := data[row.Addr-fn.Addr:]
			if a, ok := decodeAtomic(raw); ok {
				rows[i] = a.listing(row.Addr)
			} else if len(raw) >= 4 && binary.LittleEndian.Uint32(raw)&^0x100 == 0xd503405f {
				bit := raw[1] & 1
				rows[i].Op = "MSR"
				rows[i].Text = fmt.Sprintf("MSR $%d, DIT", bit)
				rows[i].GNU = fmt.Sprintf("msr dit, #%d", bit)
			}
		}
	}
	return rows, err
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
		if a, ok := decodeAtomic(data); ok {
			return a.effects()
		}
	}
	return nil
}

// x86Reg returns the register containing r and the operand width.
func x86Reg(r x86.Reg, mode int) (Register, int) {
	base := RAX
	if mode == 32 {
		base = EAX
	}
	switch {
	case r >= x86.AL && r <= x86.BH:
		return base + Register((r-x86.AL)%4), 8
	case r >= x86.SPB && r <= x86.R15B:
		return base + 4 + Register(r-x86.SPB), 8
	case r >= x86.AX && r <= x86.R15W:
		return base + Register(r-x86.AX), 16
	case r >= x86.EAX && r <= x86.R15L:
		return base + Register(r-x86.EAX), 32
	case r >= x86.RAX && r <= x86.R15:
		return RAX + Register(r-x86.RAX), 64
	case r >= x86.K0 && r <= x86.K7:
		return K0 + Register(r-x86.K0), 64
	case r >= x86.X0 && r <= x86.X31:
		return X0 + Register(r-x86.X0), 128
	case r >= x86.Y0 && r <= x86.Y31:
		return X0 + Register(r-x86.Y0), 256
	case r >= x86.Z0 && r <= x86.Z31:
		return X0 + Register(r-x86.Z0), 512
	}
	return NoRegister, 0
}

var x86Conditions = map[string]struct {
	test  string
	flags RegisterSet
}{
	"E":  {"ZF == 1", Registers(ZF)},
	"NE": {"ZF == 0", Registers(ZF)},
	"B":  {"CF == 1", Registers(CF)},
	"AE": {"CF == 0", Registers(CF)},
	"BE": {"CF == 1 or ZF == 1", Registers(CF, ZF)},
	"A":  {"CF == 0 and ZF == 0", Registers(CF, ZF)},
	"L":  {"SF != OF", Registers(SF, OF)},
	"GE": {"SF == OF", Registers(SF, OF)},
	"LE": {"ZF == 1 or SF != OF", Registers(ZF, SF, OF)},
	"G":  {"ZF == 0 and SF == OF", Registers(ZF, SF, OF)},
	"S":  {"SF == 1", Registers(SF)},
	"NS": {"SF == 0", Registers(SF)},
	"O":  {"OF == 1", Registers(OF)},
	"NO": {"OF == 0", Registers(OF)},
	"P":  {"PF == 1", Registers(PF)},
	"NP": {"PF == 0", Registers(PF)},
}

func x86Effects(in x86.Inst) *Effects {
	e := new(Effects)
	op := in.Op.String()
	e.X86.Opcode = in.Opcode
	e.X86.Zeroing = in.Zeroing
	prefixes := 0
	vectorPrefix, evex := false, false
	for _, p := range in.Prefix {
		// VEX and EVEX payload bytes can look like legacy prefixes.
		if p == 0 || p.IsVEX() || p.IsEVEX() {
			evex = p.IsEVEX()
			vectorPrefix = p.IsVEX() || evex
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
	stack, frame, acc, high := RSP, RBP, RAX, RDX
	if in.Mode == 32 {
		stack, frame, acc, high = ESP, EBP, EAX, EDX
	}
	switch op {
	case "NOP", "PAUSE":
		return e
	case "CLC", "STC", "CMC":
		e.access(CF, op == "CMC", true)
		return e
	case "CLD", "STD":
		e.access(DF, false, true)
		return e
	case "CPUID":
		for _, r := range []x86.Reg{x86.EAX, x86.ECX, x86.EBX, x86.EDX} {
			reg, _ := x86Reg(r, in.Mode)
			e.touch(reg, when(r == x86.EAX || r == x86.ECX, lowBytes(32)), AllBytes)
		}
		e.Partial = "The selected leaf determines whether ECX supplies a subleaf."
		return e
	case "MOVSB", "MOVSW", "MOVSD", "MOVSQ", "STOSB", "STOSW", "STOSD", "STOSQ":
		// String moves have two implicit addresses. Avoid treating them
		// as a single explicit memory operand.
		if in.Mode != in.AddrSize {
			return nil
		}
		e.Load, e.Store = strings.HasPrefix(op, "MOV"), true
		e.access(DF, true, false)
		for _, prefix := range in.Prefix {
			switch prefix & 0xff {
			case x86.PrefixREP, x86.PrefixREPN:
				count, _ := x86Reg(x86.ECX, in.Mode)
				e.implicit = count
				e.access(count, true, true)
				e.Partial = "The repeat count determines the range. A zero count skips the access."
			case x86.PrefixFS, x86.PrefixGS:
				if e.Load {
					seg := FS
					if prefix&0xff == x86.PrefixGS {
						seg = GS
					}
					e.implicitSecond = seg
					e.access(seg, true, false)
				}
			}
		}
		if e.Load {
			src, _ := x86Reg(x86.ESI, in.Mode)
			e.access(src, true, true)
		} else {
			width := map[string]int{"STOSB": 8, "STOSW": 16, "STOSD": 32, "STOSQ": 64}[op]
			e.touch(acc, lowBytes(width), 0)
		}
		dst, _ := x86Reg(x86.EDI, in.Mode)
		e.access(dst, true, true)
		return e
	case "MOV", "MOVZX", "MOVSX", "MOVSXD", "LEA", "MOVSS", "MOVSD_XMM",
		"MOVLPS", "MOVHPS", "MOVLPD", "MOVHPD",
		"CVTSI2SD", "CVTSI2SS", "CVTSS2SD", "CVTSD2SS",
		"SQRTSD", "SQRTSS", "ROUNDSS", "ROUNDSD", "RSQRTSS", "RCPSS":
		read, write = false, true
	case "XCHG", "XADD":
		write = true
		flags = op == "XADD"
	case "VZEROUPPER", "VZEROALL":
		mask := AllBytes
		if op == "VZEROUPPER" {
			mask &^= lowBytes(128)
		}
		last := x86.X15
		if in.Mode == 32 {
			last = x86.X7
		}
		for r := x86.X0; r <= last; r++ {
			e.touch(X0+Register(r-x86.X0), 0, mask)
		}
		return e
	case "ADD", "SUB", "AND", "OR", "XOR", "ADC", "SBB", "INC", "DEC", "NEG", "SHL", "SHR", "SAR":
		write, flags = true, true
		if op == "ADC" || op == "SBB" {
			e.access(CF, true, false)
		}
	case "CMP", "TEST", "UCOMISD", "UCOMISS", "COMISD", "COMISS", "VUCOMISD", "VUCOMISS", "VCOMISD", "VCOMISS", "PTEST", "VPTEST", "VTESTPS", "VTESTPD":
		flags = true
	case "KTESTB", "KTESTW", "KTESTD", "KTESTQ", "KORTESTB", "KORTESTW", "KORTESTD", "KORTESTQ":
		flags = true
	case "BT", "BTS", "BTR", "BTC":
		write = op != "BT"
		if _, mem := in.Args[0].(x86.Mem); mem {
			if _, variable := in.Args[1].(x86.Reg); variable {
				e.Partial = "The bit index can select a different memory word."
			}
		}
		e.Writes = Registers(CF)
		e.Undefined = Registers(OF, SF, AF, PF)
	case "POPCNT":
		read, write, flags = false, true, true
	case "BSF", "BSR":
		read, write = false, true
		e.Writes = Registers(ZF)
		e.Undefined = Registers(CF, OF, SF, AF, PF)
		e.Partial = "The destination is undefined for a zero source."
	case "CMPXCHG":
		e.implicit = acc
		write, flags = true, true
		src, _ := in.Args[1].(x86.Reg)
		_, bits := x86Reg(src, in.Mode)
		dest := lowBytes(bits)
		if bits >= 32 {
			dest = AllBytes
		}
		e.touch(acc, lowBytes(bits), dest)
		e.Partial = "The comparison decides which destination changes."
	case "NOT", "BSWAP":
		write = true
	case "IMUL", "MUL", "IDIV", "DIV":
		e.Undefined = Registers(ZF, SF, PF, AF)
		div := op == "DIV" || op == "IDIV"
		if div {
			e.Undefined.Add(CF)
			e.Undefined.Add(OF)
		} else {
			e.Writes = Registers(CF, OF)
		}
		if in.Args[1] == nil {
			e.implicit = acc
			r, _ := in.Args[0].(x86.Reg)
			_, bits := x86Reg(r, in.Mode)
			if bits == 0 {
				bits = in.MemBytes * 8
			}
			if bits == 8 {
				source := lowBytes(8)
				if div {
					source = lowBytes(16)
				}
				e.touch(acc, source, lowBytes(16))
			} else {
				dest := lowBytes(bits)
				if bits >= 32 {
					dest = AllBytes
				}
				e.touch(acc, lowBytes(bits), dest)
				e.implicitSecond = high
				e.secondOutputOnly = !div
				e.touch(high, when(div, lowBytes(bits)), dest)
			}
		} else {
			read, write = in.Args[2] == nil, true
		}
	case "CDQ", "CQO":
		e.touch(acc, lowBytes(in.DataSize), 0)
		e.access(high, false, true)
	case "LEAVE":
		// LEAVE copies the frame pointer to SP before popping the saved BP.
		e.implicit, e.implicitSecond = stack, frame
		e.access(stack, false, true)
		dest := AllBytes
		if in.DataSize == 16 {
			dest = lowBytes(16)
		}
		e.touch(frame, AllBytes, dest)
		e.Load = true
	case "CALL", "RET", "PUSH", "POP":
		e.implicit = stack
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
		if merge, ok := simdDestination(op); ok {
			read, write = merge, true
			break
		}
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
		e.Reads = condition.flags
	}
	if flags {
		e.Writes.Add(ZF)
		e.Writes.Add(SF)
		e.Writes.Add(PF)
		switch op {
		case "AND", "OR", "TEST", "XOR":
			e.Undefined = Registers(AF)
			e.Writes.Add(OF)
		case "SHL", "SHR", "SAR":
			// A zero count leaves flags intact. With a variable
			// count we cannot tell which instruction supplied them.
			n, ok := in.Args[1].(x86.Imm)
			if !ok {
				// CL can be zero. The result still depends on the destination
				// and count, but no flag has a definite producer.
				e.Partial = "The shift count is unknown. Flag dependencies stop here."
				e.Writes = RegisterSet{}
				e.Undefined = Registers(CF, OF, ZF, SF, PF, AF)
				flags = false
				break
			}
			mask := x86.Imm(31)
			if in.DataSize == 64 {
				mask = 63
			}
			n &= mask
			r, reg := in.Args[0].(x86.Reg)
			_, width := x86Reg(r, in.Mode)
			if !reg {
				width = in.MemBytes * 8
			}
			if n == 0 {
				e.Writes = RegisterSet{}
				flags = false
				// A 32-bit destination still zeroes the upper half.
				if reg && !(width == 32 && in.Mode == 64) {
					read, write = false, false
				}
				break
			}
			e.Undefined = Registers(AF)
			if op != "SAR" && int(n) >= width {
				e.Undefined.Add(CF)
			}
			if n == 1 {
				e.Writes.Add(OF)
			} else {
				e.Undefined.Add(OF)
			}
		default:
			e.Writes.Add(OF)
			e.Writes.Add(AF)
		}
		if flags && op != "INC" && op != "DEC" && !e.Undefined.Has(CF) {
			e.Writes.Add(CF)
		}
	}
	// Masked EVEX writes may merge lanes from the old destination.
	mask, hasMask := in.Args[1].(x86.Reg)
	masked := hasMask && mask >= x86.K1 && mask <= x86.K7 && in.Args[2] != nil && evex
	if masked || op == "VMASKMOVPS" || op == "VMASKMOVPD" || op == "VPMASKMOVD" || op == "VPMASKMOVQ" {
		e.Partial = "The active lanes depend on the mask. Arrows show possible inputs."
		if r, ok := in.Args[0].(x86.Reg); ok && masked && r >= x86.X0 && r <= x86.Z31 && !in.Zeroing {
			read = true
		}
	}
	// The last two register operands are the sources of a VEX
	// three-operand instruction, or the two operands of a legacy one.
	var previous x86.Reg
	for _, arg := range in.Args {
		switch r := arg.(type) {
		case x86.Mem:
			previous, e.X86.SameRegister = 0, false
		case x86.Reg:
			e.X86.SameRegister = previous == r
			previous = r
		}
	}
	if e.implicit != NoRegister {
		e.implicitReadMask = e.ReadMask(e.implicit)
	}
	e.Zero = !masked && e.X86.SameRegister && (operation(op) == OpXor || op == "SUB")
	for i, arg := range in.Args {
		if arg == nil {
			break
		}
		a := Operand{Text: arg.String(), Read: (i > 0 || read) && !e.Zero, Write: i == 0 && write || i == 1 && (op == "XCHG" || op == "XADD")}
		switch v := arg.(type) {
		case x86.Reg:
			reg, bits := x86Reg(v, in.Mode)
			if bits == 0 {
				return nil
			}
			a.Kind, a.Bits, a.Register = OperandRegister, bits, reg
			readMask, writeMask := x86Masks(in, op, v, bits, i, vectorPrefix)
			if readMask == 0 {
				a.Read = false
			}
			if width := laneBits[op]; width != 0 && bits <= 64 && width < bits && strings.Contains(op, "INSR") {
				readMask = lowBytes(width)
			}
			a.ReadMask = when(a.Read, readMask)
			e.touch(reg, a.ReadMask, when(a.Write, writeMask))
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
			base, baseWidth := x86Reg(v.Base, in.Mode)
			index, indexWidth := x86Reg(v.Index, in.Mode)
			e.X86.ShortAddress = in.AddrSize != in.Mode
			e.X86.PCRelative = v.Base == x86.RIP || v.Base == x86.EIP
			e.Address = &Address{Base: base, Index: index, Disp: v.Disp, Scale: v.Scale}
			e.touch(base, addressMask(baseWidth), 0)
			e.touch(index, addressMask(indexWidth), 0)
			if v.Segment >= x86.ES && v.Segment <= x86.GS {
				e.Address.Segment = ES + Register(v.Segment-x86.ES)
				// x86asm omits the segment from the printed memory operand.
				a.Text = e.Address.Segment.String() + ":" + a.Text
				e.access(e.Address.Segment, true, false)
			}
			if op == "LEA" {
				if v.Index != 0 && v.Index == v.Base && v.Disp == 0 && in.AddrSize == in.DataSize {
					e.Multiplier = 1 + v.Scale
				}
				enc := &e.X86

				a.Read = false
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
			if _, ok := simdDestination(op); ok {
				a.Bits = 8
			}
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
	case in.Opcode>>16 == 0x0fba, op <= 0x3f && op&7 == 4, op >= 0xb0 && op <= 0xb7:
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

func addressMask(width int) ByteMask {
	if width == 64 {
		return AllBytes
	}
	return lowBytes(width)
}

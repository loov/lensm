package disasm

import (
	"strings"

	"github.com/loov/disasm/analysis"
	"github.com/loov/disasm/objfile"
	arm "golang.org/x/arch/arm64/arm64asm"
	x86 "golang.org/x/arch/x86/x86asm"
)

// IsTransfer distinguishes direct calls and jumps from data references
// to the same address. Keep the index and the full listing in agreement.
func IsTransfer(arch, op string) bool {
	switch arch {
	case "amd64", "386":
		return op == "CALL" || strings.HasPrefix(op, "J") || strings.HasPrefix(op, "LOOP")
	case "arm64":
		switch op {
		case "BL", "BLR", "B", "BR", "CBZ", "CBNZ", "TBZ", "TBNZ":
			return true
		}
		return false
	}
	return op == "JMP" || op == "B" || op == "JAL" || op == "J"
}

// IndexDecoder reuses a listing across functions. The caller index needs
// only Go syntax for calls, jumps and possible stack accesses.
// Other architectures use the same decoder as the code view.
type IndexDecoder struct {
	rows []objfile.Inst
}

func (d *IndexDecoder) Decode(bin *objfile.Binary, fn *objfile.Func) ([]objfile.Inst, error) {
	if bin.Arch != "arm64" && bin.Arch != "amd64" && bin.Arch != "386" {
		return DecodeFunction(bin, fn)
	}
	if bin.Arch == "arm64" {
		armDecodeMu.Lock()
		defer armDecodeMu.Unlock()
	}
	d.rows = d.rows[:0]
	var armStack armStackRegs
	var ref uint64
	resolve := func(addr uint64) (string, uint64) {
		if ref == 0 && bin.Contains(addr) {
			ref = addr
		}
		return bin.Lookup(addr)
	}
	// Once an x86 register can hold a stack address, keep subsequent writes
	// for StackAccesses to track the alias until a call clears it.
	aliases := false
	mode := 64
	if bin.Arch == "386" {
		mode = 32
	}
	code := fn.Code()
	for off := 0; off < len(code); {
		pc := fn.Addr + uint64(off)
		var row objfile.Inst
		if bin.Arch == "arm64" {
			in, err := arm.Decode(code[off:])
			off += 4
			if err != nil || in.Op == 0 {
				if a, ok := decodeAtomic(code[off-4:]); ok {
					d.rows = append(d.rows, a.listing(pc))
				}
				continue
			}
			if !armStack.keep(in) {
				continue
			}
			row.Len, row.Op = 4, in.Op.String()
			row.Text = arm.GoSyntax(in, pc, resolve, nil)
		} else {
			in, err := x86.Decode(code[off:], mode)
			if err != nil || in.Op == 0 || in.Len == 0 {
				off++
				continue
			}
			// objfile corrects x86asm's extra ModRM byte for these instructions.
			if in.Op == x86.VZEROUPPER || in.Op == x86.VZEROALL {
				return DecodeFunction(bin, fn)
			}
			off += in.Len
			if !aliases && !x86IndexRow(in, &aliases) {
				continue
			}
			row.Len, row.Op = in.Len, in.Op.String()
			row.Text = x86.GoSyntax(in, pc, resolve)
		}
		row.Addr, row.Ref = pc, ref
		ref = 0
		row.Call = strings.HasPrefix(row.Text, "CALL ")
		if row.Op == "CALL" {
			aliases = false
		}
		d.rows = append(d.rows, row)
	}
	return d.rows, nil
}

// ARM64 prologues often copy SP into the frame pointer. Keep rows
// touching possible aliases and let StackScanner decide when they die.
// W and X register numbers share the same low five bits.
type armStackRegs uint32

func (regs armStackRegs) has(r arm.Reg) bool { return regs&(1<<(r&31)) != 0 }

func (regs *armStackRegs) keep(in arm.Inst) bool {
	if IsTransfer("arm64", in.Op.String()) {
		return true
	}
	switch in.Op {
	case arm.ADD, arm.SUB, arm.MOV:
		if src, ok := in.Args[1].(arm.RegSP); ok && src&31 == 31 {
			switch dst := in.Args[0].(type) {
			case arm.RegSP:
				*regs |= 1 << (dst & 31)
			case arm.Reg:
				*regs |= 1 << (dst & 31)
			}
			return true
		}
	}
	for _, a := range in.Args {
		switch v := a.(type) {
		case nil:
			return false
		case arm.Reg:
			if v <= arm.XZR && regs.has(v) {
				return true
			}
		case arm.RegSP:
			if regs.has(arm.Reg(v)) {
				return true
			}
		case arm.MemImmediate:
			return v.Base&31 == 31 || regs.has(arm.Reg(v.Base))
		}
	}
	return false
}

func x86IndexRow(in x86.Inst, aliases *bool) bool {
	if IsTransfer("amd64", in.Op.String()) {
		return true
	}
	for _, a := range in.Args {
		switch v := a.(type) {
		case nil:
			return false
		case x86.Reg:
			if (in.Op == x86.MOV || in.Op == x86.ADD || in.Op == x86.SUB) && (v == x86.RSP || v == x86.ESP || v == x86.SP || v == x86.SPB) && in.Args[0] != v {
				*aliases = true
				return true
			}
		case x86.Mem:
			if v.Base == x86.RSP || v.Base == x86.ESP || v.Base == x86.SP {
				*aliases = in.Op == x86.LEA
				return true
			}
		}
	}
	return false
}

// StackScanner follows copied stack addresses in instruction order.
type StackScanner struct {
	rows    []analysis.StackAccess
	aliases RegisterSet
}

func NewStackScanner(arch string, rows []objfile.Inst) StackScanner {
	if arch == "arm64" || arch == "wasm" {
		return StackScanner{}
	}
	return StackScanner{rows: analysis.StackAccesses(arch, rows)}
}

// NeedsEffects lets the index skip detailed decoding of ordinary moves
// whose direction the generic stack scanner already knows.
func (s *StackScanner) NeedsEffects(i int, op string) bool {
	if s.rows == nil {
		return !IsTransfer("arm64", op) || op == "BL" || op == "BLR"
	}
	switch op {
	case "MOV", "MOVSX", "MOVSXD", "MOVZX", "MOVSS", "MOVSD_XMM", "MOVUPS", "MOVAPS":
		return false
	}
	return s.rows[i].Regs > 0
}

func (s *StackScanner) Access(i int, op string, e *Effects) analysis.StackAccess {
	if s.rows != nil {
		return s.rows[i]
	}
	// ARM64 needs decoded destinations for register pairs and atomics
	// that write their first operand in Go syntax.
	if e == nil {
		return analysis.StackAccess{}
	}
	if e.Flow == FlowCall {
		s.aliases = RegisterSet{}
		return analysis.StackAccess{}
	}
	var access analysis.StackAccess
	if a := e.Address; a != nil && a.Index == NoRegister && (a.Base == SP || s.aliases.Has(a.Base)) {
		access = analysis.StackAccess{Regs: 1, Slots: 1, Store: e.Store}
		switch op {
		case "LDP", "LDPSW", "STP", "LDXP", "LDAXP", "STXP", "STLXP":
			access.Regs = 2
		}
		for _, operand := range e.Operands {
			if operand.Kind == OperandMemory {
				access.Slots = max(1, (operand.Bits+63)/64)
			}
		}
	}
	s.aliases.lo &^= e.Writes.lo
	s.aliases.hi &^= e.Writes.hi
	if (op == "ADD" || op == "SUB" || op == "MOV") && e.Reads.Has(SP) && len(e.Operands) > 0 {
		s.aliases.Add(e.Operands[0].Register)
	}
	return access
}

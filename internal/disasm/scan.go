package disasm

import (
	"slices"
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
// touching possible aliases and let StackAccesses decide when they die.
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

// StackAccesses adapts the decoded rows to the stack scanner's
// destination-last convention without changing either caller's listing.
func StackAccesses(arch string, entry uint64, raw []byte, rows []objfile.Inst) []analysis.StackAccess {
	if arch == "arm64" {
		cloned := false
		for i, row := range rows {
			off := row.Addr - entry
			if off >= uint64(len(raw)) || !strings.HasPrefix(row.Op, "CAS") {
				continue
			}
			a, ok := decodeAtomic(raw[off:])
			if !ok || !a.writesFirst() {
				continue
			}
			if !cloned {
				rows = slices.Clone(rows)
				cloned = true
			}
			a.s, a.t = a.t, a.s
			rows[i].Text = a.listing(row.Addr).Text
		}
	}
	return analysis.StackAccesses(arch, rows)
}

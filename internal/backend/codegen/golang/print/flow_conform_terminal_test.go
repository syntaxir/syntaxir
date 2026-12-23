package print_test

import (
	"fmt"

	"syntaxir.dev/sxir/internal/ir/code/exec/prim"
	"syntaxir.dev/sxir/internal/ir/code/exec/ref"
)

// terminalRun is what the terminal program of flow.skipTerminal does on an input, as the conformance
// check models it: whether it matches, the offset where its match ends and the position units that
// its terminals advance over, those that the program later backtracks over included.
type terminalRun struct {
	ok    bool
	end   int
	units int
}

// runTerminal runs the terminal program p on the input from the offset pos, on the input model
// (ref.Input) and apart from the runtime library: an operation is its code and its length in words,
// then its operands (prim.TerminalOpClass and the constants after it). A guard tests the next
// character without advancing over it, and a guard of a class advances over the character it tests
// as the class that begins its alternative.
func runTerminal(in *ref.Input, p prim.TerminalProgram, pos int) terminalRun {
	r := terminalRun{}
	r.ok, r.end = r.op(in, p, 0, pos)
	return r
}

// op runs the operation at pc from the offset pos and returns whether it matched and where.
func (r *terminalRun) op(in *ref.Input, p prim.TerminalProgram, pc, pos int) (bool, int) {
	code := p.Code
	end := pc + int(code[pc+1])
	switch code[pc] {
	case prim.TerminalOpClass:
		return r.class(in, p.Classes[code[pc+2]], pos)
	case prim.TerminalOpLiteral:
		// A literal advances over nothing where it fails.
		after, ok := in.MatchPrefix(pos, p.Lits[code[pc+2]], false)
		if !ok {
			return false, pos
		}
		r.units += in.Position(after) - in.Position(pos)
		return true, after
	case prim.TerminalOpSeq:
		return r.seq(in, p, pc+2, end, pos)
	case prim.TerminalOpChoice:
		// The dispatch table at pc+2 selects among the guarded alternatives as their guards do.
		// The units of a failed alternative stay: the program counts each advance, backtracked or not.
		for at := pc + 3; at < end; at += int(code[at+1]) {
			if ok, after := r.op(in, p, at, pos); ok {
				return true, after
			}
		}
		return false, pos
	case prim.TerminalOpOptional:
		if ok, after := r.op(in, p, pc+2, pos); ok {
			return true, after
		}
		return true, pos
	case prim.TerminalOpNot:
		if ok, _ := r.op(in, p, pc+2, pos); ok {
			return false, pos
		}
		return true, pos
	case prim.TerminalOpGuard:
		if !in.MatchClass(pos, ranges(p.Classes[code[pc+2]])) {
			return false, pos
		}
		return r.op(in, p, pc+4, pos)
	case prim.TerminalOpGuardClass:
		ok, after := r.class(in, p.Classes[code[pc+2]], pos)
		if !ok {
			return false, pos
		}
		return r.seq(in, p, pc+4, end, after)
	}
	panic(fmt.Sprintf("terminal program: operation %d at %d", code[pc], pc))
}

// seq runs the operations from pc to end in turn from the offset pos.
func (r *terminalRun) seq(in *ref.Input, p prim.TerminalProgram, pc, end, pos int) (bool, int) {
	for at := pc; at < end; at += int(p.Code[at+1]) {
		ok, after := r.op(in, p, at, pos)
		if !ok {
			return false, pos
		}
		pos = after
	}
	return true, pos
}

// class matches one character of the class c at the offset pos.
func (r *terminalRun) class(in *ref.Input, c prim.Charset, pos int) (bool, int) {
	if !in.MatchClass(pos, ranges(c)) {
		return false, pos
	}
	_, size, _ := in.At(pos)
	r.units++
	return true, pos + size
}

func ranges(c prim.Charset) ref.Ranges {
	r := ref.Ranges{Negated: c.Negated}
	for _, x := range c.Ranges {
		r.Ranges = append(r.Ranges, [2]rune{x.Lo, x.Hi})
	}
	return r
}

package bytecode

import "fmt"

// FlowType is the type of the value that a register of a Flow body holds at an instruction
// (Register Types of the specification). Each operation fixes the types of the registers it reads
// and writes (FlowShape), and a loaded body reads each register as the type that every path to the
// read leaves in it (Flow.Types).
type FlowType uint8

const (
	// FlowTUnset is the type of a register that some path leaves unwritten, or that the paths leave
	// holding values of different types: a register no instruction may read.
	FlowTUnset FlowType = iota
	// FlowTInt is an integer: a position, a count, a length, an expectation label.
	FlowTInt
	// FlowTBool is a truth value.
	FlowTBool
	// FlowTRune is a character.
	FlowTRune
	// FlowTNode is a value of the parse: a node, or the null value.
	FlowTNode
	// FlowTText is a string: the text of a range of the input or of a literal.
	FlowTText
	// FlowTVals is a list of values being gathered.
	FlowTVals
	// FlowTMark is a mark of the whole parser state (MARK).
	FlowTMark
	// FlowTExpMark is a mark of the recorded expectations (ISOLATE).
	FlowTExpMark
	// FlowTExpIDs is a list of expectations.
	FlowTExpIDs
	// FlowTFrame is a capture frame.
	FlowTFrame
	// FlowTError is a syntax error.
	FlowTError
	// FlowTRun is the run of a repetition that a Document parse resumes.
	FlowTRun
	// FlowTNull is the null value of CONST, and the null value that MATCHLIT and MATCHLITJUMP write:
	// the zero value of a register of any type but int and bool, which a read takes as the zero of
	// the type it reads (the null node, the empty list, the zero mark, the character 0).
	FlowTNull
	numFlowTypes
)

// The types of FlowShapes, by short name.
const (
	ti = FlowTInt
	tb = FlowTBool
	tr = FlowTRune
	tn = FlowTNode
	tt = FlowTText
	tv = FlowTVals
	tm = FlowTMark
	tx = FlowTExpMark
	te = FlowTExpIDs
	tf = FlowTFrame
	ty = FlowTError
	tu = FlowTRun
	tz = FlowTNull
)

var flowTypeNames = [...]string{"unset", "int", "bool", "rune", "node", "text", "vals", "mark", "expmark", "expids", "frame", "error", "run", "null"}

func (t FlowType) String() string {
	if int(t) < len(flowTypeNames) {
		return flowTypeNames[t]
	}
	return fmt.Sprintf("FlowType(%d)", uint8(t))
}

// Nullable reports whether the null value is a value of t: every type but int and bool.
func (t FlowType) Nullable() bool { return t != FlowTInt && t != FlowTBool && t != FlowTUnset }

// FlowTypeSet is a set of types, a bit 1<<t for each type t.
type FlowTypeSet uint32

// Has reports whether s holds t.
func (s FlowTypeSet) Has(t FlowType) bool { return s&(1<<t) != 0 }

// FlowTyping holds the types of the registers of a Flow body that Flow.Types found.
type FlowTyping struct {
	// Dst and Args hold, by instruction, the type of each destination and argument register: the
	// type the instruction writes, FlowTNull for the null value, and the type it reads, which for a
	// register that holds the null value is the type the operation reads it as (for EQ and NE, the
	// type of the other argument). The destination type of a discarded destination is the type the
	// operation would write. Both are nil for an instruction that no path reaches.
	Dst, Args [][]FlowType
	// Holds holds, by register, the types that some reached instruction writes to it or reads from
	// it (FlowTNull included).
	Holds []FlowTypeSet
}

// Types checks the types of the registers of f and returns them: on every path from the first
// instruction, each instruction that reads a register finds in it a value of the type its operation
// reads (FlowShape). A path leaves in a register the type of its last write: the immediate's for
// CONST (FlowTNull for the null value), the argument's for MOVE, the operation's otherwise. Where
// paths meet, a register holds the type they agree on; the null value and a value of another type
// that may be null give that type; anything else leaves it unreadable (FlowTUnset). A register reads
// as its operation's type, or as any type that may be null when it holds the null value. MOVE reads
// any type. EQ and NE read two integers or characters, two bools, or two values of one of the types
// node, text, frame, error and run (the null value matching any). LT and LE read two integers or
// characters. An instruction that continues at its target leaves there only the types of the
// destinations it writes before it does (FlowOp.TargetWrites).
//
// The operations, registers and targets must be in range, as ValidateModule checks before it calls
// Types.
func (f *Flow) Types() (*FlowTyping, error) {
	n, nr := len(f.Code), f.Regs
	ty := &FlowTyping{Dst: make([][]FlowType, n), Args: make([][]FlowType, n), Holds: make([]FlowTypeSet, nr)}
	if n == 0 {
		return ty, nil
	}
	in := make([]FlowType, n*nr) // the types at the entry of each reached instruction
	reached := make([]bool, n)
	queued := make([]bool, n)
	reached[0], queued[0] = true, true // every register starts unset
	work := []int{0}
	out, at := make([]FlowType, nr), make([]FlowType, nr)
	flow := func(to int, out []FlowType) {
		set := in[to*nr : (to+1)*nr]
		changed := false
		if !reached[to] {
			reached[to], changed = true, true
			copy(set, out)
		} else {
			for i := range set {
				if v := joinFlowTypes(set[i], out[i]); v != set[i] {
					set[i], changed = v, true
				}
			}
		}
		if changed && !queued[to] {
			queued[to] = true
			work = append(work, to)
		}
	}
	for len(work) > 0 {
		pc := work[len(work)-1]
		work = work[:len(work)-1]
		queued[pc] = false
		ins := &f.Code[pc]
		copy(out, in[pc*nr:(pc+1)*nr])
		args, dst, err := flowInstrTypes(ins, out)
		if err != nil {
			return nil, fmt.Errorf("%v at %d: %w", ins.Op, pc, err)
		}
		copy(at, out)
		jumps := 0
		if s, _ := ins.Op.Shape(); s.Target {
			jumps = ins.Op.TargetWrites()
		}
		for i, d := range ins.Dst {
			if d >= 0 {
				out[d] = dst[i]
				if i < jumps {
					at[d] = dst[i]
				}
			}
		}
		ty.Args[pc], ty.Dst[pc] = args, dst
		if !ins.Op.Ends() && pc+1 < n {
			flow(pc+1, out)
		}
		if s, _ := ins.Op.Shape(); s.Target {
			flow(ins.Target, at)
		}
	}
	for pc := range f.Code {
		if !reached[pc] {
			continue
		}
		ins := &f.Code[pc]
		for i, a := range ins.Args {
			ty.Holds[a] |= 1 << ty.Args[pc][i]
		}
		for i, d := range ins.Dst {
			if d >= 0 {
				ty.Holds[d] |= 1 << ty.Dst[pc][i]
			}
		}
	}
	return ty, nil
}

// joinFlowTypes returns the type of a register that holds a on some paths and b on others.
func joinFlowTypes(a, b FlowType) FlowType {
	switch {
	case a == b:
		return a
	case a == FlowTNull && b.Nullable():
		return b
	case b == FlowTNull && a.Nullable():
		return a
	}
	return FlowTUnset
}

// flowInstrTypes returns the types that the instruction in reads and writes when its registers hold
// the types regs, or an error when a register does not hold what it reads.
func flowInstrTypes(in *FlowInstr, regs []FlowType) (args, dst []FlowType, err error) {
	s, _ := in.Op.Shape()
	have := func(i int) FlowType { return regs[in.Args[i]] }
	bad := func(i int, want string) error {
		return fmt.Errorf("register %d holds %v, not %s", in.Args[i], have(i), want)
	}
	if !s.Poly {
		args = make([]FlowType, len(in.Args))
		for i, want := range s.ArgTypes {
			switch got := have(i); {
			case got == want:
			case got == FlowTNull && want.Nullable():
			default:
				return nil, nil, bad(i, want.String())
			}
			args[i] = want
		}
		return args, s.DstTypes, nil
	}
	switch in.Op {
	case FlowConst:
		switch in.Imm.(type) {
		case nil:
			return []FlowType{}, []FlowType{FlowTNull}, nil
		case bool:
			return []FlowType{}, []FlowType{FlowTBool}, nil
		case int:
			return []FlowType{}, []FlowType{FlowTInt}, nil
		}
		return nil, nil, fmt.Errorf("a constant of type %T", in.Imm)
	case FlowMove:
		if have(0) == FlowTUnset {
			return nil, nil, bad(0, "a value")
		}
		return []FlowType{have(0)}, []FlowType{have(0)}, nil
	case FlowEq, FlowNe:
		a, b := have(0), have(1)
		switch {
		case flowInteger(a) && flowInteger(b), a == FlowTBool && b == FlowTBool:
		case a == FlowTNull && b == FlowTNull:
			// Two null values: compared as nodes, both the null node.
			a, b = FlowTNode, FlowTNode
		case flowComparable(a) && (b == a || b == FlowTNull):
			b = a
		case flowComparable(b) && a == FlowTNull:
			a = b
		default:
			return nil, nil, fmt.Errorf("registers %d and %d hold %v and %v, which do not compare", in.Args[0], in.Args[1], a, b)
		}
		return []FlowType{a, b}, s.DstTypes, nil
	case FlowLt, FlowLe:
		for i := range 2 {
			if !flowInteger(have(i)) {
				return nil, nil, bad(i, "an int or a rune")
			}
		}
		return []FlowType{have(0), have(1)}, s.DstTypes, nil
	}
	return nil, nil, fmt.Errorf("internal error: polymorphic operation without types")
}

// flowInteger reports whether t compares as an integer: an int or a character.
func flowInteger(t FlowType) bool { return t == FlowTInt || t == FlowTRune }

// flowComparable reports whether two values of t compare by EQ and NE.
func flowComparable(t FlowType) bool {
	switch t {
	case FlowTNode, FlowTText, FlowTFrame, FlowTError, FlowTRun:
		return true
	}
	return false
}

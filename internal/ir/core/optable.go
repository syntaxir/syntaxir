package core

import (
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"
)

// Operator selection by the next character (design record 087, mechanism C).
//
// The longest match of the operators of an Operators Rule tries every operator of a list at a
// position. An operator whose line must match one of a few terminals first fails at once where the
// next character can begin none of them: it consumes nothing, counts no unit, passes no cut, calls no
// rule and records only the expectations of those terminals at the position. An OpTable holds, for
// each next character, the operators of a list that are not known to fail so, and for each operator
// the expectations that it records when it does. A longest match that reads the table runs the
// operators of the row of the next character and passes over the others, recording their
// expectations, in declaration order.

// The rows of an OpTable: one for each ASCII character, OpRowOther for every other character, which
// holds every operator, and OpRowEnd for the end of the input.
const (
	OpRowOther = 128
	OpRowEnd   = 129
	OpRows     = 130
)

// OpTableMax is the most operators that a list with a dispatch table has: a row is one word, which a
// longest match holds while it tries the operators. A longer list has no table, and its longest
// match runs every operator.
const OpTableMax = 64

// OpTable is the dispatch table of a list of operators of an Operators Rule: its prefix operators,
// or its infix and postfix operators, in declaration order (OperatorsRule.Prefix, OperatorsRule.Led).
type OpTable struct {
	// Rows holds the rows: bit i of row c is set when the longest match runs operator i of the list
	// where the next character is c. A row is a superset of the operators that can match there.
	Rows [OpRows]uint64
	// Skip holds, for each operator of the list, the expectations that its line records when it
	// fails at its first terminals, in the order it records them: what the longest match records
	// when it passes over the operator. It is nil for an operator that every row holds.
	Skip [][]ExpID
}

// Row returns the row of the table for c: an ASCII character, OpRowOther or OpRowEnd.
func (t *OpTable) Row(c int) uint64 { return t.Rows[c] }

// Runs reports whether the row for c holds operator i of the list.
func (t *OpTable) Runs(c, i int) bool { return t.Rows[c]>>uint(i)&1 != 0 }

// Prefix returns the prefix operators of the rule, in declaration order.
func (o *OperatorsRule) Prefix() []*Operator { return o.list(true) }

// Led returns the infix and postfix operators of the rule, in declaration order.
func (o *OperatorsRule) Led() []*Operator { return o.list(false) }

const opPrefix = "prefix"

func (o *OperatorsRule) list(prefix bool) []*Operator {
	var out []*Operator
	for _, op := range o.Ops {
		if (op.Kind == opPrefix) == prefix {
			out = append(out, op)
		}
	}
	return out
}

// LineFirsts returns the terminals one of which the line body n must match first, in the order in
// which the evaluation of n fails at them where the next character can begin none: n then fails
// without consuming input, counting a unit, calling a rule or passing a cut, and records exactly the
// expectations of the terminals (First.Exp), in this order, at the position. ok is false when n is
// not known to fail so: when it can match nothing, or when the way to a first terminal passes
// anything but the first items of sequences, captures, discards, text and terminal regions, and the
// alternatives of choices. In particular the way passes no call, no cut, no lookahead, no predicate,
// no label and no literal under #missing, which a parse that inserts missing tokens can match
// where the next character is not its own.
func LineFirsts(n Node) (firsts []*First, ok bool) {
	switch n := n.(type) {
	case *Lit:
		if n.Text == "" {
			return nil, false
		}
		r, _ := utf8.DecodeRuneInString(n.Text)
		if n.Fold && ('A' <= r && r <= 'Z' || 'a' <= r && r <= 'z') {
			return []*First{{Lit: true, Fold: true, Rune: r | 0x20, Exp: n.Exp}}, true
		}
		return []*First{{Lit: true, Rune: r, Exp: n.Exp}}, true
	case *ClassNode:
		return []*First{{Class: n.Class, Exp: n.Class.Exp}}, true
	case *ClassRun:
		if len(n.Classes) == 0 {
			return nil, false
		}
		return []*First{{Class: n.Classes[0], Exp: n.Classes[0].Exp}}, true
	case *Seq:
		if len(n.Items) == 0 {
			return nil, false
		}
		return LineFirsts(n.Items[0])
	case *Capture:
		return LineFirsts(n.Body)
	case *Text:
		return LineFirsts(n.Body)
	case *Drop:
		return LineFirsts(n.Body)
	case *Terminal:
		return LineFirsts(n.Body)
	case *Choice:
		if len(n.Alts) == 0 {
			return nil, false
		}
		for _, a := range n.Alts {
			fs, ok := LineFirsts(a.Body)
			if !ok {
				return nil, false
			}
			firsts = append(firsts, fs...)
		}
		return firsts, true
	}
	return nil, false
}

// begins reports whether the terminal f can match where the next character is the row c of an
// OpTable. It reports true for OpRowOther: the table decides only by an ASCII character and by the
// end of the input, where every terminal that fails examines the one unit at the position. At any
// other character what a failing terminal reads and examines depends on the terminal and on the
// position unit (a literal compares its first unit, a class decodes the character), so every
// operator runs there.
func (f *First) begins(c int) bool {
	switch {
	case c == OpRowEnd:
		return false
	case c == OpRowOther:
		return true
	case f.Lit:
		return f.Rune == rune(c) || f.Fold && f.Rune-'a'+'A' == rune(c)
	}
	in := slices.ContainsFunc(f.Class.Ranges, func(r Range) bool { return r.Lo <= rune(c) && rune(c) <= r.Hi })
	return in != f.Class.Negated
}

// NewOpTable returns the dispatch table of the operators ops, a list of an Operators Rule in
// declaration order, or nil when the next character rules out none of them, when no line has first
// terminals (LineFirsts), and for a list of more than OpTableMax operators.
func NewOpTable(ops []*Operator) *OpTable {
	if len(ops) > OpTableMax {
		return nil
	}
	t := &OpTable{Skip: make([][]ExpID, len(ops))}
	any := false
	for i, op := range ops {
		firsts, ok := LineFirsts(op.Line.Body)
		for c := range OpRows {
			if !ok || slices.ContainsFunc(firsts, func(f *First) bool { return f.begins(c) }) {
				t.Rows[c] |= 1 << uint(i)
			}
		}
		if ok {
			any = true
			for _, f := range firsts {
				t.Skip[i] = append(t.Skip[i], f.Exp)
			}
		}
	}
	if !any {
		return nil
	}
	return t
}

// sameOpTable reports whether two dispatch tables are equal, nil only to nil.
func sameOpTable(x, y *OpTable) bool {
	if x == nil || y == nil {
		return x == y
	}
	return x.Rows == y.Rows && slices.EqualFunc(x.Skip, y.Skip, func(a, b []ExpID) bool { return slices.Equal(a, b) })
}

// checkOpTables reports a dispatch table of o that is not the table of its operators (NewOpTable): a
// table that drops an operator from a row would make the longest match pass over an operator that
// can match.
func checkOpTables(o *OperatorsRule) error {
	if o.PrefixTable != nil && !sameOpTable(o.PrefixTable, NewOpTable(o.Prefix())) {
		return fmt.Errorf("the dispatch table of the prefix operators is not that of their lines")
	}
	if o.LedTable != nil && !sameOpTable(o.LedTable, NewOpTable(o.Led())) {
		return fmt.Errorf("the dispatch table of the infix and postfix operators is not that of their lines")
	}
	return nil
}

// opTableString returns the table t of n operators as text: the operators that it passes over, each
// with the rows that leave it out as character ranges.
func opTableString(t *OpTable, n int) string {
	var b strings.Builder
	for i := range n {
		if t.Skip[i] == nil {
			continue
		}
		if b.Len() > 0 {
			b.WriteString(" ")
		}
		fmt.Fprintf(&b, "%d:", i)
		for c := 0; c < OpRows; c++ {
			if !t.Runs(c, i) {
				continue
			}
			hi := c
			for hi+1 < OpRowOther && c < OpRowOther && t.Runs(hi+1, i) {
				hi++
			}
			switch {
			case c == OpRowOther:
				b.WriteString("[other]")
			case c == OpRowEnd:
				b.WriteString("[end]")
			case hi == c:
				fmt.Fprintf(&b, "[%q]", rune(c))
			default:
				fmt.Fprintf(&b, "[%q-%q]", rune(c), rune(hi))
			}
			c = hi
		}
	}
	return b.String()
}

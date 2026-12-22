package core

import (
	"slices"
	"strings"
	"testing"
)

// opLine is an operator of the kind with the line body.
func opLine(kind string, body Node) *Operator {
	return &Operator{Kind: kind, Assoc: "left", Level: 1, Line: &OpLine{Body: body}}
}

// TestLineFirsts checks which line bodies have first terminals, and their expectations in the order
// of the line.
func TestLineFirsts(t *testing.T) {
	a, b, c := &Lit{Text: "a", Exp: 1}, &Lit{Text: "bc", Exp: 2}, &ClassNode{Class: &Class{Ranges: []Range{{'0', '9'}}, Exp: 3}}
	for _, tc := range []struct {
		name string
		n    Node
		want []ExpID
		ok   bool
	}{
		{"a literal", a, []ExpID{1}, true},
		{"a class", c, []ExpID{3}, true},
		{"the first item of a sequence", seq(b, &Call{Rule: 0}), []ExpID{2}, true},
		{"a capture of a text", &Capture{Slot: 0, Body: &Text{Body: a}}, []ExpID{1}, true},
		{"a discard in a terminal region", &Terminal{Body: &Drop{Body: c}}, []ExpID{3}, true},
		{"a choice, in the order of its alternatives", choice(b, c, a), []ExpID{2, 3, 1}, true},
		{"a choice in a sequence in a choice", choice(seq(choice(a, b), c), c), []ExpID{1, 2, 3}, true},
		{"a run of classes", &ClassRun{Classes: []*Class{c.Class, c.Class}}, []ExpID{3}, true},
		{"an empty literal", &Lit{Text: "", Exp: 4}, nil, false},
		{"an empty sequence", seq(), nil, false},
		{"a call", &Call{Rule: 0}, nil, false},
		{"a choice with a call", choice(a, &Call{Rule: 0}), nil, false},
		{"a sequence that begins with a call", seq(&Call{Rule: 0}, a), nil, false},
		{"a lookahead", &Look{Body: a}, nil, false},
		{"a cut", &Cut{}, nil, false},
	} {
		firsts, ok := LineFirsts(tc.n)
		var got []ExpID
		for _, f := range firsts {
			got = append(got, f.Exp)
		}
		if ok != tc.ok || !slices.Equal(got, tc.want) {
			t.Errorf("%s: expectations %v, %t; want %v, %t", tc.name, got, ok, tc.want, tc.ok)
		}
	}
}

// TestNewOpTable checks the rows of a dispatch table: an operator is in the row of every character
// that one of its first terminals can begin with, in the row of the characters that are not ASCII,
// and, without first terminals, in every row; the row of the end of the input holds only the operators
// without first terminals.
func TestNewOpTable(t *testing.T) {
	ops := []*Operator{
		opLine("infix", &Lit{Text: "+", Exp: 1}),
		opLine("infix", &Lit{Text: "and", Fold: true, Exp: 2}),
		opLine("infix", &ClassNode{Class: &Class{Ranges: []Range{{'a', 'c'}, {'é', 'é'}}, Exp: 3}}),
		opLine("infix", &ClassNode{Class: &Class{Ranges: []Range{{'0', 'z'}}, Negated: true, Exp: 4}}),
		opLine("postfix", &Call{Rule: 0}),
		opLine("infix", choice(&Lit{Text: "é", Exp: 5}, &Lit{Text: "+=", Exp: 6})),
		opLine("infix", &Lit{Text: "1x", Fold: true, Exp: 7}),
	}
	table := NewOpTable(ops)
	if table == nil {
		t.Fatal("the operators have no table")
	}
	row := func(c int) string {
		var b strings.Builder
		for i := range ops {
			if table.Runs(c, i) {
				b.WriteByte(byte('0' + i))
			}
		}
		return b.String()
	}
	for c, want := range map[int]string{'+': "0345", 'a': "124", 'A': "14", 'b': "24", 'N': "4", '1': "46", ' ': "34", 'z': "4", '~': "34", 0: "34", 127: "34",
		OpRowOther: "0123456", OpRowEnd: "4"} {
		if got := row(c); got != want {
			t.Errorf("row %d holds the operators %s, want %s", c, got, want)
		}
	}
	for i, want := range [][]ExpID{{1}, {2}, {3}, {4}, nil, {5, 6}, {7}} {
		if !slices.Equal(table.Skip[i], want) || (table.Skip[i] == nil) != (want == nil) {
			t.Errorf("operator %d records %v where it is passed over, want %v", i, table.Skip[i], want)
		}
	}
	if NewOpTable(ops[4:5]) != nil {
		t.Error("a list in which no line has first terminals has a table")
	}
	if NewOpTable(nil) != nil {
		t.Error("an empty list has a table")
	}
	// A row is one word: a list of OpTableMax operators has a table, whose last operator is the last
	// bit of a row, and a longer list has none.
	var many []*Operator
	for range OpTableMax {
		many = append(many, opLine("infix", &Lit{Text: "+", Exp: 1}))
	}
	if full := NewOpTable(many); full == nil || !full.Runs('+', OpTableMax-1) || full.Runs('-', OpTableMax-1) || full.Row(OpRowEnd) != 0 {
		t.Errorf("the table of %d operators is %v", OpTableMax, full)
	}
	if NewOpTable(append(many, opLine("infix", &Lit{Text: "+", Exp: 1}))) != nil {
		t.Errorf("a list of more than %d operators has a table", OpTableMax)
	}
}

// TestVerifyRefusesAWrongOpTable is the negative control of the tables in Core IR: the verifier
// refuses a table that drops an operator from a row, with which a longest match would pass over a
// line that can match, one that records other expectations, and a table of the other list.
func TestVerifyRefusesAWrongOpTable(t *testing.T) {
	build := func() (*Module, *OperatorsRule) {
		o := &OperatorsRule{
			Operands: []*OpLine{{Body: class('0', '9'), Want: true}},
			Ops: []*Operator{
				{ID: 1, Kind: "infix", Assoc: "left", Level: 1, Line: &OpLine{Body: lit("+"), Want: true}},
				{ID: 2, Kind: "infix", Assoc: "left", Level: 2, Line: &OpLine{Body: lit("*"), Want: true}},
				{ID: 3, Kind: "prefix", Assoc: "left", Level: 3, Line: &OpLine{Body: lit("-"), Want: true}},
			},
		}
		m := module(rule(0, "e", o))
		o.PrefixTable, o.LedTable = NewOpTable(o.Prefix()), NewOpTable(o.Led())
		return m, o
	}
	m, o := build()
	analyzed(t, m)
	if o.LedTable == nil || o.PrefixTable == nil || !strings.Contains(Print(m, false), "dispatch led 0:['+'][other] 1:['*'][other]") {
		t.Fatalf("the rule has no tables, or the listing does not show them:\n%s", Print(m, false))
	}
	for name, edit := range map[string]func(o *OperatorsRule){
		"a row that drops an operator":     func(o *OperatorsRule) { o.LedTable.Rows['+'] &^= 1 },
		"a row that drops every operator":  func(o *OperatorsRule) { o.LedTable.Rows[OpRowOther] = 0 },
		"a row with an operator too many":  func(o *OperatorsRule) { o.LedTable.Rows['-'] |= 2 },
		"another expectation":              func(o *OperatorsRule) { o.LedTable.Skip[0] = []ExpID{o.LedTable.Skip[1][0]} },
		"no expectation":                   func(o *OperatorsRule) { o.LedTable.Skip[1] = nil },
		"the table of the other operators": func(o *OperatorsRule) { o.PrefixTable = o.LedTable },
		"the end of the input in a row":    func(o *OperatorsRule) { o.PrefixTable.Rows[OpRowEnd] = 1 },
	} {
		m, o := build()
		Analyze(m)
		edit(o)
		if err := Verify(m); err == nil || !strings.Contains(err.Error(), "dispatch table") {
			t.Errorf("%s: the verifier reports %v", name, err)
		}
	}
}

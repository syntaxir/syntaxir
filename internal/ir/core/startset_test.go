package core

import (
	"slices"
	"testing"
	"unicode/utf8"
)

func TestStartSets(t *testing.T) {
	// r0 = "a"? [x-y];  r1 = &"b" r0 / !"c" "";  r2 = r2 "z" / "q" (left recursion);  r3 = (!.);
	// r4 = !"cd" .;  r5 = ("e")+ ;  r6 = ("e" / "")+
	m := module(
		rule(0, "r0", seq(&Opt{Body: lit("a")}, class('x', 'y'))),
		rule(1, "r1", choice(seq(&Look{Body: lit("b")}, &Call{Rule: 0}), seq(&Look{Neg: true, Body: lit("c")}, lit("")))),
		rule(2, "r2", choice(seq(&Call{Rule: 2}, lit("z")), lit("q"))),
		rule(3, "r3", &Look{Neg: true, Body: &Any{}}),
		rule(4, "r4", seq(&Look{Neg: true, Body: lit("cd")}, &Any{})),
		rule(5, "r5", &Repeat{Min: 1, Max: -1, Body: lit("e")}),
		rule(6, "r6", &Repeat{Min: 1, Max: -1, Body: choice(lit("e"), lit(""))}),
	)
	s := StartSets(m)
	all := []Range{{0, utf8.MaxRune}}
	for _, c := range []struct {
		rule int
		want Start
	}{
		{0, Start{Set: []Range{{'a', 'a'}, {'x', 'y'}}}},
		// &"b" r0 begins with nothing r0 can begin with before 'b'; !"c" "" succeeds empty before
		// every character but 'c', and at the end.
		{1, Start{Null: []Range{{0, 'b'}, {'d', utf8.MaxRune}}, End: true}},
		{2, Start{Set: []Range{{'q', 'q'}}}},
		{3, Start{End: true}},
		// A negative lookahead of a literal of two characters excludes nothing.
		{4, Start{Set: all}},
		{5, Start{Set: []Range{{'e', 'e'}}}},
		{6, Start{Set: []Range{{'e', 'e'}}, Null: all, End: true}},
	} {
		if got := s.Rule(c.rule); !sameStart(got, c.want) {
			t.Errorf("rule %s: start %+v, want %+v", m.Rules[c.rule].Name, got, c.want)
		}
	}
	// A node's start set agrees with its rule's: the cache holds the final round.
	if got := s.Of(m.Rules[0].Body); !sameStart(got, s.Rule(0)) {
		t.Errorf("Of(r0 body) = %+v", got)
	}
}

func TestLeadBytes(t *testing.T) {
	has := func(s ByteSet) []int {
		var out []int
		for b := range 256 {
			if s.Has(byte(b)) {
				out = append(out, b)
			}
		}
		return out
	}
	for _, c := range []struct {
		name         string
		set          []Range
		exact, maybe []int
	}{
		{"ascii", []Range{{'a', 'c'}}, []int{'a', 'b', 'c'}, nil},
		// é (U+00E9) is C3 A9; U+0100..U+07FF lead C4..DF.
		{"two bytes", []Range{{0xE9, 0xE9}}, nil, []int{0xC3}},
		{"across classes", []Range{{0x7E, 0x800}}, []int{0x7E, 0x7F}, append(seqInts(0xC2, 0xDF), 0xE0)},
		{"four bytes", []Range{{0x1F600, 0x1F600}}, nil, []int{0xF0}},
		// U+FFFD: its own lead EF, and every byte from 0x80 that an invalid or truncated sequence
		// begins with.
		{"replacement", []Range{{utf8.RuneError, utf8.RuneError}}, nil, seqInts(0x80, 0xFF)},
	} {
		exact, maybe := LeadBytes(c.set)
		if got := has(exact); !slices.Equal(got, c.exact) {
			t.Errorf("%s: exact %x, want %x", c.name, got, c.exact)
		}
		if got := has(maybe); !slices.Equal(got, c.maybe) {
			t.Errorf("%s: maybe %x, want %x", c.name, got, c.maybe)
		}
	}
}

func seqInts(lo, hi int) []int {
	var out []int
	for b := lo; b <= hi; b++ {
		out = append(out, b)
	}
	return out
}

func TestLeafRules(t *testing.T) {
	// id = [a-z]+;  num = [0-9] id?;  ws = [ ]* (a scan site);  stmt = id ws;  memo = "m";
	// rec = "(" rec? ")";  callsRec = rec;  vars reads a variable;  rcv = #recover;
	// short = [a-z]{1,3};  pair = [0-9] short?
	// id has an unbounded repetition, which no leaf has (it may be a threshold rule of record 097), so
	// num, which calls it, is none either.
	m := module(
		rule(0, "id", &Repeat{Min: 1, Max: -1, Body: class('a', 'z')}),
		rule(1, "num", seq(class('0', '9'), &Opt{Body: &Call{Rule: 0}})),
		rule(2, "ws", &Scan{Class: class(' ', ' ').Class, Max: -1, Site: 1}),
		rule(3, "stmt", seq(&Call{Rule: 0}, &Call{Rule: 2})),
		rule(4, "memo", lit("m")),
		rule(5, "rec", seq(lit("("), &Opt{Body: &Call{Rule: 5}}, lit(")"))),
		rule(6, "callsRec", &Call{Rule: 5}),
		rule(7, "vars", lit("v")),
		rule(8, "rcv", &Recover{Body: lit("r"), Skip: lit("s")}),
		rule(9, "transient", lit("t")),
		rule(10, "short", &Repeat{Min: 1, Max: 3, Body: class('a', 'z')}),
		rule(11, "pair", seq(class('0', '9'), &Opt{Body: &Call{Rule: 10}})),
	)
	m.Rules[4].Policy.Memo = true
	m.Rules[5].Policy.Rec = true
	m.Rules[7].Policy.Vars = []string{"x"}
	m.Rules[9].Policy.Memo, m.Rules[9].Policy.Transient = true, true
	Analyze(m)
	want := []bool{false, false, false, false, false, false, false, false, false, true, true, true}
	for id, w := range want {
		if got := m.Rules[id].Policy.Leaf; got != w {
			t.Errorf("rule %s: leaf=%v, want %v", m.Rules[id].Name, got, w)
		}
	}
	if err := CheckAttributes(m); err != nil {
		t.Errorf("CheckAttributes: %v", err)
	}
	m.Rules[3].Policy.Leaf = true
	if err := CheckAttributes(m); err == nil {
		t.Errorf("CheckAttributes accepts a leaf flag on a rule that calls a scan site")
	}
}

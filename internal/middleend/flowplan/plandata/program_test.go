package plandata

import (
	"maps"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/ir/core"
)

// TestReachText checks that the text of a reach (ReachFeature), with which a pipeline text provides
// it, reads back as the reach it was written from: none, an empty reach and entries of slots and
// wrappers in tables whose names hold no dot.
func TestReachText(t *testing.T) {
	for _, r := range []map[Entry]bool{
		nil,
		{},
		{{Table: "rules", ID: 0}: true, {Table: "rules", ID: 12, Wrapper: true}: true, {Table: "recRules", ID: 3}: true},
	} {
		text := formatReach(r)
		got, err := parseReach(text)
		if err != nil {
			t.Fatalf("%q: %v", text, err)
		}
		if (got == nil) != (r == nil) || !maps.Equal(got, r) {
			t.Errorf("%q reads as %v, not %v", text, got, r)
		}
	}
	if got := formatReach(map[Entry]bool{{Table: "rules", ID: 2}: true, {Table: "rules", ID: 10, Wrapper: true}: true}); got != "rules.10/wrapper rules.2" {
		t.Errorf("the reach is written %q", got)
	}
	for _, bad := range []string{"rules", "rules.x", ".1", "rules.-1"} {
		if _, err := parseReach(bad); err == nil {
			t.Errorf("%q reads as a reach", bad)
		}
	}
}

// TestLineEndsVerified checks that the input of the planning is refused when an end of a line does not fit the
// line (verifyLineEnds), and that its dump has each end.
func TestLineEndsVerified(t *testing.T) {
	action := &core.Local{Kind: core.LocalOp}
	pass, made := &core.OpLine{}, &core.OpLine{Action: action}
	text, tuple := &core.OpLine{Action: action, Span: true}, &core.OpLine{Action: action}
	cores := func(ends map[*core.OpLine]LineEnd) *Cores {
		m := &core.Module{Rules: []*core.Rule{nil, {Name: "e", Body: &core.OperatorsRule{
			Operands: []*core.OpLine{pass, made},
			Ops:      []*core.Operator{{ID: 0, Kind: "infix", Line: text}, {ID: 1, Kind: "postfix", Line: tuple}},
		}}}}
		return &Cores{Units: []Unit{{Label: "rules", Table: "rules", IR: &TableIR{M: m, LineEnds: ends}}}}
	}
	good := cores(map[*core.OpLine]LineEnd{pass: {Form: LinePass}, made: {Form: LineRead},
		text: {Form: LineMade, Records: true, Operator: true}, tuple: {Form: LineScalar}})
	if err := verifyCores(good); err != nil {
		t.Errorf("ends that fit their lines are refused: %v", err)
	}
	var b strings.Builder
	printCores(&b, good)
	const want = "unit rules table=rules\n  rule 1 e\n    end 0 pass\n    end 1 read\n    end 2 made records operator\n    end 3 scalar\n"
	if b.String() != want {
		t.Errorf("the ends are written\n%s\nnot\n%s", b.String(), want)
	}
	for _, c := range []struct {
		name string
		line *core.OpLine
		end  LineEnd
	}{
		{"a line of no rule", &core.OpLine{}, LineEnd{}},
		{"a value passed on by a line with an action", made, LineEnd{Form: LinePass}},
		{"a value passed on that an action records", pass, LineEnd{Form: LinePass, Records: true}},
		{"a value passed on by an operator", tuple, LineEnd{Form: LinePass}},
		{"the result of an action that the line does not have", pass, LineEnd{Form: LineMade}},
		{"the operator of an operand line", made, LineEnd{Form: LineRead, Operator: true}},
		{"an operator that is not the text of its match", tuple, LineEnd{Form: LineRead, Operator: true}},
		{"no form", made, LineEnd{Form: LineScalar + 1}},
	} {
		if err := verifyCores(cores(map[*core.OpLine]LineEnd{c.line: c.end})); err == nil {
			t.Errorf("%s: the end %s is not refused", c.name, c.end)
		}
	}
}

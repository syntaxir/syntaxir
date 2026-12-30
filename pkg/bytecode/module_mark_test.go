package bytecode_test

import (
	"fmt"
	"maps"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/runtime/program"
	"syntaxir.dev/sxir/internal/testing/enginetest"
	"syntaxir.dev/sxir/pkg/bytecode"
)

// TestModuleMarkValidation checks that a module is rejected if a rule or an operand line, whose end names
// the tuple that it makes, leaves the tuple unmarked, if any other line marks its tuple, whose mark
// nothing would clear, and if the captures of a scope become the fields of a value that is not the tuple
// of the scope, which a memo entry or an earlier tree may hold.
func TestModuleMarkValidation(t *testing.T) {
	t.Parallel()
	prog := enginetest.CompileBare(t, "rule main = x:e y:\"!\"\nrule e = #operators {\n    operand a:[0-9] b:[a-z]\n    level { infix left o:\"+\" }\n}\n")
	base := prog.Module()
	if err := program.ValidateModule(base); err != nil {
		t.Fatal(err)
	}
	main := -1
	for i, r := range base.Rules {
		if base.Strings[r.Name] == "main" && r.Value != nil && len(r.Scope) > 0 {
			main = i
		}
	}
	if main < 0 || len(base.OperatorsRules) != 1 || len(base.OperatorsRules[0].Operands[0].Scope) == 0 {
		t.Fatal("the module has no rule main or no operand line that shapes a value with captures")
	}
	for _, tc := range []struct {
		name, want string
		rule       func(s *bytecode.FlowShapeOf)
		lines      func(o *bytecode.OperatorsRuleInfo)
	}{
		{"unmarked tuple of a rule", "a tuple of its value is not marked", func(s *bytecode.FlowShapeOf) { s.Own = false }, nil},
		{"captures of a rule on a node", "the value of a scope with captures is not a tuple", func(s *bytecode.FlowShapeOf) { s.Tuple = false }, nil},
		{"unmarked tuple of an operand line", "own=false of its tuple", nil, func(o *bytecode.OperatorsRuleInfo) { o.Operands[0].Shape.Own = false }},
		{"captures of an operand line on a node", "the value of a scope with captures is not a tuple", nil, func(o *bytecode.OperatorsRuleInfo) { o.Operands[0].Shape.Tuple = false }},
		{"marked tuple of an operator line", "own=true of its tuple", nil, func(o *bytecode.OperatorsRuleInfo) { o.InfixPostfix[0].Line.Shape.Own = true }},
	} {
		m := *base
		if tc.rule != nil {
			m.Rules = append([]bytecode.RuleInfo(nil), base.Rules...)
			s := *m.Rules[main].Value
			tc.rule(&s)
			m.Rules[main].Value = &s
		}
		if tc.lines != nil {
			o := base.OperatorsRules[0]
			o.Operands = append([]bytecode.LineInfo(nil), o.Operands...)
			o.InfixPostfix = append([]bytecode.OperatorInfo(nil), o.InfixPostfix...)
			tc.lines(&o)
			m.OperatorsRules = []bytecode.OperatorsRuleInfo{o}
		}
		if err := program.ValidateModule(&m); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: got %v, want an error with %q", tc.name, err, tc.want)
		}
	}
}

// TestModuleInstructionMarks flips the mark of each instruction that makes a node, in modules whose rules
// return, gather, capture and splice nodes of every kind, and checks that the module is rejected: a node
// with a wrong mark is stored with the mark, or reaches the end of its rule without it.
func TestModuleInstructionMarks(t *testing.T) {
	t.Parallel()
	seen := map[string]int{}
	for _, src := range []string{
		"rule main = item* $$\nrule item = \"a\" [0-9] / [b-d] / name\nrule name = \"n\" \"m\"?\n",
		"rule main = (x:[a-z] y:\"!\")* z:(p:\"(\" q:[0-9]) $$\n",
		"rule main = (x:[0-9])* t t t (\"a\" / _s)? $$\nrule t = \"tt\" / \"u\"\nrule _s = [x-y] [0-9]\n",
		"rule main = _h \"x\" / [0-9]+\nrule _h = \"a\" [b-c]\n",
		"rule main = v:e => $v\nrule e = #operators {\n    operand a:[0-9] b:[a-z]\n    operand [A-Z]\n    level { infix left o:\"+\" p:\"!\" }\n}\n",
		"rule main = (stmt #recover(skip=[^;]* \";\"))* $$\nrule stmt = [a-z] \"=\" [0-9] \";\"#missing\n",
	} {
		base := enginetest.CompileBare(t, src).Module()
		if err := program.ValidateModule(base); err != nil {
			t.Fatal(err)
		}
		check := func(where string, f *bytecode.Flow) {
			for pc := range f.Code {
				in := &f.Code[pc]
				old, own := in.Imm, false
				switch x := in.Imm.(type) {
				case bool:
					if in.Op == bytecode.FlowConst {
						continue
					}
					in.Imm, own = !x, x
				case bytecode.FlowClassNodeOf:
					own, x.Own = x.Own, !x.Own
					in.Imm = x
				case bytecode.FlowLitNodeOf:
					own, x.Own = x.Own, !x.Own
					in.Imm = x
				case bytecode.FlowInsertionOf:
					own, x.Own = x.Own, !x.Own
					in.Imm = x
				case bytecode.FlowShapeOf:
					tuple := x.Mode == 2
					if in.Op == bytecode.FlowScopeValue {
						tuple = x.Tuple
					}
					if in.Op == bytecode.FlowShapeCapture && x.Mode == 0 {
						tuple, x.Elems = true, false
					}
					if !tuple || x.Elems && !x.Shared {
						continue // it makes no tuple, so the mark has no effect
					}
					own, x.Own = x.Own, !x.Own
					in.Imm = x
				default:
					continue
				}
				seen[fmt.Sprint(in.Op, " own=", own)]++
				if err := program.ValidateModule(base); err == nil {
					t.Errorf("%s: %v at %d: the module with own=%t is accepted\n%s", where, in.Op, pc, !own, src)
				}
				in.Imm = old
			}
		}
		for i, f := range base.Flows {
			check(base.Strings[base.Rules[i].Name], f)
		}
		for _, o := range base.OperatorsRules {
			for i, l := range o.Operands {
				check(fmt.Sprint("operand ", i), l.Flow)
			}
			for i, l := range o.InfixPostfix {
				check(fmt.Sprint("operator ", i), l.Line.Flow)
			}
		}
	}
	for _, want := range []string{"NEWSEQ own=true", "NEWSEQ own=false", "NEWLIST own=true", "NEWLIST own=false", "SCOPEVALUE own=false",
		"MATCHCLASSNODE own=true", "MATCHCLASSNODE own=false", "MATCHLITNODE own=true", "MATCHLITNODE own=false"} {
		if seen[want] == 0 {
			t.Errorf("no module has an instruction %s; there are %v", want, seen)
		}
	}
	t.Log(seen)
}

// TestModuleMarkFlows checks the marks of bodies that no lowering writes.
func TestModuleMarkFlows(t *testing.T) {
	t.Parallel()
	base := enginetest.CompileBare(t, "rule main = (x:e)* y:e\nrule e = [0-9] / f\nrule f = [a-z] \"!\"\n").Module()
	main := -1
	for i, r := range base.Rules {
		if base.Strings[r.Name] == "main" && r.Value != nil {
			main = i
		}
	}
	if main < 0 || len(base.Scopes) == 0 {
		t.Fatal("the module has no rule main with a value shape or no scope")
	}
	ins := func(op bytecode.FlowOp, imm any, dst, args []int) bytecode.FlowInstr {
		return bytecode.FlowInstr{Op: op, Dst: dst, Args: args, Imm: imm}
	}
	pos, kids := ins(bytecode.FlowPos, nil, []int{1}, nil), ins(bytecode.FlowNewVals, 0, []int{2}, nil)
	seq := func(own bool) bytecode.FlowInstr { return ins(bytecode.FlowNewSeq, own, []int{0}, []int{1, 2}) }
	push := ins(bytecode.FlowPushKid, nil, nil, []int{0})
	frame := ins(bytecode.FlowNewFrame, 0, []int{3}, nil)
	attach := ins(bytecode.FlowAttachFrame, 0, []int{0}, []int{0, 1, 3})
	null, ret := ins(bytecode.FlowConst, nil, []int{0}, nil), ins(bytecode.FlowReturnOk, nil, nil, []int{0})
	insert := func(own bool) bytecode.FlowInstr {
		return ins(bytecode.FlowInsertMissing, bytecode.FlowInsertionOf{Site: 1, Own: own}, []int{4, 5}, []int{1, 6})
	}
	noIDs := ins(bytecode.FlowConst, nil, []int{6}, nil)
	for _, tc := range []struct {
		name, want string
		code       []bytecode.FlowInstr
	}{
		{"the tuple of the rule", "", []bytecode.FlowInstr{pos, kids, seq(true), ret}},
		{"captures of an element", "", []bytecode.FlowInstr{pos, kids, seq(false), frame, attach, push, null, ret}},
		{"captures of a stored tuple", "not a tuple made for them", []bytecode.FlowInstr{pos, kids, seq(false), push, frame, attach, push, null, ret}},
		{"captures of the tuple of the rule", "not a tuple made for them", []bytecode.FlowInstr{pos, kids, seq(true), frame, attach, push, null, ret}},
		{"an insertion", "", []bytecode.FlowInstr{pos, noIDs, insert(false), null, ret}},
		{"a marked insertion", "no node to mark", []bytecode.FlowInstr{pos, noIDs, insert(true), null, ret}},
	} {
		m := *base
		m.Flows = maps.Clone(base.Flows)
		m.Flows[main] = &bytecode.Flow{Regs: 7, Code: tc.code}
		err := program.ValidateModule(&m)
		if tc.want == "" && err != nil || tc.want != "" && (err == nil || !strings.Contains(err.Error(), tc.want)) {
			t.Errorf("%s: got %v, want an error with %q", tc.name, err, tc.want)
		}
	}
}

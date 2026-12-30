package bytecode_test

import (
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/runtime/engine"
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
	copied := ins(bytecode.FlowMove, nil, []int{4}, []int{0})
	pushCopy := ins(bytecode.FlowPushKid, nil, nil, []int{4})
	attachCopy := ins(bytecode.FlowAttachFrame, 0, []int{5}, []int{4, 1, 3})
	retCopy := ins(bytecode.FlowReturnOk, nil, nil, []int{4})
	unfresh := ins(bytecode.FlowUnfresh, nil, nil, []int{4})
	unfreshFirst := ins(bytecode.FlowUnfresh, nil, nil, []int{0})
	other := func(own bool) bytecode.FlowInstr {
		return ins(bytecode.FlowNewSeq, own, []int{4}, []int{1, 2})
	}
	emit := ins(bytecode.FlowEmitStream, nil, nil, []int{0})
	yes := ins(bytecode.FlowConst, true, []int{6}, nil)
	item := ins(bytecode.FlowCheckpointItem, nil, nil, []int{0})
	slot := ins(bytecode.FlowCheckpointSlot, nil, nil, []int{0})
	checkpoint := ins(bytecode.FlowCheckpoint, nil, nil, []int{1, 6, 0, 6})
	restore := ins(bytecode.FlowRestoreItem, nil, []int{0}, nil)
	restoreSlot := ins(bytecode.FlowRestoreSlot, nil, []int{0}, nil)
	jump := func(op bytecode.FlowOp, to int, args ...int) bytecode.FlowInstr {
		return bytecode.FlowInstr{Op: op, Args: args, Target: to}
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
		{"captures of a tuple stored through a copy", "not a tuple made for them", []bytecode.FlowInstr{pos, kids, seq(false), copied, pushCopy, frame, attach, push, null, ret}},
		{"captures of a copy of a stored tuple", "not a tuple made for them", []bytecode.FlowInstr{pos, kids, seq(false), copied, push, frame, attachCopy, null, ret}},
		{"captures of a copy", "", []bytecode.FlowInstr{pos, kids, seq(false), copied, frame, attachCopy, push, null, ret}},
		{"captures of a tuple stored through a copy on one path", "not a tuple made for them", []bytecode.FlowInstr{
			pos, kids, seq(false), copied, frame, yes, jump(bytecode.FlowJumpFalse, 8, 6), pushCopy, attach, push, null, ret}},
		{"captures of a new tuple in each iteration", "", []bytecode.FlowInstr{
			pos, kids, frame, yes, seq(false), copied, attach, pushCopy, jump(bytecode.FlowJumpFalse, 11, 6),
			ins(bytecode.FlowStep, nil, []int{1}, []int{1}), jump(bytecode.FlowJump, 4), null, ret}},
		{"captures of the tuple of an earlier iteration", "not a tuple made for them", []bytecode.FlowInstr{
			pos, kids, frame, yes, seq(false), attach, push, jump(bytecode.FlowJumpFalse, 10, 6),
			ins(bytecode.FlowStep, nil, []int{1}, []int{1}), jump(bytecode.FlowJump, 5), null, ret}},
		{"a marked tuple stored through a copy", "nothing clears its mark", []bytecode.FlowInstr{pos, kids, seq(true), copied, pushCopy, null, ret}},
		{"a marked tuple cleared through a copy and stored", "", []bytecode.FlowInstr{pos, kids, seq(true), copied, unfresh, push, null, ret}},
		{"a mark cleared through a register that holds the node on one path only", "nothing clears its mark", []bytecode.FlowInstr{
			pos, kids, yes, seq(true), jump(bytecode.FlowJumpFalse, 7, 6), copied, jump(bytecode.FlowJump, 8), other(true),
			unfreshFirst, pushCopy, null, ret}},
		{"a mark cleared through a register that holds the node on every path", "", []bytecode.FlowInstr{
			pos, kids, yes, seq(true), jump(bytecode.FlowJumpFalse, 7, 6), copied, jump(bytecode.FlowJump, 8), copied,
			unfreshFirst, pushCopy, null, ret}},
		{"marks cleared through both registers", "", []bytecode.FlowInstr{
			pos, kids, yes, seq(true), jump(bytecode.FlowJumpFalse, 7, 6), copied, jump(bytecode.FlowJump, 8), other(true),
			unfreshFirst, unfresh, pushCopy, push, null, ret}},
		{"captures of a tuple that another register stored on one path", "not a tuple made for them", []bytecode.FlowInstr{
			pos, kids, yes, seq(false), frame, jump(bytecode.FlowJumpFalse, 8, 6), copied, jump(bytecode.FlowJump, 9), other(false),
			push, attachCopy, null, ret}},
		{"the copy of the tuple of the rule", "", []bytecode.FlowInstr{pos, kids, seq(true), copied, retCopy}},
		{"an unmarked tuple of the rule", "is not marked own", []bytecode.FlowInstr{pos, kids, seq(false), ret}},
		{"a stored and returned tuple", "is not marked own", []bytecode.FlowInstr{pos, kids, seq(false), copied, pushCopy, ret}},
		{"a stream element", "", []bytecode.FlowInstr{pos, kids, seq(false), emit, null, ret}},
		{"a marked stream element", "nothing clears its mark", []bytecode.FlowInstr{pos, kids, seq(true), emit, null, ret}},
		{"nodes in a checkpoint", "", []bytecode.FlowInstr{pos, kids, yes, seq(false), item, slot, checkpoint, push, null, ret}},
		{"a marked item in a checkpoint", "nothing clears its mark", []bytecode.FlowInstr{pos, kids, seq(true), item, null, ret}},
		{"a marked capture in a checkpoint", "nothing clears its mark", []bytecode.FlowInstr{pos, kids, seq(true), slot, null, ret}},
		{"a marked element in a checkpoint", "nothing clears its mark", []bytecode.FlowInstr{pos, kids, yes, seq(true), checkpoint, null, ret}},
		{"captures of a tuple in a checkpoint", "not a tuple made for them", []bytecode.FlowInstr{pos, kids, seq(false), item, frame, attach, push, null, ret}},
		{"captures of a restored item", "not a tuple made for them", []bytecode.FlowInstr{pos, restore, frame, attach, push, null, ret}},
		{"captures of a restored capture", "not a tuple made for them", []bytecode.FlowInstr{pos, restoreSlot, frame, attach, push, null, ret}},
		{"a restored item as the value of the rule", "", []bytecode.FlowInstr{pos, restore, ret}},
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

// checkMarkWork checks that the work of the check of the marks of the module m grows with the size of
// its bodies: each instruction is visited once, with only the registers that hold a node of interest
// there. No path that jumps back changes a state, so no body of a compiled module comes near the bound
// where the check gives up. It returns the number of instructions of the largest body.
func checkMarkWork(t *testing.T, name string, m *bytecode.Module, nodes int) int {
	t.Helper()
	largest := 0
	bytecode.CheckModuleMarks(m, func(body string, f *bytecode.Flow, w bytecode.MarkWork, err error) {
		if err != nil {
			t.Errorf("%s: %s: %v", name, body, err)
		}
		if w.Changes != 0 || w.Widened != 0 {
			t.Errorf("%s: %s: %+v, want no change by a path that jumps back", name, body, w)
		}
		if w.Visits > len(f.Code) || w.Nodes > nodes*len(f.Code) {
			t.Errorf("%s: %s: %+v for %d instructions, want at most one visit and %d registers for each", name, body, w, len(f.Code), nodes)
		}
		largest = max(largest, len(f.Code))
	})
	return largest
}

// TestModuleMarksOfGrammars checks that the compiled file of a grammar whose bodies join many states loads,
// in every mode: choices with many alternatives that capture, nested repetitions, operators, left
// recursion with captures, and streams with recovery; and of one whose rules return inserted tokens.
func TestModuleMarksOfGrammars(t *testing.T) {
	t.Parallel()
	// The alternatives of a captured sequence: each sets another register of the sequence's captures.
	alternatives := func(n int) string {
		alts := make([]string, n)
		for i := range alts {
			alts[i] = fmt.Sprintf("c%d:\"%d;\"", i, i)
		}
		return "(" + strings.Join(alts, " / ") + ")"
	}
	nested := `"a"`
	for i := range 12 {
		nested = fmt.Sprintf("(x%d:(%s / n:m) y%d:\"%c\" / \"%c\")*", i, nested, i, 'b'+i, 'b'+i)
	}
	srcs := map[string]string{
		"nested repetitions": "rule main = " + nested + " $$\nrule m = \"m\" [0-9]\n",
		"repeated choice":    "rule main = (x:(" + alternatives(20) + " \"z\"))* $$\n",
		"operators": "rule main = e $$\nrule e = #operators {\n    operand a:(" + alternatives(12) + " \"z\")\n    operand [0-9]\n" +
			"    level { infix left o:(p:\"+\" q:\"!\"? / r:\"-\") }\n    level { prefix m:\"~\" }\n}\n",
		"left recursion":      "rule main = e $$\nrule e = l:e o:(p:\"+\" / q:\"-\") r:t / t\nrule t = l:t o:\"*\" r:f / f\nrule f = \"(\" x:e \")\" / [0-9]\n",
		"inserted tokens":     "rule main = semi (word semi)* $$\nrule semi = \";\" #missing\nrule word = x:(a:[a-z] b:(\"!\" #missing))\n",
		"stream":              "rule main = (x:(" + alternatives(12) + " \"z\"))* #stream $$\n",
		"stream after items":  "rule main = h:[a-z] k:(\"!\" (n:[0-9])*) t ((n:[a-z] \"=\" v:[0-9] \";\") #recover(skip=[^;]* \";\"))* #stream $$\nrule t = [a-z] \"t\"\n",
		"stream and recovery": "rule main = ((n:[a-z] \"=\" v:(a:[0-9] / b:[A-Z]) \";\") #recover(skip=[^;]* \";\"))* #stream $$\n",
	}
	for _, n := range []int{9, 20, 200} {
		srcs[fmt.Sprint(n, " alternatives")] = "rule main = x:(" + alternatives(n) + " \"z\") $$\n"
	}
	for name, src := range srcs {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			prog := enginetest.CompileBare(t, src)
			for _, mode := range []engine.CompiledMode{engine.CompiledParse, engine.CompiledRecognize, engine.CompiledDocument} {
				data, err := prog.Marshal("main", mode)
				if err != nil {
					t.Fatalf("%v: %v", mode, err)
				}
				loaded, _, err := engine.LoadProgram(data)
				if err != nil {
					t.Fatalf("%v: the compiled file does not load: %v", mode, err)
				}
				// The registers of the captures of all alternatives are live in each of them.
				checkMarkWork(t, fmt.Sprint(mode), loaded.Module(), 400)
			}
		})
	}
}

// TestModuleMarkWork checks the work of the check of the marks on the test grammars and on bodies that no
// lowering writes. It counts visits and registers, not time.
func TestModuleMarkWork(t *testing.T) {
	t.Parallel()
	files, err := filepath.Glob("../../testdata/grammars/*/*.sxir")
	if err != nil {
		t.Fatal(err)
	}
	largest := 0
	for _, file := range files {
		src, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		largest = max(largest, checkMarkWork(t, filepath.Base(file), enginetest.CompileBare(t, string(src)).Module(), 8))
	}
	if largest < 1000 {
		t.Errorf("the largest body has %d instructions, too few to show how the work grows", largest)
	}
	t.Logf("%d grammars: the largest body has %d instructions", len(files), largest)

	check := func(name string, f *bytecode.Flow, visits, nodes int) bytecode.MarkWork {
		w, err := bytecode.CheckMarks(f)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if w.Visits > visits*len(f.Code) || w.Nodes > nodes*len(f.Code) {
			t.Errorf("%s: %+v for %d instructions, want at most %d visits and %d registers for each", name, w, len(f.Code), visits, nodes)
		}
		return w
	}
	body := func(regs int) (*bytecode.Flow, func(op bytecode.FlowOp, imm any, target int, dst []int, args ...int)) {
		f := &bytecode.Flow{Regs: regs}
		return f, func(op bytecode.FlowOp, imm any, target int, dst []int, args ...int) {
			f.Code = append(f.Code, bytecode.FlowInstr{Op: op, Imm: imm, Target: target, Dst: dst, Args: args})
		}
	}

	// A chain of forward branches that join: each doubles the paths, and a check that visits an
	// instruction before all that lead to it visits the rest of the chain again.
	const diamonds, width = 800, 4
	f, add := body(3 + diamonds)
	add(bytecode.FlowPos, nil, 0, []int{0})
	add(bytecode.FlowNewVals, 0, 0, []int{1})
	add(bytecode.FlowConst, true, 0, []int{2})
	for i := range diamonds {
		r := 3 + i
		add(bytecode.FlowNewSeq, false, 0, []int{r}, 0, 1)
		add(bytecode.FlowJumpFalse, nil, len(f.Code)+2, nil, 2)
		add(bytecode.FlowPushKid, nil, 0, nil, r)
		if i >= width {
			add(bytecode.FlowPushKid, nil, 0, nil, r-width)
		}
	}
	add(bytecode.FlowConst, nil, 0, []int{3})
	add(bytecode.FlowReturnOk, nil, 0, nil, 3)
	check("a chain of branches", f, 1, 2*width)

	// A loop that moves each register to the one before it: what the last one holds reaches one more
	// register in each iteration, so without a bound the check visits the loop once for each register.
	shift := func(regs int, end bytecode.FlowOp) *bytecode.Flow {
		f, add := body(3 + regs)
		add(bytecode.FlowPos, nil, 0, []int{0})
		add(bytecode.FlowNewVals, 0, 0, []int{1})
		add(bytecode.FlowConst, true, 0, []int{2})
		for i := range regs {
			add(bytecode.FlowNewSeq, false, 0, []int{3 + i}, 0, 1)
		}
		loop := len(f.Code)
		for i := range regs - 1 {
			add(bytecode.FlowMove, nil, 0, []int{3 + i}, 4+i)
		}
		add(bytecode.FlowNewList, false, 0, []int{2 + regs}, 0, 1)
		add(bytecode.FlowJumpTrue, nil, loop, nil, 2)
		if end == bytecode.FlowPushKid {
			add(end, nil, 0, nil, 3)
		}
		add(bytecode.FlowConst, nil, 0, []int{3})
		add(bytecode.FlowReturnOk, nil, 0, nil, 3)
		return f
	}
	const regs = 300
	f = shift(regs, bytecode.FlowReturnOk)
	if w := check("a loop that moves registers", f, bytecode.MaxMarkChanges+2, 2*(bytecode.MaxMarkChanges+2)*regs); w.Widened == 0 {
		t.Errorf("a loop that moves registers: the check gave up on no state: %+v", w)
	}
	if w, err := bytecode.CheckMarks(shift(regs, bytecode.FlowPushKid)); err == nil || w.Widened == 0 {
		t.Errorf("a node of a state that the check gave up on is stored: %+v, %v", w, err)
	}
	if w, err := bytecode.CheckMarks(shift(4, bytecode.FlowPushKid)); err != nil || w.Widened != 0 {
		t.Errorf("a short loop that moves registers: %+v, %v", w, err)
	}
}

package flowpass

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/cancel"
	"syntaxir.dev/sxir/internal/ir/code"
	"syntaxir.dev/sxir/internal/ir/code/exec/prim"
	"syntaxir.dev/sxir/internal/ir/code/flow"
	"syntaxir.dev/sxir/internal/ir/core"
	"syntaxir.dev/sxir/internal/middleend/codepass"
	"syntaxir.dev/sxir/internal/middleend/corepass"
	"syntaxir.dev/sxir/internal/middleend/flowlower"
	"syntaxir.dev/sxir/internal/middleend/flowlower/lowerdata"
	"syntaxir.dev/sxir/internal/middleend/flowplan"
	"syntaxir.dev/sxir/internal/pass"
)

func class(lo, hi rune) *core.ClassNode {
	return &core.ClassNode{Class: &core.Class{Ranges: []core.Range{{Lo: lo, Hi: hi}}}}
}

func lit(s string) *core.Lit { return &core.Lit{Text: s} }

func seq(items ...core.Node) *core.Seq { return &core.Seq{Items: items} }

func choice(bodies ...core.Node) *core.Choice {
	c := &core.Choice{}
	for _, b := range bodies {
		c.Alts = append(c.Alts, &core.Alt{Body: b})
	}
	return c
}

// keywords returns a choice of MinTerminalLeaves literals, a terminal region.
func keywords() *core.Choice {
	var alts []core.Node
	for i := range corepass.MinTerminalLeaves {
		alts = append(alts, lit(fmt.Sprintf("k%02d", i)))
	}
	return choice(alts...)
}

// forms returns a value-free rule with every form that a pass replaces, after the Core passes, and its
// module: a terminal region (a negative lookahead of keywords; any character after it is no terminal
// form, so the region ends there), a choice whose first alternative begins with a guarded class
// followed by two more, a class of its own, literals of one code point, and one too long to be compared
// in place.
func forms(t *testing.T) (*core.Module, *core.Rule) {
	t.Helper()
	body := seq(
		&core.Look{Body: keywords(), Neg: true},
		&core.Any{},
		choice(seq(class('a', 'z'), class('0', '9'), class('x', 'y'), lit("q")), seq(lit("r"), class('a', 'z'), class('0', '9'))),
		class('m', 'n'),
		lit("longer"),
	)
	return ruleWith(t, body)
}

// ruleWith returns the rule whose body is body, after the Core passes, and its module.
func ruleWith(t *testing.T, body core.Node) (*core.Module, *core.Rule) {
	t.Helper()
	return ruleOf(t, body, false)
}

// ruleOf is ruleWith for a rule whose value the parser wants if want.
func ruleOf(t *testing.T, body core.Node, want bool) (*core.Module, *core.Rule) {
	t.Helper()
	m := &core.Module{Exps: []string{"any character", "beginning of input", "end of input", "beginning of line", "end of line"}}
	core.Walk(body, func(n core.Node) {
		switch n := n.(type) {
		case *core.Lit:
			n.Exp = core.ExpID(len(m.Exps))
			m.Exps = append(m.Exps, `"`+n.Text+`"`)
		case *core.ClassNode:
			n.Class.Exp = core.ExpID(len(m.Exps))
			m.Exps = append(m.Exps, "class")
			m.Classes = append(m.Classes, n.Class)
		}
	})
	r := &core.Rule{ID: 0, Name: "r", Body: body, Want: want, Policy: core.Policy{Seen: -1}}
	m.Rules = []*core.Rule{r}
	core.CallGraph(m)
	core.Analyze(m)
	m, _, err := corepass.Run(m, corepass.RunOptions{VerifyEach: true})
	if err != nil {
		t.Fatal(err)
	}
	return m, m.Rules[0]
}

// all is a target with every form.
var all = Target{Terminals: true, ClassRuns: true, ClassTables: true, GuardedClasses: true, InlineLiterals: true, LiteralMisses: true, LiteralSkips: true}

// values gives class-tables one range, so that every class is a candidate, and inline-literals its
// default.
func values(name string) int {
	switch name {
	case PassClassTables:
		return 1
	case PassInlineLiterals:
		return 4
	case PassLiteralSkips:
		return 1
	}
	return 0
}

// lowered is a function lowered from the forms rule, the passes of forms that ran on it, and its
// listing after Finish. Canonicalize, which every run ends with, is not among ran: lower checks it.
type lowered struct {
	ran  []string
	text string
	m    *code.Module
}

// testEnv is what a test runs the passes under: the target, the observation of the parser, the
// flags that are on (all when Flag is nil) and the numbers of the passes that take one (values when
// Value is nil).
type testEnv struct {
	Target  Target
	Observe bool
	Flag    func(name string) bool
	Value   func(name string) int
}

// options returns the options of a run under e that verifies after each pass.
func (e *testEnv) options(t *testing.T) RunOptions {
	t.Helper()
	value := e.Value
	if value == nil {
		value = values
	}
	var s pass.Settings
	set := func(name string, v int) {
		var err error
		if s, err = s.With(name, v); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range append(Names(), corepass.PassGuards) {
		switch {
		case e.Flag != nil && !e.Flag(name):
			set(name, 0)
		case name == PassClassTables || name == PassInlineLiterals || name == PassLiteralSkips:
			set(name, value(name))
		}
	}
	return RunOptions{Settings: s, Observe: e.Observe, Target: e.Target, VerifyEach: true}
}

// lower lowers the forms rule with opts, runs the passes under env, verifying after each, checks that
// canonicalize ran once and last, and ends them.
func lower(t *testing.T, opts lowerdata.Options, env *testEnv) lowered {
	t.Helper()
	m, r := forms(t)
	return lowerRule(t, m, r, opts, env)
}

// lowerRule is lower for the rule r of the module m.
func lowerRule(t *testing.T, m *core.Module, r *core.Rule, opts lowerdata.Options, env *testEnv) lowered {
	t.Helper()
	opts.Guarded = flowplan.Guarded(m, opts)
	f, err := flowlower.Lower(m, r, "r", opts)
	if err != nil {
		t.Fatal(err)
	}
	f, ran, err := Run(f, env.options(t))
	if err != nil {
		t.Fatal(err)
	}
	if i := slices.Index(ran, codepass.PassCanonicalize); i != len(ran)-1 {
		t.Fatalf("ran %v: canonicalize is not the last pass", ran)
	}
	ran = ran[:len(ran)-1]
	finishModule(f, nil)
	if err := flow.VerifyModule(f); err != nil {
		t.Fatalf("after Finish: %v\n%s", err, code.FuncStringIn(f, flow.FuncOf(f)))
	}
	return lowered{ran, code.FuncStringIn(f, flow.FuncOf(f)), f}
}

// marks are the operations by which each pass shows in a function, with the guarded classes shown by
// an advance by a variable the pass made.
var marks = map[string]func(l lowered) bool{
	PassTerminals:      func(l lowered) bool { return strings.Contains(l.text, string(flow.OpSkipTerminal)) },
	PassClassRuns:      func(l lowered) bool { return strings.Contains(l.text, string(flow.OpSkipClasses)) },
	PassClassTables:    func(l lowered) bool { return strings.Contains(l.text, string(flow.OpMatchClass)) },
	PassInlineLiterals: func(l lowered) bool { return strings.Contains(l.text, string(flow.OpHasLit)) },
	PassLiteralMisses:  func(l lowered) bool { return strings.Contains(l.text, string(flow.OpUntrackedInPlace)) },
	PassLiteralSkips:   func(l lowered) bool { return strings.Contains(l.text, string(flow.OpSkipLit)) },
	PassGuardedClasses: func(l lowered) bool { return guardedAdvance(l.m) },
}

// guardedAdvance reports whether the function of m advances by a variable other than size: the size of
// a guard's character that the class it guards consumes.
func guardedAdvance(m *code.Module) bool {
	found := false
	code.Walk(flow.FuncOf(m).Body, func(s code.Stmt) {
		if d, ok := s.(*code.Do); ok && d.Call.Callee == flow.OpAdvance && len(d.Call.Args) == 1 {
			if v, ok := d.Call.Args[0].(*code.Local); ok && v.Name != "size" {
				found = true
			}
		}
	}, nil)
	return found
}

// shows returns the passes whose marks the function has, in the order of the pipeline.
func shows(l lowered) []string {
	var out []string
	for _, name := range FormNames() {
		if marks[name](l) {
			out = append(out, name)
		}
	}
	return out
}

// Every pass changes the ordinary function of a target with every form, and a flag that is off
// removes exactly its pass and its mark.
func TestPassesDisable(t *testing.T) {
	names := FormNames()
	full := lower(t, lowerdata.Options{}, &testEnv{Target: all})
	if !slices.Equal(full.ran, names) || !slices.Equal(shows(full), names) {
		t.Fatalf("ran %v, shows %v, want %v:\n%s", full.ran, shows(full), names, full.text)
	}
	for _, off := range names {
		l := lower(t, lowerdata.Options{}, &testEnv{Target: all, Flag: func(name string) bool { return name != off }})
		// literal-misses changes only what inline-literals wrote: without it, neither runs.
		want := slices.DeleteFunc(slices.Clone(names), func(n string) bool {
			return n == off || off == PassInlineLiterals && n == PassLiteralMisses
		})
		if !slices.Equal(l.ran, want) {
			t.Errorf("without %s: ran %v, want %v", off, l.ran, want)
		}
		if marks[off](l) {
			t.Errorf("without %s: its mark is still in\n%s", off, l.text)
		}
		if l.text == full.text {
			t.Errorf("without %s: the same function", off)
		}
	}
	// A pass that takes a number is off at 0 too.
	for _, name := range []string{PassClassTables, PassInlineLiterals} {
		l := lower(t, lowerdata.Options{}, &testEnv{Target: all, Value: func(n string) int {
			if n == name {
				return 0
			}
			return values(n)
		}})
		if marks[name](l) {
			t.Errorf("%s at 0: its mark is still in\n%s", name, l.text)
		}
		if name == PassInlineLiterals && marks[PassLiteralMisses](l) {
			t.Errorf("%s at 0: the mark of %s is in\n%s", name, PassLiteralMisses, l.text)
		}
	}
	// guarded-classes needs the guards: without the Core pass it does not run.
	l := lower(t, lowerdata.Options{}, &testEnv{Target: all, Flag: func(name string) bool { return name != corepass.PassGuards }})
	if slices.Contains(l.ran, PassGuardedClasses) {
		t.Errorf("guarded-classes ran without guards")
	}
}

// A pass applies only to the targets that have its form, and none to the empty target, which keeps
// the function as the lowering wrote it.
func TestPassesTarget(t *testing.T) {
	plain := lower(t, lowerdata.Options{}, &testEnv{})
	if len(plain.ran) != 0 || len(shows(plain)) != 0 {
		t.Fatalf("empty target: ran %v, shows %v", plain.ran, shows(plain))
	}
	only := map[string]Target{
		PassTerminals:      {Terminals: true},
		PassGuardedClasses: {GuardedClasses: true},
		PassClassRuns:      {ClassRuns: true},
		PassClassTables:    {ClassTables: true},
		PassInlineLiterals: {InlineLiterals: true},
		// literal-misses changes what inline-literals wrote, so its target has both forms.
		PassLiteralMisses: {InlineLiterals: true, LiteralMisses: true},
		PassLiteralSkips:  {LiteralSkips: true},
	}
	for name, target := range only {
		want := []string{name}
		if name == PassLiteralMisses {
			want = []string{PassInlineLiterals, PassLiteralMisses}
		}
		l := lower(t, lowerdata.Options{}, &testEnv{Target: target})
		if !slices.Equal(l.ran, want) || !slices.Equal(shows(l), want) {
			t.Errorf("target of %s: ran %v, shows %v", name, l.ran, shows(l))
		}
	}
	// Without the form of inline-literals there is no comparison in place to miss.
	if l := lower(t, lowerdata.Options{}, &testEnv{Target: Target{LiteralMisses: true}}); len(l.ran) != 0 {
		t.Errorf("target of literal-misses alone: ran %v", l.ran)
	}
}

// The passes respect the function: a parse that reports its rules has no terminal programs, a
// function lowered for Documents records every read and keeps its classes, and a traced copy reads
// every literal through the operation that records it.
func TestPassesFunction(t *testing.T) {
	for _, c := range []struct {
		name string
		opts lowerdata.Options
		env  testEnv
		want []string
	}{
		{"observed", lowerdata.Options{Observe: true}, testEnv{Observe: true, Target: all},
			[]string{PassGuardedClasses, PassClassRuns, PassClassTables, PassInlineLiterals, PassLiteralMisses, PassLiteralSkips}},
		{"document", lowerdata.Options{Document: true}, testEnv{Target: all}, []string{PassInlineLiterals, PassLiteralMisses, PassLiteralSkips}},
		{"traced", lowerdata.Options{Traced: true, Observe: true}, testEnv{Observe: true, Target: all}, nil},
		{"node", lowerdata.Options{Node: true}, testEnv{Target: all}, []string{PassGuardedClasses, PassInlineLiterals, PassLiteralMisses, PassLiteralSkips}},
	} {
		env := c.env
		l := lower(t, c.opts, &env)
		if got := shows(l); !slices.Equal(got, c.want) {
			t.Errorf("%s: shows %v, want %v:\n%s", c.name, got, c.want, l.text)
		}
	}
}

// TestLiteralMissesReplacement checks the literals whose miss literal-misses records directly: those
// without U+FFFD, which an invalid byte of the input decodes to and an in-place comparison does not find;
// a literal with it keeps matchLit as the only alternative of its comparison.
func TestLiteralMissesReplacement(t *testing.T) {
	m, r := ruleWith(t, seq(lit("a"), lit("b\uFFFD"), lit("cd")))
	l := lowerRule(t, m, r, lowerdata.Options{}, &testEnv{Target: all})
	if got := strings.Count(l.text, string(flow.OpHasLit)); got != 3 {
		t.Fatalf("%d literals compared in place, want 3:\n%s", got, l.text)
	}
	if got := strings.Count(l.text, string(flow.OpUntrackedInPlace)); got != 2 {
		t.Errorf("%d misses recorded directly, want 2 (the literals without U+FFFD):\n%s", got, l.text)
	}
}

// TestClassRunsGuarded checks the classes that class-runs joins: a class that consumes a guard's
// character is none of them, so the guarded alternative's run begins at its second class, and the
// other alternative's run is its two classes after the literal.
func TestClassRunsGuarded(t *testing.T) {
	l := lower(t, lowerdata.Options{}, &testEnv{Target: Target{ClassRuns: true, GuardedClasses: true}})
	var runs []string
	code.Walk(flow.FuncOf(l.m).Body, func(s code.Stmt) {
		if st, ok := s.(*code.If); ok {
			if n, ok := st.Cond.(*code.Unary); ok {
				if c, ok := n.X.(*code.Call); ok && c.Callee == flow.OpSkipClasses {
					runs = append(runs, fmt.Sprint(len(c.Imm.(prim.ClassRun))))
				}
			}
		}
	}, nil)
	if !slices.Equal(runs, []string{"2", "2"}) || !guardedAdvance(l.m) {
		t.Errorf("runs %v, guarded %v, want two runs of two and a guarded class:\n%s", runs, guardedAdvance(l.m), l.text)
	}
}

// TestClassRunsValues checks the runs of a sequence that builds a tuple: consecutive classes match as one
// that appends their values, a class alone keeps its form and its append, and the run takes the place of
// the reads, the cells and the appends of its classes.
func TestClassRunsValues(t *testing.T) {
	items := []core.Node{class('a', 'c'), class('0', '9'), lit("-"), class('x', 'z'), lit("+"), class('a', 'c'), class('0', '9'), class('x', 'z')}
	for _, n := range items {
		*n.Attrs() = core.Attrs{Want: true, Shape: core.Shape{Mode: core.SinglePass, K: 1}}
	}
	body := seq(items...)
	*body.Attrs() = core.Attrs{Want: true, Shape: core.Shape{Mode: core.SingleTuple, K: len(items), Elems: true}}
	m, r := ruleOf(t, body, true)
	opts := lowerdata.Options{}
	count := func(l lowered, op string) int { return strings.Count(l.text, op+"(") }
	off := lowerRule(t, m, r, opts, &testEnv{Target: Target{}})
	on := lowerRule(t, m, r, opts, &testEnv{Target: Target{ClassRuns: true}})
	if got := count(off, flow.OpMatchClasses); got != 0 {
		t.Fatalf("%d runs without the pass:\n%s", got, off.text)
	}
	if got := count(on, flow.OpMatchClasses); got != 2 {
		t.Errorf("%d runs, want 2:\n%s", got, on.text)
	}
	for _, op := range []string{flow.OpPeek, flow.OpAppend, flow.OpNewMatch} {
		if was, is := count(off, op), count(on, op); was-is != 5 {
			t.Errorf("%s: %d with the pass and %d without, want the 5 of the runs gone:\n%s", op, is, was, on.text)
		}
	}
	// class-tables replaces the class alone, and keeps the append of its value.
	tabled := lowerRule(t, m, r, opts, &testEnv{Target: Target{ClassRuns: true, ClassTables: true}})
	if got, want := count(tabled, flow.OpAppend), count(on, flow.OpAppend); got != want || count(tabled, flow.OpMatchClass) != 1 {
		t.Errorf("%d appends, want %d, and one class table:\n%s", got, want, tabled.text)
	}
}

// TestClassTablesLooks checks the lookaheads of a class: a negative and a positive one match as one
// operation each, which fails on a match and on a miss, and a lookahead of another expression keeps its
// silent depth and matches its class through the table inside it.
func TestClassTablesLooks(t *testing.T) {
	m, r := ruleWith(t, seq(lit("a"), &core.Look{Body: class('0', '9'), Neg: true, Site: 1}, &core.Look{Body: class('x', 'z'), Site: 2},
		&core.Look{Body: seq(class('p', 'q'), lit("!")), Neg: true, Site: 3}))
	l := lowerRule(t, m, r, lowerdata.Options{}, &testEnv{Target: Target{ClassTables: true}})
	var looks []string
	silences := 0
	code.Walk(flow.FuncOf(l.m).Body, func(s code.Stmt) {
		if d, ok := s.(*code.Do); ok && d.Call.Callee == flow.OpSilent {
			silences++
		}
		st, ok := s.(*code.If)
		if !ok {
			return
		}
		cond, fails := st.Cond, "on a match"
		if n, ok := cond.(*code.Unary); ok {
			cond, fails = n.X, "on a miss"
		}
		if c, ok := cond.(*code.Call); ok && c.Callee == flow.OpLookClass {
			looks = append(looks, fmt.Sprintf("site %d %s", c.Imm.(prim.ClassLook).Site, fails))
		}
	}, nil)
	if want := []string{"site 1 on a match", "site 2 on a miss"}; !slices.Equal(looks, want) {
		t.Errorf("lookaheads %v, want %v:\n%s", looks, want, l.text)
	}
	// The entry and the two ends of the lookahead of the sequence.
	if silences != 3 {
		t.Errorf("%d changes of the silent depth, want the 3 of the third lookahead:\n%s", silences, l.text)
	}
	if got := strings.Count(l.text, flow.OpMatchClass+"("); got != 1 {
		t.Errorf("%d class tables outside the forms of lookaheads, want 1:\n%s", got, l.text)
	}
}

// Finish leaves no block of a form, no variable that only a replaced form named, and the
// variables a pass made among the others; it does nothing to a function without forms.
func TestFinish(t *testing.T) {
	l := lower(t, lowerdata.Options{}, &testEnv{Target: all})
	if strings.Contains(l.text, "form") {
		t.Errorf("a form block is left:\n%s", l.text)
	}
	fn := flow.FuncOf(l.m)
	a := flow.AttrsOf(fn)
	if a.Forms != nil {
		t.Error("forms after Finish")
	}
	named := flow.NamedVars(fn.Body)
	for _, v := range a.Vars {
		if !named[v] && v != "v" && v != "c" {
			t.Errorf("variable %s is declared and named nowhere:\n%s", v, l.text)
		}
	}
	if len(fn.Locals) < len(a.Vars) {
		t.Errorf("locals %v, vars %v", fn.Locals, a.Vars)
	}
	for i, v := range a.Vars {
		if fn.Locals[i].Name != v {
			t.Errorf("local %d is %s, var %s", i, fn.Locals[i].Name, v)
		}
	}
	// A second Finish, and one on a function without forms, change nothing.
	before := code.FuncStringIn(l.m, fn)
	finishModule(l.m, nil)
	if after := code.FuncStringIn(l.m, fn); after != before {
		t.Errorf("a second Finish changed the function:\n%s", after)
	}
}

// Canonicalize, which no flag turns off, runs after the passes of forms, also when none applies, and
// keeps what they made (lower checks that it runs last).
func TestCanonicalizeRunsLast(t *testing.T) {
	if _, ok := pass.Lookup(codepass.PassCanonicalize); ok {
		t.Errorf("canonicalize is a flag")
	}
	l := lower(t, lowerdata.Options{}, &testEnv{Target: all})
	if !slices.Equal(l.ran, FormNames()) || !slices.Equal(shows(l), FormNames()) {
		t.Errorf("ran %v, shows %v, want %v", l.ran, shows(l), FormNames())
	}
	plain := lower(t, lowerdata.Options{}, &testEnv{})
	if len(plain.ran) != 0 {
		t.Errorf("empty target: ran %v", plain.ran)
	}
}

// TestGuardsFlagNamesTheCorePass checks that the flag that guarded-classes reads is that of the Core
// pass guards, registered under that name.
func TestGuardsFlagNamesTheCorePass(t *testing.T) {
	if guardsFlag != corepass.PassGuards {
		t.Errorf("guarded-classes reads the flag %q, the Core pass guards is %q", guardsFlag, corepass.PassGuards)
	}
	if _, ok := pass.Lookup(guardsFlag); !ok {
		t.Errorf("no flag %q is registered", guardsFlag)
	}
}

// TestLiteralSkips checks the literals that literal-skips matches without their value: every one that is
// not compared in place, except a literal with U+FFFD, which has a match of its own, and the alternative
// of a comparison in place, which keeps matchLit.
func TestLiteralSkips(t *testing.T) {
	m, r := ruleWith(t, seq(lit("a"), lit("b\uFFFDcde"), lit("cdefg"), lit("é")))
	count := func(l lowered, op string) int { return strings.Count(l.text, op+"(") }
	for _, tc := range []struct {
		name         string
		target       Target
		skips, match int
	}{
		{"alone", Target{LiteralSkips: true}, 3, 1},
		{"after inline-literals", Target{InlineLiterals: true, LiteralSkips: true}, 1, 3},
		{"after literal-misses", all, 1, 3},
	} {
		l := lowerRule(t, m, r, lowerdata.Options{}, &testEnv{Target: tc.target})
		if skips, match := count(l, flow.OpSkipLit), count(l, flow.OpMatchLit); skips != tc.skips || match != tc.match {
			t.Errorf("%s: %d skipLit and %d matchLit, want %d and %d:\n%s", tc.name, skips, match, tc.skips, tc.match, l.text)
		}
	}
}

// TestLiteralMissesNeedsTheMiss checks that literal-misses rewrites only a literal whose match leaves
// exactly where matchLit misses (if _, ok = matchLit(lit); !ok { exit }), and leaves any other form,
// which recording the expectation and leaving would not reproduce, as it is.
func TestLiteralMissesNeedsTheMiss(t *testing.T) {
	lit := prim.Lit{Text: "ab", Exp: 1}
	form := func(init *code.Set, cond code.Expr, then []code.Stmt, els *code.Block) *code.Func {
		match := &code.If{Init: init, Cond: cond, Then: &code.Block{Stmts: then}, Else: els}
		return &code.Func{Name: "f", Body: &code.Block{Stmts: []code.Stmt{&code.If{
			Cond: &code.Call{Callee: flow.OpHasLit, Imm: lit},
			Then: &code.Block{Stmts: []code.Stmt{&code.Do{Call: &code.Call{Callee: flow.OpAdvanceLit, Imm: lit}}}},
			Else: &code.Block{Stmts: []code.Stmt{match}}}}}}
	}
	set := func(ok string) *code.Set {
		return &code.Set{Dst: []code.Place{{}, {Name: ok}}, Values: []code.Expr{&code.Call{Callee: flow.OpMatchLit, Imm: lit}}}
	}
	exit := []code.Stmt{&code.Exit{Label: "fail"}}
	for _, tc := range []struct {
		name string
		fn   *code.Func
		want bool
	}{
		{"leaves on the miss", form(set("ok"), code.Not(code.L("ok")), exit, nil), true},
		{"leaves on the match", form(set("ok"), code.L("ok"), exit, nil), false},
		{"tests another local", form(set("ok"), code.Not(code.L("other")), exit, nil), false},
		{"keeps the text of the match", form(&code.Set{Dst: []code.Place{{Name: "n"}, {Name: "ok"}}, Values: []code.Expr{&code.Call{Callee: flow.OpMatchLit, Imm: lit}}}, code.Not(code.L("ok")), exit, nil), false},
		{"does more than leave", form(set("ok"), code.Not(code.L("ok")), append([]code.Stmt{&code.Comment{Text: "x"}}, exit...), nil), false},
		{"has an else", form(set("ok"), code.Not(code.L("ok")), exit, &code.Block{}), false},
	} {
		literalMisses(tc.fn, func(any) bool { return true }, cancel.New(context.Background()))
		got := false
		code.Walk(tc.fn.Body, func(st code.Stmt) {
			if s, ok := st.(*code.If); ok {
				if c, ok := s.Cond.(*code.Call); ok && c.Callee == flow.OpUntrackedInPlace {
					got = true
				}
			}
		}, nil)
		if got != tc.want {
			t.Errorf("%s: rewritten %v, want %v", tc.name, got, tc.want)
		}
	}
}

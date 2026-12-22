package golang

import (
	"fmt"
	"slices"
	"strings"

	"syntaxir.dev/sxir/internal/backend/codegen"
	"syntaxir.dev/sxir/internal/backend/codegen/golang/libprint"
	"syntaxir.dev/sxir/internal/backend/codegen/golang/print"
	"syntaxir.dev/sxir/internal/ir/code"
	"syntaxir.dev/sxir/internal/ir/code/action"
	"syntaxir.dev/sxir/internal/ir/code/exec"
	"syntaxir.dev/sxir/internal/ir/code/exec/compose"
	"syntaxir.dev/sxir/internal/ir/code/exec/library"
	"syntaxir.dev/sxir/internal/ir/code/exec/prim"
	"syntaxir.dev/sxir/internal/ir/code/tval"
	"syntaxir.dev/sxir/internal/ir/core"
	"syntaxir.dev/sxir/internal/middleend/corepass"
	"syntaxir.dev/sxir/internal/middleend/execlower/execdata"
	"syntaxir.dev/sxir/internal/middleend/flowlower/lowerdata"
	"syntaxir.dev/sxir/internal/middleend/flowplan/plandata"
	"syntaxir.dev/sxir/internal/pass"
	"syntaxir.dev/sxir/internal/pass/pipe"
	"syntaxir.dev/sxir/pkg/grammar/ast"
)

// The Operators Rules of a Go parser run functions of their own, built for each rule's table by the
// builders of the library's Operators Rule compositions (compose.StaticOperators): the step
// go-operators! sets the library of the tables to them, the pass specialize, within the lens
// go-library, specializes them for the features of the parser, and print-go prints them with the
// parser (StaticOperators is the setting):
//
//	go-operators!
//	within go-library {
//	  specialize!
//	}
//	print-go!

// StaticOperators is the setting of the functions of each Operators Rule of its own (mechanism G550):
// off, every Operators Rule runs the library's table interpreter.
const StaticOperators = "go-static-operators"

// ReturnedOperators is the setting of the functions whose levels leave the outcome that ended them to
// the level that called them (compose.StaticOperators.Returned, mechanism G700): off, the levels of
// every Operators Rule share a carry.
const ReturnedOperators = "returned-operators"

// OperatorLineState is the setting of the functions that save, restore and pass on only the state that
// the lines of an Operators Rule can change (compose.StaticLine.Lacks, mechanism G710): off, they treat
// every line as one that can change all of it.
const OperatorLineState = "operator-line-state"

// OperatorsSite is a site of ReturnedOperators and of OperatorLineState: the name of an Operators Rule in the table of a label.
type OperatorsSite struct{ Table, Rule string }

// SiteLabel names the site by its table and rule.
func (s OperatorsSite) SiteLabel() string { return s.Table + " " + s.Rule }

// LibraryLens is the lens go-library: the library of the Go tables (execdata.Tables.Library).
var LibraryLens = pipe.RegisterLens(execdata.TablesIR, execdata.TablesIR, library.IR, library.IR,
	&pipe.Lens[*execdata.Tables, *execdata.Tables, *library.Library, *library.Library]{
		Name: "go-library",
		Get:  func(t *execdata.Tables) *library.Library { return t.Library },
		Put: func(t *execdata.Tables, l *library.Library) (*execdata.Tables, error) {
			out := *t
			out.Library = l
			return &out, nil
		},
	})

// Operators is the step go-operators: it sets the library of the tables to the functions of each
// Operators Rule of each table that the plan holds the lines of, with one request for each function in
// the file of its table, for the features of the parser: Typed in a typed table, Missing if the parser
// has the insertion program, and Units unless it has no limit controls. Where the decision of the
// parser runs no Operators Rule through functions of its own (Decision.StaticOperators), the library
// has no request.
var Operators = pipe.New(pipe.Def[*execdata.Tables, *execdata.Tables]{
	Decl: pipe.Decl{Name: "go-operators", Required: true,
		Obligation: "The library of the tables holds the functions of the Operators Rules of the Go parser that print-go prints.",
		Features:   []pipe.FeatureID{codegen.TargetFeature.ID()},
		Params:     []string{ReturnedOperators, OperatorLineState}, Patterns: []string{ReturnedOperators, OperatorLineState}},
	In: execdata.TablesIR, Out: execdata.TablesIR,
	Run: func(c *pipe.Ctx[*execdata.Tables], t *execdata.Tables) (*execdata.Tables, pass.PreservedSet, error) {
		target, ok := pipe.Feature(c, codegen.TargetFeature).(*Target)
		if !ok {
			return nil, pass.PreserveNone(), fmt.Errorf("internal error: go-operators runs for the target %s", pipe.Feature(c, codegen.TargetFeature).Backend())
		}
		d, err := target.Decision()
		if err != nil {
			return nil, pass.PreserveNone(), err
		}
		var rules []compose.StaticOperators
		var files []string
		if d.StaticOperators {
			for i, label := range t.Names {
				allowed := func(setting, rule string) bool {
					return c.Value(setting) != 0 && c.Allow(setting, OperatorsSite{Table: label, Rule: rule})
				}
				for _, s := range staticOperators(label, typedTable(d.tableOf(label)), t.Tables[i], allowed) {
					rules = append(rules, s)
					files = append(files, label)
				}
			}
		}
		m, err := compose.StaticOperatorsModule(rules)
		if err != nil {
			return nil, pass.PreserveNone(), err
		}
		// A parser that inserts tokens in any of its tables (the Node rules, or the recognizer's alone
		// in a parser generated with -recognize only) prints the functions with the insertion events.
		var on []string
		if d.Ins != nil || d.InsRec != nil {
			on = append(on, exec.Missing)
		}
		if !d.Opts.NoLimitControls {
			on = append(on, exec.Units)
		}
		l := &library.Library{Module: m, Private: true}
		for i := range rules {
			feats := on
			if rules[i].Typed {
				feats = append([]string{exec.Typed}, on...)
			}
			for _, fn := range rules[i].Funcs() {
				l.Requests = append(l.Requests, library.Request{File: files[i], Fn: fn, On: feats, Name: fn})
			}
		}
		out := *t
		out.Library = l
		return &out, pass.PreserveNone(), nil
	},
})

// tableOf returns the rule table that the table labeled label fills.
func (d *Decision) tableOf(label string) string {
	for _, s := range d.specs {
		if s.name == label {
			return s.table
		}
	}
	return ""
}

// StaticSuffix is the suffix of the names of the functions of the Operators Rule rule in the table
// labeled label (compose.StaticOperators.Suffix), which makes them unique in the parser's package.
func StaticSuffix(label string, rule int) string {
	return fmt.Sprintf("Of%s%s%d", strings.ToUpper(label[:1]), label[1:], rule)
}

// staticOperators returns the static tables of the Operators Rules of the table t labeled label,
// typed if typed: each rule of its Core IR that is an Operators Rule whose every line the plan holds.
// A line's slots are the distinct names of its planned scope, as the printer counts them, and an
// operand line that the plan lowers as a flat function returns its value (compose.StaticLine.Value).
// The levels of a rule that can return their outcomes (returnsOutcomes) do so if allowed allows the
// setting ReturnedOperators at the rule, and its lines have the state they lack (lineLacks) if it allows
// OperatorLineState.
func staticOperators(label string, typed bool, t *plandata.Table[code.Exec], allowed func(setting, rule string) bool) []compose.StaticOperators {
	if t == nil || t.Plan == nil || t.IR == nil {
		return nil
	}
	var facts *corepass.Facts
	var out []compose.StaticOperators
	for _, r := range t.IR.M.Rules {
		o, ok := r.Body.(*core.OperatorsRule)
		if !ok {
			continue
		}
		s := compose.StaticOperators{Suffix: StaticSuffix(label, r.ID), Typed: typed, Threshold: r.Policy.Threshold, PrefixTable: o.PrefixTable != nil, LedTable: o.LedTable != nil}
		line := func(n int, l *core.OpLine) (compose.StaticLine, bool) {
			spec, ok := t.Plan.Func(plandata.Key{Use: plandata.OperatorsLine, Rule: r.ID, Line: n})
			if !ok {
				return compose.StaticLine{}, false
			}
			names := map[string]bool{}
			for _, sl := range spec.Slots {
				names[sl.Name] = true
			}
			return compose.StaticLine{Line: n, Slots: len(names), Fresh: l.FreshFrame, Value: spec.Form == lowerdata.Flat}, true
		}
		// The rule holds its values in registers of its static type if typed-rules typed its operand lines, all
		// or none of them.
		static := 0
		for i := range o.Operands {
			// A register of the offsets form is another type than one of the values of the same static type.
			if f := lineFunc(t, r.ID, i); f != nil && (resultType(f).Kind == code.KStatic || resultType(f).Kind == code.KStr) {
				static++
				s.Values = &compose.StaticValues{Type: compose.StaticRegister(resultType(f).String()), Apply: s.Suffix}
			}
		}
		if static != 0 && static != len(o.Operands) {
			panic(fmt.Sprintf("internal error: %d of the %d operand lines of the Operators Rule %s return values of its static type", static, len(o.Operands), r.Name))
		}
		complete := true
		if o.Skip != nil {
			_, s.Skip = t.Plan.Func(plandata.Key{Use: plandata.OperatorsSkip, Rule: r.ID})
			complete = s.Skip
		}
		for i, l := range o.Operands {
			sl, ok := line(i, l)
			complete = complete && ok
			sl.Passes = s.Values != nil && !makes(t, lineFunc(t, r.ID, i))
			s.Operands = append(s.Operands, sl)
		}
		for _, op := range o.Ops {
			sl, ok := line(len(o.Operands)+op.ID, op.Line)
			complete = complete && ok
			so := compose.StaticOperator{Infix: op.Kind == ast.Infix, Postfix: op.Kind == ast.Postfix, Line: sl}
			// An operator that a row of its list's table leaves out is passed over there.
			if op.Kind == ast.Prefix {
				so.Passed = o.PrefixTable != nil && o.PrefixTable.Skip[len(s.Prefix)] != nil
				s.Prefix = append(s.Prefix, so)
			} else {
				so.Passed = o.LedTable != nil && o.LedTable.Skip[len(s.Led)] != nil
				s.Led = append(s.Led, so)
			}
		}
		if complete {
			if facts == nil {
				facts = corepass.Compute(t.IR.M, nil)
			}
			s.Returned = returnable(facts, o) && allowed(ReturnedOperators, r.Name)
			if slices.ContainsFunc(o.Lines(), func(l *core.OpLine) bool { return lineLacks(l) != 0 }) && allowed(OperatorLineState, r.Name) {
				setLineState(&s, o)
			}
			setEnds(&s, t.IR, o)
			out = append(out, s)
		}
	}
	return out
}

// setEnds sets which lines of the Operators Rule o of the table ir make their values by functions of their own
// (print.OperatorsEnds) in its static table s. The rule applies its operators by its own function if one of
// them has an end of its own.
func setEnds(s *compose.StaticOperators, ir *plandata.TableIR, o *core.OperatorsRule) {
	for i, l := range o.Operands {
		_, s.Operands[i].End = ir.LineEnds[l]
	}
	for _, op := range o.Ops {
		_, ends := ir.LineEnds[op.Line]
		s.Ends = s.Ends || ends
	}
}

// returnsOutcomes reports whether the functions of the Operators Rule o may take the form whose levels
// return their outcomes (compose.StaticOperators.Returned): o has an infix or postfix operator, and no
// operand line or operator part can match without consuming input, with token insertion or without. An
// empty prefix or postfix part is no match, so it does not matter here.
func returnsOutcomes(facts *corepass.Facts, o *core.OperatorsRule) bool {
	led := false
	for _, op := range o.Ops {
		led = led || op.Kind != ast.Prefix
		if op.Kind == ast.Infix && facts.NullableIns(op.Line.Body) {
			return false
		}
	}
	return led && !slices.ContainsFunc(o.Operands, func(l *core.OpLine) bool { return facts.NullableIns(l.Body) })
}

// returnable is returnsOutcomes; the tests replace it to print the form for a rule that must not take it.
var returnable = returnsOutcomes

// setLineState sets the state that the lines of the Operators Rule o lack in its static table s.
func setLineState(s *compose.StaticOperators, o *core.OperatorsRule) {
	if o.Skip != nil {
		s.SkipLacks = lineLacks(o.Skip)
	}
	for i, l := range o.Operands {
		s.Operands[i].Lacks = lineLacks(l)
	}
	prefix, led := s.Prefix, s.Led
	for _, op := range o.Ops {
		ops := &led
		if op.Kind == ast.Prefix {
			ops = &prefix
		}
		(*ops)[0].Line.Lacks, (*ops)[0].Line.NoValue = lineLacks(op.Line), !op.Line.Want
		*ops = (*ops)[1:]
	}
}

// lineLacks is judgeLine; the tests replace it to print functions of a wrong judgement.
var lineLacks = judgeLine

// judgeLine returns the state that no match of the line l changes, by the effects of its body
// (core.Attrs.Eff), which include those of the rules it calls that outlast a call: the recovered errors
// and the inserted tokens. A line that opens a frame, of its own or for the elements of a repetition,
// writes the trail of the captures.
func judgeLine(l *core.OpLine) compose.LineState {
	var lacks compose.LineState
	eff := l.Body.Attrs().Eff.Set
	for _, x := range []struct {
		eff   core.Effect
		state compose.LineState
	}{{core.EffCut, compose.StateCut}, {core.EffBind, compose.StateBind}, {core.EffRecover, compose.StateRecover}} {
		if eff&x.eff == 0 {
			lacks |= x.state
		}
	}
	captures := len(l.Scope) > 0 || l.FreshFrame || eff&core.EffCapture != 0
	core.Walk(l.Body, func(n core.Node) {
		if r, ok := n.(*core.Repeat); ok && r.Scope != nil {
			captures = true
		}
	})
	if !captures {
		lacks |= compose.StateCapture
	}
	return lacks
}

// lineFunc returns the function of the operand line n of the Operators Rule rule in the table t, or nil if
// the plan does not hold the line.
func lineFunc(t *plandata.Table[code.Exec], rule, n int) *code.Func {
	for i, s := range t.Plan.Funcs {
		if s.Key == (plandata.Key{Use: plandata.OperatorsLine, Rule: rule, Line: n}) {
			return t.Module.Module().Funcs[i]
		}
	}
	return nil
}

// resultType returns the type of the local of the value that the function f of a rule or a line returns.
func resultType(f *code.Func) code.Type {
	a := prim.AttrsOf(f)
	for _, p := range f.Locals {
		if a != nil && p.Name == a.Result {
			return p.Type
		}
	}
	return code.Type{}
}

// makes reports whether the value of the typed operand line f of the table t is always a struct that the
// line's action makes, which has the range of the line: the line ends by evaluating the typed function of an
// action (tval.eval) that gives nothing but structs that it makes (tval.MakesResult). The value of any other line may be one made
// elsewhere, with a range of its own.
func makes(t *plandata.Table[code.Exec], f *code.Func) bool {
	a := prim.AttrsOf(f)
	var eval *code.Call
	code.Walk(f.Body, func(s code.Stmt) {
		set, ok := s.(*code.Set)
		if !ok || len(set.Dst) != 1 || set.Dst[0].Reg || set.Dst[0].Name != a.Result || len(set.Values) != 1 {
			return
		}
		eval, _ = set.Values[0].(*code.Call)
	}, nil)
	if eval != nil && eval.Callee == tval.OpHold {
		eval, _ = eval.Args[0].(*code.Call)
	}
	if eval == nil || eval.Callee != tval.OpEval {
		return false
	}
	_, _, variants := action.SiteFuncs(t.IR.Actions.Module())
	fn := variants[eval.Imm.(tval.Eval).Action.Action]
	if fn == nil {
		return false
	}
	return tval.MakesResult(fn)
}

// staticPrinter returns the printer of the functions of the Operators Rules that the specialized
// library l holds (print.Params.StaticOperators), or nil if it holds none. The functions of a rule
// were built with the slot counts of the plan, which must be those of the scopes that the printer
// prints.
func staticPrinter(l *library.Library) func(table string, rule int, lines map[int]string, skip string, slots map[int]int, values *print.StaticValues, ends *print.OperatorsEnds) (string, string, bool, error) {
	if l == nil || len(l.Requests) == 0 {
		return nil
	}
	return func(table string, rule int, lines map[int]string, skip string, slots map[int]int, values *print.StaticValues, ends *print.OperatorsEnds) (string, string, bool, error) {
		suffix := StaticSuffix(table, rule)
		var reqs []int
		for i, r := range l.Requests {
			if r.File == table && strings.HasSuffix(r.Name, suffix) {
				reqs = append(reqs, i)
			}
		}
		if len(reqs) == 0 {
			return "", "", false, nil
		}
		typed := slices.Contains(l.Requests[reqs[0]].On, exec.Typed)
		for _, i := range reqs {
			if err := checkSlots(l.Funcs[i], slots); err != nil {
				return "", "", false, err
			}
		}
		run := func(n int) string {
			m, ok := lines[n]
			if !ok {
				panic(fmt.Sprintf("internal error: the Operators Rule %d of the table %s has no line %d", rule, table, n))
			}
			return m
		}
		src, err := libprint.StaticOperators(l, reqs, typed, run, skip, values, ends)
		if err != nil {
			return "", "", false, err
		}
		return src, l.Requests[reqs[0]].Name, true, nil
	}
}

// checkSlots reports an error if the function f runs a line (opr.runLine) in a frame opened with
// another number of slots than slots holds for the line: the frame that f opens for each line is the
// last one before the line runs, and a line that runs in no frame of its own has no slots.
func checkSlots(f *code.Func, slots map[int]int) error {
	var err error
	last := 0
	code.Walk(f.Body, nil, func(x code.Expr) {
		c, ok := x.(*code.Call)
		if !ok || err != nil {
			return
		}
		switch c.Callee {
		case "frame.open":
			last = -1
			if k, ok := c.Args[0].(*code.Const); ok {
				last = int(k.Value.(int64))
			}
		case "opr.runLine":
			n := c.Imm.(int)
			if want, ok := slots[n]; !ok || want != last {
				err = fmt.Errorf("internal error: %s runs the line %d in a frame of %d slots, and the table gives it %d", f.Name, n, last, want)
			}
			last = 0
		}
	})
	return err
}

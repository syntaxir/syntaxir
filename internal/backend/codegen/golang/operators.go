package golang

import (
	"fmt"
	"slices"
	"strings"

	"syntaxir.dev/sxir/internal/backend/codegen"
	"syntaxir.dev/sxir/internal/backend/codegen/golang/libprint"
	"syntaxir.dev/sxir/internal/ir/code"
	"syntaxir.dev/sxir/internal/ir/code/exec"
	"syntaxir.dev/sxir/internal/ir/code/exec/compose"
	"syntaxir.dev/sxir/internal/ir/code/exec/library"
	"syntaxir.dev/sxir/internal/ir/core"
	"syntaxir.dev/sxir/internal/middleend/execlower/execdata"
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
// has the insertion program, and Units unless it has no limit controls. With StaticOperators off the
// library has no request.
var Operators = pipe.New(pipe.Def[*execdata.Tables, *execdata.Tables]{
	Decl: pipe.Decl{Name: "go-operators", Required: true,
		Obligation: "The library of the tables holds the functions of the Operators Rules of the Go parser that print-go prints.",
		Features:   []pipe.FeatureID{codegen.TargetFeature.ID()},
		Params:     []string{StaticOperators}, Patterns: []string{StaticOperators}},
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
		if c.Value(StaticOperators) != 0 && c.Allow(StaticOperators, nil) {
			for i, label := range t.Names {
				for _, s := range staticOperators(label, typedTable(d.tableOf(label)), t.Tables[i]) {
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
// A line's slots are the distinct names of its planned scope, as the printer counts them.
func staticOperators(label string, typed bool, t *plandata.Table[code.Exec]) []compose.StaticOperators {
	if t == nil || t.Plan == nil || t.IR == nil {
		return nil
	}
	var out []compose.StaticOperators
	for _, r := range t.IR.M.Rules {
		o, ok := r.Body.(*core.OperatorsRule)
		if !ok {
			continue
		}
		s := compose.StaticOperators{Suffix: StaticSuffix(label, r.ID), Typed: typed, PrefixTable: o.PrefixTable != nil, LedTable: o.LedTable != nil}
		line := func(n int, l *core.OpLine) (compose.StaticLine, bool) {
			spec, ok := t.Plan.Func(plandata.Key{Use: plandata.OperatorsLine, Rule: r.ID, Line: n})
			if !ok {
				return compose.StaticLine{}, false
			}
			names := map[string]bool{}
			for _, sl := range spec.Slots {
				names[sl.Name] = true
			}
			return compose.StaticLine{Line: n, Slots: len(names), Fresh: l.FreshFrame}, true
		}
		complete := true
		if o.Skip != nil {
			_, s.Skip = t.Plan.Func(plandata.Key{Use: plandata.OperatorsSkip, Rule: r.ID})
			complete = s.Skip
		}
		for i, l := range o.Operands {
			sl, ok := line(i, l)
			complete = complete && ok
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
			out = append(out, s)
		}
	}
	return out
}

// staticPrinter returns the printer of the functions of the Operators Rules that the specialized
// library l holds (print.Params.StaticOperators), or nil if it holds none. The functions of a rule
// were built with the slot counts of the plan, which must be those of the scopes that the printer
// prints.
func staticPrinter(l *library.Library) func(table string, rule int, lines map[int]string, skip string, slots map[int]int) (string, string, bool, error) {
	if l == nil || len(l.Requests) == 0 {
		return nil
	}
	return func(table string, rule int, lines map[int]string, skip string, slots map[int]int) (string, string, bool, error) {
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
		src, err := libprint.StaticOperators(l, reqs, typed, run, skip)
		if err != nil {
			return "", "", false, err
		}
		return src, l.Requests[reqs[0]].Name, true, nil
	}
}

// checkSlots reports an error if the function f runs a line (opr.runLine) in a frame opened with
// another number of slots than slots holds for the line: the frame that f opens for each line is the
// last one before the line runs.
func checkSlots(f *code.Func, slots map[int]int) error {
	var err error
	last := -1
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
		}
	})
	return err
}

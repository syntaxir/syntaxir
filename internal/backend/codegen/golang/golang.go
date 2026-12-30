// Package golang is the Go backend of a compilation: it decides the tables of a Go parser, gives the
// planning what they are planned from, and declares the step print-go, which prints the parser with
// the Go printer (package print) from its tables at the Exec stage. The printer runs no step: it
// receives the parser that this package decided and the tables that the pipeline lowered.
package golang

import (
	"fmt"
	"slices"
	"sync"

	"syntaxir.dev/sxir/internal/backend/codegen"
	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/backend/codegen/golang/print"
	"syntaxir.dev/sxir/internal/cancel"
	"syntaxir.dev/sxir/internal/driver/result"
	"syntaxir.dev/sxir/internal/frontend/elaborate"
	"syntaxir.dev/sxir/internal/ir/core"
	"syntaxir.dev/sxir/internal/middleend/execlower/execdata"
	"syntaxir.dev/sxir/internal/middleend/flowlower"
	"syntaxir.dev/sxir/internal/middleend/flowlower/lowerdata"
	"syntaxir.dev/sxir/internal/middleend/flowpass"
	"syntaxir.dev/sxir/internal/middleend/flowplan"
	"syntaxir.dev/sxir/internal/middleend/flowplan/plandata"
	"syntaxir.dev/sxir/internal/pass"
	"syntaxir.dev/sxir/internal/pass/pipe"
	"syntaxir.dev/sxir/pkg/grammar/ast"
)

// The tables of a Go parser are decided before any of them is built (Decide), built (Decision.Sources)
// and planned with the program (Decision.Cores, flowplan.Planning), lowered to the Exec stage by the
// pipeline of the compilation and printed from it (Printing).

// FlowTarget is the forms of the Flow passes that Go prints: every one.
var FlowTarget = flowpass.Target{Terminals: true, ClassRuns: true, ClassTables: true, GuardedClasses: true, InlineLiterals: true, LiteralMisses: true}

// TableLabels are the names of the tables that a Go parser can have, in the order in which they are
// built: the Node table, the recognizer, the typed table, the Node table, the recognizer and the typed
// table of the insertion program, those of the strict program, and their traced copies.
var TableLabels = []string{"rules", "recRules", "typed", "insRules", "insRecRules", "insTyped", "strictRules", "strictRecRules", "strictTyped",
	"rulesTraced", "recRulesTraced", "typedTraced", "insRulesTraced", "insRecRulesTraced", "insTypedTraced", "strictRulesTraced", "strictRecRulesTraced", "strictTypedTraced"}

// Target is the Go target of a compilation (common.Target), which print-go reads: the program, the
// builds of the programs derived from it, the start rule and the options of the target, which
// print.Validate completed. The tables of its parser are decided once from them (Target.Decide).
type Target struct {
	Prog    codegen.Checked
	Derived codegen.Derived
	Start   *common.Rule
	Opts    common.GenOptions
	// hooks are the hooks of a test, or nil (print.Hooks).
	hooks *print.Hooks
	// once makes the decision, or the error of reading it before it is made (Target.Decision).
	once     sync.Once
	decision *Decision
	err      error
}

// NewTarget returns the Go target of the program prog with the builds of the programs derived from it,
// the start rule start, the options opts, which print.Validate completed, and the hooks of a test,
// which production leaves nil.
func NewTarget(prog codegen.Checked, derived codegen.Derived, start *common.Rule, opts common.GenOptions, hooks *print.Hooks) *Target {
	return &Target{Prog: prog, Derived: derived, Start: start, Opts: opts, hooks: hooks}
}

// Backend names the backend of the target.
func (*Target) Backend() string { return "go" }

// Decide returns the decision of the parser of the target, which the first call makes (Decide),
// asking direct about the typed rules whose entry points may build their values directly, and then
// operators once whether each Operators Rule runs through functions of its own (StaticOperators); a
// later call returns that decision and asks nothing.
func (t *Target) Decide(direct func(*common.Rule) bool, operators func() bool) (*Decision, error) {
	t.once.Do(func() {
		t.decision, t.err = Decide(t.Prog, t.Derived, t.Start, t.Opts, direct)
		if t.err == nil {
			t.decision.StaticOperators = operators()
		}
		if t.err == nil && t.hooks != nil {
			t.decision.refuse = t.hooks.RefuseRecRule
			t.decision.defaultStreamOnly = t.hooks.StreamStartsDefaultOnly
		}
	})
	return t.decision, t.err
}

// Decision returns the decision that Target.Decide made. Reading it before is an internal error,
// which stays the target's.
func (t *Target) Decision() (*Decision, error) {
	t.once.Do(func() { t.err = fmt.Errorf("internal error: the Go parser of the target is read before it is decided") })
	return t.decision, t.err
}

// tableSpec is one table of a Go parser: its name in the dumps (print.Generator.IRTable), the rule table it
// fills (rules, recRules, trules, insRules, insRecRules, insTrules, strictRules, strictRecRules or
// strictTrules), the program of its rules, the input of the
// elaboration of the program, and whether it is a traced copy.
type tableSpec struct {
	name, table string
	prog        *common.Program
	elab        elaborate.Program
	traced      bool
}

// A Decision is what a Go parser of a program is made of, decided from the program and the options
// before any table is built: the options as the program completes them, the recognizer, the
// insertion program and its recognizer, the typed entry points and the tables.
type Decision struct {
	print.Parser
	// StaticOperators reports whether each Operators Rule of the parser runs through functions of its
	// own (the setting StaticOperators, decided by Target.Decide).
	StaticOperators bool
	// roots are the typed rules that the typed entry points enter.
	roots []plandata.Entry
	specs []tableSpec
	// refuse is a test's hook (hooks.RefuseRecRule).
	refuse func(*common.Rule, *core.Rule) bool
	// defaultStreamOnly is a test's mutant (hooks.StreamStartsDefaultOnly).
	defaultStreamOnly bool
	// guards is what the guards of choices do under logical units (common.GenOptions.LogicalVariant).
	guards lowerdata.LogicalGuards
}

// Decide decides the Go parser of prog that starts at start with the options opts, which Validate
// completed: the typed entry points, and with them whether the typed table is built and whether a
// typed-only parser keeps its Node rules (common.GenOptions.KeepNodes), and the derived programs that
// derived checks: the recognizer, for a grammar that uses #missing the insertion program, whose
// tables the parses with missing-token insertion enabled run, with its recognizer, and for a grammar
// whose strict pass has rule flags of its own (check.Model.StrictFlags) the strict program, whose
// tables the strict passes of the parses with recovery enabled run, with its recognizer. It asks direct
// once about each typed rule whose entry points may build its values directly
// (print.TypedEntries).
func Decide(prog codegen.Checked, derived codegen.Derived, start *common.Rule, opts common.GenOptions, direct func(*common.Rule) bool) (*Decision, error) {
	// A typed-only parser that has to keep its Node rules is decided again with them, with the
	// answers of the first decision.
	answers := map[int]bool{}
	once := func(r *common.Rule) bool {
		a, ok := answers[r.ID]
		if !ok {
			a = direct(r)
			answers[r.ID] = a
		}
		return a
	}
	return decide(prog, derived, start, opts, once)
}

func decide(prog codegen.Checked, derived codegen.Derived, start *common.Rule, opts common.GenOptions, direct func(*common.Rule) bool) (*Decision, error) {
	if opts.Stream && !start.Stream {
		return nil, fmt.Errorf("stream generation needs a #stream repetition at the top level of the start rule %s", start.Name)
	}
	d := &Decision{Parser: print.Parser{Opts: opts, Prog: prog.View, Start: start}}
	if opts.LogicalVariant != "" && !opts.LogicalUnits() {
		return nil, fmt.Errorf("the variant %q of logical units needs limit controls", opts.LogicalVariant)
	}
	switch opts.LogicalVariant {
	case "":
	case "keep-guards":
		d.guards = lowerdata.GuardsKeep
	case "event":
		d.guards = lowerdata.GuardsEvent
	default:
		return nil, fmt.Errorf("unknown variant %q of logical units", opts.LogicalVariant)
	}
	typed := false
	if opts.Types {
		// The typed entry points fix the typed rules that the reachable rules start from, and
		// whether the Node rule bodies are needed.
		directRules, roots, needTyped, needNodes, err := print.TypedEntries(&d.Parser, direct)
		if err != nil {
			return nil, err
		}
		if opts.TypedOnly && needNodes && !opts.KeepNodes && !opts.DisableKeepNodes {
			// A typed entry point converts the Node result of its rule, so the Node rule functions
			// are needed; generate with them.
			opts.KeepNodes = true
			return decide(prog, derived, start, opts, direct)
		}
		typed, d.roots, d.Direct = needTyped, roots, directRules
	}
	var rec, ins, insRec codegen.Checked
	if opts.Recognize {
		// The recognizer: the program in which no rule builds a value, in a rule table of its own.
		var err error
		if rec, err = derived.Recognizer(); err != nil {
			return nil, err
		}
		d.Rec = rec.View
	}
	if prog.View.Run.HasMissing {
		// The parses with missing-token insertion enabled run the insertion program, as on every
		// backend: its tables lower the #missing sites with their insertions and keep no guard, so
		// that the tables of the parses without insertion stay as they are without #missing. A
		// recognize-only parser, which has no Parse, needs only the recognizer of the program.
		var err error
		if !opts.RecognizeOnly {
			if ins, err = derived.Insertion(); err != nil {
				return nil, err
			}
			d.Ins = ins.View
		}
		if opts.Recognize {
			if insRec, err = derived.InsertionRecognizer(); err != nil {
				return nil, err
			}
			d.InsRec = insRec.View
		}
	}
	var strict, strictRec codegen.Checked
	if prog.View.StrictFlags != nil {
		// The strict passes of the parses with recovery enabled run the strict program
		// (spec/runtime/parsing.md#strict-first-recovery): its leaders leave out the left calls of the
		// skips of recoveries. A grammar whose strict pass has the rule flags of the program runs the
		// tables of the program in its strict passes.
		var err error
		if !opts.RecognizeOnly {
			if strict, err = derived.Strict(); err != nil {
				return nil, err
			}
			d.Strict = strict.View
		}
		if opts.Recognize {
			if strictRec, err = derived.StrictRecognizer(); err != nil {
				return nil, err
			}
			d.StrictRec = strictRec.View
		}
	}
	add := func(traced bool, suffix string) {
		if !traced || !print.NoNodeRules(opts) {
			d.specs = append(d.specs, tableSpec{"rules" + suffix, "rules", prog.View, prog.Elab, traced})
		}
		if d.Rec != nil {
			d.specs = append(d.specs, tableSpec{"recRules" + suffix, "recRules", rec.View, rec.Elab, traced})
		}
		if typed {
			d.specs = append(d.specs, tableSpec{"typed" + suffix, "trules", prog.View, prog.Elab, traced})
		}
		if d.Ins != nil {
			d.specs = append(d.specs, tableSpec{"insRules" + suffix, "insRules", ins.View, ins.Elab, traced})
		}
		if d.InsRec != nil {
			d.specs = append(d.specs, tableSpec{"insRecRules" + suffix, "insRecRules", insRec.View, insRec.Elab, traced})
		}
		if typed && d.Ins != nil {
			// The typed table of the insertion program, which the typed parses with missing-token
			// insertion enabled run, as the Node parses run insRules.
			d.specs = append(d.specs, tableSpec{"insTyped" + suffix, "insTrules", ins.View, ins.Elab, traced})
		}
		if d.Strict != nil {
			d.specs = append(d.specs, tableSpec{"strictRules" + suffix, "strictRules", strict.View, strict.Elab, traced})
		}
		if d.StrictRec != nil {
			d.specs = append(d.specs, tableSpec{"strictRecRules" + suffix, "strictRecRules", strictRec.View, strictRec.Elab, traced})
		}
		if typed && d.Strict != nil {
			// The typed table of the strict program, which the strict passes of the typed parses run.
			d.specs = append(d.specs, tableSpec{"strictTyped" + suffix, "strictTrules", strict.View, strict.Elab, traced})
		}
	}
	add(false, "")
	if opts.Observability {
		// An observed parse runs the traced copies of the tables.
		add(true, "Traced")
	}
	return d, nil
}

// insTyped reports whether the parser has the typed table of the insertion program (insTrules).
func (d *Decision) insTyped() bool { return d.hasTable("insTrules") }

// strictTyped reports whether the parser has the typed table of the strict program (strictTrules).
func (d *Decision) strictTyped() bool { return d.hasTable("strictTrules") }

// hasTable reports whether the parser has the rule table table.
func (d *Decision) hasTable(table string) bool {
	for _, s := range d.specs {
		if s.table == table {
			return true
		}
	}
	return false
}

// streamStarts returns the start rules whose stream bodies the table of the spec s has, in the order
// of the program's start rules. The Node tables of a stream parser run that of the start rule of
// ParseStream: the Node table, the insertion table, which a stream parse with missing-token insertion
// enabled runs, and the strict table, which a strict-only stream parse runs. Every table that a batch
// parse of a start rule with a #stream repetition runs has its stream body when that parse may
// recover, as its recovery pass resumes from the checkpoint of the strict pass
// (spec/runtime/streaming.md#recovery-in-a-stream), or when a rule calls the start rule again, as the
// parse's own call walks the repetition outside the run site that the nested calls walk
// (spec/runtime/parsing.md#run-sites): the typed tables and the Node tables of a parser
// with Node parses for every such start rule, which ParseRule and ParseRuleValue parse, and the tables
// of the recognizer, which record and replay the checkpoints alone, for the start rule of Recognize.
func (d *Decision) streamStarts(s tableSpec) []*common.Rule {
	var starts []*common.Rule
	for _, name := range d.Prog.StartRules {
		if !d.Prog.ByName[name].Stream {
			continue
		}
		start, runs := name == d.Start.Name, d.startRecovers(name) || s.prog.ByName[name].Rec
		if !start && d.defaultStreamOnly {
			continue
		}
		var has bool
		switch s.table {
		case "rules", "insRules", "strictRules":
			has = start && d.Opts.Stream || runs && !print.NoNodeRules(d.Opts)
		case "trules", "insTrules", "strictTrules":
			has = runs
		case "recRules", "insRecRules", "strictRecRules":
			has = start && runs
		}
		if has {
			starts = append(starts, s.prog.ByName[name])
		}
	}
	return starts
}

// checkStreamBodies returns an error if a table of t has no stream body for a start rule that needs one
// (streamStarts), which the planning leaves out where it cannot lower the body: a parse of the rule would
// then walk the repetition as a run site, and its recovery pass would start at the beginning of the input.
// A typed table needs that of a rule whose typed entry points build the values directly (Parser.Direct).
func (d *Decision) checkStreamBodies(t *execdata.Tables) error {
	for _, s := range d.specs {
		table := t.Table(s.name)
		if table == nil {
			return fmt.Errorf("internal error: the table %s is not lowered", s.name)
		}
		for _, r := range d.streamStarts(s) {
			if typedTable(s.table) && !d.Direct[d.Prog.ByName[r.Name].ID] {
				continue
			}
			if _, ok := table.Plan.Func(plandata.Key{Use: plandata.StreamBody, Rule: r.ID}); !ok {
				return fmt.Errorf("internal error: the table %s has no stream body of the start rule %s", s.name, r.Name)
			}
		}
	}
	return nil
}

// checkpoints reports whether a stream body of the table of the spec s keeps and resumes checkpoints:
// whether the table has that of a start rule whose batch parse may recover (streamStarts).
func (d *Decision) checkpoints(s tableSpec) bool {
	for _, r := range d.streamStarts(s) {
		if d.startRecovers(r.Name) {
			return true
		}
	}
	return false
}

// startRecovers reports whether a batch parse of the start rule name may run a recovery pass: the rule
// or a rule it calls has a #recover, or a #missing site, with or without insertion.
func (d *Decision) startRecovers(name string) bool {
	for _, prog := range []*common.Program{d.Prog, d.Ins} {
		if prog == nil {
			continue
		}
		if r := prog.ByName[name]; r != nil && (r.Recovers || r.Missing) {
			return true
		}
	}
	return false
}

// typedTable reports whether the rule table table is a typed one: the typed table, or that of the
// insertion or the strict program.
func typedTable(table string) bool {
	return table == "trules" || table == "insTrules" || table == "strictTrules"
}

// framesOf returns the label of the unit whose frame layouts the framed bodies of the rule table
// table have: the typed table has those of the Node table of its program.
func framesOf(table string) string {
	switch table {
	case "insTrules":
		return "insRules"
	case "strictTrules":
		return "strictRules"
	}
	return "rules"
}

// Labels returns the names of the tables of the parser in the order in which they are built.
func (d *Decision) Labels() []string {
	l := make([]string, len(d.specs))
	for i, s := range d.specs {
		l[i] = s.name
	}
	return l
}

// Sources returns the builds of the Core IR of the tables, in the order of Labels. The Node table,
// the typed table and the traced copies of both build the same module from the program, the
// recognizer and its traced copy theirs from the recognizer, and the tables of the insertion program
// and of its recognizer theirs from those programs, which the key of the build says.
func (d *Decision) Sources() []common.TableSource {
	s := make([]common.TableSource, len(d.specs))
	for i, t := range d.specs {
		switch t.table {
		case "recRules":
			s[i] = common.TableSource{Build: flowplan.TableBuild(t.elab, plandata.TableConfig{}), Key: "recognizer", Origin: true}
		case "insRules", "insTrules":
			s[i] = common.TableSource{Build: flowplan.TableBuild(t.elab, plandata.TableConfig{Values: true}), Key: "insertion", Origin: true}
		case "insRecRules":
			s[i] = common.TableSource{Build: flowplan.TableBuild(t.elab, plandata.TableConfig{}), Key: "insertion-recognizer", Origin: true}
		case "strictRules", "strictTrules":
			s[i] = common.TableSource{Build: flowplan.TableBuild(t.elab, plandata.TableConfig{Values: true}), Key: "strict", Origin: true}
		case "strictRecRules":
			s[i] = common.TableSource{Build: flowplan.TableBuild(t.elab, plandata.TableConfig{}), Key: "strict-recognizer", Origin: true}
		default:
			s[i] = common.TableSource{Build: flowplan.TableBuild(t.elab, plandata.TableConfig{Values: true}), Key: "program", Origin: true}
		}
	}
	return s
}

// module returns the Core module of the table of the rule table table that is no traced copy, from
// the modules mods of the tables in the order of Labels, or nil if the parser has none.
func (d *Decision) module(mods []*core.Module, table string) *core.Module {
	for i, s := range d.specs {
		if s.table == table && !s.traced {
			return mods[i]
		}
	}
	if table == "trules" || table == "rules" {
		// The typed table and the Node table are built from the same module.
		for i, s := range d.specs {
			if s.prog == d.Prog && !s.traced {
				return mods[i]
			}
		}
	}
	if table == "insTrules" || table == "insRules" {
		// So are the typed table and the Node table of the insertion program.
		for i, s := range d.specs {
			if s.prog == d.Ins && !s.traced {
				return mods[i]
			}
		}
	}
	if table == "strictTrules" || table == "strictRules" {
		// And those of the strict program.
		for i, s := range d.specs {
			if s.prog == d.Strict && !s.traced {
				return mods[i]
			}
		}
	}
	return nil
}

// Cores returns what the program is planned from (flowplan.Planning), given the Core modules mods of
// the tables in the order of Labels: the Node table, the recognizer if the parser has one and, with
// typed output, the typed table, the entry points: the start rules of the Node and recognizer tables
// and the typed rules that the typed entry points enter, and the tables of the parser as the units
// that the planning plans. Every table but the Node table of a typed-only parser, whose rows the
// typed table shares, leaves out the rules that the plan does not reach unless the options keep them
// (common.GenOptions.KeepUnreachable); the expectation table is numbered from the Node and
// recognizer tables with every rule. With operandValues, the typed table of the ordinary parse also
// plans the operand lines of its Operators Rules as functions that return their values
// (plandata.Unit.OperandValues), which the functions of each rule's own call; a parser with
// Documents too, since no Document parses with its typed table. An observed parser keeps the framed lines.
// It polls control, which may be nil.
func (d *Decision) Cores(mods []*core.Module, operandValues bool, control *cancel.Control) *plandata.Cores {
	c := &plandata.Cores{}
	// The Node tables of the insertion and the strict program of a parser without Node rules
	// (print.NoNodeRules) are entered by no entry point: their rows only carry the facts that the
	// typed tables of those programs share, as the Node table's rows do.
	nodes := print.NoNodeRules(d.Opts)
	for _, name := range d.Prog.StartRules {
		c.Roots = append(c.Roots, plandata.Entry{Table: "rules", ID: d.Prog.ByName[name].ID})
		if d.Rec != nil {
			c.Roots = append(c.Roots, plandata.Entry{Table: "recRules", ID: d.Rec.ByName[name].ID})
		}
		if d.Ins != nil && !nodes {
			c.Roots = append(c.Roots, plandata.Entry{Table: "insRules", ID: d.Ins.ByName[name].ID})
		}
		if d.InsRec != nil {
			c.Roots = append(c.Roots, plandata.Entry{Table: "insRecRules", ID: d.InsRec.ByName[name].ID})
		}
		if d.Strict != nil && !nodes {
			c.Roots = append(c.Roots, plandata.Entry{Table: "strictRules", ID: d.Strict.ByName[name].ID})
		}
		if d.StrictRec != nil {
			c.Roots = append(c.Roots, plandata.Entry{Table: "strictRecRules", ID: d.StrictRec.ByName[name].ID})
		}
	}
	c.Roots = append(c.Roots, d.roots...)
	if d.insTyped() {
		// The typed table of the insertion program is entered where the typed table is: the insertion
		// program has the rules of the grammar in the order of the program (SetInsertion).
		for _, e := range d.roots {
			c.Roots = append(c.Roots, plandata.Entry{Table: "insTrules", ID: e.ID, Wrapper: e.Wrapper})
		}
	}
	if d.strictTyped() {
		// So is the typed table of the strict program (SetStrict).
		for _, e := range d.roots {
			c.Roots = append(c.Roots, plandata.Entry{Table: "strictTrules", ID: e.ID, Wrapper: e.Wrapper})
		}
	}
	add := func(table string, pr *common.Program) {
		t := plandata.CoreTable{Name: table, M: d.module(mods, table), Typed: typedTable(table), Slots: (table == "rules" || table == "insRules" || table == "strictRules") && d.Opts.Document}
		for _, r := range append(append([]*common.Rule(nil), pr.RuleList...), pr.Twins...) {
			_, operatorsRule := r.Def.Expr.(*ast.OperatorsRule)
			t.Rules = append(t.Rules, plandata.CallRule{Leader: r.Leader, Operators: operatorsRule})
		}
		c.Tables = append(c.Tables, t)
	}
	add("rules", d.Prog)
	if d.Rec != nil {
		add("recRules", d.Rec)
	}
	if d.Opts.Types {
		add("trules", d.Prog)
	}
	if d.Ins != nil {
		add("insRules", d.Ins)
	}
	if d.InsRec != nil {
		add("insRecRules", d.InsRec)
	}
	if d.insTyped() {
		add("insTrules", d.Ins)
	}
	if d.Strict != nil {
		add("strictRules", d.Strict)
	}
	if d.StrictRec != nil {
		add("strictRecRules", d.StrictRec)
	}
	if d.strictTyped() {
		add("strictTrules", d.Strict)
	}
	for i, s := range d.specs {
		all := append(append([]*common.Rule(nil), s.prog.RuleList...), s.prog.Twins...)
		u := plandata.Unit{Label: s.name, Table: s.table, IR: d.tableIR(s, mods[i], control), Rules: make([]*plandata.Rule, len(all)),
			Prune:       !d.Opts.KeepUnreachable && !(nodes && s.table == "rules"),
			NoOperators: nodes && s.table == "rules",
			Typed:       typedTable(s.table), Frames: framesOf(s.table),
			OperandValues: operandValues && s.table == "trules" && !d.Opts.Observability,
			Numbered:      !s.traced && !typedTable(s.table)}
		for j, r := range all {
			u.Rules[j] = r.PlanRule()
		}
		for _, r := range d.streamStarts(s) {
			u.Streams = append(u.Streams, r.PlanRule())
		}
		if d.refuse != nil && !u.Typed {
			refuse := d.refuse
			m := u.IR.M
			u.Refuse = func(k plandata.Key) bool {
				return k.Use == plandata.RuleBody && refuse(all[k.Rule], m.Rules[k.Rule])
			}
		}
		c.Units = append(c.Units, u)
	}
	return c
}

// tableIR returns the table whose Core IR after the Core passes is m, with the lowering options of the
// table s: a typed table holds its text slots as ranges (lowerdata.Options.TextRanges). It polls
// control, which may be nil.
func (d *Decision) tableIR(s tableSpec, m *core.Module, control *cancel.Control) *plandata.TableIR {
	o := d.Opts
	examined := o.Document || s.traced
	if s.table == "trules" || s.table == "strictTrules" {
		// Node is false: a function lowered with the options of one runtime is never printed for the other.
		// No Document runs the typed table: a typed Document parses with the Node table and returns views
		// of its result, so the table neither records the examined input for one nor resumes runs.
		return &plandata.TableIR{M: m, Values: true, Opts: lowerdata.Options{Logical: o.LogicalUnits(), Guards: d.guards, Recovers: flowlower.Recovers(m), Sure: flowplan.SureRecoveries(m, false, control), Observe: s.traced, Document: s.traced,
			Traced: s.traced, TextRanges: true, Checkpoints: d.checkpoints(s)}}
	}
	if s.table == "insTrules" {
		// The typed table of the insertion program lowers the #missing sites with their insertions and
		// keeps no guard, as the Node table of the program does (insRules).
		return &plandata.TableIR{M: m, Values: true, Opts: lowerdata.Options{Logical: o.LogicalUnits(), Guards: lowerdata.GuardsNone, Recovers: flowlower.Recovers(m),
			Inserts: flowlower.Inserts(m), Sure: flowplan.SureRecoveries(m, flowlower.Inserts(m), control), Observe: s.traced, Document: s.traced, Traced: s.traced, TextRanges: true, Checkpoints: d.checkpoints(s)}}
	}
	if s.table == "insRules" || s.table == "insRecRules" {
		// The tables of the insertion program, which only parses inserting missing tokens run: they
		// lower the #missing sites with their insertions and keep no guard (lowerdata.GuardsNone), as
		// the insertion modules of the VMs do. A Document with a missing-token limit runs them, so with
		// Documents they resume runs as the other tables do; an observed parse records the examined input.
		return flowplan.TableOf(m, plandata.TableConfig{Values: s.table == "insRules", Logical: o.LogicalUnits(), Guards: lowerdata.GuardsNone, Observe: s.traced, Document: examined,
			Resume: o.Document, Traced: s.traced, Inserts: true, Checkpoints: d.checkpoints(s)}, control)
	}
	return flowplan.TableOf(m, plandata.TableConfig{Values: s.table != "recRules" && s.table != "strictRecRules", Logical: o.LogicalUnits(), Guards: d.guards, Observe: s.traced, Document: examined,
		// A parser with Documents resumes the runs of its repetitions; an observed parse records the
		// examined input (Document) but keeps no runs (lowerdata.Options.Resume). Its #missing sites
		// lower as their literals, so that the parses without insertion pay nothing for them. The
		// stream body of a start rule keeps and resumes its checkpoints when a parse of the rule may
		// recover (lowerdata.Options.Checkpoints, checkpoints).
		Resume: o.Document, Traced: s.traced, Checkpoints: d.checkpoints(s)}, control)
}

// printingParams are the parameters of print-go, each also a pattern: the decisions of its sites.
var printingParams = append(slices.Clone(codegen.Params), TypedObjectSlabs, TypedListSlabs, TypedOutputBootstrap, TypedChunkGrowth, SpanlessValues, print.DirectReads, print.LazyInputCount, print.RowSharing)

// Printing is the step print-go: it prints the files of the Go parser of the target of the pipeline
// (codegen.TargetFeature) from its tables at the Exec stage, with the Go printer, which receives the
// values of the step's parameters (print.Params). Each parameter is a pattern of the step too, whose
// decisions a bisection limit can skip (pipe.Ctx.Allow): the sites of the printer's parameters
// (common.Params), and each storage parameter that is on, decided once for a typed parser.
var Printing = pipe.New(pipe.Def[*execdata.Tables, result.Output]{
	Decl: pipe.Decl{Name: "print-go", Required: true, Obligation: "The files are the Go parser of the tables.", Features: []pipe.FeatureID{codegen.TargetFeature.ID()},
		Params: printingParams, Patterns: printingParams},
	In: execdata.TablesIR, Out: result.IR,
	Run: func(c *pipe.Ctx[*execdata.Tables], t *execdata.Tables) (result.Output, pass.PreservedSet, error) {
		target, ok := pipe.Feature(c, codegen.TargetFeature).(*Target)
		if !ok {
			return nil, pass.PreserveNone(), fmt.Errorf("internal error: print-go runs for the target %s", pipe.Feature(c, codegen.TargetFeature).Backend())
		}
		d, err := target.Decision()
		if err != nil {
			return nil, pass.PreserveNone(), err
		}
		var h print.Hooks
		if target.hooks != nil {
			h = *target.hooks
		}
		// A storage parameter acts on typed output only, so only a typed parser decides it.
		storage := func(flag string) bool { return c.Value(flag) != 0 && (!d.Parser.Opts.Types || c.Allow(flag, nil)) }
		params := print.Params{Params: codegen.ParamsOf(c.Value, c.Allow), DirectReads: c.Value(print.DirectReads) != 0, SpanlessValues: c.Value(SpanlessValues) != 0 && d.Parser.Opts.Types, Control: cancel.New(c.Context())}
		params.TypedObjectSlabs, params.TypedListSlabs = storage(TypedObjectSlabs), storage(TypedListSlabs)
		params.TypedOutputBootstrap, params.TypedChunkGrowth = storage(TypedOutputBootstrap), storage(TypedChunkGrowth)
		// The count of the input is decided once for the parser.
		params.LazyInputCount = c.Value(print.LazyInputCount) != 0 && c.Allow(print.LazyInputCount, nil)
		params.RowSharing = c.Value(print.RowSharing) != 0
		params.StaticOperators = staticPrinter(t.Library)
		if err := d.checkStreamBodies(t); err != nil {
			return nil, pass.PreserveNone(), err
		}
		files, err := print.Print(&d.Parser, params, t, h)
		if err != nil {
			return nil, pass.PreserveNone(), err
		}
		return &result.Files{Lang: result.Go, Files: files}, pass.PreserveNone(), nil
	},
})

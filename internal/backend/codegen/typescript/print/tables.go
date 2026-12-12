package print

import (
	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/cancel"
	"syntaxir.dev/sxir/internal/driver/result"
	"syntaxir.dev/sxir/internal/middleend/execlower/execdata"
)

// A Parser is a TypeScript parser of a program as the TypeScript backend decided it: the program, the
// recognizer, the insertion program and its recognizer, the start rule and the options, which
// Validate checked.
type Parser struct {
	Prog *common.Program
	Rec  *common.Program // the recognizer, or nil
	// Ins and InsRec are the insertion program, which the parses with missing-token insertion enabled
	// run, and its recognizer, which the recognitions with it enabled run, each nil if the parser has
	// none: only a parser of a grammar with #missing has them, a recognize-only one only InsRec.
	Ins, InsRec *common.Program
	Start       *common.Rule
	Opts        common.GenOptions
}

// Tables returns the rule tables of the parser as the feature analysis reads them: the Node table,
// the recognizer, and the tables of the insertion program and of its recognizer, which insert missing
// tokens.
func (p *Parser) Tables() []common.RuleTable {
	t := common.Tables(p.Prog, p.Rec)
	if p.Ins != nil {
		t = append(t, common.RuleTable{Prog: p.Ins, Name: "insRules", Inserts: true})
	}
	if p.InsRec != nil {
		t = append(t, common.RuleTable{Prog: p.InsRec, Name: "insRecRules", Inserts: true})
	}
	return t
}

// Params are the values of the parameters of the step print-ts that the TypeScript printer reads: those
// of both printers and the TypeScript printer's own.
type Params struct {
	common.Params
	// SparseMemo keeps the first-call table of a large parser sparse (useSparseMemo).
	SparseMemo bool
	// GuardedLengths prints and assembles truncate with a guard (ts-guarded-lengths); off, with the bare store.
	GuardedLengths bool
	// DeepCalls prints the resumable forms of the rules that reach a recursive rule and the switch to them past a nesting
	// (ts-deep-calls); off, the parser recurses on the host stack alone.
	DeepCalls bool
	// SharedEmptyFields lets a retyped node share the empty field list (ts-shared-empty-fields).
	SharedEmptyFields bool
	// FrameReuse lets a rule's invocation close its capture frame for a later frame (ts-frame-reuse).
	FrameReuse bool
	// PopShrinks lets truncate pop a shrink of at most four entries (ts-pop-shrinks).
	PopShrinks bool
	// OwnedConversion converts a fresh node of a rule's value to its named node type in place (ts-owned-conversion).
	OwnedConversion bool
	// PackedFailures returns the value of an action expression and its failure as one value (ts-packed-failures).
	PackedFailures bool
	// SettledLimit sets the default compute limit from the length of the prepared input (ts-settled-limit).
	SettledLimit bool
	// GrowthInPlace reuses the records and states of left-recursion growths (ts-growth-in-place).
	GrowthInPlace bool
	// LazyFields makes the records of the fields of a node on the first read of fields (ts-lazy-fields).
	LazyFields bool
	// Control, if not nil, is the control of the printing step (cancel.New of the context of the step), which the
	// printers of the grammar's code poll (BodyTarget.Control, Target.Control).
	Control *cancel.Control
}

// Print prints the parser p from its tables at the Exec stage with the parameters params and the
// hooks of a test, or returns the reach of the printed code (common.Replan) if it differs from
// that of the plan, unless the compilation gave the plan its reach (given), a bisection limit is set
// or the hooks keep the plan's reach (Hooks.KeepPlanReach).
func Print(p *Parser, params Params, tables *execdata.Tables, given bool, hooks *Hooks) (result.Output, error) {
	live := liveOf(tables.Plan)
	tsg := newGenerator(p.Prog, p.Opts, live)
	tsg.Params, tsg.sparseMemo, tsg.guardedLengths, tsg.sharedEmptyFields, tsg.frameReuse, tsg.popShrinks, tsg.deepCalls, tsg.ownedConversion, tsg.packedFailures, tsg.settledLimit, tsg.growthInPlace, tsg.lazyFields, tsg.tables, tsg.control = params.Params, params.SparseMemo, params.GuardedLengths, params.SharedEmptyFields, params.FrameReuse, params.PopShrinks, params.DeepCalls, params.OwnedConversion, params.PackedFailures, params.SettledLimit, params.GrowthInPlace, params.LazyFields, tables, params.Control
	if err := tsg.generate(p); err != nil {
		return nil, err
	}
	keep := given || p.Opts.Debug.OptBisectLimit != nil || hooks != nil && hooks.KeepPlanReach
	if printed := tsg.printedReach(p); !keep && !printed.equal(live) {
		return &common.Replan{Lang: result.TypeScript, Reach: printed.entries()}, nil
	}
	if hooks != nil && hooks.Generator != nil {
		defer hooks.Generator(tsg)
	}
	files, err := tsg.print(p)
	if err != nil {
		return nil, err
	}
	return &result.Files{Lang: result.TypeScript, Files: files}, nil
}

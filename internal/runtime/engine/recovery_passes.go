package engine

import (
	"slices"

	"syntaxir.dev/sxir/internal/runtime/state"
	"syntaxir.dev/sxir/pkg/runtime/instrument"
	"syntaxir.dev/sxir/pkg/runtime/value"
)

// The driver of the passes of a batch parse (spec/runtime/parsing.md#recovery-passes). A parse with
// recovery enabled (state.RecoveryEnabled) first runs its strict pass: the strict program
// (strictProgram), without insertion and with every #recover inert (state.Parser.Strict). If the
// strict pass succeeds, or stops with an error other than a syntax error, its outcome is the
// parse's. If it fails with a syntax error, the recovery pass runs on a fresh parser over the same
// input: the program with insertion when the parse inserts, the whole missing-token limit, a fresh
// memo and fresh records, under the same budget control, whose units continue from the strict pass
// and whose default compute limit gains the default of the pass. The outcome of the recovery pass
// gives the parse's (passes.outcome). A parse whose options turn recovery off
// (ParseOptions.NoRecovery) runs the strict pass alone; any other parse runs as its own pass,
// unchanged.

// passes is the plan of the passes of a batch parse with the options o.
type passes struct {
	// strict reports that the first pass is a strict pass, and recovers that a recovery pass follows
	// it when it fails with a syntax error.
	strict, recovers bool
	// mut is the setting of the tests (state.Tuning.PassMut).
	mut int
}

// planPasses returns the passes of a parse of prog from the start rule start with the options o.
func (prog *Program) planPasses(start string, o ParseOptions) passes {
	recovers := state.RecoveryEnabled(o, &prog.sharedProgram, start)
	ps := passes{strict: recovers || o.NoRecovery, recovers: recovers, mut: o.Tune.PassMut}
	if ps.mut == state.PassRecoveryOnly && !o.NoRecovery {
		ps.strict, ps.recovers = false, false
	}
	return ps
}

// strictOnly returns the plan of a parse that runs one pass, which is strict only when the options
// o turn recovery off: a stream or a Document, which do not fall back to a recovery pass.
func strictOnly(o ParseOptions) passes {
	return passes{strict: o.NoRecovery, mut: o.Tune.PassMut}
}

// admitFirst admits the first pass of a parse of prog with the plan ps (admitParse): a strict pass
// runs the strict program (strictProgram) with the options of the first pass (firstOptions).
func (prog *Program) admitFirst(start string, o ParseOptions, ps passes, f state.Family, stream bool, src source) (*Program, *state.Rule, *state.BudgetControl, error) {
	first := prog
	if ps.strict && ps.mut != state.PassStrictInsertionProgram && ps.mut != state.PassStrictPlainProgram {
		var err error
		if first, err = prog.strictProgram(); err != nil {
			return nil, nil, nil, err
		}
	}
	return first.admitParse(start, ps.firstOptions(o), f, stream, src)
}

// passRun is the pass that a parser runs: the one place where the driver tells a pass apart, which
// observation reads to name the pass of an event.
type passRun struct {
	// strict reports a strict pass, which inserts nothing, and inert that #recover is inert in it
	// (state.Parser.Strict); recovery reports the recovery pass (state.Parser.RecoveryPass). A parse
	// without recovery enabled runs one pass that is neither.
	strict, inert, recovery bool
}

// recoveryPass is the recovery pass of a parse.
var recoveryPass = passRun{recovery: true}

// first returns the first pass of the plan ps.
func (ps passes) first() passRun {
	return passRun{strict: ps.strict, inert: ps.strict && ps.mut != state.PassStrictRecovers}
}

// set sets up p to run the pass r.
func (r passRun) set(p *state.Parser) { p.Strict, p.RecoveryPass = r.inert, r.recovery }

// outcome returns the error of a parse whose recovery pass ended on p with err, after a strict pass
// that failed with strictErr, and whether the value of the recovery pass is the parse's
// (spec/runtime/parsing.md#recovery-passes). A recovery pass that fails with a syntax error, or that
// the missing-token limit stops, leaves the strict pass's error, without a value. Any other stop,
// such as a compute limit or a cancellation, is the parse's as it is. A recovery pass that succeeds
// carries the strict pass's error as its first diagnostic, before the errors it recovered, even when
// it recovered none, as a #recover in a lookahead leaves none. The first recovered error equal to
// it (sameSyntaxError) is left out after it, so that the list is what a stream, which delivers the
// strict error before any element of the recovery pass, delivers.
func (ps passes) outcome(p *state.Parser, strictErr *value.SyntaxError, err error) (error, bool) {
	if p.Aborted {
		if _, limit := err.(*state.MissingLimitStop); limit && ps.mut != state.PassRecoveryLimitError {
			return strictErr, false
		}
		return err, false
	}
	switch e := err.(type) {
	case nil:
		if ps.mut == state.PassRecoveryNoStrictDiagnostic {
			return nil, true
		}
		return value.SyntaxErrors{strictErr}, true
	case value.SyntaxErrors:
		if ps.mut == state.PassRecoveryNoStrictDiagnostic {
			return e, true
		}
		errs := append(make(value.SyntaxErrors, 0, len(e)+1), strictErr)
		equal := func(r *value.SyntaxError) bool { return sameSyntaxError(r, strictErr) }
		switch i := slices.IndexFunc(e, equal); {
		case ps.mut == state.PassRecoveryDropAllEqual:
			errs = append(errs, slices.DeleteFunc(slices.Clone(e), equal)...)
		case i >= 0 && ps.mut != state.PassRecoveryDuplicateStrict:
			errs = append(append(errs, e[:i]...), e[i+1:]...)
		default:
			errs = append(errs, e...)
		}
		return errs, true
	case *value.SyntaxError:
		if ps.mut == state.PassRecoveryError {
			return e, false
		}
		return strictErr, false
	}
	return err, false
}

// admitPasses makes the checks of admitParse that the options of the first pass (firstOptions) no
// longer see, in the order of admitParse: the start rule, then the missing-token limit.
func (prog *Program) admitPasses(start string, o ParseOptions) error {
	if err := prog.CheckStart(start); err != nil {
		return err
	}
	return admitMissing(o)
}

// firstOptions returns the options of the first pass: a strict pass inserts nothing, so it runs
// the program without insertion. The options keep the missing-token limit for its validation, which
// admitMissing does before the parse.
func (ps passes) firstOptions(o ParseOptions) ParseOptions {
	if ps.strict && ps.mut != state.PassStrictInsertionProgram {
		o.MissingTokens = 0
	}
	return o
}

// sameSyntaxError reports whether a and b report the same error: the same position and the same
// reported content (value.SyntaxError.Message), which is the messages of @error when either has
// any, whatever expected items they hide, and the expected items otherwise.
func sameSyntaxError(a, b *value.SyntaxError) bool {
	if a.Pos != b.Pos {
		return false
	}
	if len(a.Messages) > 0 || len(b.Messages) > 0 {
		return slices.Equal(a.Messages, b.Messages)
	}
	return slices.Equal(a.Expected, b.Expected)
}

// fallsBack returns the syntax error of a pass that ended on p with err when the pass is a strict
// pass that the recovery pass follows: it failed with a syntax error, which is no stop of the parse
// (state.Parser.Aborted). It returns nil otherwise.
func (ps passes) fallsBack(p *state.Parser, err error) *value.SyntaxError {
	if !ps.recovers || p.Aborted {
		return nil
	}
	e, _ := err.(*value.SyntaxError)
	return e
}

// recoveryProgram returns the program that runs the recovery pass of a parse of prog with the
// options o, from the start rule start in the closure family f, under the budget control c of the
// parse, which admitParse made for the strict pass: the insertion program when the parse inserts,
// the recognizer when it recognizes, and the metered program under a control, prepared as
// admitParse prepares the program of a pass.
func (prog *Program) recoveryProgram(start string, o ParseOptions, f state.Family, c *state.BudgetControl) (*Program, error) {
	base := prog
	if o.MissingTokens > 0 && prog.HasMissing && !prog.insertion {
		ins, err := prog.insertionProgram()
		if err != nil {
			return nil, err
		}
		base = ins
	}
	c.Check()
	if o.Recognize {
		rec, err := base.Recognizer()
		c.Check()
		if err != nil {
			return nil, err
		}
		base = rec
	}
	if !state.BudgetControlsEnabled || c == nil {
		_, err := base.rule(o.Backend, start, f, nil)
		return base, err
	}
	active, err := base.prepareControlledProgram(o.Backend, c)
	if err != nil {
		return nil, err
	}
	_, err = active.prepareControlledRule(o.Backend, start, f, c)
	return active, err
}

// label returns the pass that the observation of the parse names for the pass p: p itself, unless a
// test swaps the passes (state.PassSwapped).
func (ps passes) label(p instrument.Pass) instrument.Pass {
	if ps.mut == state.PassSwapped {
		return instrument.PassRecovery - p
	}
	return p
}

// startStrictPass labels p, the parser of the first pass, and the control of the parse with the
// strict pass (label).
func (ps passes) startStrictPass(p *state.Parser, control *state.BudgetControl) {
	p.Pass = ps.label(instrument.PassStrict)
	if control != nil {
		control.Pass = p.Pass
	}
}

// startRecoveryPass returns the parser of the recovery pass of active, which follows the strict pass
// that ended on p: a fresh parser over the input of p, with the control of the parse, whose memory
// counts the strict pass no longer holds, and whose default compute limit, if it has one, caps the
// recovery pass on its own (state.BudgetControl.AddPass). It releases p, whose input it moves. A
// reader parse commits again (state.Input.ReaderCommits) when commits reads it.
func (ps passes) startRecoveryPass(p *state.Parser, active *Program, control *state.BudgetControl, commits bool) *state.Parser {
	q := state.AcquirePooledParser(&active.sharedProgram)
	p.MoveInput(q)
	p.ReleaseBatchScratch()
	q.ReaderCommits = commits
	q.Pass = ps.label(instrument.PassRecovery)
	control.ReleasePass()
	if ps.mut != state.PassRecoveryOneBudget {
		control.AddPass(ps.mut == state.PassRecoveryCumulativeBudget)
	}
	control.StartRecoveryPass(q.Pass)
	if ps.mut == state.PassRecoveryUnits && control != nil {
		control.Used = 0
	}
	return q
}

// reportCompute stores in the report of o, if it has one, the compute units that c has counted, in
// total and by pass (state.BudgetControl.Report): zeros for a nil control, which a parse that is
// rejected before it starts has.
func reportCompute(o ParseOptions, c *state.BudgetControl) {
	r := o.ComputeReport
	if r == nil {
		return
	}
	c.Report(r)
	switch o.Tune.PassMut {
	case state.PassSwapped:
		r.StrictUnits, r.RecoveryUnits = r.RecoveryUnits, r.StrictUnits
	case state.PassReportAllStrict:
		r.StrictUnits, r.RecoveryUnits = r.Units, 0
	}
}

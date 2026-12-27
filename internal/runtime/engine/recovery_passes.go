package engine

import (
	"io"
	"slices"

	"syntaxir.dev/sxir/internal/runtime/state"
	"syntaxir.dev/sxir/pkg/runtime/value"
)

// The driver of the passes of a batch parse (spec/runtime/parsing.md#strict-first-recovery). A parse with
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
// o turn recovery off: a Document without recovery enabled.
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
// (spec/runtime/parsing.md#strict-first-recovery). A recovery pass that fails with a syntax error, or that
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
	base, err := prog.recoveryBase(o)
	if err != nil {
		return nil, err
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

// recoveryBase returns the program, before any metering, that runs the recovery pass of a parse of
// prog with the options o: the insertion program when the parse inserts, and prog otherwise.
func (prog *Program) recoveryBase(o ParseOptions) (*Program, error) {
	if o.MissingTokens > 0 && prog.HasMissing && !prog.insertion {
		return prog.insertionProgram()
	}
	return prog, nil
}

// startRecoveryPass returns the parser of the recovery pass of active, which follows the strict pass
// of strict that ended on p with the error strictErr, on the backend b in the closure family f: a
// fresh parser over the input of p (recoveryParser) that reads the entries of p's memo that the
// recovery pass shares with the strict pass, those of the pass-independent rules that some rule of
// active reads them for (strictReads). It releases p, whose input it moves. A reader parse commits
// again (state.Input.ReaderCommits) when commits reads it. When reread is not nil, the recovery pass
// reads its input from reread, the source read again from its start, with the unit and the input
// limit of the strict pass, instead of taking the input of p.
func (ps passes) startRecoveryPass(p *state.Parser, strictErr *value.SyntaxError, strict, active *Program, b Backend, f state.Family, control *state.BudgetControl, commits bool, reread io.Reader) (*state.Parser, error) {
	reads, err := active.strictReads(strict, b, f, control)
	if err != nil {
		return nil, err
	}
	q := ps.recoveryParser(p, state.AcquirePooledParser(&active.sharedProgram), strictErr, control, reads, reread, true)
	q.ReaderCommits = commits
	return q, nil
}

// recoveryParser makes q, a fresh parser, the parser of the recovery pass that follows the strict
// pass that ended on p with the error strictErr, and returns it. q reads the entries of p's memo for
// the rules that reads reports (state.Parser.HandStrictEntries), whose memory stays counted; it takes
// the input of p, or reads it again from reread when that is not nil; it resumes from the last
// checkpoint of the strict pass (resumeAt) and records no error equal to strictErr
// (state.Parser.StrictError). The parser p of a batch parse releases its scratch. q runs under the control of the parse, whose memory counts the strict
// pass no longer holds, and whose default compute limit, if it has one, caps the recovery pass on
// its own (state.BudgetControl.AddPass).
func (ps passes) recoveryParser(p, q *state.Parser, strictErr *value.SyntaxError, control *state.BudgetControl, reads func(rule int32) bool, reread io.Reader, batch bool) *state.Parser {
	stats := p.Tuning().Handoff
	if stats != nil {
		*stats = state.HandoffStats{Strict: control.MemoryUsed()}
	}
	p.HandStrictEntries(q, control, reads)
	if ps.mut != state.PassRecoveryDuplicates {
		q.StrictError = strictErr
	}
	ps.resumeAt(p, q)
	if reread != nil {
		q.SetReaderInput(reread, p.Unit, control, p.MaxInput)
	} else {
		p.MoveInput(q)
	}
	if batch {
		p.ReleaseBatchScratch()
	}
	control.ReleasePass()
	if ps.mut != state.PassRecoveryOneBudget {
		control.AddPass(ps.mut == state.PassRecoveryCumulativeBudget)
	}
	if ps.mut == state.PassRecoveryUnits && control != nil {
		control.Used = 0
	}
	if stats != nil {
		control.AttachMemory(q)
		stats.Recovery = control.MemoryUsed()
	}
	return q
}

// strictReads links the rules that a recovery pass of active runs on the backend b in the family f to
// those of strict, the program of the strict pass before it (linkStrict), and reports which rules of
// strict, by ID, the pass reads strict entries for: the rules that the StrictID of some rule of
// active names.
func (active *Program) strictReads(strict *Program, b Backend, f state.Family, c *state.BudgetControl) (func(rule int32) bool, error) {
	if err := active.linkStrict(strict, b, f, c); err != nil {
		return nil, err
	}
	rules, err := active.ruleSet(active.backend(b), f, c)
	if err != nil {
		return nil, err
	}
	var read []bool
	for _, r := range rules {
		if r == nil || r.StrictID < 0 {
			continue
		}
		if r.StrictID >= len(read) {
			read = append(read, make([]bool, r.StrictID+1-len(read))...)
		}
		read[r.StrictID] = true
	}
	if read == nil {
		return nil, nil
	}
	return func(rule int32) bool { return int(rule) < len(read) && read[rule] }, nil
}

// keepCheckpoints makes the strict pass on p record the checkpoints of a start rule with a #stream
// repetition (state.Parser.KeepCheckpoints) when a recovery pass follows it, which resumes from the
// last one (resumeAt). A strict-only parse keeps none.
func (ps passes) keepCheckpoints(p *state.Parser) {
	if ps.recovers && ps.mut != state.PassNoCheckpoints {
		p.KeepCheckpoints()
	}
}

// resumeAt makes the recovery pass on q resume from the checkpoint that the strict pass on p
// recorded at its last commit point, if an element of the streaming repetition of its start rule
// matched there; otherwise the recovery pass starts at the beginning of the input
// (spec/runtime/streaming.md#recovery-in-a-stream).
func (ps passes) resumeAt(p, q *state.Parser) {
	if ck := p.TakeCheckpoint(); ck != nil && ps.mut != state.PassRestartStream {
		q.BeginResume(ck)
	}
}

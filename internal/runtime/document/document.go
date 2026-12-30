package document

import (
	"fmt"
	"weak"

	"syntaxir.dev/sxir/internal/runtime/state"
	"syntaxir.dev/sxir/pkg/runtime"
	"syntaxir.dev/sxir/pkg/runtime/input"
	"syntaxir.dev/sxir/pkg/runtime/value"
	valueimpl "syntaxir.dev/sxir/pkg/runtime/value/impl"
)

// Document parses a text that is edited repeatedly. It reuses the memo of the previous parse for
// the parts the edits do not affect.
//
// Each memo result records the input range [from, examined) it examined. For an edit
// [start, end):
//   - Results with examined <= start are reused as is (they examined only input before the edit).
//   - Results with from >= end are reused with their positions shifted by the edit's length
//     difference (they examined only input after the edit). However, results of rules whose
//     result depends on position values, and results containing recovered errors, cannot be
//     shifted.
//   - All other results are discarded.
//   - Results that read the seed of a growing left recursion never enter the memo table: they
//     are kept only while the growth lasts, so no later parse reuses them.
//
// Edit applies these rules only to the results at the edited positions; any other result applies
// the edits made since its last use when it is next looked up (AdvanceEntry).
//
// A shifted result is placed under the shift when it is reused (shiftResult): its nodes do not
// change, so trees returned by earlier parses keep their positions.
type Document struct {
	changes  *documentChanges
	identity *documentIdentity
	sequence uint64
	runner   Runner
	start    string
	back     state.Backend // resolved construction backend
	defaults state.ParseOptions
	in       state.Input // current text (fully loaded)
	// strict is the strict memo with its records: the memo of the strict pass of a parse with
	// recovery enabled, and the one memo of any other parse. recovery is the recovery memo with its
	// records, for the recovery pass, or nil when the Document has recovery disabled or is
	// strict-only (spec/runtime/documents.md#recovery).
	strict   pass
	recovery *recoveryPass
	stats    runtime.ParseStats
	edits    []state.DocEdit // all edits so far, which memo entries apply when they are looked up
	// Candidate-only weak reference: dropped snapshots must remain collectible.
	previousSnapshot weak.Pointer[snapshotGraph]
	// previousRoot is the root of the last published snapshot graph (0 before one): the logical
	// fact that a snapshot was taken, which stays when the collector drops previousSnapshot.
	previousRoot int
}

// pass is a memo of a Document with the records kept beside it, for the parses of one pass.
type pass struct {
	runner  Runner // the program of the pass
	memo    *state.MemoTable
	runs    map[state.RunKey]*state.RunRecord
	runGen  uint32             // edit generation of runs; unchanged parses keep this map
	machine state.BackendState // the backend state of the pass's last parse, cleared and kept for the next one
	// kids is the parser's stack of repetition values, kept for the pass's next parse. Each pass keeps
	// its own, so that a strict pass never counts the capacity that a recovery pass grew.
	kids []*valueimpl.Node
	// resumed is the number of repetition elements the pass's last parse resumed (for tests).
	resumed int
}

// recoveryPass is the recovery memo of a Document with recovery enabled and what runs its passes.
type recoveryPass struct {
	pass
	// outcome returns the error of a parse whose recovery pass ended on p with err after a strict
	// pass that failed with strictErr, and whether the value of the recovery pass is the parse's
	// (the engine's rule of the passes, under the mutant mut of the tests, state.Tuning.PassMut).
	outcome func(mut int, p *state.Parser, strictErr *value.SyntaxError, err error) (error, bool)
}

// Recovery is the recovery pass of a Document with recovery enabled: the program that runs it and
// the rule that picks the outcome of a parse whose strict pass fails (recoveryPass.outcome).
type Recovery struct {
	Runner  Runner
	Outcome func(mut int, p *state.Parser, strictErr *value.SyntaxError, err error) (error, bool)
}

// Runner is the program a Document parses with. The engine's Program
// implements it; the Document only resolves the backend, prepares the program
// for one parse and runs it.
type Runner interface {
	// SelectBackend returns the backend that a request for b runs on.
	SelectBackend(b state.Backend) state.Backend
	// PrepareRun returns the runner that parses on backend b under the budget control c.
	PrepareRun(b state.Backend, c *state.BudgetControl) (Runner, error)
	// Shared returns the program part that a parser for this runner reads.
	Shared() *state.SharedProgram
	// Run parses p's input from the rule start on backend b.
	Run(p *state.Parser, b state.Backend, start string) (*valueimpl.Node, error)
	// LinkStrict prepares the rules of this runner on backend b for a recovery pass that reads the
	// memo of a strict pass that strict ran (state.Rule.StrictID), under the budget control c. Both
	// are runners that PrepareRun returned for the parse.
	LinkStrict(strict Runner, b state.Backend, c *state.BudgetControl) error
}

// New returns a Document that parses the text in from the rule start on backend back: with runner
// alone, or, with recovery enabled (rec not nil), with runner in the strict pass and rec.Runner in
// the recovery pass. o holds the construction options.
func New(runner Runner, rec *Recovery, start string, back state.Backend, o state.ParseOptions, in state.Input) *Document {
	d := &Document{identity: new(documentIdentity), sequence: 1, start: start, back: back, defaults: o, in: in}
	d.strict = pass{runner: runner, memo: state.NewDocumentMemo()}
	if rec != nil {
		d.recovery = &recoveryPass{pass: pass{runner: rec.Runner, memo: state.NewDocumentMemo()}, outcome: rec.Outcome}
	}
	return d
}

// passes returns the memos of the Document: the strict memo, then the recovery memo if it has one.
func (d *Document) passes() []*pass {
	if d.recovery == nil {
		return []*pass{&d.strict}
	}
	return []*pass{&d.strict, &d.recovery.pass}
}

// maxEdits bounds the edit log: when it is full, the memo is dropped and the log restarts. It is a
// variable for tests.
var maxEdits = 1 << 16

// ParseDefaults returns a copy of the construction options. Invocation counters
// are separate from these defaults.
func (d *Document) ParseDefaults() state.ParseOptions { return d.defaults }

// Text returns the current text.
func (d *Document) Text() string { return d.in.Text(0, d.in.Loaded()) }

// Stats returns the evaluation and memo usage counts of the last Parse.
func (d *Document) Stats() runtime.ParseStats { return d.stats }

// Parse parses the current text. Parser-produced syntax diagnostics belong to
// this call; returned Nodes can share the Document's mutable graph.
func (d *Document) Parse() (value.Node, error) { return d.ParseWith(d.defaults) }

// ParseWith parses using fully resolved options. Unit, effective backend and
// recognition mode must match construction; this method does not merge defaults.
func (d *Document) ParseWith(o state.ParseOptions) (value.Node, error) {
	n, err := d.parseStored(o)
	return value.NodeOf(n), err
}

// parseStored is ParseWith returning the stored value of the parse.
func (d *Document) parseStored(o state.ParseOptions) (*valueimpl.Node, error) {
	if d.changes != nil {
		var n *valueimpl.Node
		_, err := d.snapshotWith(o, &n)
		return n, err
	}
	return d.parseWithCapture(o, nil)
}

// parseWithCapture keeps parsing and result capture inside one interruption and
// cleanup boundary. capture uses the same controller as the parser.
//
// With recovery enabled the parse runs the strict pass on the strict memo and, only when that pass
// fails with a syntax error, the recovery pass on the recovery memo, under the same control, whose
// units continue from the strict pass: an explicit compute limit caps their sum, and the default
// caps each pass on its own (spec/runtime/documents.md#recovery). capture sees the parser and the
// outcome of the pass that decides the parse.
func (d *Document) parseWithCapture(o state.ParseOptions, capture func(*state.Parser, *valueimpl.Node, error) error) (n *valueimpl.Node, err error) {
	if err := d.checkOptions(o); err != nil {
		return nil, err
	}
	if o.ComputeReport != nil {
		*o.ComputeReport = 0
	}
	var p *state.Parser
	cur := &d.strict                          // the pass that p runs
	executionStarted, counted := false, false // counted: the counts of p are in d.stats
	limited := false                          // the missing-token limit stopped the recovery pass
	// between is set from the end of a strict pass that the recovery pass follows to the start of
	// its execution: an interruption or a setup error there ends a parse whose execution started,
	// which clears both memos (spec/runtime/documents.md#recovery).
	between := false
	starting := false // the strict pass is being set up, up to the check at its start
	defer func() {
		x := recover()
		if f, ok := x.(state.Fatal); ok && starting && o.Tune.DocPassMut != state.DocPassStartKeeps {
			if stop, ok := f.Err.(*runtime.LimitError); ok && stop.Kind == runtime.LimitMemory {
				// The caches fit the limit alone, but not with the text. The next parse starts without
				// them, or every later one would stop here (spec/runtime/parsing.md#memory-limit).
				d.ResetHistory()
			}
		}
		if p != nil {
			p.CloseTrace()
			if executionStarted {
				if x != nil {
					p.Aborted = true
				}
				d.finishParse(cur, p, !counted, limited)
			}
			// Setup has not changed Document-owned state. Detach only the
			// temporary parser if admission or the pre-run check failed.
			d.detach(p)
		}
		if between && (x != nil || err != nil) {
			d.invalidateParseState()
		}
		if x != nil {
			if f, ok := x.(state.Fatal); ok {
				n, err = nil, f.Err
			} else if cp, ok := x.(state.ContextPanic); ok {
				panic(cp.Value)
			} else {
				// run already classified VM faults; never classify again.
				panic(x)
			}
		}
	}()
	depth, err := state.DepthLimit(o, d.back)
	if err != nil {
		return nil, err
	}
	lim, _ := state.ResolveLimits(o.Limits, uint64(d.in.Loaded()), false)
	if err := state.CheckInputUnits(lim, uint64(d.in.Loaded())); err != nil {
		return nil, err
	}
	c := state.NewBudgetControl(o.Context, lim)
	if c == nil && o.ComputeReport != nil {
		c = state.NewReportControl(lim) // it counts, and limits nothing
	}
	if !state.BudgetControlsEnabled && c != nil {
		return nil, state.ErrNoControls
	}
	if c != nil && o.Limits.Compute == 0 && lim.Compute != 0 {
		c.PassDefault = true // each pass has a default of its own (AddPass), as in a batch parse
	}
	if o.ComputeReport != nil {
		defer func() { *o.ComputeReport = c.Used - c.Doc }()
	}
	c.Check()
	if lim.Memory != 0 && d.retainedBytes() > lim.Memory && d.recovery != nil && o.Tune.DocPassMut != state.DocPassReleaseBoth {
		// The recovery memo goes first, so that the strict memo goes only where that of a Document
		// without recovery does.
		d.dropRecovery()
	}
	if lim.Memory != 0 && d.retainedBytes() > lim.Memory {
		// The caches alone pass the limit: drop them and parse from scratch, rather than fail every
		// later parse of the Document.
		d.ResetHistory()
	}
	if lim.Memory != 0 && d.recovery != nil && o.Tune.DocPassMut != state.DocPassStrictKeepsRecovery {
		// During the strict pass, which never reads the recovery memo, and the publication of a
		// parse that it decides, the Document releases that memo before it reports a memory stop,
		// so that it stops on a valid text only where a Document without recovery that has the same
		// strict memo does. Recovery stays on. The release lowers the count by what it releases and leaves the rest as the pass
		// counted it at its start: the pass takes the records of the runs that it resumes out of the
		// history, still holds them, and a parse without recovery counts them to its end.
		mut := o.Tune.DocPassMut
		start := d.retainedBesides(&d.strict, false, mut)
		c.SetRelease(func() {
			before := d.retainedBesides(&d.strict, false, mut)
			d.dropRecovery()
			c.SetRetained(start - (before - d.retainedBesides(&d.strict, false, mut)))
		})
	}
	if o.Tune.DocPassMut == state.DocPassStatsBeforeSetup {
		d.stats = runtime.ParseStats{}
	}
	active, setupErr := d.strict.runner.PrepareRun(d.back, c)
	if setupErr != nil {
		return nil, setupErr
	}
	// The strict pass of a Document with recovery enabled, and every parse of a strict-only one
	// (WithoutRecovery, fixed at construction), runs the program without insertion with #recover
	// inert. A Document without recovery enabled runs its one pass as a parse from scratch would.
	strict := o.NoRecovery || d.recovery != nil
	strictActive := active
	// The strict memo numbers the assignments of both passes. The recovery pass can go on with variables
	// that the strict pass bound, so both take the count at the start of the parse (state.Parser.Reach).
	reach := d.strict.memo.Assignments()
	starting = true
	p = d.newPassParser(&d.strict, active, o, c, lim, depth, strict, nil, reach)
	starting = false
	if d.recovery != nil && o.Tune.PassMut != state.PassNoCheckpoints {
		// The recovery pass of a start rule with a #stream repetition resumes at the last commit
		// point of the strict pass, as in a batch parse (spec/runtime/documents.md#recovery).
		p.KeepCheckpoints()
	}
	// Execution starts: a stop before it, in the setup above, keeps the last statistics, and from
	// here they are the counts of this parse's passes (countPass).
	d.stats = runtime.ParseStats{}
	executionStarted = true
	n, err = active.Run(p, d.back, d.start)
	if _, failed := err.(*value.SyntaxError); failed && d.recovery != nil && !p.Aborted {
		// The check at the end of a strict pass that the recovery pass follows
		// (spec/runtime/parsing.md#checks-and-interruptions), while the pass still holds the checkpoint:
		// a count above the memory limit releases it, as at any check of the pass.
		c.Check()
	}
	if f := o.Tune.PassEnd; f != nil {
		f(p, err)
	}
	if o.Tune.DocPassMut == state.DocPassCaptureKeepsRecovery {
		c.SetRelease(nil)
	}
	strictErr, err := d.fallsBack(p, err)
	if strictErr != nil {
		// The recovery pass reads its memo and releases none of its entries. A parse that the
		// strict pass decides keeps the release through the publication of its outcome and the
		// capture of a snapshot, which read no recovery memo either.
		c.SetRelease(nil)
		// The strict pass failed with a syntax error: it is complete, and the recovery pass runs
		// from fresh state on the recovery memo, reading the strict memo for the pass-independent
		// rules (state.Parser.MemoLookup). The memory that the strict pass held stays counted
		// where the strict memo keeps it reachable, its values and their keys; the rest, its
		// working storage, is no longer reachable.
		p.CloseTrace()
		ck := p.TakeCheckpoint(nil) // HoldPassStorage counts the values it refers to
		d.finishParse(&d.strict, p, true, false)
		d.detach(p)
		sp := p
		p, executionStarted = nil, false
		between = o.Tune.DocPassMut != state.DocPassBetweenKeeps
		rec := d.recovery
		c.Check()
		if active, setupErr = rec.runner.PrepareRun(d.back, c); setupErr != nil {
			return nil, setupErr
		}
		if setupErr = active.LinkStrict(strictActive, d.back, c); setupErr != nil {
			return nil, setupErr
		}
		hand := o.Tune.Handoff
		if c == nil {
			hand = nil
		}
		if hand != nil {
			*hand = state.HandoffStats{Strict: c.MemoryUsed()}
		}
		if o.Tune.DocPassMut != state.DocPassStrictUncounted {
			c.HoldPassStorage(sp)
		}
		c.ReleasePass()
		if o.Tune.PassMut != state.PassRecoveryOneBudget {
			c.AddPass(o.Tune.PassMut == state.PassRecoveryCumulativeBudget)
		}
		share := d.strict.memo
		if o.Tune.DocPassMut == state.DocPassShareNone {
			share = nil
		}
		pm := &rec.pass
		if o.Tune.DocPassMut == state.DocPassOneMemo {
			pm, share = &d.strict, nil
		}
		if o.Tune.DocPassMut == state.DocPassReachPerPass {
			reach = d.strict.memo.Assignments()
		}
		cur = pm
		p = d.newPassParser(pm, active, o, c, lim, depth, false, share, reach)
		if hand != nil {
			hand.Recovery = c.MemoryUsed()
		}
		// The recovered errors leave out the first one equal to the strict error, which the outcome
		// puts first (state.Parser.StrictError), as in a batch parse.
		p.StrictError = strictErr
		if ck != nil && o.Tune.PassMut != state.PassRestartStream {
			p.BeginResume(ck)
		}
		executionStarted, between = true, false
		n, err = active.Run(p, d.back, d.start)
		if f := o.Tune.PassEnd; f != nil {
			f(p, err)
		}
		_, limited = err.(*state.MissingLimitStop)
		limited = limited && p.Aborted
		var keep bool
		if err, keep = rec.outcome(o.Tune.PassMut, p, strictErr, err); !keep {
			n = nil
		}
	}
	if !p.Aborted {
		c.Check()
		// Snapshot capture publishes its own diagnostics. Ordinary Parse must
		// detach recovered errors from memo entries before exposing them.
		if capture == nil {
			if recovered, ok := err.(value.SyntaxErrors); ok {
				m := p.FreeBegin(true) // work of the Document that a parse from scratch does not do
				err = copyDocumentDiagnostics(p, recovered)
				p.FreeEnd(m)
				c.Check()
			}
		}
	}
	if capture != nil && !limited {
		// A stop at the missing-token limit publishes no snapshot, although the parse returns the
		// syntax error of its strict pass (spec/runtime/documents.md#missing-tokens).
		//
		// The capture and the comparison of a snapshot are work that a parse from scratch does not do:
		// Document units, which no Compute limit counts and which keep the polls for cancellation and
		// memory (spec/runtime/documents.md#change-notifications).
		d.countPass(cur, p)
		counted = true
		m := p.FreeBegin(true)
		err = capture(p, n, err)
		p.FreeEnd(m)
	}
	return n, err
}

// fallsBack returns the syntax error of the strict pass that ended on p with err when the recovery
// pass follows it: the Document has recovery enabled, and the pass failed with a syntax error,
// which is no stop of the parse (state.Parser.Aborted). It returns nil otherwise, and the error of
// the parse: err, or the memory stop of the recovery pass when the strict pass dropped the checkpoint
// that this pass would resume from (state.Parser.RecoveryStop). That stop ends the parse as one in the
// recovery pass does, so it marks p stopped: the Document drops both memos, although the strict pass
// completed, and publishes no snapshot (spec/runtime/documents.md#recovery).
func (d *Document) fallsBack(p *state.Parser, err error) (*value.SyntaxError, error) {
	if d.recovery == nil || p.Aborted {
		return nil, err
	}
	e, _ := err.(*value.SyntaxError)
	if e == nil {
		return nil, err
	}
	if stop := p.RecoveryStop(); stop != nil {
		p.Aborted = p.Tuning().DocPassMut != state.DocPassStopKeepsMemos
		return nil, stop
	}
	return e, err
}

// newPassParser returns the parser of a pass of a parse with the options o on the memo pm, run by
// active under the control c with the limits lim and the depth limit depth: strict reports a strict
// pass, which inserts nothing and leaves #recover inert (state.Parser.Strict), and share is the
// strict memo that a recovery pass reads, or nil. reach is the reach of the parse (state.Parser.Reach).
func (d *Document) newPassParser(pm *pass, active Runner, o state.ParseOptions, c *state.BudgetControl, lim runtime.Limits, depth int, strict bool, share *state.MemoTable, reach uint64) *state.Parser {
	runs, lastRuns := pm.runs, pm.runs
	gen := uint32(len(d.edits))
	if runs != nil && pm.runGen == gen {
		// Memo hits may skip every repetition. Keep valid same-generation
		// records without copying the map or advancing their edit generation.
		lastRuns = nil
	} else {
		runs = map[state.RunKey]*state.RunRecord{}
	}
	p := &state.Parser{Prog: active.Shared(), Input: d.in, Memo: pm.memo, StrictMemo: share, MemoAll: true, NoPlain: true, MaxDepth: depth, Gen: gen, Edits: d.edits, Expectations: o.Expectations,
		Runs: runs, LastRuns: lastRuns, KidStack: pm.kids}
	p.Control = c
	p.SetTuning(o.Tune)
	p.Reach = reach
	if (!pm.memo.Empty() || len(pm.runs) != 0) && !o.Tune.ShareChunks {
		// Only a pass whose own memo and runs hold no results of an earlier parse builds its values in
		// chunks, whatever it reads from the strict memo (spec/runtime/documents.md#retained-storage).
		p.OwnValues()
	} else if o.Tune.DocPassMut != state.DocPassScratchShares {
		// The texts of a pass from scratch are parts of the text of its revision, and a later snapshot
		// can take them from the memo. Records shared from snapshot to snapshot over many such passes
		// would keep a whole text for each, so the next snapshot shares none with those before. A
		// recovery pass can be from scratch in every parse: after each drop of the recovery memo alone,
		// and where the memo keeps no result, as when every rule reaches an insertion.
		// previousRoot stays: it decides the units of the next capture (shareWithPrevious).
		d.previousSnapshot = weak.Pointer[snapshotGraph]{}
	}
	p.Strict = strict && o.Tune.PassMut != state.PassStrictRecovers
	// The recovery pass of a parse with recovery enabled: its failure returns the strict pass's
	// error, so it builds no final error and charges no unit for one (state.Parser.SyntaxError), as
	// the recovery pass of a parse from scratch does.
	p.RecoveryPass = !strict && d.recovery != nil
	// The strict pass of a parse with recovery evaluates the top call of a start rule with #stream,
	// whose inner calls reuse the memo as usual (spec/runtime/documents.md#recovery).
	p.EvalStreamTop = strict && d.recovery != nil
	if !strict && o.MissingTokens > 0 && p.Prog.HasMissing {
		// Each parse has the whole limit, as a parse from scratch of the text has. The memo keeps
		// no result of a rule that can insert and the runs keep no element that reached an
		// insertion, so a later parse reuses no insertion and no attempt of this one.
		p.StartMissing(o.MissingTokens)
	}
	if c != nil && lim.Memory != 0 {
		// The memory of a Document is the sum of its memos: a pass counts its own memo and the
		// strict memo it reads through the parser, and what the Document retains besides them.
		c.SetRetained(d.retainedBesides(pm, share != nil, o.Tune.DocPassMut))
		c.AttachMemory(p)
	}
	if o.Traced() {
		p.SetTrace(o.Trace, o.Profiles)
		p.SelectTrace(o.TraceSelection)
	}
	c.Check()
	if reuseDocumentVMValues && pm.machine != nil {
		pm.machine.Keep(d.in.Loaded(), false)
		pm.machine.Attach(p)
		p.Backend = pm.machine
	}
	return p
}

// detach lets the parser p of a pass that has ended, whose trace is closed, go of the parse's
// control and trace.
func (d *Document) detach(p *state.Parser) {
	p.Control = nil
	p.ReleaseTraceReferences()
}

// checkOptions rejects the options of a parse that the Document cannot run: stream diagnostics, and a
// unit, backend, recognition mode, expectations mode, missing-token limit or recovery setting other
// than those of its construction. A rejected parse changes nothing, not even the change notifications.
func (d *Document) checkOptions(o state.ParseOptions) error {
	if err := state.ValidateStreamDiagnostics(o, false); err != nil {
		return err
	}
	if o.Unit != d.in.Unit || d.strict.runner.SelectBackend(o.Backend) != d.back || o.Recognize || o.Expectations != d.defaults.Expectations || o.MissingTokens != d.defaults.MissingTokens || o.NoRecovery != d.defaults.NoRecovery {
		return fmt.Errorf("document parse cannot change unit, backend, recognition mode, expectations, missing-token limit or recovery")
	}
	return nil
}

// finishParse transfers the reusable state of the pass on the memo pm that ended on p, whose trace
// is closed, before the parser is detached, and adds the counts of the pass to the statistics of
// the parse when count is set (countPass). Mandatory cleanup is unbudgeted, so interruption cannot
// abort it.
//
// limited reports that the missing-token limit stopped the recovery pass on p: the parse returns the
// error of its strict pass, which completed, so the Document keeps the strict memo.
func (d *Document) finishParse(pm *pass, p *state.Parser, count, limited bool) {
	if count {
		d.countPass(pm, p)
	}
	d.keepPass(pm, p, limited)
}

// countPass adds the counts of the pass on the memo pm that ended on p to the statistics of the
// parse: to its totals, and as the counts of the strict or the recovery pass.
func (d *Document) countPass(pm *pass, p *state.Parser) {
	s := p.ReportedStats()
	ps := runtime.PassStats{Evaluated: s.Evaluated, Reused: s.Reused, MemoHits: s.MemoHits, ResumedElements: s.ResumedElements}
	if pm == &d.strict {
		d.stats.Strict = ps
	} else {
		d.stats.Recovery = ps
	}
	if p.Tuning().DocPassMut == state.DocPassStatsLast {
		d.stats.Evaluated, d.stats.Reused, d.stats.MemoHits, d.stats.ResumedElements = 0, 0, 0, 0
	}
	d.stats.Evaluated += ps.Evaluated
	d.stats.Reused += ps.Reused
	d.stats.MemoHits += ps.MemoHits
	d.stats.ResumedElements += ps.ResumedElements
}

// keepPass keeps the reusable state of the pass on the memo pm that ended on p, or drops the history
// when the pass stopped: only the recovery memo when the missing-token limit stopped it (limited).
func (d *Document) keepPass(pm *pass, p *state.Parser, limited bool) {
	// The insertions of the seeds of left recursion belong to this parse: the memo keeps no result
	// of a rule that can insert, so no later parse replays them, and the document does not keep them
	// among the bytes that it retains.
	p.Memo.DropMissingSeeds()
	// Let go of the nodes, even on a trace panic. Every truncation of the stack clears the slots
	// it drops (state.Parser.TruncateKids and the functions beside it), so only the slots still on
	// it hold nodes: clearing them costs what this parse pushed, not the capacity that earlier
	// parses left (spec/runtime/documents.md#work-of-a-document-parse).
	clear(p.KidStack)
	pm.kids = p.KidStack[:0]
	if reuseDocumentVMValues {
		pm.machine = p.Backend
		if pm.machine != nil {
			// A whole-rule memo hit evaluates no bodies and never writes the
			// backend's stacks. Their already cleared storage needs no second scan.
			pm.machine.Keep(d.in.Loaded(), p.Stats.Evaluated != 0)
		}
	}
	// Keep the tables the parse built on demand, so later parses and edits reuse them.
	d.in.Offs, d.in.Lines = p.Offs, p.Lines
	if p.Aborted {
		// The parse stopped inside growths and runs: discard its state rather than sort out which
		// of its results a completed parse would have kept. An interruption in either pass drops
		// both memos; the missing-token limit, which stops only a recovery pass, drops the recovery
		// memo alone (spec/runtime/documents.md#recovery).
		switch mut := p.Tuning().DocPassMut; {
		case limited && mut != state.DocPassLimitDropsBoth:
			d.dropRecovery()
		case mut == state.DocPassAbortKeepsOther:
			pm.release()
		default:
			d.invalidateParseState()
		}
	} else {
		state.KeepSeedResults(pm.memo, p)
		pm.memo.DropIndexes()
		pm.memo.CloseSlots()
		pm.runs, pm.resumed = p.Runs, p.Resumed
		pm.runGen = p.Gen
	}
	if pm != &d.strict && p.Tuning().DocPassMut != state.DocPassStrictOpen {
		// The strict memo closed when its pass ended, but a read of the recovery pass that removes the
		// last entry of a position can open a chunk of it again (state.Parser.memoGetIn).
		d.strict.memo.CloseSlots()
	}
}

// invalidateParseState drops the history after an interrupted parse, whose state is incomplete.
func (d *Document) invalidateParseState() {
	for _, pm := range d.passes() {
		if pm.machine != nil {
			pm.machine.Release()
		}
	}
	d.dropHistory()
}

// dropRecovery drops the recovery memo with its runs and stacks and leaves the strict memo, its runs and
// the edit log, whose edits the strict entries still have to be moved by: for a recovery pass that stops
// at the missing-token limit, and where the memory limit needs the room, before a parse or during its
// strict pass. The strict memo never goes without the recovery memo (dropHistory).
func (d *Document) dropRecovery() {
	d.recovery.release()
	if d.defaults.Tune.DocPassMut == state.DocPassRecoveryDropsLog {
		d.edits = nil
	}
}

// release drops the memo pm with its records and gives its backend's storage back.
func (pm *pass) release() {
	if pm.machine != nil {
		pm.machine.Release()
	}
	pm.drop()
}

// drop drops the memo pm with its records.
func (pm *pass) drop() {
	pm.memo = state.NewDocumentMemo()
	pm.runs, pm.machine, pm.kids, pm.resumed, pm.runGen = nil, nil, nil, 0, 0
}

// Edit replaces [start, end) of the text (in the Document's position unit) with text.
// With byte positions, start and end must lie on character boundaries.
// Invalid UTF-8 bytes are separate characters; an edit may complete a prefix.
func (d *Document) Edit(start, end int, text string) error {
	n := d.in.Loaded()
	if start < 0 || end < start || end > n {
		return fmt.Errorf("invalid range [%d,%d) for text of length %d", start, end, n)
	}
	if d.in.Unit == input.Bytes {
		for _, pos := range []int{start, end} {
			var err error
			if state.DocumentPieceInput && d.in.Pieces != nil {
				err = d.in.Pieces.ValidBoundary(pos)
			} else {
				err = state.ValidBoundary(d.in.Src, input.Bytes, pos)
			}
			if err != nil {
				return err
			}
		}
	}
	if err := d.nextVersion(); err != nil {
		return err
	}
	from := d.Version()
	delta := d.in.Replace(start, end, text)
	d.sequence++
	d.recordEdit(from, []input.TextEdit{{Start: start, End: end, Text: text}})
	if state.DocumentPieceInput && d.in.Pieces == nil && d.in.Loaded() >= state.DocumentPieceMinSize {
		// A small Document can grow into the measured range where the piece
		// representation wins. Promote once, after the flat edit has completed.
		d.in.Pieces = state.NewDocumentPieces(d.in.Text(0, d.in.Loaded()), d.in.Unit)
		d.in.In, d.in.Bs, d.in.Src, d.in.Offs, d.in.SrcOK = nil, nil, "", nil, false
	}
	if len(d.edits) == maxEdits {
		d.dropHistory()
		return nil
	}
	// The edit applies to both memos by the same rule (spec/runtime/documents.md#recovery).
	d.edits = state.EditMemo(d.strict.memo, d.edits, state.DocEdit{Start: start, End: end, Delta: delta})
	if d.recovery != nil && d.defaults.Tune.DocPassMut != state.DocPassEditStrictOnly {
		d.recovery.memo.Splice(d.edits)
	}
	return nil
}

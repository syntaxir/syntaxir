package engine

import (
	"context"
	"fmt"
	"io"
	"runtime"
	"sync"

	"syntaxir.dev/sxir/internal/runtime/program"
	"syntaxir.dev/sxir/internal/runtime/state"
	"syntaxir.dev/sxir/internal/runtime/vm"
	"syntaxir.dev/sxir/pkg/runtime/value"
	valueimpl "syntaxir.dev/sxir/pkg/runtime/value/impl"
)

// Parse parses the whole input with the rule start.
// It also returns a *SyntaxError if only part of the input matched.
// If errors were recovered with #recover, it returns SyntaxErrors along with the resulting node.
// If the whole input still did not match after recovery, it returns only the last error.
func (prog *Program) Parse(start, input string) (value.Node, error) {
	return prog.ParseWith(start, input, ParseOptions{})
}

// ParseWith parses with options such as the position unit.
func (prog *Program) ParseWith(start, input string, o ParseOptions) (value.Node, error) {
	n, err := prog.parseSource(start, textSource(input), nil, o)
	return value.NodeOf(n), err
}

// recognizable reports an error when prog cannot recognize: without the grammar, only the module
// of a compiled grammar in recognize mode recognizes. It builds nothing, so parses check it before
// any other work.
func (prog *Program) recognizable() error {
	if prog.src != nil || prog.loaded && prog.mode == CompiledRecognize {
		return nil
	}
	return modeError(prog.mode, CompiledRecognize, "recognition needs")
}

// Recognizer returns a program that only checks whether the input conforms to the grammar,
// without building a tree (recognition); it is built on first use. The memo for value-free rules
// belongs to that separate program, so it does not mix with that of ordinary parses. The recognizer
// of an insertion program is an insertion program.
func (prog *Program) Recognizer() (*Program, error) {
	prog.recOnce.Do(func() {
		if prog.src == nil {
			if prog.recErr = prog.recognizable(); prog.recErr == nil {
				prog.rec = prog // the module of a compiled grammar in recognize mode is the recognizer's
			}
			return
		}
		src, err := prog.src.Recognizer()
		if err != nil {
			prog.recErr = err
			return
		}
		prog.rec = New(src)
		prog.rec.insertion = prog.insertion
	})
	return prog.rec, prog.recErr
}

// insertionProgram returns the program that the parses with missing-token insertion enabled run
// when prog's grammar uses #missing: the grammar built with the rule flags of insertion
// (check.Model.InsertionFlags), whose leaders grow the cycles that exist only with insertion, and
// whose modules the bytecode VMs lower for insertion. It is built on first use. The parses without
// insertion keep running prog, so they neither grow those rules, lose the memoization of their
// members nor run the insertion form of the bytecode.
func (prog *Program) insertionProgram() (*Program, error) {
	prog.insOnce.Do(func() {
		src, err := prog.src.Insertion()
		if err != nil {
			prog.insErr = err
			return
		}
		prog.ins = New(src)
		prog.ins.insertion = true
	})
	return prog.ins, prog.insErr
}

// strictProgram returns the program that the strict passes of the parses with recovery enabled run
// (spec/runtime/parsing.md#strict-first-recovery): the grammar built with the rule flags of the strict pass
// (check.Model.StrictFlags), in which the skip of a recovery makes no left call, so that its leaders
// are those of the grammar with every #recover replaced by its expression. Its memoization is
// prog's: which rules are transient follows from the call sites of the grammar, skips included
// (check.RuleFact.Transient), so it memoizes every rule that prog memoizes, and a rule that only a
// skip calls a second time is still memoized in the strict pass. It is prog itself when those flags
// are prog's own. A program loaded from a compiled grammar has it from the strict part of its file
// (LoadProgram), or is its own when the file has none. It is built on first use.
func (prog *Program) strictProgram() (*Program, error) {
	prog.strictOnce.Do(func() {
		if prog.src == nil {
			prog.strict = prog
			return
		}
		src, err := prog.src.Strict()
		switch {
		case err != nil:
			prog.strictErr = err
		case src == prog.src:
			prog.strict = prog
		default:
			prog.strict = New(src)
		}
	})
	return prog.strict, prog.strictErr
}

// backend resolves backend b, choosing one based on the grammar when b is the default.
func (prog *Program) backend(b Backend) Backend {
	if b == Default {
		if prog.src == nil {
			return Bytecode
		}
		return Closure
	}
	return b
}

// optionsFamily is state.FamilyOf for a parse with the options o that does not read a Document (a Document's
// parses run the call-preserving family): such a parse sets NoPlain exactly when it is traced
// (state.Parser.SetTrace).
func optionsFamily(o ParseOptions) state.Family {
	if o.Traced() {
		return state.CallPreserving
	}
	return state.Inlined
}

// familyRules returns the rules that the closure backend runs in the family f, by ID (rule.id),
// building them on first use. The build of the Core IR polls the context of c, the parse's budget
// control (nil for none); if the context ends, familyRules returns its error and leaves the family
// unbuilt. The build that returns last among those that read the Core IR drops it (closureCore); a
// build that panicked, other than by a panic of the parse's context, counts as returned, since its
// family only reports an error after.
func (prog *Program) familyRules(f state.Family, c *state.BudgetControl) ([]*state.Rule, error) {
	fam := &prog.families[f]
	if !fam.built.Load() {
		if err := prog.buildFamilyRules(fam, f, c); err != nil {
			return nil, err
		}
	}
	return fam.rules, fam.err
}

// buildFamilyRules builds the family f into fam unless it is built (familyRules). It returns an
// error only for a build that the parse's context cancelled. The Core IR is built before fam.mu is
// taken (closureCore.module), since its build calls the parse's context; fam.mu is held only while
// the closures, which call no context method, are built.
func (prog *Program) buildFamilyRules(fam *closureFamily, f state.Family, c *state.BudgetControl) error {
	if prog.src == nil {
		fam.mu.Lock()
		defer fam.mu.Unlock()
		fam.err = errClosureNeedsSource
		fam.built.Store(true)
		return nil
	}
	var ctx context.Context
	if c != nil {
		ctx = c.Ctx
	}
	m, err := prog.coreModule(fam, f, ctx)
	if cancelled, ok := err.(state.BuildCancelled); ok {
		return cancelled.Err
	}
	fam.mu.Lock()
	defer fam.mu.Unlock()
	if fam.built.Load() {
		return nil
	}
	returned := false
	defer func() {
		if !returned {
			fam.err = fmt.Errorf("internal error: the closure family %d was not built", f)
			fam.built.Store(true)
			prog.core.done()
		}
	}()
	if err == nil {
		fam.rules, err = prog.src.Family(m, f)
	}
	returned = true
	fam.err = err
	fam.built.Store(true)
	prog.core.done()
	return nil
}

// coreModule returns the Core IR for the build of the family f (closureCore.module). A panic of the
// build that is not the parse context's (state.ContextPanic) is recorded on fam as an internal error,
// as a panic of the closures' build is, and re-raised.
func (prog *Program) coreModule(fam *closureFamily, f state.Family, ctx context.Context) (any, error) {
	defer func() {
		if x := recover(); x != nil {
			if _, ok := x.(state.ContextPanic); !ok {
				fam.mu.Lock()
				if !fam.built.Load() {
					fam.err = fmt.Errorf("internal error: the closure family %d was not built", f)
					fam.built.Store(true)
					prog.core.done()
				}
				fam.mu.Unlock()
			}
			panic(x)
		}
	}()
	return prog.core.module(ctx)
}

// closureRule returns the rule the closure backend runs for the rule name in the family f, or nil
// if there is none.
func (prog *Program) closureRule(name string, f state.Family, c *state.BudgetControl) (*state.Rule, error) {
	sr := prog.ByName[name]
	if sr == nil {
		return nil, nil
	}
	rules, err := prog.familyRules(f, c)
	if err != nil {
		return nil, err
	}
	return rules[sr.ID], nil
}

// rule returns the rule name for backend b; the closure backend returns it from the family f, which
// it builds on first use under the parse's budget control c (familyRules).
func (prog *Program) rule(b Backend, name string, f state.Family, c *state.BudgetControl) (*state.Rule, error) {
	if err := program.EntryError(name); err != nil {
		return nil, err
	}
	var r *state.Rule
	switch prog.backend(b) {
	case Bytecode, BytecodeIterative:
		v, err := prog.prepareVM(prog.backend(b), f)
		if err != nil {
			return nil, err
		}
		r = v.Rule(name)
	case Closure:
		if prog.src == nil {
			return nil, errClosureNeedsSource
		}
		var err error
		if r, err = prog.closureRule(name, f, c); err != nil {
			return nil, err
		}
	default:
		return nil, fmt.Errorf("unknown backend %d", b)
	}
	if r == nil {
		return nil, fmt.Errorf("rule %s is not defined", name)
	}
	return r, nil
}

// familyVM is the VM program of one VM and family, prepared on first use.
type familyVM struct {
	once sync.Once
	vm   *vm.Program
}

// vmIndex returns the index of the VM backend b (Bytecode or BytecodeIterative) in Program.vms.
func vmIndex(b Backend) int {
	if b == BytecodeIterative {
		return 1
	}
	return 0
}

// prepareVM returns the VM program of the VM backend b (Bytecode or BytecodeIterative) in the family
// f, preparing it on first use.
func (prog *Program) prepareVM(b Backend, f state.Family) (*vm.Program, error) {
	m, actionExprs, err := prog.moduleActions(f)
	if err != nil {
		return nil, err
	}
	v := &prog.vms[vmIndex(b)][f]
	v.once.Do(func() {
		if b == BytecodeIterative {
			v.vm = vm.NewIterative(m, actionExprs, f)
		} else {
			v.vm = vm.New(m, actionExprs, f)
		}
	})
	return v.vm, nil
}

// DamageVMLiterals prepares the VM programs of prog and makes every literal instruction of them name
// a literal past the string table, as a corrupted module that escaped the checks of a loaded file
// would, so that a VM parse faults when it runs one (vm.Program.DamageLiterals); restore undoes it.
// It is exported for the tests of the engine and of package document, which check how a fault of
// the VM is reported.
func (prog *Program) DamageVMLiterals() (restore func(), err error) {
	var undo []func()
	for _, b := range []Backend{Bytecode, BytecodeIterative} {
		for _, f := range []state.Family{state.Inlined, state.CallPreserving} {
			v, err := prog.prepareVM(b, f)
			if err != nil {
				return nil, err
			}
			undo = append(undo, v.DamageLiterals())
		}
	}
	return func() {
		for _, u := range undo {
			u()
		}
	}, nil
}

// vmFor returns the VM program of the VM backend b in the family f, which rule has prepared.
func (prog *Program) vmFor(b Backend, f state.Family) *vm.Program { return prog.vms[vmIndex(b)][f].vm }

// descs returns the expectation table of backend b in the family f (call it after rule has
// prepared it).
func (prog *Program) descs(b Backend, f state.Family) []string {
	if be := prog.backend(b); be == Bytecode || be == BytecodeIterative {
		return prog.vmFor(be, f).Descs()
	}
	return prog.DescTable
}

// recoverParse turns an aborted parse (fatal) into an error. Runtime faults in bytecode
// execution are reported as errors caused by an invalid module.
func recoverParse(x any, b Backend, err *error) {
	if x == nil {
		return
	}
	if f, ok := x.(state.Fatal); ok {
		*err = f.Err
		return
	}
	if tp, ok := x.(state.TracePanic); ok {
		panic(tp.Value) // a panic of the trace function, not of the parse
	}
	if cp, ok := x.(state.ContextPanic); ok {
		panic(cp.Value)
	}
	if re, ok := x.(runtime.Error); ok && (b == Bytecode || b == BytecodeIterative) {
		*err = fmt.Errorf("invalid bytecode: %v", re)
		return
	}
	panic(x)
}

// Run parses the whole input of p with the start rule start.
func (prog *Program) Run(p *state.Parser, b Backend, start string) (n *valueimpl.Node, err error) {
	p.Aborted = false
	r, err := prog.rule(b, start, state.FamilyOf(p), p.Control)
	if err != nil {
		return nil, err
	}
	p.Descs = prog.descs(b, state.FamilyOf(p))
	stride := prog.NSeen
	if be := prog.backend(b); be == Bytecode || be == BytecodeIterative {
		stride = prog.vmFor(be, state.FamilyOf(p)).NumSeen()
	}
	p.Memo.StartFirstCalls(stride, state.SparseMemo && stride > 64 && p.Loaded() > 1024)
	p.SeedVars()
	defer func() {
		if x := recover(); x != nil {
			p.Aborted = true
			n = nil
			if p.ReaderCall {
				// A panic of the caller's reader is not a fault of the parse.
				if tp, ok := x.(state.TracePanic); ok {
					panic(tp.Value)
				}
				panic(x)
			}
			recoverParse(x, prog.backend(b), &err)
		}
	}()
	p.BeginCommits()
	p.Top = r
	v, ok := p.CallTop(r)
	if ok && p.AtEOF() {
		if len(p.Recovered) > 0 {
			return v, value.SyntaxErrors(p.RecoveredErrors())
		}
		return v, nil
	}
	if ok {
		p.Expect(p.Pos, program.IDEndInput)
	}
	return nil, p.SyntaxError()
}

// Rules returns the names of the rules that can be entry points, in declaration order. A hidden
// rule is not one.
func (prog *Program) Rules() []string {
	if prog.src == nil {
		m := prog.Module()
		var names []string
		seen := map[string]bool{}
		for _, r := range m.Rules {
			if name := m.Strings[r.Name]; !seen[name] && !program.HiddenRule(name) { // value-free twins follow the original rules
				seen[name] = true
				names = append(names, name)
			}
		}
		return names
	}
	names := make([]string, 0, len(prog.RuleList))
	for _, r := range prog.RuleList {
		if !program.HiddenRule(r.Name) {
			names = append(names, r.Name)
		}
	}
	return names
}

// ParseStream parses with the rule start while reading from r.
// Each element of the #stream repetition at the top level of start's body is passed to emit as
// soon as it matches. Passed elements are not retained and the input before them is discarded,
// so the whole input never has to be held in memory.
// If emit returns an error, the parse is aborted and that error is returned.
func (prog *Program) ParseStream(start string, r io.Reader, emit func(value.Node) error) error {
	return prog.ParseStreamWith(start, r, emit, ParseOptions{})
}

// ParseStreamWith parses a stream with options such as the position unit.
func (prog *Program) ParseStreamWith(start string, r io.Reader, emit func(value.Node) error, o ParseOptions) (err error) {
	reportCompute(o, nil)
	// Admission invokes caller-owned Context methods before execution recovery.
	// Preserve their panic values rather than classifying them as VM faults.
	defer func() {
		if x := recover(); x != nil {
			if f, ok := x.(state.Fatal); ok {
				err = f.Err
			} else if cp, ok := x.(state.ContextPanic); ok {
				panic(cp.Value)
			} else {
				panic(x)
			}
		}
	}()
	if err := state.ValidateStreamDiagnostics(o, true); err != nil {
		return err
	}
	if o.Recognize {
		return fmt.Errorf("recognition is not supported for stream parsing")
	}
	start = prog.ResolveStart(start) // an empty name selects the default start rule
	if err := prog.checkMode(o, false); err != nil {
		return err
	}
	if err := prog.admitPasses(start, o); err != nil {
		return err
	}
	// With recovery enabled the stream runs its strict pass first, which keeps the checkpoint of
	// each commit point, and on a syntax failure the recovery pass, which resumes at the last one
	// (spec/runtime/streaming.md#recovery-in-a-stream).
	ps := prog.planPasses(start, o)
	active, rule, control, err := prog.admitFirst(start, o, ps, optionsFamily(o), true, chunkSource())
	if err != nil {
		return err
	}
	defer reportCompute(o, control)
	control.Check()
	p := state.NewControlledStreamParser(&active.sharedProgram, r, o.Unit, control)
	p.Input.MaxInput = int(state.ResolveInput(o.Limits.Input))
	// p is the parser of the pass that runs, which the recovery below reads, and strictErr the
	// error of the strict pass once the recovery pass runs.
	var strictErr *value.SyntaxError
	defer func() { p.ReleaseTraceReferences() }() // after error recovery, including rethrown panics
	defer func() {
		x := recover()
		if x != nil && (p.ReaderCall || p.EmitCall) {
			// A caller panic is not a VM fault. Trace callbacks may have
			// already attributed a nested reader panic; unwrap it as usual.
			if tp, ok := x.(state.TracePanic); ok {
				panic(tp.Value)
			}
			panic(x)
		}
		recoverParse(x, active.backend(o.Backend), &err)
		if _, stop := x.(state.Fatal); stop && strictErr != nil {
			// A stop aborts the recovery pass: the missing-token limit leaves the strict pass's
			// error, and any other stop is the parse's (passes.outcome).
			p.Aborted = true
			err, _ = ps.outcome(p, strictErr, err)
		}
	}()
	ps.keepCheckpoints(p)
	err = active.runStreamPass(p, o, rule, emit, control, ps.first())
	if f := o.Tune.PassEnd; f != nil {
		f(p, err)
	}
	strictErr, err = ps.fallsBack(p, err)
	if strictErr == nil {
		return err
	}
	strict := active
	recovery, err := prog.recoveryProgram(start, o, optionsFamily(o), control)
	if err != nil {
		return err
	}
	active = recovery // which the recovery above reads: never nil
	reads, err := active.strictReads(strict, o.Backend, optionsFamily(o), control, state.StrictUsesOf(p.Tuning().ShareMut))
	if err != nil {
		return err
	}
	if ps.mut == state.PassStreamFreshMemo {
		reads = nil
	}
	// The recovery pass reads the entries of the adoptable rules that the strict pass stored at or
	// after the commit point (state.Parser.MemoLookup); it stores its own results in a memo of its own.
	q, err := ps.recoveryParser(p, active, o.Backend, optionsFamily(o), strictErr, control, reads, nil, true)
	if err != nil {
		return err
	}
	p.ReleaseTraceReferences()
	p = q
	if rule, err = active.rule(o.Backend, start, optionsFamily(o), control); err != nil {
		return err
	}
	if ck := p.StreamResume(); ck != nil {
		// The input before the commit point is gone, and so are the memo entries there.
		p.Memo.Base = ck.Pos()
	}
	if ps.mut != state.PassRecoveryNoStrictDiagnostic {
		// The strict pass's error is the first diagnostic of the stream, delivered with the first
		// element of the recovery pass, or at its end when it delivers none.
		p.SeedRecovered(strictErr)
	}
	err = active.runStreamPass(p, o, rule, emit, control, recoveryPass)
	if f := o.Tune.PassEnd; f != nil {
		f(p, err)
	}
	if _, failed := err.(*value.SyntaxError); failed || p.DiagnosticTail.Limit == 0 {
		// A diagnostic tail already holds the strict pass's error, which the stream delivered to it
		// first, so the outcome leads only the errors of a stream without one.
		err, _ = ps.outcome(p, strictErr, err)
	}
	return err
}

// runStreamPass runs one pass of the stream parse with the options o on p, whose input is set, from
// the start rule rule, delivering the elements to emit: the pass run, which inserts nothing when it
// is strict, and otherwise inserts under the whole missing-token limit when the program of active
// inserts. A recovery pass resumes from the checkpoint that the strict pass kept, if any
// (passes.resumeAt).
func (active *Program) runStreamPass(p *state.Parser, o ParseOptions, rule *state.Rule, emit func(value.Node) error, control *state.BudgetControl, run passRun) error {
	p.SetTuning(o.Tune)
	run.set(p)
	if !run.strict && o.MissingTokens > 0 && active.HasMissing {
		// One limit for the whole stream, whose attempts its commits keep counted. A commit drops
		// the insertions before it (state.Parser.CommitMissing), which no backtracking reaches, so
		// the stream inserts what the batch parse does.
		p.StartMissing(o.MissingTokens)
	}
	control.AttachMemory(p)
	defer p.ReportPeaks()
	control.Check()
	p.MaxDepth, _ = state.DepthLimit(o, o.Backend) // admitParse rejected an invalid limit
	p.Expectations = o.Expectations
	if emit != nil {
		p.Emit = func(n *valueimpl.Node) error { return emit(value.NodeOf(n)) }
	}
	p.StreamID = rule.ID
	p.Diagnostic = o.DiagnosticCallback
	p.DiagnosticTail.Limit = o.DiagnosticLimit
	if (p.Diagnostic != nil || o.DiagnosticLimit > 0) && p.Emit == nil {
		// A diagnostic-only stream still needs element commit boundaries.
		p.Emit = func(*valueimpl.Node) error { return nil }
	}
	if p.Missing != nil && o.Tune.MissingMut == state.MissingLimitPerElement {
		emit := p.Emit
		p.Emit = func(n *valueimpl.Node) error {
			p.Missing.Attempts = 0
			return emit(n)
		}
	}
	if state.StreamPrefixIsolation && p.Emit == nil {
		p.NodeChunks = 0 // No callback: collect the ordinary repetition instead.
	}
	p.Descs = active.descs(o.Backend, optionsFamily(o))
	if o.Traced() {
		p.SetTrace(o.Trace, o.Profiles)
		p.SelectTrace(o.TraceSelection)
		defer p.CloseTrace()
	}
	control.Check()
	p.SeedVars()
	_, ok := p.CallTop(rule)
	if ok && p.AtEOF() {
		control.Check()
		if p.Diagnostic != nil || p.DiagnosticTail.Limit > 0 {
			if err := p.ReportRecovered(); err != nil {
				// The callback's error ends the parse as it is, also when it is a syntax error, which
				// a pass that returned it would seem to fail with.
				panic(state.Fatal{Err: err})
			}
		}
		if p.DiagnosticTail.Limit > 0 {
			return p.DiagnosticTail.Result(p)
		}
		if len(p.Recovered) > 0 {
			return value.SyntaxErrors(p.RecoveredErrors())
		}
		return nil
	}
	if ok {
		p.Expect(p.Pos, program.IDEndInput)
	}
	err := p.SyntaxError()
	control.Check()
	return err
}

// admitMissing rejects a negative missing-token limit.
func admitMissing(o ParseOptions) error {
	if o.MissingTokens < 0 {
		return fmt.Errorf("missing token limit must be nonnegative")
	}
	return nil
}

// reportCompute stores in the report of o, if it has one, the compute units that c has spent: zero
// for a nil control, which a parse that is rejected before it starts has.
func reportCompute(o ParseOptions, c *state.BudgetControl) {
	if o.ComputeReport == nil {
		return
	}
	if c == nil {
		*o.ComputeReport = 0
		return
	}
	*o.ComputeReport = c.Used - c.Doc // what an explicit Compute limit counts: the units of both passes
}

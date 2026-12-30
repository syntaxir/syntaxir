package libgo

import (
	"fmt"
	"unsafe"

	sxirvalue "syntaxir.dev/sxir/pkg/runtime/value"
)

// The typed Document runtime, appended to generated parsers made with both sxir gen -types and
// -document: Document.ParseValue parses directly into typed values, which a typed Document keeps
// privately (typedDocumentState) and publishes as read-only values that later results may share.
// The generated CloneValue copies a published value.

// TypedDocumentCloneBase is the state of a CloneValue copy of a published typed Document value. The
// generated typedDocumentClone embeds it and adds the copies of the grammar's types.
//
// TypedDocumentCloneBase is for generated parsers; not a stable API.
type TypedDocumentCloneBase struct {
	Control *BudgetControl
	Values  map[any]any
	Slices  map[DocumentSliceKey]any
	Tasks   []TypedDocumentCloneTask
}

// TypedDocumentCloneTask is a value whose copy (target) has yet to be filled from source.
//
// TypedDocumentCloneTask is for generated parsers; not a stable API.
type TypedDocumentCloneTask struct{ Source, Target any }

func (c *TypedDocumentCloneBase) Begin(control *BudgetControl) { c.Control = control }

func (c *TypedDocumentCloneBase) Remember(from, to any) {
	if c.Values == nil {
		c.Values = make(map[any]any)
	}
	c.Values[from] = to
}

// TableBytes returns the bytes of the tables of the copied values and slices: their keys and values.
func (c *TypedDocumentCloneBase) TableBytes() uint64 {
	return uint64(len(c.Values))*2*anyBytes + uint64(len(c.Slices))*(uint64(unsafe.Sizeof(DocumentSliceKey{}))+anyBytes)
}

func (c *TypedDocumentCloneBase) ReleaseBase() {
	c.Control, c.Values, c.Slices, c.Tasks = nil, nil, nil, nil
}

// TypedDocumentParse parses the Document d with the typed rule root and returns the value that publish
// makes of the parse result. The values of a typed Document parse are write-once: they are published
// as they are, and later parses reuse them, so publish must not write to them; a reused value that
// edits moved is copied (TMove), with mover copying the struct values. a is the generated code's
// allocation chunks.
//
// With recovery enabled the parse runs its passes as a Node parse does (DocumentParseConverted), on
// the typed memos: the strict pass on the strict one, and after its syntax failure the recovery pass on
// the recovery one, which reads the strict one for the pass-independent rules (strictLookup). The
// values of the strict pass stay in its memo, which later parses reuse.
//
// TypedDocumentParse is for generated parsers; not a stable API.
func TypedDocumentParse[T any](d *Document, root *TRule, o parseOptions, a typedDocumentStorage, mover TMover, publish func(any) T) (res T, err error) {
	defer recoverParse(&res, &err)
	st := d.State
	if o.unit != st.unit {
		return res, fmt.Errorf("document parse cannot change unit")
	}
	if o.expectations != st.expectations {
		return res, fmt.Errorf("document parse cannot change expectations")
	}
	o = prepareUnits(o, uint64(st.units()))
	st.releaseOverLimit(o)
	st.armRelease(o)
	// Admission leaves reusable state untouched. Once execution can begin,
	// discard private memo values on interruption or caller-context panic.
	completed := false
	defer func() {
		if !completed {
			st.dropTypedMemo()
		}
	}()
	if mover != nil {
		// The copies of the moves of the parse are its own (TMove).
		defer mover.TMoveForget()
	}
	// Do not recycle the parsers: memo values and expectations may refer into their arenas.
	a.SetBudgetControl(o.control.memoryControl())
	defer a.SetBudgetControl(nil)
	st.passStats = [2]documentStats{}
	first := st.firstPass()
	p, v, parseErr := st.runTypedPass(root, o, a, mover, first, nil, nil, checkpoints{}, TMove{})
	if strictErr := st.fallsBack(first, p.Parser, parseErr); strictErr != nil && !p.stopped {
		// The strict pass failed with a syntax error: the recovery pass runs on the recovery memo,
		// and the values of the strict pass stay in the strict memo.
		units := p.endPassUnits()
		p.releaseObservation()
		o.control.endStrictPass(p.Parser)
		resume := p.takeCheckpoints()
		o.control.releasePass()
		p, v, parseErr = st.runTypedPass(root, o, a, mover, passRecovery, strictErr, units, resume, p.move)
		if !p.stopped {
			var keep bool
			if parseErr, keep = passOutcome(strictErr, parseErr); !keep {
				v = nil
			}
		}
	}
	defer p.releaseObservation()
	// Context implementations may return any public error type. A fatal stop (a limit, the context
	// or the memory count) must not be mistaken for a completed syntax failure.
	if p.stopped || o.control != nil && o.control.interrupted {
		return res, parseErr
	}
	if parseErr != nil {
		switch parseErr.(type) {
		case *sxirvalue.SyntaxError, sxirvalue.SyntaxErrors:
		default:
			return res, parseErr
		}
	}
	// The conversion that publish makes observes the context of the parse too (conversionControl).
	c, done := conversionControl(o.unitsCtx, o.control)
	defer done()
	a.SetBudgetControl(c)
	c.Check()
	if v != nil {
		res = publish(v)
	}
	err = typedDocumentError(parseErr)
	completed = true
	return res, err
}

// startOwnValues is Parser.startOwnValues for the values of the typed library and for the memo entries,
// which hold them and stay in the memo of the Document. The capture frames stay in chunks: no value and
// no entry refers to one.
func (p *TParser) startOwnValues() {
	p.Parser.startOwnValues()
	p.nodes.own, p.vals.own, p.fields.own = true, true, true
	p.matches.own, p.matchesV.own = true, true
	p.memoSlab.own, p.memoSides.own = true, true
}

// runTypedPass runs the pass of the kind k of a typed parse of the Document with the options o, as
// runNodePass does for a Node parse, and returns its parser, its value and its error. The recovery
// pass follows a strict pass that failed with strictErr and whose counter ended as prev, and
// resumes from the checkpoint that resume holds, if any (takeCheckpoints); when the
// missing-token limit stops it, it drops the recovery memo alone. moves holds the copies of moved
// values that the strict pass made, which the recovery pass goes on with, as mover does with those of
// the struct values: the passes of a parse copy each value once. A pass that completes keeps its memo
// and runs for the next parse.
func (d *documentState) runTypedPass(root *TRule, o parseOptions, a typedDocumentStorage, mover TMover, k passKind, strictErr *sxirvalue.SyntaxError, prev *passUnits, resume checkpoints, moves TMove) (*TParser, any, error) {
	memo, pass := &d.typedMemo, 0
	if k == passRecovery {
		memo, pass = &d.recovery.typedMemo, 1
	}
	cache, ok := (*memo).(*typedDocumentState)
	if !ok {
		cache = &typedDocumentState{}
		*memo = cache
	}
	p := &TParser{Parser: &Parser{Document: d}, TypedDocument: cache, memoSlots: cache.slots, memoGap: cache.memoGap, move: moves, mover: mover}
	if k == passRecovery {
		p.strictTyped, _ = d.typedMemo.(*typedDocumentState)
		p.StrictError = strictErr
		p.ckpt = resume
	}
	p.keepCheckpoints(root.forPass(o, k), k == passStrict && d.recovers)
	// The runs of the last parse: the records of the same text, which this parse takes over, or those
	// of the text before the edits since, which it may resume once (Document.Parse).
	p.edits, p.gen = d.edits, uint32(len(d.edits))
	p.truns, p.tlastRuns = cache.runs, cache.runs
	if p.truns != nil && cache.runGen == p.gen {
		p.tlastRuns = nil
	} else {
		p.truns = map[runKey]*trunRecord{}
	}
	if k != passRecovery {
		d.reach = d.assignments
	}
	p.reach = d.reach
	if len(cache.slots) != 0 || len(cache.runs) != 0 {
		// The memo and the runs of the pass hold results of earlier parses (runNodePass).
		p.startOwnValues()
		a.OwnValues()
	}
	p.setControl(o.control)
	if o.control != nil && o.control.limits.Memory != 0 {
		o.control.attachTypedMemory(p, a)
		// The parse reads none of what the Document retains as it counts: the Node memo tables are not
		// its own, and the typed memos are counted by their estimate.
		o.control.retained = d.retainedBytes()
	}
	d.stats = documentStats{}
	p.Observation = newObservation(&o.observe, p.Parser, &d.stats.Resumed)
	v, err := p.runSource(root, "", nil, o, a, k, prev) // the input is the Document's text (useDocumentInput)
	d.passStats[pass] = d.stats
	if p.stopped {
		if _, limit := err.(*missingLimitStop); limit && k == passRecovery {
			// The missing-token limit ends the recovery pass without ending the parse, which returns
			// the strict pass's error (passOutcome): the strict pass completed, and only the recovery
			// memo goes.
			d.recovery.typedMemo = nil
			p.stopped = false
			return p, nil, strictErr
		}
		return p, v, err
	}
	if o.control != nil && o.control.interrupted {
		return p, v, err
	}
	cache.slots, cache.memoGap = p.memoSlots, p.memoGap
	cache.runs, cache.runGen = p.truns, p.gen
	return p, v, err
}

// typedDocumentError copies the diagnostics of err. Diagnostics are private memo data
// too; publishing their original pointers or Expected/Messages slices would let caller mutation
// alter a later parse.
func typedDocumentError(err error) error {
	clone := func(e *sxirvalue.SyntaxError) *sxirvalue.SyntaxError {
		if e == nil {
			return nil
		}
		out := new(sxirvalue.SyntaxError)
		*out = *e
		if e.Expected != nil {
			out.Expected = make([]string, len(e.Expected))
			for i, s := range e.Expected {
				out.Expected[i] = s
			}
		}
		if e.Messages != nil {
			out.Messages = make([]string, len(e.Messages))
			for i, s := range e.Messages {
				out.Messages[i] = s
			}
		}
		return out
	}
	switch e := err.(type) {
	case *sxirvalue.SyntaxError:
		return clone(e)
	case sxirvalue.SyntaxErrors:
		out := make(sxirvalue.SyntaxErrors, len(e))
		for i, item := range e {
			out[i] = clone(item)
		}
		return out
	}
	return err
}

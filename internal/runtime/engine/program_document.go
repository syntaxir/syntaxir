package engine

import (
	"fmt"

	"syntaxir.dev/sxir/internal/runtime/document"
	"syntaxir.dev/sxir/internal/runtime/state"
	"syntaxir.dev/sxir/pkg/runtime/value"
)

// NewDocument creates a Document that parses text with the rule start. Positions are in code
// points.
func (prog *Program) NewDocument(start, text string) (*document.Document, error) {
	return prog.NewDocumentWith(start, text, ParseOptions{})
}

// NewDocumentWith creates a Document with options such as the position unit. Positions passed
// to Edit use the same unit.
func (prog *Program) NewDocumentWith(start, text string, o ParseOptions) (d *document.Document, err error) {
	if err := state.ValidateStreamDiagnostics(o, false); err != nil {
		return nil, err
	}
	defer func() {
		if x := recover(); x != nil {
			if f, ok := x.(state.Fatal); ok {
				d, err = nil, f.Err
			} else if cp, ok := x.(state.ContextPanic); ok {
				panic(cp.Value)
			} else {
				panic(x)
			}
		}
	}()
	if o.Recognize {
		return nil, fmt.Errorf("recognition is not supported for documents")
	}
	start = prog.ResolveStart(start) // an empty name selects the default start rule
	if err := prog.checkMode(o, true); err != nil {
		return nil, err
	}
	// The passes are fixed at construction, as the options are. With recovery enabled
	// (state.RecoveryEnabled), active is the strict program, which every strict pass runs, and the
	// recovery pass runs the program with insertion under a missing-token limit, or prog otherwise
	// (spec/runtime/documents.md#recovery). Without recovery (NoRecovery), active is the strict
	// program without insertion, whatever the limit, and a Document without recovery enabled runs
	// prog, or its insertion program under a missing-token limit.
	if err := prog.admitPasses(start, o); err != nil {
		return nil, err
	}
	ps := prog.planPasses(start, o)
	if !ps.recovers {
		ps = strictOnly(o)
	}
	active, _, c, err := prog.admitFirst(start, o, ps, state.CallPreserving, false, textSource(text))
	if err != nil {
		return nil, err
	}
	var rec *document.Recovery
	if ps.recovers {
		base, err := prog.recoveryBase(o)
		if err != nil {
			return nil, err
		}
		// A recovery pass prepares its program under the control of its parse (PrepareRun).
		rec = &document.Recovery{Runner: base, Outcome: func(mut int, p *state.Parser, strictErr *value.SyntaxError, err error) (error, bool) {
			return passes{strict: true, recovers: true, mut: mut}.outcome(p, strictErr, err)
		}}
	}
	c.Check()
	in := state.NewControlledDocumentInput(text, o.Unit, c)
	c.Check()
	in.Control = nil // construction counters never become parse defaults
	return document.New(active, rec, start, prog.backend(o.Backend), o, in), nil
}

// LinkStrict sets the StrictID of the rules that a recovery pass of prog runs on backend b to the IDs
// of the rules of strict, the program of the strict pass before it (linkStrict), under the budget
// control c.
func (prog *Program) LinkStrict(strict document.Runner, b Backend, c *state.BudgetControl) error {
	sp, ok := strict.(*Program)
	if !ok {
		return fmt.Errorf("strict pass of a foreign runner %T", strict)
	}
	return prog.linkStrict(sp, b, state.CallPreserving, c)
}

// NewChangeDocumentWith creates a Document with NewDocumentWith and enables its
// change notifications with EnableChanges(queueLimit).
func (p *Program) NewChangeDocumentWith(start, text string, o ParseOptions, queueLimit int) (*ChangeDocument, error) {
	d, err := p.NewDocumentWith(start, text, o)
	if err != nil {
		return nil, err
	}
	if err := d.EnableChanges(queueLimit); err != nil {
		return nil, err
	}
	return &ChangeDocument{Document: d}, nil
}

// SelectBackend returns the backend that a request for b runs on.
func (prog *Program) SelectBackend(b Backend) Backend { return prog.backend(b) }

// Shared returns the program part that a parser for prog reads.
func (prog *Program) Shared() *state.SharedProgram { return &prog.sharedProgram }

// PrepareRun returns the program that parses a Document on backend b under the budget control c.
func (prog *Program) PrepareRun(b Backend, c *state.BudgetControl) (document.Runner, error) {
	active, err := prog.prepareControlledProgram(b, c)
	if err != nil {
		return nil, err
	}
	if active.backend(b) == Closure && active.src != nil {
		// A Document parse runs the call-preserving family (its parser sets NoPlain): build it
		// here, after the check that ends prepareControlledProgram and before one more, rather than
		// inside the parse.
		if _, err := active.familyRules(state.CallPreserving, c); err != nil {
			return nil, err
		}
		c.Check()
	}
	return active, nil
}

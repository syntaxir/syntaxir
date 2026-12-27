package engine

import (
	"fmt"

	"syntaxir.dev/sxir/internal/runtime/document"
	"syntaxir.dev/sxir/internal/runtime/state"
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
	// With a missing-token limit, active is the insertion program, which every parse of the
	// Document runs: the limit is fixed at construction. Without recovery (NoRecovery, fixed at
	// construction too), it is the strict program without insertion, whatever the limit.
	if err := prog.admitPasses(start, o); err != nil {
		return nil, err
	}
	active, _, c, err := prog.admitFirst(start, o, strictOnly(o), state.CallPreserving, false, textSource(text))
	if err != nil {
		return nil, err
	}
	c.Check()
	in := state.NewControlledDocumentInput(text, o.Unit, c)
	c.Check()
	in.Control = nil // construction counters never become parse defaults
	return document.New(active, start, prog.backend(o.Backend), o, in), nil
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

package state

import (
	"syntaxir.dev/sxir/internal/runtime/limits"
	"syntaxir.dev/sxir/pkg/runtime/value"
)

// The engine's implementations of the operations of the stream compositions printed in
// stream_exec.go.

// streamReport delivers the recovered errors committed since the last report (stream.report); an
// error of the diagnostic callback ends the parse with it, before the element is delivered.
func (p *Parser) streamReport() {
	if err := p.ReportRecovered(); err != nil {
		panic(Fatal{Err: err})
	}
}

// streamRelease releases what the committed elements held (stream.release): the trail, the capture
// frames that only finished calls referred to, and the chunks that would chain the delivered
// elements to the parser.
func (p *Parser) streamRelease() {
	p.Trail = cutStack(&p.peaks.trail, p.Trail, 0)
	if StreamFrameScratch {
		// Only the frames taken before the repetition began are live at an element boundary.
		p.RewindFrames(p.streamFrames)
	}
	p.splitChunks()
}

// streamDropRecords discards what the parse keeps before pos besides the memo (stream.dropRecords).
// Completed calls may have shortened the trail and the stack of the backend before the commit, so
// their inactive capacity is cleared here, once a window has passed: a large element's references
// do not survive indefinitely in a small stream.
func (p *Parser) streamDropRecords(pos int) {
	if StreamUndoCleanup {
		clear(p.Trail[:cap(p.Trail)])
	}
	if StreamStackCleanup && p.Backend != nil {
		p.Backend.ClearInactive()
	}
	p.PruneSkipRecords(pos)
	if p.Tr != nil {
		p.Tr.discard(pos)
	}
}

// streamSettleErrors forgets the recovered errors before the boundary (stream.settleErrors). The
// element boundary is irreversible, and its recovered errors have already been delivered and
// collected. Without tracing, callbacks own defensive copies and memo entries own separate slices,
// so a small cleared backing array can serve the next element. A trace callback may retain
// Recovered(), and large scratch is released. The active start-rule call saved an empty recovery
// prefix; speculative element marks are no longer active after emission.
func (p *Parser) streamSettleErrors() {
	if p.Tr == nil && cap(p.Recovered) <= streamRecoveryScratchMax {
		clear(p.Recovered[:cap(p.Recovered)])
		p.Recovered = cutStack(&p.peaks.recovered, p.Recovered, 0)
	} else {
		notePeak(&p.peaks.recovered, p.Recovered)
		p.Recovered = nil
	}
	p.diagnosed, p.diagnosedSkip, p.diagnosedList = 0, 0, nil
	if p.strictSkipped {
		// The recovered error that the parse leaves out as equal to the strict pass's error is among
		// the forgotten ones: the lists of the later errors leave out none (dropStrict).
		p.StrictError = nil
	}
	if BudgetControlsEnabled && p.Control != nil {
		// With a diagnostic limit, the tail counts the errors it keeps, and only memo entries
		// may still hold the originals, until the next prune recounts them (recountMemoHeld);
		// without one, Recovered keeps the errors and errs keeps counting them.
		p.Control.memoHeld = limits.SaturatingAdd(p.Control.memoHeld, p.Control.errs)
		p.Control.errs = 0
	}
}

// ReportRecovered runs only at an irreversible stream boundary. Earlier
// recoveries in a speculative branch may have been removed by backtracking.
// The first report of the recovery pass of a stream delivers the strict pass's error first
// (SeedRecovered).
func (p *Parser) ReportRecovered() error {
	if p.Diagnostic == nil && p.DiagnosticTail.Limit == 0 {
		return nil
	}
	if e := p.seed; e != nil {
		p.seed = nil
		if err := p.callDiagnostic(e); err != nil {
			return err
		}
		if p.DiagnosticTail.Limit > 0 {
			p.DiagnosticTail.AddStrict(e)
		}
		if BudgetControlsEnabled {
			p.Control.Check()
		}
	}
	return p.deliverRecovered()
}

// reportError delivers the recovered error original to the diagnostic callback, as a copy that
// the callback owns, and to the diagnostic tail (deliverRecovered).
func (p *Parser) reportError(original *value.SyntaxError) error {
	if err := p.callDiagnostic(original); err != nil {
		return err
	}
	if p.DiagnosticTail.Limit > 0 {
		p.DiagnosticTail.Add(original)
	}
	if BudgetControlsEnabled {
		p.Control.Check()
	}
	return nil
}

// callDiagnostic delivers original to the diagnostic callback, if there is one, as a copy that the
// callback owns.
func (p *Parser) callDiagnostic(original *value.SyntaxError) error {
	if BudgetControlsEnabled {
		p.Control.Check()
	}
	if p.Diagnostic != nil {
		e := *original
		e.Expected = append([]string(nil), e.Expected...)
		e.Messages = append([]string(nil), e.Messages...)
		p.EmitCall = true
		err := p.Diagnostic(&e)
		p.EmitCall = false
		if err != nil {
			return err
		}
	}
	return nil
}

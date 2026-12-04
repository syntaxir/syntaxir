package libgo

import "syntaxir.dev/sxir/pkg/runtime/value/impl"

// The repetition runs of a typed Document parse, which resumes them as a Node parse does
// (document_runs.go): the printed compositions of the runs decide which recorded elements a
// repetition reuses, so that a typed Document reuses the elements that the engine reuses. The values
// of the elements are values of the typed library, which move by copy (TMove).

// ResumeOn reports whether a repetition resumes its run (flow.resumeOn): in a typed Document parse,
// outside a lookahead.
//
// ResumeOn is for generated parsers; not a stable API.
func (p *TParser) ResumeOn() bool { return p.truns != nil && p.Silent == 0 }

// ResumeStart starts the run of the repetition site at the position (flow.resumeStart), as
// Parser.ResumeStart does.
//
// ResumeStart is for generated parsers; not a stable API.
func (p *TParser) ResumeStart(site, min, max int, shiftable bool) *TRunState {
	var r *TRunState
	if n := len(p.tfreeRuns); n > 0 {
		r = p.tfreeRuns[n-1]
		p.tfreeRuns = p.tfreeRuns[:n-1]
	} else {
		r = new(TRunState)
	}
	p.runStart(r, site, min, max, shiftable)
	return r
}

// ResumeFinish records the run r of a repetition that matched (flow.resumeFinish), and keeps r for the
// next run that starts.
//
// ResumeFinish is for generated parsers; not a stable API.
func (p *TParser) ResumeFinish(r *TRunState) {
	p.runFinish(r)
	clear(r.mid)
	clear(r.post)
	clear(r.moved)
	r.win, r.sumN, r.old = nil, 0, valueimpl.Parts[runElemOf[any], ExpID]{}
	p.tfreeRuns = append(p.tfreeRuns, r)
}

// runInit is run.init.
func (p *TParser) runInit(r *TRunState, site, min, max int, shiftable bool) {
	runInitOf(p.Parser, r, site, min, max, shiftable)
}

// runTakeHere is run.takeHere.
func (p *TParser) runTakeHere(r *TRunState) bool { return takeHere(p.truns, r) }

// runTakeLast is run.takeLast.
func (p *TParser) runTakeLast(r *TRunState, at, gen int) bool {
	return takeLast(p.tlastRuns, r, at, gen)
}

// runTakeSpan is run.takeSpan: it moves the old elements old[i:i+n] of r by shift, their values by
// copy (TMove).
func (p *TParser) runTakeSpan(r *TRunState, i, n, shift, _ int) {
	p.replayPolls(n)
	takeSpanOf(r, i, n, shift, func(v any) (any, bool) { return p.tmove(v, shift), true })
}

// runAdd is run.add.
func (p *TParser) runAdd(r *TRunState, after bool, start, end, from, examined, far int, exp []ExpID, v any) {
	r.add(after, start, end, from, examined, far, exp, v)
}

// runClean is run.clean.
func (p *TParser) runClean(r *TRunState) bool { return runCleanOf(p.Parser, r) }

// runRecord is run.record.
func (p *TParser) runRecord(r *TRunState) { p.truns[r.key] = recordOf(r, p.gen) }

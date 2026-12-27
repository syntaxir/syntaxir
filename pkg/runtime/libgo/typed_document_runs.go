package libgo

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
func (p *TParser) ResumeStart(site, min, max int, shiftable, seeded bool) *TRunState {
	var r *TRunState
	if n := len(p.tfreeRuns); n > 0 {
		r = p.tfreeRuns[n-1]
		p.tfreeRuns = p.tfreeRuns[:n-1]
	} else {
		r = new(TRunState)
	}
	p.runStart(r, site, min, max, shiftable, seeded)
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
	r.old = nil
	p.tfreeRuns = append(p.tfreeRuns, r)
}

// runInit is run.init.
func (p *TParser) runInit(r *TRunState, site, min, max int, shiftable, seeded bool) {
	runInitOf(p.Parser, r, site, min, max, shiftable, seeded)
}

// runTakeHere is run.takeHere.
func (p *TParser) runTakeHere(r *TRunState) bool { return takeHere(p.truns, r) }

// runTakeLast is run.takeLast.
func (p *TParser) runTakeLast(r *TRunState, at, gen int) bool {
	return takeLast(p.tlastRuns, r, at, gen)
}

// runTake is run.take: it moves the old element i of r by shift offsets, its value by copy (TMove)
// by valueShift positions.
func (p *TParser) runTake(r *TRunState, i, shift, valueShift, _ int) any {
	el := &r.old[i]
	if valueShift != 0 {
		el.v = p.tmove(el.v, valueShift)
	}
	if shift != 0 {
		el.shift(shift)
	}
	return el.v
}

// runAdd is run.add.
func (p *TParser) runAdd(r *TRunState, after bool, start, end, from, examined, far int, exp []ExpID, v any) {
	r.add(p.Parser, after, start, end, from, examined, far, exp, v)
}

// runClean is run.clean.
func (p *TParser) runClean(r *TRunState) bool { return runCleanOf(p.Parser, r) }

// runReadSeed is run.readSeed.
func (p *TParser) runReadSeed(r *TRunState) bool { return runReadSeedOf(p.Parser, r) }

// runRecord is run.record.
func (p *TParser) runRecord(r *TRunState) { recordRun(p.Parser, p.truns, r) }

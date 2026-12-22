package libgo

// The recount of the memory that the holders of a memo keep, which the engine and the generated
// parsers share (core.go): each parser provides its memo (eachMemoHolder), its diagnostic limit
// (diagnosticLimited) with the errors of its tail (tailErrors), the errors of its insertions of
// missing tokens (eachMissingError) and its memory limit (BudgetControl.memoryLimit).

// recountMemoHeld replaces memoryCounts.memoHeld, at a memo prune, with the bytes that the
// holders that remain reach: the keys of the memo entries and the insertions of the seeds they hold,
// and the lists of recovered errors of the entries, the skip records and the record, with, under a
// diagnostic limit, the errors themselves, which Recovered counts through errs otherwise. Under a
// diagnostic limit the errors that the tail keeps (tailErrors) and those of the insertions of the
// missing-token mode (eachMissingError) are reached too, and the recount takes over the errors built
// since the errors were last settled (memoryCounts.errs): every error that remains is counted here
// once, and the others are returned. Each shared key and list counts once. It runs only for a finite memory limit and only if something was
// charged, so it costs the unlimited path nothing. It is not a charged step: its units would depend
// on the representation of the lists, and the compute total is the same with or without a memory
// limit. The sets it builds are working space that the check does not count.
func (p *Parser) recountMemoHeld() {
	if !p.countsMemory() || p.Control.memoryLimit() == 0 || p.Control.memoHeld == 0 {
		return
	}
	r := errReach{withErrors: p.diagnosticLimited()}
	if r.withErrors {
		r.addErrors(p.tailErrors())
		p.eachMissingError(r.addError)
	}
	keys := make(map[*any]struct{})
	p.eachMemoHolder(func(errs recEntry, env []any, seed uint64) {
		r.add(errs)
		r.bytes += seed
		if len(env) > 0 {
			if _, met := keys[&env[0]]; !met {
				keys[&env[0]] = struct{}{}
				r.bytes += uint64(len(env)) * anyBytes
			}
		}
	})
	for _, s := range p.skipTables {
		if s != nil {
			s.eachErrs(r.add)
		}
	}
	r.add(p.Recovered...)
	p.Control.memoHeld = r.bytes
	if r.withErrors {
		p.Control.errs = 0
	}
}

// eachErrs calls f with the errors of each record of the table.
func (s *skipSlots) eachErrs(f func(...recEntry)) {
	for _, r := range s.recs {
		if r.errs != nil {
			f(*r.errs)
		}
	}
	for _, rs := range s.more {
		for _, r := range rs {
			if r.errs != nil {
				f(*r.errs)
			}
		}
	}
}

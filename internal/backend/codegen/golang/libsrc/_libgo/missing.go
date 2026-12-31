package libgo

import (
	"fmt"
	"unsafe"

	sxirruntime "syntaxir.dev/sxir/pkg/runtime"
	sxirvalue "syntaxir.dev/sxir/pkg/runtime/value"
	"syntaxir.dev/sxir/pkg/runtime/value/impl"
)

// The missing-token mode (spec/language/pragmas.md#missing): a parse with a positive limit of missing
// tokens (WithMissingTokens) of a grammar with #missing inserts the literal of a #missing site where it
// does not match, as a recovered error. The insertions on the current path of the parse are a path that
// backtracking shortens (ResetMissing); the attempts they took stay taken. A site inserts at most once for
// an activation of its rule and a position on the path, so that a repetition or a left-recursive growth
// cannot insert forever, while nested activations of a rule, which begin at different positions, each
// insert for themselves.
//
// The results of a rule that can insert (Rule.Missing) depend on the insertions before them, so the
// missing-token mode evaluates them again at every call instead of reusing them from the memo or from a
// context of left recursion. Only the seed of a growing leader is reused, as the growth adopted it, with
// the insertions that it made (missingSeed), which a reuse records again (replayMissing).

// missingToken is an insertion: the site of the grammar that inserted, the offset of the start of the
// activation of its rule that it inserted for, the offset of the insertion, and the syntax error it
// recovered. One without an error records no insertion: it marks, on the path, that a result holding
// an insertion was taken where all its insertions were on the path already, so that what a match
// leaves on the path is empty exactly when its result holds no insertion (repeatMissing).
type missingToken struct {
	site, act, pos int
	err            *sxirvalue.SyntaxError
	// id identifies the recording of the insertion on the path (newestMissing): installMissing gives each
	// recording a new one, also of an insertion that a match or a seed records again.
	id int
}

// missingSite is a site for an activation and at a position, which inserts at most once on the path.
type missingSite struct{ site, act, pos int }

// key returns the identity of the insertion t.
func (t *missingToken) key() missingSite { return missingSite{t.site, t.act, t.pos} }

// missingState is the state of a parse in the missing-token mode.
type missingState struct {
	limit, attempts int
	// reached counts the arrivals at an insertion site, a #missing literal that did not match, and the
	// insertions replayed. An arrival in a lookahead or the skip of an Operators Rule counts too,
	// although nothing is inserted there: the same call may read a growth that inserted at that site
	// where the repetition runs again inside the growth. A Document keeps no run of the repetition
	// elements in which it changed (runClean).
	reached int
	// path is the insertions on the current path, in order, after the first dropped ones, which stream
	// commits forgot (commitMissing); installed holds their sites. The marks of the path count the
	// dropped insertions too, so that a mark means the same before and after a commit, and droppedNewest
	// is the id of the last of them.
	path                   []missingToken
	installed              map[missingSite]bool
	dropped, droppedNewest int
	// ended reports that a reset went back before a dropped insertion, which ends the parse
	// (ResetMissing).
	ended bool
	// label is the message of the outermost @error label entered around #missing sites (MissingScope),
	// or 0 outside one.
	label ExpID
	// seedBytes counts the bytes of the insertions that seeds hold (missingSeed), for the memory limit.
	seedBytes uint64
	// events counts the insertions recorded on the path: the id of the last one.
	events int
	// activation is the start of the innermost activation of an Operators Rule, which the #missing sites
	// of its lines insert for (missingActivation).
	activation int
}

// MissingActivation returns the start of the innermost activation of an Operators Rule, which the
// #missing sites of its lines insert for, 0 outside the missing-token mode (flow.activation,
// missing.activation).
//
// MissingActivation is for generated parsers; not a stable API.
func (p *Parser) MissingActivation() int {
	if !p.Inserting() {
		return 0
	}
	return p.missing.activation
}

// SetMissingActivation begins the activation of an Operators Rule at start, or gives that of the caller
// back, in the missing-token mode (missing.setActivation).
func (p *Parser) SetMissingActivation(start int) {
	if p.Inserting() {
		p.missing.activation = start
	}
}

// missingTokenBytes is the size of an insertion, for the memory limit.
const missingTokenBytes = uint64(unsafe.Sizeof(missingToken{}))

// missingSeed is the insertions that a seed of a growing leader made, which a reuse records again.
type missingSeed []missingToken

// Inserting reports whether the parse runs in the missing-token mode.
func (p *Parser) Inserting() bool { return usedFeatures&featureMissing != 0 && p.missing != nil }

// SetInsertion makes each rule of rules run as the rule of the same position of ins, the table of the
// insertion program of their grammar, in the parses with missing-token insertion enabled (forMissing).
// The insertion program is the grammar compiled again with the rule flags of insertion, so its tables
// begin with the same rules of the grammar, in the same order. Those are the rules that a parse can
// start at, and the ones to pass: the value-free twins that follow them can differ, since insertion can
// put a rule on a left-recursive cycle, where a rule has no twin.
//
// SetInsertion is for generated parsers; not a stable API.
func SetInsertion(rules, ins []*Rule) {
	if len(rules) != len(ins) {
		panic(fmt.Sprintf("internal error: the insertion table has %d rules for %d", len(ins), len(rules)))
	}
	for i, r := range rules {
		if r.Name != ins[i].Name {
			panic(fmt.Sprintf("internal error: the insertion table has the rule %s for %s", ins[i].Name, r.Name))
		}
		r.ins = ins[i]
	}
}

// forMissing returns the rule that a parse with the options o runs for r: the rule of the table of the
// insertion program when o enables missing-token insertion of a grammar that uses #missing, as every
// insertion parse runs the insertion program, and r otherwise, so that the parses without insertion
// run tables that hold no insertion.
func (r *Rule) forMissing(o parseOptions) *Rule {
	if usedFeatures&featureMissing != 0 && o.missingTokens > 0 && r.ins != nil {
		return r.ins
	}
	return r
}

// startMissing sets up the missing-token mode of a parse with the limit of the options o.
func (p *Parser) startMissing(o parseOptions) {
	if usedFeatures&featureMissing != 0 && o.missingTokens > 0 && p.g.HasMissing {
		p.use(featureMissing)
		p.missing = &missingState{limit: o.missingTokens}
	}
}

// missingReached returns the insertion sites reached and the insertions replayed so far
// (missingState.reached), 0 outside the missing-token mode.
func (p *Parser) missingReached() int {
	if !p.Inserting() {
		return 0
	}
	return p.missing.reached
}

// MissingLen returns the length in entries of the insertion path of the missing-token mode, those
// that insert nothing and those that stream commits dropped included, 0 outside the mode.
//
// MissingLen is for generated parsers; not a stable API.
func (p *Parser) MissingLen() int {
	if !p.Inserting() {
		return 0
	}
	return p.missing.dropped + len(p.missing.path)
}

// NewestMissing returns the id of the newest insertion on the path, also when a stream commit dropped
// it, 0 for an empty path or outside the missing-token mode.
func (p *Parser) NewestMissing() int {
	if !p.Inserting() {
		return 0
	}
	s := p.missing
	if len(s.path) == 0 {
		return s.droppedNewest
	}
	return s.path[len(s.path)-1].id
}

// ResetMissing drops the insertions on the current path after the mark n, so that their sites may
// insert at their positions again. It does nothing outside the missing-token mode.
//
// ResetMissing is for generated parsers; not a stable API.
func (p *Parser) ResetMissing(n int) {
	// The first two conditions are Inserting, written out: a call of it would make ResetMissing too large to
	// be inlined.
	if usedFeatures&featureMissing != 0 && p.missing != nil && n-p.missing.dropped < len(p.missing.path) {
		p.dropMissing(n)
	}
}

// dropMissing is ResetMissing where it drops an insertion. It is not inlined, so that ResetMissing is: every
// backtracking point calls it, and outside the missing-token mode it then costs one test.
//
//go:noinline
func (p *Parser) dropMissing(n int) {
	s := p.missing
	i := n - s.dropped
	if i < 0 {
		// Only a call that was open at a stream commit holds a mark before a dropped insertion: the
		// start rule's call and the path to its #stream repetition, whose failure ends the parse. The
		// parse then inserts no more (installMissing), so the path is cut to the mark.
		s.ended, s.dropped, i = true, n, 0
	}
	if i >= len(s.path) {
		return
	}
	for _, t := range s.path[i:] {
		if t.err != nil {
			delete(s.installed, t.key())
		}
	}
	clear(s.path[i:])
	s.path = cutStack(&p.peaks.path, s.path, i)
}

// commitMissing forgets the insertions on the path before the stream commit point pos (missing.commit).
// An insertion is recorded at the position of the parse, so they are the first insertions of the path;
// no later step inserts before pos or resets to a mark before them, except the failure that ResetMissing
// ends. It does nothing outside the missing-token mode.
func (p *Parser) commitMissing(pos int) {
	if !p.Inserting() {
		return
	}
	s := p.missing
	if s.ended {
		panic(fmt.Sprintf("internal error: a stream commit at %d after the missing-token path went back before a commit", pos))
	}
	n := 0
	for n < len(s.path) && s.path[n].pos < pos {
		if s.path[n].err != nil {
			delete(s.installed, s.path[n].key())
		}
		n++
	}
	if n == 0 {
		return
	}
	s.droppedNewest = s.path[n-1].id
	// The path is a working stack, which the memory count holds at its most (stackPeaks).
	notePeak(&p.peaks.path, s.path)
	k := copy(s.path, s.path[n:])
	clear(s.path[k:])
	s.path = s.path[:k]
	s.dropped += n
}

// install puts the insertion t on the path, taking an attempt of the limit if charge is set, and reports
// false, changing nothing, if its site inserted for the activation at its position on the path.
func (p *Parser) installMissing(t missingToken, charge bool) bool {
	s := p.missing
	k := t.key()
	if s.installed[k] {
		return false
	}
	if s.ended {
		panic(fmt.Sprintf("internal error: an insertion at %d after the missing-token path went back before a stream commit", t.pos))
	}
	if charge {
		if s.attempts >= s.limit {
			panic(fatal{err: &sxirruntime.MissingTokenLimitError{Limit: s.limit, Position: p.position(t.pos)}})
		}
		s.attempts++
	}
	if s.installed == nil {
		s.installed = make(map[missingSite]bool)
	}
	s.installed[k] = true
	s.events++
	t.id = s.events
	s.path = append(s.path, t)
	return true
}

// InsertMissing inserts the literal of the #missing site where it did not match, at the position, for
// the activation of its rule that began at act, with the expectations exps of the failed match: in the
// missing-token mode, outside a lookahead, where the site has not inserted for the activation at the
// position on the path, it builds the syntax error of the insertion (with
// the message of the @error label that MissingScope entered in place of exps, in a parse that records
// expectations), takes an attempt of the limit, which ends the parse with a MissingTokenLimitError where
// none remains, puts the insertion on the path, records the error as recovered and returns it and true.
// Otherwise it returns false and inserts nothing; in the missing-token mode it counts the arrival either
// way (missingState.reached).
//
// InsertMissing is for generated parsers; not a stable API.
func (p *Parser) InsertMissing(site, act int, exps []ExpID) (*sxirvalue.SyntaxError, bool) {
	return p.insertMissing(site, act, exps, false)
}

// InsertMissingLogical is InsertMissing that counts the syntax error it builds, an event of one compute
// unit, and checks the counter first (flow.insertMissing).
//
// InsertMissingLogical is for generated parsers; not a stable API.
func (p *Parser) InsertMissingLogical(site, act int, exps []ExpID) (*sxirvalue.SyntaxError, bool) {
	return p.insertMissing(site, act, exps, true)
}

// insertMissing is InsertMissing, which counts the error it builds if logical is set.
func (p *Parser) insertMissing(site, act int, exps []ExpID, logical bool) (*sxirvalue.SyntaxError, bool) {
	if !p.Inserting() {
		return nil, false
	}
	p.missing.reached++
	if p.Silent > 0 || p.missing.installed[missingSite{site, act, p.Pos}] {
		return nil, false
	}
	if logical {
		p.unitsSized(1)
	}
	if p.missing.label != 0 {
		exps = []ExpID{p.missing.label}
	}
	e := p.MakeError(p.Pos, exps)
	p.installMissing(missingToken{site: site, act: act, pos: p.Pos, err: e}, true)
	p.PushRecovered(e)
	return e, true
}

// NewMissingNode returns the missing node of the insertion of the literal expected whose error is e, at
// start: an empty terminal of type missing with the fields expected and message. own is whether it is the value of its rule or operand line (Shaper.Own).
//
// NewMissingNode is for generated parsers; not a stable API.
func (p *Parser) NewMissingNode(start int, expected string, e *sxirvalue.SyntaxError, own bool) *valueimpl.Node {
	return p.NewNode(valueimpl.NewData(valueimpl.MissingKind, p.At(start), p.At(start), valueimpl.FlagIf(own, valueimpl.FlagFresh)|valueimpl.FlagTerminal).WithFields(valueimpl.Fields{{Name: "expected", Value: expected}, {Name: "message", Value: e.Error()}}))
}

// MissingScope enters an @error label around #missing sites with the message msg: in the missing-token
// mode of a parse that records expectations, where no label is entered, msg becomes the expectation of the
// insertions inside. It returns the label entered before, which MissingScopeEnd restores, as an int, the
// type of the Flow IR operation (flow.missingScope).
//
// MissingScope is for generated parsers; not a stable API.
func (p *Parser) MissingScope(msg ExpID) int {
	if !p.Inserting() {
		return 0
	}
	prev := p.missing.label
	if p.Expectations && prev == 0 {
		p.missing.label = msg
	}
	return int(prev)
}

// MissingScopeEnd leaves the @error label that MissingScope entered, restoring the label prev that it
// returned.
//
// MissingScopeEnd is for generated parsers; not a stable API.
func (p *Parser) MissingScopeEnd(prev int) {
	if p.Inserting() {
		p.missing.label = ExpID(prev)
	}
}

// insertionCount returns the number of entries of seed that record an insertion.
func insertionCount(seed []missingToken) int {
	n := 0
	for i := range seed {
		if seed[i].err != nil {
			n++
		}
	}
	return n
}

// repeatMissing puts on the path an entry that records no insertion. It keeps the id of the newest
// insertion, since the insertions on the path are as before.
func (p *Parser) repeatMissing() {
	p.missing.path = append(p.missing.path, missingToken{id: p.NewestMissing()})
}

// MissingSince returns a copy of the insertions on the path after the first n, nil if there are none,
// counting one compute unit for each insertion it copies before it copies them (spec/runtime/parsing.md,
// Compute Units).
func (p *Parser) MissingSince(n int) missingSeed {
	if !p.Inserting() {
		return nil
	}
	s := p.missing
	i := n - s.dropped
	if i < 0 {
		panic(fmt.Sprintf("internal error: the missing-token mark %d is before the %d insertions that stream commits dropped", n, s.dropped))
	}
	if i >= len(s.path) {
		return nil
	}
	if k := insertionCount(s.path[i:]); k > 0 {
		p.unitsSized(k)
	}
	return missingSeed(append([]missingToken(nil), s.path[i:]...))
}

// missingSeedOf returns the insertions on the path after the first n as missingSince does, for a seed
// of a growth that replaces the seed old: the parse keeps the new seed's insertions until another
// replaces it or the growth ends (releaseMissingSeed), and their bytes count against the memory limit
// while it does.
func (p *Parser) missingSeedOf(n int, old missingSeed) missingSeed {
	p.releaseMissingSeed(old)
	seed := p.MissingSince(n)
	if seed != nil {
		p.missing.seedBytes += uint64(cap(seed)) * missingTokenBytes
	}
	return seed
}

// releaseMissingSeed stops counting the insertions of a seed that the parse no longer keeps.
func (p *Parser) releaseMissingSeed(seed missingSeed) {
	if seed != nil {
		p.missing.seedBytes -= uint64(cap(seed)) * missingTokenBytes
	}
}

// ReplayMissing records again the insertions seed that a reused result made and the errors errs that it
// recovered. An insertion whose site already inserted at its position on the path is not put on it
// again, and its error is left out: the errors are then recorded one by one. The restore counts one
// compute unit per insertion of seed, and under such a duplicate one per error of errs, including those
// left out (spec/runtime/parsing.md#compute-units). Recording an insertion again takes an attempt of the
// limit if charge is set, as a reuse from the memo does; the selection of an operator candidate does
// not, since the candidate's insertions took theirs.
func (p *Parser) ReplayMissing(seed missingSeed, errs recEntry, charge bool) {
	if len(seed) == 0 {
		if !errs.None() {
			p.RecAdd(errs)
		}
		return
	}
	if n := insertionCount(seed); n > 0 {
		p.unitsSized(n)
		p.missing.reached += n
	}
	var dup map[*sxirvalue.SyntaxError]bool
	appended := false
	for _, t := range seed {
		if t.err == nil {
			continue
		}
		if p.installMissing(t, charge) {
			appended = true
			continue
		}
		if dup == nil {
			dup = make(map[*sxirvalue.SyntaxError]bool)
		}
		dup[t.err] = true
	}
	if !appended {
		// The result taken holds an insertion, and nothing on the path says so yet.
		p.repeatMissing()
	}
	if dup == nil {
		if !errs.None() {
			p.RecAdd(errs)
		}
		return
	}
	all := appendRecErrors(nil, []recEntry{errs})
	p.unitsSized(len(all))
	for _, e := range all {
		if !dup[e] {
			p.PushRecovered(e)
		}
	}
}

// insertsRule reports that the results of r depend on the insertions before them in this parse: r
// contains #missing, directly or through the rules it calls, in the missing-token mode. Such a rule is
// evaluated again at every call, in a context of left recursion as outside one.
func (p *Parser) insertsRule(r *Rule) bool { return r.Missing && p.Inserting() }

// missingSilent reports that a call of r runs in a lookahead of the missing-token mode, where no site
// inserts: a growth of r there has seeds of its own.
func (p *Parser) missingSilent(r *Rule) bool { return p.Silent > 0 && p.insertsRule(r) }

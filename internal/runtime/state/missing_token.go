package state

import (
	"fmt"
	"unsafe"

	"syntaxir.dev/sxir/pkg/runtime"
	"syntaxir.dev/sxir/pkg/runtime/value"
	"syntaxir.dev/sxir/pkg/runtime/value/impl"
)

// MissingTokenSite is the identity of an insertion: the #missing site ID, the start Act of the rule
// activation that the site belongs to, and the position Pos. A site inserts at most once for an
// activation and position on the current path (spec/language/pragmas.md#missing).
type MissingTokenSite struct{ ID, Act, Pos int }
type MissingTokenEvent struct {
	Site MissingTokenSite
	Err  *value.SyntaxError
	// id identifies the recording of the event on the path (NewestMissing): installMissing gives each
	// recording a new one, also of an event that an attempt, a seed or a reused result records again.
	id int
}

// MissingTokenState belongs to one invocation. The path rolls back; attempts do
// not. Completed results depending on this state must never be memo-reused.
//
// A stream commit forgets the events of the path before its commit point (commitMissing): Path holds
// the events after the first dropped ones, which no later step reads, and the marks count the dropped
// events too, so that a mark means the same before and after a commit.
type MissingTokenState struct {
	Limit, Attempts int
	Path            []MissingTokenEvent
	// dropped is the number of events at the start of the path that stream commits forgot, and
	// droppedNewest the id of the last of them.
	dropped, droppedNewest int
	// ended reports that a reset went back before a dropped event, which ends the parse
	// (ResetMissing).
	ended     bool
	installed map[MissingTokenSite]bool
	// Seeds holds the insertions of the memo entries that are seeds of left recursion (formSeed), so
	// that no ordinary entry is larger; seedBytes counts their bytes, for the memory limit. A seed's
	// insertions go when another replaces it or its entry is retired (dropSeed).
	Seeds map[*MemoEntry][]MissingTokenEvent
	label ExpID // outermost enclosing @error, or zero
	// Reached counts the arrivals at an insertion site outside a lookahead and the insertions
	// replayed: what the parse did depends on the insertions while it changes, so a Document
	// keeps no run of the repetition elements in which it changed (runClean).
	Reached   int
	seedBytes uint64
	// events counts the events recorded on the path: the id of the last one.
	events int
	// activation is the start of the innermost rule activation that sets it: an Operators Rule's,
	// whose lines read it (MissingActivation), and in the closure backend any rule whose body has a
	// #missing site (MissingActivationScope).
	activation int
}

// MissingActivation returns the start of the innermost activation that SetMissingActivation began, 0
// without the missing-token mode (missing.activation).
func (p *Parser) MissingActivation() int {
	if p.Missing == nil {
		return 0
	}
	return p.Missing.activation
}

// SetMissingActivation sets the start of the innermost activation to start, in the missing-token mode
// (missing.setActivation).
func (p *Parser) SetMissingActivation(start int) {
	if p.Missing != nil {
		p.Missing.activation = start
	}
}

// MissingActivationScope runs the body m of a rule with #missing sites as an activation that begins at
// the position, so that its sites insert for it (InsertMissingAt). It is emitted only for such rules of
// grammars using the feature.
func MissingActivationScope(m Matcher) Matcher {
	return func(p *Parser) (*valueimpl.Node, bool) {
		if p.Missing == nil {
			return m(p)
		}
		prev := p.Missing.activation
		p.Missing.activation = p.Pos
		v, ok := m(p)
		p.Missing.activation = prev
		return v, ok
	}
}

// NewestMissing returns the id of the newest insertion event of the path, 0 for an empty path or
// without the missing-token mode. It reads the copy that pathChanged keeps, which the reference build
// checks against the path at every read.
func (p *Parser) NewestMissing() int {
	if CarryShadow {
		p.checkMissingCopies()
	}
	return p.missingNewest
}

// checkMissingCopies panics when the copies of the length of the path and of its newest event differ
// from the path: a change of the path did not go through pathChanged.
func (p *Parser) checkMissingCopies() {
	if p.Missing == nil {
		return
	}
	s := p.Missing
	n, newest := s.dropped+len(s.Path), s.droppedNewest
	if len(s.Path) > 0 {
		newest = s.Path[len(s.Path)-1].id
	}
	if p.MissingLen != n || p.missingNewest != newest {
		panic(fmt.Sprintf("missing-token path of %d events, newest %d, but the parser keeps %d and %d", n, newest, p.MissingLen, p.missingNewest))
	}
}

// pathChanged updates the copies of the length of the path of insertions and of its newest event that
// the parser keeps for marks and for the carry of an Operators Rule.
func (p *Parser) pathChanged() {
	s := p.Missing
	p.MissingLen, p.missingNewest = s.dropped+len(s.Path), s.droppedNewest
	if len(s.Path) > 0 {
		p.missingNewest = s.Path[len(s.Path)-1].id
	}
}

// StartMissing begins the missing-token mode of the parse with the limit of insertions, on an empty
// path.
func (p *Parser) StartMissing(limit int) {
	p.Missing, p.MissingLen, p.missingNewest = &MissingTokenState{Limit: limit}, 0, 0
	if p.Memo != nil {
		p.Memo.missing = p.Missing
	}
}

func (p *Parser) missingMark() int {
	return p.MissingLen
}

// ResetMissing removes the events of the path after the first mark (missing.reset).
func (p *Parser) ResetMissing(mark int) {
	if p.Missing == nil {
		return
	}
	s := p.Missing
	i := mark - s.dropped
	if i < 0 {
		// Only a call that was open at a stream commit holds a mark before a dropped event: the start
		// rule's call and the path to its #stream repetition, whose failure ends the parse. The parse
		// then inserts no more (installMissing), so the path is cut to the mark.
		s.ended, s.dropped, i = true, mark, 0
	}
	for _, event := range s.Path[i:] {
		delete(s.installed, event.Site)
	}
	clear(s.Path[i:])
	s.Path = s.Path[:i]
	p.pathChanged()
}

// commitMissing forgets the events of the path before the stream commit point pos (missing.commit). An
// event is recorded at the position of the parse, so they are the first events of the path; no later
// step inserts before pos or resets to a mark before them, except the failure that ResetMissing ends.
func (p *Parser) commitMissing(pos int) {
	s := p.Missing
	if s.ended {
		panic(fmt.Sprintf("internal error: a stream commit at %d after the missing-token path went back before a commit", pos))
	}
	n := 0
	for n < len(s.Path) && s.Path[n].Site.Pos < pos {
		delete(s.installed, s.Path[n].Site)
		n++
	}
	if n == 0 {
		return
	}
	s.droppedNewest = s.Path[n-1].id
	k := copy(s.Path, s.Path[n:])
	clear(s.Path[k:])
	s.Path = s.Path[:k]
	s.dropped += n
	p.pathChanged()
}

// MissingEvents returns a copy of the insertions on the current path after the first mark, which a
// store keeps: a seed of left recursion (RecordMissingSeed) or an attempt of an Operators Rule. The
// copy counts one compute unit for each insertion it copies (spec/runtime/parsing.md#compute-units).
func (p *Parser) MissingEvents(mark int) []MissingTokenEvent {
	if p.Missing == nil {
		return nil
	}
	events := p.Missing.Path[p.heldMissing(mark):]
	p.countUnits(len(events))
	return append([]MissingTokenEvent(nil), events...)
}

// heldMissing returns the index in Path of the mark, which is not before a dropped event.
func (p *Parser) heldMissing(mark int) int {
	i := mark - p.Missing.dropped
	if i < 0 {
		panic(fmt.Sprintf("internal error: the missing-token mark %d is before the %d events that stream commits dropped", mark, p.Missing.dropped))
	}
	return i
}

func (p *Parser) InsertMissing(event MissingTokenEvent) bool {
	return p.installMissing(event, true)
}

func (p *Parser) installMissing(event MissingTokenEvent, charge bool) bool {
	s := p.Missing
	if s == nil || s.installed[event.Site] {
		return false
	}
	if s.ended {
		panic(fmt.Sprintf("internal error: an insertion at %d after the missing-token path went back before a stream commit", event.Site.Pos))
	}
	if charge && s.Attempts >= s.Limit {
		panic(Fatal{&runtime.MissingTokenLimitError{Limit: s.Limit, Position: event.Site.Pos}})
	}
	if charge {
		s.Attempts++
	}
	if s.installed == nil {
		s.installed = make(map[MissingTokenSite]bool)
	}
	s.installed[event.Site] = true
	s.events++
	event.id = s.events
	s.Path = append(s.Path, event)
	p.pathChanged()
	return true
}

// Only active/selected LR seeds need insertion snapshots. Keep these in the
// opt-in invocation state rather than enlarging every ordinary memo entry.
func (p *Parser) MissingSeedEvents(e *MemoEntry) []MissingTokenEvent {
	if p.Missing == nil {
		return nil
	}
	return p.Missing.Seeds[e]
}

// RecordMissingSeed records the insertions on the path after mark as those of the seed e, in place of
// any it held.
func (p *Parser) RecordMissingSeed(e *MemoEntry, mark int) {
	s := p.Missing
	if s == nil {
		return
	}
	events := p.MissingEvents(mark)
	s.dropSeed(e)
	if len(events) == 0 {
		return
	}
	if s.Seeds == nil {
		s.Seeds = make(map[*MemoEntry][]MissingTokenEvent)
	}
	s.Seeds[e] = events
	s.seedBytes += seedEventBytes(events)
	e.form |= formSeed
}

// DropMissingSeed releases the insertions of the seed e, which no step reads any more.
func (p *Parser) DropMissingSeed(e *MemoEntry) {
	if p.Missing != nil {
		p.Missing.dropSeed(e)
	}
}

// MoveMissingSeed gives the insertions of the seed e to its copy cp, which replaces it.
func (p *Parser) MoveMissingSeed(e, cp *MemoEntry) {
	s := p.Missing
	if s == nil || e.form&formSeed == 0 {
		return
	}
	if events, ok := s.Seeds[e]; ok {
		delete(s.Seeds, e)
		s.Seeds[cp] = events
	}
}

// dropSeed releases the insertions of the seed e, if it holds any.
func (s *MissingTokenState) dropSeed(e *MemoEntry) {
	if events, ok := s.Seeds[e]; ok {
		s.seedBytes -= seedEventBytes(events)
		delete(s.Seeds, e)
	}
	e.form &^= formSeed
}

func seedEventBytes(events []MissingTokenEvent) uint64 {
	return uint64(cap(events)) * uint64(unsafe.Sizeof(MissingTokenEvent{}))
}

// ReplayMissing restores a chosen seed/candidate. Repeated events already on
// the path neither cost attempts nor duplicate their insertion diagnostic.
// Consuming recovery diagnostics remain subject to their existing replay rules.
func (p *Parser) ReplayMissing(events []MissingTokenEvent, errs RecEntry) {
	p.restoreMissing(events, errs, true)
}

// Selecting an operator candidate restores an already charged synthesis; it is
// not a memo replay and does not take an attempt for that synthesis a second time.
// Either way, it counts one compute unit for each insertion of events, and, when it
// records the errors one by one, one for each of errs (spec/runtime/parsing.md#compute-units).
func (p *Parser) restoreMissing(events []MissingTokenEvent, errs RecEntry, charge bool) {
	p.countUnits(len(events))
	p.Missing.Reached += len(events)
	var duplicate map[*value.SyntaxError]bool
	for _, event := range events {
		if p.Missing.installed[event.Site] {
			if duplicate == nil {
				duplicate = make(map[*value.SyntaxError]bool)
			}
			duplicate[event.Err] = true
		} else {
			p.installMissing(event, charge)
		}
	}
	if duplicate == nil {
		p.RecAdd(errs)
		return
	}
	// The errors are recorded one by one, without those of the repeated insertions.
	all := errs.AppendErrors(nil)
	p.countUnits(len(all))
	for _, err := range all {
		if !duplicate[err] {
			p.PushRecovered(err)
		}
	}
}

// MissingErrorScope is emitted only for grammars using this feature; ordinary
// grammars retain the existing errorAttr path, without scope/defer machinery.
func MissingErrorScope(m Matcher, msg ExpID) Matcher {
	return func(p *Parser) (*valueimpl.Node, bool) {
		prev := p.EnterMissingScope(msg)
		defer p.LeaveMissingScope(prev)
		return m(p)
	}
}

// Inserting reports that the parse inserts missing tokens (flow.inserting).
func (p *Parser) Inserting() bool { return p.Missing != nil }

// EnterMissingScope enters an @error label whose message msg (an ExpID with MsgBit) the insertions
// inside take as their expectation, in a parse that inserts missing tokens and records
// expectations, where no label is entered. It returns the label entered before, which
// LeaveMissingScope restores (flow.missingScope).
func (p *Parser) EnterMissingScope(msg ExpID) ExpID {
	if p.Missing == nil {
		return 0
	}
	prev := p.Missing.label
	if p.Expectations && prev == 0 {
		p.Missing.label = msg
	}
	return prev
}

// LeaveMissingScope restores the label prev that EnterMissingScope returned (flow.missingScopeEnd).
func (p *Parser) LeaveMissingScope(prev ExpID) {
	if p.Missing != nil {
		p.Missing.label = prev
	}
}

// InsertMissingAt inserts the literal of the #missing site at the position, where it did not
// match with the expectations exp, for the activation of its rule that began at act
// (flow.insertMissing). In a parse that inserts missing tokens, outside a lookahead, where the site
// has not inserted for the activation at the position on the current path, it
// builds the syntax error of the insertion with exp, or with the label that EnterMissingScope
// entered, which counts and checks a compute unit; takes an attempt, which ends the parse with a
// MissingTokenLimitError where none remains; puts the insertion on the path; records the error as
// a recovered error; and returns it and true. Otherwise it returns false and changes nothing.
func (p *Parser) InsertMissingAt(site, act int, exp []ExpID) (*value.SyntaxError, bool) {
	if p.Missing == nil || p.Silent > 0 {
		return nil, false
	}
	p.Missing.Reached++
	key := MissingTokenSite{site, act, p.Pos}
	if p.Missing.installed[key] {
		return nil, false
	}
	if p.Missing.label != 0 {
		exp = []ExpID{p.Missing.label}
	}
	e := p.RecoveryError(p.Pos, exp)
	p.InsertMissing(MissingTokenEvent{Site: key, Err: e})
	p.PushRecovered(e)
	return e, true
}

// MissingNode returns the missing node of the insertion whose error is e at start, for a literal
// whose text is expected (flow.newMissingNode).
func (p *Parser) MissingNode(start int, expected string, e *value.SyntaxError) *valueimpl.Node {
	return p.NewNode(valueimpl.NewData(valueimpl.MissingKind, int32(start), int32(start), valueimpl.FlagFresh|valueimpl.FlagTerminal).WithFields(valueimpl.Fields{{Name: "expected", Value: expected}, {Name: "message", Value: p.RecoveryErrorText(e)}}))
}

// MissingLiteral preserves the entire ordinary literal match before trying an
// insertion. Its stable compile-time site is independent of invocation state; the activation it
// inserts for is the one that MissingActivationScope began around the body of its rule.
func MissingLiteral(literal Matcher, site int, expected string, build bool) Matcher {
	return func(p *Parser) (*valueimpl.Node, bool) {
		if p.Missing == nil || p.Silent > 0 {
			return literal(p)
		}
		m0 := p.Mark()
		v, ok, far, exp := Tracked(p, literal)
		if ok {
			p.MergeExpected(far, exp)
			return v, true
		}
		p.Reset(m0)
		e, ok := p.InsertMissingAt(site, p.Missing.activation, exp)
		if !ok {
			p.MergeExpected(far, exp)
			return nil, false
		}
		if !build {
			return nil, true
		}
		return p.MissingNode(m0.Pos, expected, e), true
	}
}

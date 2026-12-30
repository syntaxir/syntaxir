package state

import (
	"fmt"

	"syntaxir.dev/sxir/pkg/runtime/value"
	"syntaxir.dev/sxir/pkg/runtime/value/impl"
)

// MissingTokenSite is the identity of an insertion: the #missing site ID, the start Act of the rule
// activation that the site belongs to, and the position Pos. A site inserts at most once for an
// activation and position on the current path (spec/language/pragmas.md#missing).
type MissingTokenSite struct{ ID, Act, Pos int }

// An event without an error records no insertion: it marks, on the path, that a result holding an
// insertion was taken where all its insertions were on the path already, so that the events a match
// leaves on the path are empty exactly when its result holds no insertion (repeatMissing).
type MissingTokenEvent struct {
	Site MissingTokenSite
	Err  *value.SyntaxError
	// id identifies the recording of the event on the path (NewestMissing): installMissing gives each
	// recording a new one, also of an event that an attempt, a seed or a reused result records again.
	id int
	// index is the number of events on the path before the event, those that a commit dropped
	// included: the mark (MissingLen) at which it was recorded.
	index int
}

// MissingTokenState belongs to one invocation. The path rolls back; attempts do
// not. Completed results depending on this state must never be memo-reused.
type MissingTokenState struct {
	Limit, Attempts int
	// Path holds the events on the path that no commit dropped, in the order of the path
	// (CommitMissing). length is the number of events on the path, the dropped ones included, which
	// marks count (MissingLen): an event's index orders it on the path, so a reset to a mark drops the
	// events at or after it, whichever commits dropped before.
	Path      []MissingTokenEvent
	length    int
	installed map[MissingTokenSite]bool
	label     ExpID // outermost enclosing @error, or zero
	// Reached counts the arrivals at an insertion site, a #missing literal that did not match, and
	// the insertions replayed. An arrival in a lookahead or the skip of an Operators Rule counts too,
	// although nothing is inserted there: the same call may read a growth that inserted at that site
	// where the repetition runs again inside the growth. A Document keeps no run of the repetition
	// elements in which it changed (runClean).
	Reached int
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
	n, newest := p.Missing.length, 0
	if path := p.Missing.Path; len(path) > 0 {
		newest = path[len(path)-1].id
		if path[len(path)-1].index >= n {
			panic(fmt.Sprintf("missing-token path of %d events, of which the newest has index %d", n, path[len(path)-1].index))
		}
	}
	if p.MissingLen != n || p.missingNewest != newest {
		panic(fmt.Sprintf("missing-token path of %d events, newest %d, but the parser keeps %d and %d", n, newest, p.MissingLen, p.missingNewest))
	}
}

// pathChanged updates the copies of the length of the path of insertions and of its newest event that
// the parser keeps for marks and for the carry of an Operators Rule.
func (p *Parser) pathChanged() {
	path := p.Missing.Path
	p.MissingLen, p.missingNewest = p.Missing.length, 0
	if len(path) > 0 {
		p.missingNewest = path[len(path)-1].id
	}
}

// StartMissing begins the missing-token mode of the parse with the limit of insertions, on an empty
// path.
func (p *Parser) StartMissing(limit int) {
	p.Missing, p.MissingLen, p.missingNewest = &MissingTokenState{Limit: limit}, 0, 0
}

func (p *Parser) missingMark() int {
	return p.MissingLen
}

// ResetMissing drops the insertions on the path after the first mark, so that their sites may
// insert at their positions again (flow.resetMissing). A commit may have dropped some of them
// already, which a reset never brings back.
func (p *Parser) ResetMissing(mark int) {
	if p.Missing == nil {
		return
	}
	s := p.Missing
	i := s.since(mark)
	for _, event := range s.Path[i:] {
		if event.Err != nil {
			delete(s.installed, event.Site)
		}
	}
	clear(s.Path[i:])
	s.Path = cutStack(&p.peaks.path, s.Path, i)
	s.length = min(s.length, mark)
	p.pathChanged()
}

// since returns the index in Path of the first event at or after the mark.
func (s *MissingTokenState) since(mark int) int {
	i := len(s.Path)
	for i > 0 && s.Path[i-1].index >= mark {
		i--
	}
	return i
}

// insertionCount returns the number of events that record an insertion.
func insertionCount(events []MissingTokenEvent) int {
	n := 0
	for i := range events {
		if events[i].Err != nil {
			n++
		}
	}
	return n
}

// repeatMissing puts on the path an event that records no insertion. It keeps the id of the newest
// insertion, since the insertions on the path are as before.
func (p *Parser) repeatMissing() {
	s := p.Missing
	s.Path = append(s.Path, MissingTokenEvent{id: p.missingNewest, index: s.length})
	s.length++
	p.pathChanged()
}

// CommitMissing drops, at a commit at pos of a stream or reader parse (missing.commit), the insertions on the
// path before pos with their records of a site that inserted for an activation at a position
// (spec/runtime/parsing.md#reader-input): no evaluation reads below pos again, so no site asks for
// those records. A reader parse keeps those at the position of an anchor, where an evaluation may
// still start again. The events that record no insertion go too: they speak to the calls in progress
// when they were recorded, and none of those asks for the path across a commit. The attempts stay
// counted, and the inserted values and the recovered errors stay in the result. The marks stay valid
// (MissingTokenState.length).
func (p *Parser) CommitMissing(pos int) {
	s := p.Missing
	if s == nil || p.tune.CommitMut == CommitKeepInsertions {
		return
	}
	var anchors map[int]bool
	if p.anchored != nil {
		for i := range p.Anchors {
			if a := p.Anchors[i].Pos; a < pos {
				if anchors == nil {
					anchors = map[int]bool{}
				}
				anchors[a] = true
			}
		}
	}
	p.peaks.path = max(p.peaks.path, len(s.Path))
	kept := s.Path[:0]
	for _, event := range s.Path {
		if event.Err == nil {
			continue
		}
		if at := event.Site.Pos; at >= pos || anchors[at] {
			kept = append(kept, event)
		} else {
			delete(s.installed, event.Site)
		}
	}
	clear(s.Path[len(kept):])
	s.Path = kept
	p.pathChanged()
}

// MissingEvents returns a copy of the insertions on the current path after the first mark, which a
// store keeps: a seed of left recursion (RecordMissingSeed) or an attempt of an Operators Rule. The
// copy counts one compute unit for each insertion it copies (spec/runtime/parsing.md#compute-units).
func (p *Parser) MissingEvents(mark int) []MissingTokenEvent {
	if p.Missing == nil {
		return nil
	}
	events := p.Missing.Path[p.Missing.since(mark):]
	p.countUnits(insertionCount(events))
	return append([]MissingTokenEvent(nil), events...)
}

func (p *Parser) InsertMissing(event MissingTokenEvent) bool {
	return p.installMissing(event, true)
}

// MissingLimitStop is the stop of a parse that needs more insertions of missing tokens than its limit,
// at the insertion past it: the parse ends, whatever alternative the insertion is on. It is no error
// of the public API: the driver of the passes returns the strict pass's error in its place
// (spec/runtime/parsing.md#strict-first-recovery).
type MissingLimitStop struct {
	Limit, Position int
}

func (e *MissingLimitStop) Error() string {
	return fmt.Sprintf("missing token insertion limit %d exceeded at position %d", e.Limit, e.Position)
}

func (p *Parser) installMissing(event MissingTokenEvent, charge bool) bool {
	s := p.Missing
	if s == nil || s.installed[event.Site] {
		return false
	}
	if charge && s.Attempts >= s.Limit {
		panic(Fatal{&MissingLimitStop{Limit: s.Limit, Position: event.Site.Pos}})
	}
	if charge {
		s.Attempts++
	}
	if s.installed == nil {
		s.installed = make(map[MissingTokenSite]bool)
	}
	s.installed[event.Site] = true
	s.events++
	event.id, event.index = s.events, s.length
	s.length++
	s.Path = append(s.Path, event)
	p.pathChanged()
	return true
}

// MissingSeedEvents returns the insertions recorded for the seed e of left recursion
// (RecordMissingSeed), which the memo table keeps apart from its entries (MemoTable.seeds).
func (p *Parser) MissingSeedEvents(e *MemoEntry) []MissingTokenEvent {
	if p.Missing == nil {
		return nil
	}
	return p.Memo.seeds[e]
}

func (p *Parser) RecordMissingSeed(e *MemoEntry, mark int) {
	if p.Missing == nil {
		return
	}
	events := p.MissingEvents(mark)
	p.Memo.dropSeed(e)
	if len(events) == 0 {
		return
	}
	if p.Memo.seeds == nil {
		p.Memo.seeds = make(map[*MemoEntry][]MissingTokenEvent)
	}
	p.Memo.seeds[e] = events
	p.Memo.seedBytes += seedEventsBytes(events)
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
	n := insertionCount(events)
	p.countUnits(n)
	p.Missing.Reached += n
	var duplicate map[*value.SyntaxError]bool
	appended := false
	for _, event := range events {
		if event.Err == nil {
			continue
		}
		if p.Missing.installed[event.Site] {
			if duplicate == nil {
				duplicate = make(map[*value.SyntaxError]bool)
			}
			duplicate[event.Err] = true
		} else {
			appended = p.installMissing(event, charge) || appended
		}
	}
	if len(events) != 0 && !appended {
		// The result taken holds an insertion, and nothing on the path says so yet.
		p.repeatMissing()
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

// RunIgnoresSilentSites counts no arrival at an insertion site in a lookahead or the skip of an
// Operators Rule, so that a Document records a run whose elements reached one there (Tuning.RunMut).
const RunIgnoresSilentSites = 3

// arriveMissing counts the arrival at an insertion site whose literal did not match
// (MissingTokenState.Reached), and reports whether the site may insert there: outside a lookahead and
// the skip of an Operators Rule. It must run in the missing-token mode.
func (p *Parser) arriveMissing() bool {
	if p.Silent == 0 || p.tune.RunMut != RunIgnoresSilentSites {
		p.Missing.Reached++
	}
	return p.Silent == 0
}

// InsertMissingAt inserts the literal of the #missing site at the position, where it did not
// match with the expectations exp, for the activation of its rule that began at act
// (flow.insertMissing). In a parse that inserts missing tokens, outside a lookahead, where the site
// has not inserted for the activation at the position on the current path, it
// builds the syntax error of the insertion with exp, or with the label that EnterMissingScope
// entered, which counts and checks a compute unit; takes an attempt, which ends the parse with a
// MissingLimitStop where none remains; puts the insertion on the path; records the error as
// a recovered error; and returns it and true. Otherwise it returns false and inserts nothing; in the
// missing-token mode it counts the arrival either way (arriveMissing).
func (p *Parser) InsertMissingAt(site, act int, exp []ExpID) (*value.SyntaxError, bool) {
	if p.Missing == nil || !p.arriveMissing() {
		return nil, false
	}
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
// whose text is expected (flow.newMissingNode). own is core.Attrs.Own of the literal.
func (p *Parser) MissingNode(start int, expected string, e *value.SyntaxError, own bool) *valueimpl.Node {
	return p.NewNode(valueimpl.NewData(valueimpl.MissingKind, int32(start), int32(start), valueimpl.FlagIf(own, valueimpl.FlagFresh)|valueimpl.FlagTerminal).WithFields(valueimpl.Fields{{Name: "expected", Value: expected}, {Name: "message", Value: p.RecoveryErrorText(e)}}))
}

// MissingLiteral preserves the entire ordinary literal match before trying an
// insertion. Its stable compile-time site is independent of invocation state; the activation it
// inserts for is the one that MissingActivationScope began around the body of its rule.
func MissingLiteral(literal Matcher, site int, expected string, build, own bool) Matcher {
	return func(p *Parser) (*valueimpl.Node, bool) {
		if p.Missing == nil {
			return literal(p)
		}
		if p.Silent > 0 {
			v, ok := literal(p)
			if !ok {
				p.arriveMissing()
			}
			return v, ok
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
		return p.MissingNode(m0.Pos, expected, e, own), true
	}
}

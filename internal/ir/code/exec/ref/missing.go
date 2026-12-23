package ref

import (
	"fmt"
	"slices"
	"strings"

	"syntaxir.dev/sxir/internal/ir/code"
)

// The reference model of the missing-token mode (the operations of component recovered with the
// feature missing): the tokens inserted so far, in order, each at a site of the grammar, for the
// activation of its rule that began at a position, and at a position, with the error it recovered,
// and the tokens that a memo entry's call inserted. A token is inserted at most once at a site for an
// activation and a position, until missing.reset removes it; the start of the innermost activation
// of an Operators Rule is what missing.activation returns. An entry of the path whose error is nil
// holds no token: missing.replay records it where the call inserted one and none is recorded anew. A
// stream commit (missing.commit) forgets the tokens before its commit point: the model keeps them on
// its path, which the commit does not change, and refuses every later step that would read them,
// which is what lets a runtime let them go.

// Names of the operations that conformance cases use to insert a token and to record the tokens that
// a call inserted. They are not operations of the parser VM: the grammar's code makes them.
const (
	MissingInsertOp = "test.missingInsert"
	MissingSeedOp   = "test.missingSeed"
)

// missingToken is a token inserted at a site, for the activation that began at act, and at a position,
// with the error it recovered.
type missingToken struct {
	site, act, pos int64
	err            *Err
	// event is the identity of the recording of the token on the path (missing.newest), given when it is
	// installed: a token recorded again is a new event.
	event int64
}

// missingState is the state of the missing-token mode.
type missingState struct {
	path      []missingToken
	installed map[[3]int64]bool
	// events counts the events recorded on the path, the identity of the last one.
	events int64
	// activation is the start of the innermost activation of an Operators Rule (missing.activation).
	activation int64
	// forgotten is the number of tokens at the start of the path that a stream commit forgot, and
	// floor the last commit point: no token is inserted before it.
	forgotten, floor int64
	// ended reports that a reset went back before a forgotten token: only a call that was open at the
	// commit resets there, and its failure ends the parse, so no step but a reset, a mark and the
	// questions about the mode follows.
	ended bool
}

// endedAllows reports whether the operation o may follow a reset before a forgotten token.
func endedAllows(o *code.Op) bool {
	switch o.Name {
	case "missing.reset", "missing.mark", "missing.active", "missing.recompute", "missing.activation", "missing.setActivation":
		return true
	}
	return false
}

// key is the identity of the token t: its site, activation and position.
func (t missingToken) key() [3]int64 { return [3]int64{t.site, t.act, t.pos} }

// allowsMissing reports whether a call of an operation of the missing-token mode meets its
// precondition.
func (m *Model) allowsMissing(o *code.Op, args []any) (allowed, ok bool) {
	s := &m.missing
	if s.ended && strings.HasPrefix(o.Name, "missing.") && !endedAllows(o) || s.ended && (o.Name == MissingInsertOp || o.Name == MissingSeedOp) {
		return false, true
	}
	switch o.Name {
	case "missing.reset":
		mark := args[0].(int64)
		return mark >= 0 && mark <= int64(len(s.path)), true
	case "missing.commit":
		// The tokens before the commit point are a prefix of the path, since a token is inserted at the
		// position of the parse, and commits do not go back.
		pos := args[0].(int64)
		return pos >= s.floor && !slices.ContainsFunc(s.path[s.before(pos):], func(t missingToken) bool { return t.err != nil && t.pos < pos }), true
	case "missing.replay":
		e := args[0].(*Entry)
		return m.cfg.Missing && !e.pruned && s.after(e.seed), true
	case "missing.replayResult":
		r := ctxRes(args[0])
		return m.cfg.Missing && r != nil && s.after(r.seed), true
	case MissingInsertOp:
		return m.cfg.Missing && args[2].(int64) >= s.floor, true
	case MissingSeedOp:
		mark := args[1].(int64)
		return m.cfg.Missing && !args[0].(*Entry).pruned && mark >= s.forgotten && mark <= int64(len(s.path)), true
	}
	return false, false
}

// recomputes reports whether the results of the rule of index i depend on the tokens inserted before
// them (missing.recompute): the rule can insert a token, itself or through a rule it calls, in the
// missing-token mode.
func (m *Model) recomputes(i int64) bool {
	return m.cfg.Missing && int(i) < len(m.cfg.MissingRules) && m.cfg.MissingRules[i]
}

// callMissing runs an operation of the missing-token mode, and reports false for any other.
func (m *Model) callMissing(o *code.Op, args []any) ([]any, bool) {
	s := &m.missing
	switch o.Name {
	case "missing.active":
		return []any{m.cfg.Missing}, true
	case "missing.recompute":
		return []any{m.recomputes(args[0].(RuleRef).Index)}, true
	case "missing.mark":
		return []any{int64(len(s.path))}, true
	case "missing.activation":
		return []any{s.activation}, true
	case "missing.setActivation":
		if m.cfg.Missing {
			s.activation = args[0].(int64)
		}
		return nil, true
	case "missing.newest":
		if len(s.path) == 0 {
			return []any{int64(0)}, true
		}
		return []any{s.path[len(s.path)-1].event}, true
	case "missing.reset":
		m.resetMissing(args[0].(int64))
		return nil, true
	case "missing.commit":
		if m.cfg.Missing {
			pos := args[0].(int64)
			s.forgotten, s.floor = s.before(pos), pos
		}
		return nil, true
	case "missing.replay":
		e := args[0].(*Entry)
		m.replayMissing(e.seed, e.errs)
		return nil, true
	case "missing.replayResult":
		r := ctxRes(args[0])
		m.replayMissing(r.seed, r.errs)
		return nil, true
	case MissingInsertOp:
		return []any{m.insertMissing(missingToken{site: args[0].(int64), act: args[1].(int64), pos: args[2].(int64), err: args[3].(*Err)})}, true
	case MissingSeedOp:
		e := args[0].(*Entry)
		e.seed = slices.Clone(s.path[args[1].(int64):])
		return nil, true
	}
	return nil, false
}

// insertMissing inserts the token t and records its error, unless a token is at its site for its
// activation and position, and reports whether it inserted it.
func (m *Model) insertMissing(t missingToken) bool {
	s := &m.missing
	if s.installed[t.key()] {
		return false
	}
	s.install(t)
	m.rec = append(slices.Clip(m.rec), t.err.list())
	return true
}

// resetMissing removes the tokens inserted after mark, in the missing-token mode.
func (m *Model) resetMissing(mark int64) {
	s := &m.missing
	if !m.cfg.Missing {
		return
	}
	for _, t := range s.path[mark:] {
		if t.err != nil {
			delete(s.installed, t.key())
		}
	}
	s.path = s.path[:mark]
	if mark < s.forgotten {
		s.ended, s.forgotten = true, mark
	}
}

// MissingForgotten returns the number of tokens at the start of the path that stream commits forgot.
func (m *Model) MissingForgotten() int64 { return m.missing.forgotten }

// before returns the number of tokens of the path before the position pos.
func (s *missingState) before(pos int64) int64 {
	n := int64(0)
	for n < int64(len(s.path)) && s.path[n].pos < pos {
		n++
	}
	return n
}

// after reports whether the tokens are all at or after the last commit point.
func (s *missingState) after(tokens []missingToken) bool {
	return !slices.ContainsFunc(tokens, func(t missingToken) bool { return t.err != nil && t.pos < s.floor })
}

func (s *missingState) install(t missingToken) {
	if s.installed == nil {
		s.installed = map[[3]int64]bool{}
	}
	s.installed[t.key()] = true
	s.events++
	t.event = s.events
	s.path = append(s.path, t)
}

// errPtrs appends the errors of l, in order, to errs.
func (l *ErrList) errPtrs(errs []*Err) []*Err {
	if l.entries == nil {
		return append(errs, l.ptr)
	}
	for _, e := range l.entries {
		errs = e.errPtrs(errs)
	}
	return errs
}

// observeMissing returns the tokens inserted so far that a stream commit did not forget, which a
// runtime holds, for a parse in the missing-token mode, and nil for any other parse.
func (m *Model) observeMissing() []string {
	if !m.cfg.Missing {
		return nil
	}
	out := []string{}
	for _, t := range m.missing.path[m.missing.forgotten:] {
		if t.err == nil {
			out = append(out, "no token")
			continue
		}
		out = append(out, fmt.Sprintf("site %d for %d at %d error %d", t.site, t.act, t.pos, t.err.ID))
	}
	return out
}

// replayMissing records again the tokens that a call inserted and the errors errs it recovered: the
// errors are shared as rec.add shares them, unless a token is already present, whose errors are left
// out one by one.
func (m *Model) replayMissing(tokens []missingToken, errs any) {
	s := &m.missing
	dup := map[*Err]bool{}
	appended := false
	for _, t := range tokens {
		switch {
		case t.err == nil:
		case s.installed[t.key()]:
			dup[t.err] = true
		default:
			s.install(t)
			appended = true
		}
	}
	if len(tokens) != 0 && !appended {
		newest := int64(0)
		if len(s.path) != 0 {
			newest = s.path[len(s.path)-1].event
		}
		s.path = append(s.path, missingToken{event: newest})
	}
	l, _ := errs.(*ErrList)
	switch {
	case l == nil || l.n == 0:
	case len(dup) == 0:
		m.rec = append(slices.Clip(m.rec), l)
	default:
		for _, err := range l.errPtrs(nil) {
			if !dup[err] {
				m.rec = append(slices.Clip(m.rec), err.list())
			}
		}
	}
}

// errsQuantity returns exec.QErrs for a call of o with args, in the state before the call.
func (m *Model) errsQuantity(o *code.Op, args []any) int64 {
	switch o.Name {
	case "missing.replay":
		// The errors are copied one by one only to leave out those of tokens already present; otherwise
		// they are shared as rec.add shares them.
		e := args[0].(*Entry)
		if l, ok := e.errs.(*ErrList); ok && m.missing.repeats(e.seed) {
			return int64(l.n)
		}
		return 0
	case "missing.replayResult":
		r := ctxRes(args[0])
		if l, ok := r.errs.(*ErrList); ok && m.missing.repeats(r.seed) {
			return int64(l.n)
		}
		return 0
	case "opr.replay":
		a := args[0].(*OprAttempt)
		if l, ok := a.errs.(*ErrList); ok && m.missing.repeats(a.missing) {
			return int64(l.n)
		}
		return 0
	}
	panic("ref: no quantity errs for " + o.Name)
}

// repeats reports whether recording the tokens again finds one of them present: inserted before, or
// earlier among them.
func (s *missingState) repeats(tokens []missingToken) bool {
	seen := map[[3]int64]bool{}
	for _, t := range tokens {
		if t.err == nil {
			continue
		}
		k := t.key()
		if s.installed[k] || seen[k] {
			return true
		}
		seen[k] = true
	}
	return false
}

// countTokens returns the number of entries of path that hold a token.
func countTokens(path []missingToken) int64 {
	n := int64(0)
	for _, t := range path {
		if t.err != nil {
			n++
		}
	}
	return n
}

// tokensQuantity returns exec.QTokens for a call of o with args, in the state before the call.
func (m *Model) tokensQuantity(o *code.Op, args []any) int64 {
	switch o.Name {
	case "missing.reset":
		if !m.cfg.Missing {
			return 0
		}
		return countTokens(m.missing.path[args[0].(int64):])
	case "missing.commit":
		// The tokens that the commit forgets, which a runtime lets go of.
		if !m.cfg.Missing {
			return 0
		}
		n := m.missing.before(args[0].(int64))
		if n <= m.missing.forgotten {
			return 0
		}
		return countTokens(m.missing.path[m.missing.forgotten:n])
	case "missing.replay":
		return countTokens(args[0].(*Entry).seed)
	case "missing.replayResult":
		return countTokens(ctxRes(args[0]).seed)
	case "opr.attemptMissing":
		// The tokens inserted after the mark, which the match copies.
		return countTokens(m.missing.path[args[6].(int64):])
	case "opr.replay":
		return countTokens(args[0].(*OprAttempt).missing)
	case "rule.invokePlain":
		// The tokens that a failed evaluation inserted, which the call removes.
		e := m.next(args[0].(RuleRef).Index)
		if !m.cfg.Missing || e.OK {
			return 0
		}
		// The evaluation is an activation of the rule, which begins at the position before the call.
		n, seen, act := int64(0), map[[3]int64]bool{}, m.regs["pos"].(int64)
		for _, t := range e.Missing {
			k := [3]int64{t.Site, act, t.Pos}
			if !m.missing.installed[k] && !seen[k] {
				n++
			}
			seen[k] = true
		}
		return n
	}
	panic("ref: no quantity tokens for " + o.Name)
}

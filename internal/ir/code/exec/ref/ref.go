// Package ref holds the reference models of the parser VM's state components (design 065): naive
// Go implementations of the contracts in internal/ir/code/exec, written for clarity, never printed
// or optimized. The conformance suite runs operation sequences on a model and on an implementation
// and compares them. A model also checks the precondition of each call, so that randomized
// sequences stay within what compositions guarantee, and computes the abstract quantities that
// cost bounds are written in.
package ref

import (
	"fmt"
	"math"
	"slices"
	"strings"
	"sync"

	"syntaxir.dev/sxir/internal/ir/code"
	"syntaxir.dev/sxir/internal/ir/code/exec"
)

// Config sets up the components of a model.
type Config struct {
	// Rules is the number of rules whose memoization is deferred (component seen).
	Rules int
	// Limit is the compute limit, 0 for none.
	Limit uint64
	// MaxDepth is the nesting limit.
	MaxDepth int64
	// LazyEdits models a memo that is a gap buffer and applies edits to an entry when it finds it, as
	// the engine's is: it keeps the entries memo.splice removes until a lookup or a store replaces
	// them, and its slots hold the gap as well. The charges of memo.lookup and memo.store count both.
	LazyEdits bool
	// Vars are the initial values of the variables, in slot order, as identifiers (Value).
	Vars []int64
	// RuleVars are the slots of the variables that each rule reads, in the order of its memo key.
	RuleVars [][]int64
	// NoExpectations makes a parse that does not record expectations (exp.recording is false).
	NoExpectations bool
	// Document makes a Document parse (doc.active is true).
	Document bool
	// Stream makes a stream parse, which memoizes a rule on its first call (seen.defers is false).
	Stream bool
	// Oprs are the Operators Rules of a case, the rules of the indexes of RuleRef for the operations
	// of the Operators Rule family.
	Oprs []OprRule
	// SourceInfo makes a parse that records source information: a node that an Operators Rule makes
	// carries the name of the rule, unless the parse is Typed.
	SourceInfo bool
	// Typed models a parser of typed values, whose nodes carry no rule's name.
	Typed bool
	// CtxRules are the left-recursion shapes of the rules of the indexes of RuleRef for the ctx
	// operations; a rule past the list is on no cycle.
	CtxRules []CtxRule
	// RuleSpecs are what the grammar says of the rules of RuleVars, by index, and the scripts of their
	// bodies; a rule without one has none of the properties and a body that fails at once.
	RuleSpecs []RuleSpec
	// DocCallMemo models a target whose Document parse calls rules through the call protocol of a
	// parse from scratch (as the engine's does): rule.memo reports the rules that the Document parse
	// memoizes, and rule.docOnlyMemo is false outside a Document parse.
	DocCallMemo bool
	// Observed makes a parse that is observed (obs.active is true).
	Observed bool
	// Traced makes a parse that is traced (call.tracked is true outside a traced call).
	Traced bool
	// Missing makes a parse in the missing-token mode, and MissingRules the rules, by index in RuleVars,
	// that can insert a missing token themselves or through a rule they call.
	Missing      bool
	MissingRules []bool
	// CallUnitBefore models a target whose call protocol charges the unit of a call before rule.invoke
	// or rule.invokePlain runs (as the generated runtimes' do), so that these charge no unit of their
	// own and a call that reaches them has paid it.
	CallUnitBefore bool
}

// Datum is the model's handle of a value. Its identifier stands for the value that Value returns.
type Datum struct{ ID int64 }

// RuleRef is the model's handle of a rule of Config.RuleVars.
type RuleRef struct{ Index int64 }

// Scope is a variable environment of the model. A binding that changes it makes a new one.
type Scope struct{ vals []int64 }

// Value returns the value of a conformance identifier: an integer below 1,000; from 1,000 to 1,999 a
// string of id-1,000 "a"; and from 2,000 a string of id-2,000 "b". Different identifiers are different
// values, and two strings of the same length can differ.
//
// The string of an identifier is made once, so that every use of an identifier is the same bytes of the
// same memory, as the model of the comparison of values (exec.QValueCompare) has it.
func Value(id int64) any {
	switch {
	case id < 1000:
		return int(id)
	case id < 2000:
		return cachedString(id, "a", int(id-1000))
	}
	return cachedString(id, "b", int(id-2000))
}

var strCache sync.Map // int64 -> string

func cachedString(id int64, c string, n int) string {
	if s, ok := strCache.Load(id); ok {
		return s.(string)
	}
	s, _ := strCache.LoadOrStore(id, strings.Repeat(c, n))
	return s.(string)
}

// Model is the reference model of the components of the parser VM. It implements code.Machine.
type Model struct {
	cfg Config

	// memo
	entries map[memoKey]*Entry
	at      map[int64]int // live entries per position
	covered int64         // one more than the largest position stored at, at least floor
	floor   int64         // the memo keeps no entries before floor (memo.prune)
	// held are the entries that memo.splice removed and that a memo with Config.LazyEdits still holds,
	// with the edits before each was stored or last found. They count in the charge of memo.lookup
	// (exec.QAdvance); no lookup finds them.
	held  map[memoKey]int64
	edits int64 // the number of memo.splice calls
	// slots, gap and gapLen are the layout of a memo with Config.LazyEdits: the length of its slots,
	// and the position and the length of the gap in them.
	slots, gap, gapLen int64

	// seen
	seen  map[[2]int64]bool
	rules []seenCounts

	// budget
	used uint64

	// depth
	depth int64

	// env
	env *Scope
	// keys holds the values of each Values handle that env.key returned; canon, the identifier that
	// stands for them in a memo key, which equal values share.
	keys    map[int64][]int64
	canon   map[string]int64
	nextKey int64

	// rec holds the entries of the recovered-error list: errors that rec.push recorded, as lists of one
	// error, and the lists that rec.add recorded or rec.since put in place of the entries after its mark
	rec []*ErrList

	// expected
	exp expState

	// call: the doc operations
	doc  docState
	regs map[string]any

	// the Operators Rule family: the handles of the rules of Config.Oprs, made when asked for, and
	// what opr.setCutFailed, opr.setNudBound and opr.setAfterEmpty recorded
	oprs       []*oprRule
	operands   [][]*OprLine
	noOprs     OprList
	zeroMark   *Opaque
	cutFailed  bool
	nudBound   int64
	afterEmpty bool
	// carry is the carry of the activation (opr.keep), nil for none
	carry *OprCarry

	// growth: the dependency memo of left recursion
	ctx ctxModel

	// frames: the capture frames and their trail
	frm frameState
	// rules
	rule ruleState

	// observe
	obs obsState

	// missing-token mode
	missing missingState

	// call: the traced call path
	call callState

	// what action expressions make: the elements gathered and the values made
	actionExprs actionState
}

// Err is an Err handle of the model.
type Err struct {
	ID int64
	// single is the list of this error alone. A target holds an error as an entry of its own, which is
	// equal to every other entry of the same error, so that the model makes one list for each error.
	single *ErrList
}

// list returns the list of the error e alone.
func (e *Err) list() *ErrList {
	if e.single == nil {
		e.single = &ErrList{err: e.ID, ptr: e, n: 1}
	}
	return e.single
}

// ErrList is a list of recovered errors: one error, which rec.push recorded, or the entries that
// rec.since made a list of, at least two. It never changes once made, and lists share it.
type ErrList struct {
	err     int64      // the identifier of the error of a list of one, made by rec.push
	ptr     *Err       // that error
	entries []*ErrList // the entries of a list that rec.since made
	n       int        // the number of errors
}

// errs appends the identifiers of the errors of l to ids.
func (l *ErrList) errs(ids []int64) []int64 {
	if l.entries == nil {
		return append(ids, l.err)
	}
	for _, e := range l.entries {
		ids = e.errs(ids)
	}
	return ids
}

// Unrolled returns the number of lists that listing the errors of l visits, l and the lists in it with
// every shared one counted where it occurs.
func (l *ErrList) Unrolled() int {
	n := 1
	for _, e := range l.entries {
		n += e.Unrolled()
	}
	return n
}

// Recovered returns the identifiers of the recovered errors.
func (m *Model) Recovered() []int64 {
	var ids []int64
	for _, e := range m.rec {
		ids = e.errs(ids)
	}
	return ids
}

// Entries returns the number of entries of the recovered-error list, which rec.mark returns.
func (m *Model) Entries() int64 { return int64(len(m.rec)) }

// Unrolled returns the number of lists that listing the recovered errors visits: those of the entries
// and the lists in them, with every shared one counted where it occurs. It is less than twice the
// number of errors (linear-cost.md, Lemma 14).
func (m *Model) Unrolled() int {
	n := 0
	for _, e := range m.rec {
		n += e.Unrolled()
	}
	return n
}

// List returns the unrolled size of the list l, a result of rec.since, and the number of its errors.
func (m *Model) List(l any) (visits, errs int) {
	x := l.(*ErrList)
	return x.Unrolled(), x.n
}

type slotKey struct{ rule, pos, level int64 }

type memoKey struct {
	slotKey
	vals int64
}

// Entry is a memo entry of the model.
type Entry struct {
	key    memoKey
	ok     bool
	end    int64
	silent bool
	value  any
	errs   any
	// recorded reports a record of memo.examine; before and examined are the input it recorded, and
	// pinned reports memo.pin.
	examined                 int64
	recorded, before, pinned bool
	// pruned reports an entry that memo.prune or memo.splice made invalid, or that memo.store replaced.
	pruned bool
	// applied is the number of edits since which the entry was stored or last found: a target that
	// applies edits to an entry when it finds it has applied those before it.
	applied int64
	// present is the present set that memo.setPresent recorded, joined with that of the entry the
	// store replaced.
	present uint64
	// seed is the tokens that the call of the entry inserted (MissingSeedOp).
	seed []missingToken
	// far and expected are what memo.setExpected recorded, expected nil before it.
	far      int64
	expected *ExpKept
}

// Pos returns the position of the entry's key.
func (e *Entry) Pos() int64 { return e.key.pos }

// from returns the start of the input recorded with e.
func (e *Entry) from() int64 {
	if e.before {
		return e.key.pos - 1
	}
	return e.key.pos
}

type seenCounts struct {
	calls, repeats int32
	eager          bool
}

// New returns a model in the state at the start of a parse.
func New(cfg Config) *Model {
	return &Model{cfg: cfg, entries: map[memoKey]*Entry{}, at: map[int64]int{},
		seen: map[[2]int64]bool{}, rules: make([]seenCounts, cfg.Rules),
		env: &Scope{vals: cfg.Vars}, keys: map[int64][]int64{}, canon: map[string]int64{}}
}

// Values returns the model's Values handle for the conformance identifier id: the identifier itself.
// Two Values are equal when their identifiers are; each stands for a single value.
func (m *Model) Values(id int64) any { return id }

// key returns the key of the arguments of a memo operation. The Values handles that env.key returned
// for equal values stand for one key.
func (m *Model) key(args []any) memoKey {
	vals := args[3].(int64)
	if k, ok := m.keys[vals]; ok {
		vals = m.canon[fmt.Sprint(k)]
	}
	return memoKey{slotKey{args[0].(int64), args[1].(int64), args[2].(int64)}, vals}
}

// keyCost returns what comparing the key of an entry inspects: one for each value, a string counting
// two more for each of its bytes; a Values handle of a conformance case is one value.
func (m *Model) keyCost(vals int64) int64 {
	for _, k := range m.keys {
		if m.canon[fmt.Sprint(k)] == vals {
			n := int64(0)
			for _, id := range k {
				n += 1 + stringCost(id)
			}
			return n
		}
	}
	return 1
}

// stringCost returns two for each byte of the value id if it is a string, and 0 otherwise.
func stringCost(id int64) int64 {
	if s, ok := Value(id).(string); ok {
		return 2 * int64(len(s))
	}
	return 0
}

// envPath returns exec.QEnvPath for the variables of the model.
func (m *Model) envPath() int64 {
	path := int64(1)
	for limit := 16; len(m.cfg.Vars) > limit; limit *= 16 {
		path++
	}
	return path
}

// Allows reports whether a call of o with args meets its precondition in the current state.
func (m *Model) Allows(o *code.Op, args []any) bool {
	switch o.Name {
	case "memo.store":
		return args[5].(int64) >= args[1].(int64) && args[1].(int64) >= 0
	case "memo.prune":
		return args[0].(int64) >= m.floor
	case "memo.ok", "memo.end", "memo.silent", "memo.value", "memo.errs", "memo.examined", "memo.before":
		return !args[0].(*Entry).pruned
	case "memo.examine":
		e := args[0].(*Entry)
		return !e.pruned && args[2].(int64) >= e.key.pos
	case "memo.pin":
		return !args[0].(*Entry).pruned
	case "memo.splice":
		start, end, delta := args[0].(int64), args[1].(int64), args[2].(int64)
		return 0 <= start && start <= end && start <= end+delta
	case "seen.first":
		r, pos := args[0].(int64), args[1].(int64)
		return r >= 0 && r < int64(m.cfg.Rules) && pos >= 0
	case "depth.exit":
		return m.depth > 0
	case "env.lookup":
		return args[0].(int64) >= 0 && args[0].(int64) < int64(len(m.env.vals))
	case "env.bind":
		return args[0].(int64) >= 0 && args[0].(int64) < int64(len(m.env.vals))
	case "rec.truncate", "rec.since":
		return args[0].(int64) >= 0 && args[0].(int64) <= int64(len(m.rec))
	}
	if allowed, ok := m.allowsActionState(o, args); ok {
		return allowed
	}
	if allowed, ok := m.allowsObs(o); ok {
		return allowed
	}
	if allowed, ok := m.allowsRule(o, args); ok {
		return allowed
	}
	if allowed, ok := m.allowsCall(o, args); ok {
		return allowed
	}
	if allowed, ok := m.allowsMissing(o, args); ok {
		return allowed
	}
	return m.allowsExp(o, args) && m.allowsDoc(o, args) && (!isOpr(o.Name) || m.allowsOpr(o, args)) && m.allowsCtx(o, args) &&
		(!isFrameOp(o.Name) || m.allowsFrame(o, args))
}

// Quantity returns the cost quantity name for a call of o with args, in the state before the call.
func (m *Model) Quantity(name string, o *code.Op, args []any) int64 {
	if q, ok := m.ctxQuantity(name, o, args); ok {
		return q
	}
	if q, ok := m.actionStateQuantity(name, o, args); ok {
		return q
	}
	switch name {
	case exec.QAdvance:
		if !m.cfg.LazyEdits {
			return 0
		}
		k := m.key(args)
		if e := m.entries[k]; e != nil {
			return min(m.edits-e.applied, 1)
		}
		if applied, ok := m.held[k]; ok {
			return min(m.edits-applied, 1)
		}
		return 0
	case exec.QN:
		return int64(min(args[0].(uint64), math.MaxInt64))
	case exec.QPruned:
		n := 0
		for at, k := range m.at {
			if at < args[0].(int64) {
				n += k
			}
		}
		return int64(n)
	case exec.QCovered:
		return max(m.covered-m.floor, 0)
	case exec.QVars:
		return int64(len(m.cfg.RuleVars[args[0].(RuleRef).Index]))
	case exec.QSegs:
		return int64(len(m.rec)) - args[0].(int64)
	case exec.QKeyBytes:
		n := int64(0)
		for _, slot := range m.cfg.RuleVars[args[0].(RuleRef).Index] {
			if s, ok := Value(m.env.vals[slot]).(string); ok {
				n += int64(len(s))
			}
		}
		return n
	case exec.QEnvPath:
		return m.envPath()
	case exec.QEnvRebind:
		if m.env.vals[args[0].(int64)] == args[1].(Datum).ID {
			return 0
		}
		return m.envPath()
	case exec.QValueCompare:
		old, v := Value(m.env.vals[args[0].(int64)]), Value(args[1].(Datum).ID)
		s, ok := old.(string)
		t, ok2 := v.(string)
		if !ok || !ok2 || len(s) != len(t) {
			return 0
		}
		if m.env.vals[args[0].(int64)] == args[1].(Datum).ID && len(s) > 0 {
			return 1 // the same value: the same bytes of the same memory
		}
		return 2 * int64(len(s))
	case exec.QSet:
		return setSize(args)
	case exec.QBody:
		return m.bodyQuantity(o, args)
	case exec.QErrs:
		return m.errsQuantity(o, args)
	case exec.QTokens:
		return m.tokensQuantity(o, args)
	}
	panic("ref: unknown quantity " + name)
}

// Call implements code.Machine.
func (m *Model) Call(o *code.Op, args []any) []any {
	switch o.Name {
	case "memo.lookup":
		e := m.entries[m.key(args)]
		if e != nil {
			e.applied = m.edits
		}
		return []any{e, e != nil}
	case "memo.store":
		e := &Entry{key: m.key(args), ok: args[4].(bool), end: args[5].(int64), silent: args[6].(bool), value: args[7], errs: args[8], applied: m.edits}
		// The store never narrows the calls that the current entry under the key answers.
		if old := m.entries[e.key]; old != nil {
			if !old.silent && e.silent {
				return []any{old}
			}
			e.present = old.present
		}
		return []any{m.put(e)}
	case "memo.prune":
		m.prune(args[0].(int64))
		return nil
	case "memo.floor":
		return []any{m.floor}
	case "memo.examine":
		e := args[0].(*Entry)
		e.recorded, e.before, e.examined, e.pinned = true, args[1].(bool), args[2].(int64), false
		return nil
	case "memo.examined":
		return []any{args[0].(*Entry).examined}
	case "memo.before":
		return []any{args[0].(*Entry).before}
	case "memo.pin":
		args[0].(*Entry).pinned = true
		return nil
	case "memo.splice":
		m.splice(args[0].(int64), args[1].(int64), args[2].(int64))
		return nil
	case "memo.ok":
		return []any{args[0].(*Entry).ok}
	case "memo.end":
		return []any{args[0].(*Entry).end}
	case "memo.silent":
		return []any{args[0].(*Entry).silent}
	case "memo.value":
		return []any{args[0].(*Entry).value}
	case "memo.errs":
		return []any{args[0].(*Entry).errs}
	case "seen.first":
		return []any{m.first(args[0].(int64), args[1].(int64))}
	case "seen.defers":
		return []any{!m.cfg.Document && !m.cfg.Stream}
	case "budget.charge":
		n := args[0].(uint64)
		if m.Exceeds(n) {
			panic(code.Interrupt{Reason: "limit"})
		}
		m.charge(n)
		return nil
	case "budget.chargeKey":
		// What the implementation charges joins the budget as the charges inside any operation do.
		return nil
	case "budget.used":
		return []any{m.used}
	case "depth.enter":
		m.depth++
		if m.depth > m.cfg.MaxDepth {
			panic(code.Interrupt{Reason: "nesting"})
		}
		return nil
	case "depth.exit":
		m.depth--
		return nil
	case "depth.current":
		return []any{m.depth}
	case "env.lookup":
		return []any{Datum{m.env.vals[args[0].(int64)]}}
	case "env.bind":
		slot, id := args[0].(int64), args[1].(Datum).ID
		if m.env.vals[slot] != id {
			vals := slices.Clone(m.env.vals)
			vals[slot] = id
			m.env = &Scope{vals: vals}
		}
		return nil
	case "env.scope":
		return []any{m.env}
	case "env.restore":
		m.env = args[0].(*Scope)
		return nil
	case "env.key":
		return []any{m.envKey(args[0].(RuleRef))}
	case "rec.mark":
		return []any{int64(len(m.rec))}
	case "rec.push":
		m.rec = append(slices.Clip(m.rec), args[0].(*Err).list())
		return nil
	case "rec.truncate":
		m.rec = m.rec[:args[0].(int64)]
		return nil
	case "rec.since":
		after := m.rec[args[0].(int64):]
		switch len(after) {
		case 0:
			return []any{&ErrList{entries: []*ErrList{}}}
		case 1:
			return []any{after[0]}
		}
		l := &ErrList{entries: slices.Clone(after)}
		for _, e := range after {
			l.n += e.n
		}
		m.rec = append(m.rec[:args[0].(int64):args[0].(int64)], l)
		return []any{l}
	case "rec.add":
		// The null handle is the list of no errors, as a result that recorded none keeps it.
		if l, _ := args[0].(*ErrList); l != nil && l.n > 0 {
			m.rec = append(slices.Clip(m.rec), l)
		}
		return nil
	case "rec.none":
		l, _ := args[0].(*ErrList)
		return []any{l == nil || l.n == 0}
	case "stream.settleErrors":
		m.rec = nil
		return nil
	}
	if res, ok := m.callActionState(o, args); ok {
		return res
	}
	if res, ok := m.callExp(o, args); ok {
		return res
	}
	if res, ok := m.callDoc(o, args); ok {
		return res
	}
	if res, ok := m.callCtx(o, args); ok {
		return res
	}
	if res, ok := m.callOpr(o, args); ok {
		return res
	}
	if res, ok := m.callRule(o, args); ok {
		return res
	}
	if res, ok := m.callFrame(o, args); ok {
		return res
	}
	if res, ok := m.callObs(o, args); ok {
		return res
	}
	if res, ok := m.callMissing(o, args); ok {
		return res
	}
	if res, ok := m.callCall(o, args); ok {
		return res
	}
	panic(fmt.Sprintf("ref: no model of %s", o.Name))
}

// envKey returns a new Values handle for the values of the variables of r; equal values make the same
// key in the memo (key).
func (m *Model) envKey(r RuleRef) int64 {
	k := []int64{}
	for _, slot := range m.cfg.RuleVars[r.Index] {
		k = append(k, m.env.vals[slot])
	}
	m.nextKey--
	m.keys[m.nextKey] = k
	if _, ok := m.canon[fmt.Sprint(k)]; !ok {
		m.canon[fmt.Sprint(k)] = m.nextKey
	}
	return m.nextKey
}

// Dead reports whether the handle h is no longer valid: an entry that memo.prune or memo.splice
// removed, or that memo.store replaced, a frame that frame.close ended, a seed that grow.adopt
// replaced, or the state of a growth whose record no longer is among the growths in progress, as after
// grow.end. An implementation may reuse what a dead handle stood for.
func (m *Model) Dead(h any) bool {
	switch x := h.(type) {
	case *GrowState:
		gs := m.ctx.growths
		return x.gi >= len(gs) || gs[x.gi].serial != x.serial
	case *Entry:
		return x.pruned
	case *Frame:
		return x.closed
	case *CtxResult:
		return x.dead
	}
	return false
}

// Exceeds reports whether charging n units would exceed the compute limit.
func (m *Model) Exceeds(n uint64) bool {
	l := m.cfg.Limit
	return l != 0 && (m.used > l || n > l-m.used)
}

// Absorb adds the n units that an implementation charged inside another operation to the budget
// and reports whether they exceed the limit (then the units used are unchanged). The conformance
// suite calls it, because the charges inside operations are the implementation's: within the
// operation's cost bound, they join the budget that budget.charge and budget.used see.
func (m *Model) Absorb(n uint64) (exceeded bool) {
	if m.Exceeds(n) {
		return true
	}
	m.charge(n)
	return false
}

func (m *Model) charge(n uint64) {
	if math.MaxUint64-m.used < n {
		m.used = math.MaxUint64
	} else {
		m.used += n
	}
}

// put stores e under its key, replacing the entry there; before the floor it keeps nothing.
func (m *Model) put(e *Entry) *Entry {
	if e.key.pos < m.floor {
		return e
	}
	if old := m.entries[e.key]; old == nil {
		m.at[e.key.pos]++
	} else if old != e {
		// The replaced entry is dead: an implementation may reuse it for a later entry.
		old.pruned = true
	}
	delete(m.held, e.key)
	m.entries[e.key] = e
	m.covered = max(m.covered, e.key.pos+1)
	m.slots = max(m.slots, m.slot(e.key.pos)+1)
	return e
}

// slot returns the index in the slots of a memo with Config.LazyEdits of position pos.
func (m *Model) slot(pos int64) int64 {
	if pos >= m.gap {
		return pos + m.gapLen
	}
	return pos
}

// moveGap applies an edit to the layout of a memo with Config.LazyEdits: the gap takes the positions
// the edit replaces, and gives the positions of the new text, widened with room for later insertions
// when it holds too few.
func (m *Model) moveGap(start, end, delta int64) {
	m.slots = max(m.slots, end+m.gapLen+1)
	m.gapLen += end - start
	n := end - start + delta
	if n > m.gapLen {
		more := n - m.gapLen + max(1024, m.slots/16)
		m.slots += more
		m.gapLen += more
	}
	m.gap, m.gapLen = start+n, m.gapLen-n
}

// prune removes the entries before pos and makes pos the floor.
func (m *Model) prune(pos int64) {
	for k := range m.entries {
		if k.pos < pos {
			m.entries[k].pruned = true
			delete(m.entries, k)
			delete(m.at, k.pos)
		}
	}
	m.floor = pos
	m.covered = max(m.covered, pos)
}

// splice applies an edit: it keeps the entries before start, moves the entries after end by delta, as
// copies, when they hold no recovered errors and read no position or the edit keeps the length of the
// text, and removes the others; at an insertion, an entry at its point that examined nothing and would
// move stays and moves both. Two entries that it brings to one key answer the same calls there and are
// joined as memo.store joins them, into one that answers the calls of both: the one computed outside a
// silent context if only one of them is, and otherwise the one from the lower position before the edit,
// with the union of their present sets. Every entry from before it is dead.
func (m *Model) splice(start, end, delta int64) {
	m.edits++
	m.moveGap(start, end, delta)
	// hold keeps a removed entry as a memo with Config.LazyEdits does: the positions from start to end
	// are decided at once, and the others move with the input.
	hold := func(k memoKey, applied int64, held map[memoKey]int64) {
		switch {
		case !m.cfg.LazyEdits:
			return
		case k.pos < start:
		case k.pos > end:
			k.pos += delta
		default:
			return
		}
		held[k] = applied
	}
	old, oldHeld := m.entries, m.held
	m.entries, m.at, m.covered, m.held = map[memoKey]*Entry{}, map[int64]int{}, m.floor, map[memoKey]int64{}
	for k, applied := range oldHeld {
		hold(k, applied, m.held)
	}
	// keep puts c, kept from an entry at position from before the edit, joining it with the entry that the
	// edit already brought to its key. Every such pair comes from two positions, so the join is the same
	// whatever the order of old.
	origin := map[memoKey]int64{}
	keep := func(c *Entry, from int64) {
		if x := m.entries[c.key]; x != nil {
			present := x.present | c.present
			if x.silent == c.silent && origin[c.key] < from || !x.silent && c.silent {
				x.present = present
				c.pruned = true
				return
			}
			c.present = present
			x.pruned = true
		}
		origin[c.key] = from
		m.put(c)
	}
	for _, e := range old {
		e.pruned = true
		c := *e
		c.pruned = false
		switch {
		case !e.recorded:
			hold(e.key, e.applied, m.held)
			continue
		case e.examined <= start:
			// An insertion keeps an entry that examined nothing at its point both where it is and after the
			// inserted input, where the entries that examined input from that point move.
			if start == end && delta != 0 && e.key.pos == start && e.from() == start && e.errs == nil && !e.pinned {
				d := c
				d.key.pos += delta
				d.end += delta
				d.examined += delta
				d.far += delta
				keep(&d, e.key.pos)
			}
		case e.from() >= end && e.errs == nil && (delta == 0 || !e.pinned):
			c.key.pos += delta
			c.end += delta
			c.examined += delta
			c.far += delta
		default:
			hold(e.key, e.applied, m.held)
			continue
		}
		keep(&c, e.key.pos)
	}
}

func (m *Model) first(rule, pos int64) bool {
	c := &m.rules[rule]
	if c.eager {
		return false
	}
	calls := uint32(c.calls) + 1
	if calls == 1<<31 {
		calls >>= 1
		c.repeats >>= 1
	}
	c.calls = int32(calls)
	k := [2]int64{rule, pos}
	if !m.seen[k] {
		m.seen[k] = true
		return true
	}
	c.repeats++
	if c.repeats > c.calls>>4 {
		c.eager = true
	}
	return false
}

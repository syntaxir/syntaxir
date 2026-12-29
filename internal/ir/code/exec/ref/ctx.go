package ref

import (
	"fmt"
	"maps"
	"slices"

	"syntaxir.dev/sxir/internal/ir/code"
	"syntaxir.dev/sxir/internal/ir/code/exec"
)

// The reference model of the dependency memo of left recursion (the ctx operations): the growths in
// progress, the dependency frames of the evaluations in a context and the tables of the contexts
// (design 065, "Left-recursion contexts and growth"), and the growth outside a context (grow.begin,
// grow.ctx, grow.longer and grow.adopt). Conformance cases also install growths and begin and end
// lookaheads with operations of their own (CtxGrow, CtxReseed, CtxUngrow, CtxLookBegin and
// CtxLookEnd) instead of running the growth in a context, so the seed identities of those growths are
// the cases'.

// CtxRule is the left-recursion shape of the rule of a RuleRef index: its cycle (0 for none) and
// whether it is a leader of the cycle.
type CtxRule struct {
	Cycle  int64
	Leader bool
}

// CtxGrowthBits is the number of growths of a cycle that have a bit in a word of bits of present and
// called sets, the same on every backend: those whose number (growthNumber) is below it. A context with
// another growth has the present set presentWide, which names none of its growths: a memo entry holds a
// word of bits, so no entry answers a call in such a context and every result there goes to the
// table of the context. A binding gives the same growths a bit.
const CtxGrowthBits = 31

// presentWide is the present set of a context with a growth that has no bit: no word of bits has it.
const presentWide uint64 = 1 << CtxGrowthBits

// The values of ctx.pop.
const (
	CtxStoreNowhere int64 = iota
	CtxStoreMemo
	CtxStoreCtx
)

// obsNone is the outcome of a lookahead with none memoized in the current context.
const obsNone uint64 = 1 << 63

// CtxResult is the model's CtxResult handle: a seed, a result kept in a context table or the result of
// a growth. The null result is nil.
type CtxResult struct {
	ok             bool
	end            int64
	value, errs    any
	examined, from int64
	silent         bool
	far            int64
	kept           *ExpKept
	// seed is the tokens that the call of the result inserted in the missing-token mode, which no
	// operation of the model records yet: a result replays only its errors.
	seed []missingToken
	// dead marks a seed that grow.adopt replaced: an implementation may reuse its storage.
	dead bool
}

// ctxRes returns the CtxResult handle a, nil for the null result, which the model returns as nil, as
// every other null handle.
func ctxRes(a any) *CtxResult {
	r, _ := a.(*CtxResult)
	return r
}

// CtxState is the model's Ctx handle: the context state of a memoized call.
type CtxState struct {
	gp          int
	present     uint64
	ctx, framed bool
	// outer is the called set of the enclosing call, which ctx.callsBegin set aside.
	outer callSet
	// ds are the dependencies that ctx.pop ended, and sd those that ctx.keep stores.
	ds []ctxDep
	sd []ctxSDep
	// pushed, popped and done record the calls of ctx.push, ctx.pop (its result) and ctx.done
	// with the state, for the preconditions; frame is the number of frames after ctx.push.
	pushed, done bool
	popped       int64
	frame        int
}

// callSet is the called set of the evaluation of a call in progress: the bits of the growths of the
// cycle whose leader it called at pos, the start of the call. It is of cycle 0, to which nothing is
// added, outside every call.
type callSet struct {
	set        uint64
	pos, cycle int64
}

type depKind uint8

const (
	depSeed depKind = iota
	depObs
	depShadow
)

// ctxDep is a dependency in a frame: a seed of growths[idx] read with identity val, or the outcome val
// of the lookahead site idx observed in the context of depth d, or a shadow: a seed that an observation
// at depth d read.
type ctxDep struct {
	kind   depKind
	idx, d int
	val    uint64
}

// ctxSDep is a stored dependency: a seed or shadow by the leader's key, or an observation by site.
type ctxSDep struct {
	kind            depKind
	rule, min, site int64
	val             uint64
}

type growKey struct{ rule, min int64 }

type growthRec struct {
	pos, cycle int64
	key        growKey
	bit        uint64
	num        int64
	seed       *CtxResult
	id         uint64
	// serial tells the growths apart, so that a Grow handle names only the growth it began.
	serial uint64
	// nest is the identity of the sequence of growths that the growth ends in the table of its context
	// (ctxModel.nestIn), 0 for the first growth.
	nest int64
}

// GrowState is the model's Grow handle: the growth that grow.begin began, at index gi of the growths
// in progress, whose context begins at index gp.
type GrowState struct {
	gi, gp int
	start  int64
	serial uint64
	// evaluating is set while a step is between grow.isolate and grow.keepStep, with the number of
	// frames after the step's frame began and the isolation of its expectations; missed is set when the
	// last grow.memoStep found no step.
	evaluating, missed bool
	frame              int
	exp                *ExpMark
	// called is the called set of the call in progress before the step being evaluated.
	called uint64
	// pending is the step that grow.keepStep returned last, with its identity as a seed, until
	// grow.adoptStep adopts it or grow.grew reports that it did not grow.
	pending   *CtxResult
	pendingID uint64
}

// failSeed is the identity of every failed seed of grow.begin. The identities of the seeds that
// grow.adopt adopts count up from it, as the implementations count them, so that a case that also
// gives growths identities of its own compares them with the same results on both.
const failSeed uint64 = 1

type ctxFrame struct {
	pos       int64
	gp, depth int
	deps      []ctxDep
}

type ctxHead struct {
	look    bool
	step    bool
	id, min int64
	nest    int64
}

// ctxSlot is a result of a head under the values of the dependencies of its set: the result of a call
// with its key, or the outcome of a lookahead.
type ctxSlot struct {
	res *CtxResult
	// id is the identity of a step's result as a seed.
	id      uint64
	key     int64
	outcome uint64
	deps    []ctxSDep
	// called is the called set of the evaluation that made the result or the outcome.
	called uint64
}

type ctxSet struct {
	seeds []growKey
	obs   []int64
	vals  map[string][]*ctxSlot
}

type ctxTable struct {
	pos   int64
	depth int
	heads map[ctxHead][]*ctxSet
	// canon holds the results of the steps of the growths in the table by growth, end and success,
	// with the identity that equal results share (grow.go).
	canon map[canonKey]canonRec
	// nests holds the identities of the sequences of growths of the contexts of the table, from 1:
	// the first growth alone has 0.
	nests map[nestKey]int64
}

// nestKey is a sequence of growths, from the first one of a context inwards: the identity of all
// but the last one, and the last one.
type nestKey struct {
	outer int64
	key   growKey
}

type lookRec struct {
	site     int64
	examined int64
	// frame is the number of frames after the lookahead began.
	frame int
	// called is the called set of the call around the lookahead before it.
	called uint64
}

// ctxModel is the state of the component growth.
type ctxModel struct {
	growths []growthRec
	frames  []ctxFrame
	tables  []*ctxTable
	looks   []lookRec
	// calls is the called set of the call in progress, and open the calls that ctx.callsBegin began and
	// that have not ended.
	calls callSet
	open  []*CtxState
	guard []int64
	// tableUnits and depUnits count the table and dependency work of the operation in progress.
	tableUnits, depUnits int64
	// keyCost is Model.keyCost: what comparing the key of a result inspects.
	keyCost func(int64) int64
	// serials counts the growths begun, seeds the seeds that grow.adopt adopted and the steps of a growth in a context made.
	serials, seeds uint64
	// grown is the last result of the growth that ended last, of the rule grownRule, which the call of its
	// leader keeps.
	grown     *CtxResult
	grownRule int64
}

func (m *Model) ctxRule(r RuleRef) CtxRule {
	if int(r.Index) < len(m.cfg.CtxRules) {
		return m.cfg.CtxRules[r.Index]
	}
	return CtxRule{}
}

// growthNumber returns the number of the growth of the leader r at the binding level min among
// the growths of its cycle at a position: k + n*min, where the n leaders of the cycle are numbered
// from 0 in the order of Config.CtxRules and k is the number of r. Each leader and binding level of
// a cycle has its own number, and the growths at binding level 0 have the numbers of their leaders.
func (m *Model) growthNumber(r RuleRef, min int64) int64 {
	c := m.ctxRule(r)
	k, n := int64(0), int64(0)
	for i, x := range m.cfg.CtxRules {
		if x.Leader && x.Cycle == c.Cycle {
			if int64(i) < r.Index {
				k++
			}
			n++
		}
	}
	return k + n*min
}

// growthBit returns the bit of the growth of the leader r at the binding level min in the words of
// bits of present sets, and 0 if it has none.
func (m *Model) growthBit(r RuleRef, min int64) uint64 {
	c := m.ctxRule(r)
	if !c.Leader || c.Cycle == 0 {
		return 0
	}
	if k := m.growthNumber(r, min); k < CtxGrowthBits {
		return 1 << k
	}
	return 0
}

func (m *Model) pos() int64 { return m.regs["pos"].(int64) }

// silent reports whether the parse is inside a lookahead (the register silent).
func (m *Model) silent() bool {
	n, _ := m.regs["silent"].(int64)
	return n > 0
}

func (s *ctxModel) gammaAt(pos, cycle int64) int {
	i := len(s.growths)
	for i > 0 && s.growths[i-1].pos == pos && s.growths[i-1].cycle == cycle {
		i--
	}
	return i
}

func (s *ctxModel) gammaFind(gp int, k growKey) int {
	for i := len(s.growths) - 1; i >= gp; i-- {
		if s.growths[i].key == k {
			return i
		}
	}
	return -1
}

// nestIn gives the innermost growth, which began at pos in the context of the growths from gp, the
// identity of the sequence that it ends, which counts one lookup in the table. Results of a context are
// kept under the sequence of its growths, not under the set of them, so that what a call counts
// does not depend on an order in which another call grew the same leaders before.
func (s *ctxModel) nestIn(pos int64, gp int) {
	n := len(s.growths) - 1
	k := nestKey{outer: s.growths[n-1].nest, key: s.growths[n].key}
	t := s.table(pos, gp, true)
	s.tableUnits++
	id, ok := t.nests[k]
	if !ok {
		if t.nests == nil {
			t.nests = map[nestKey]int64{}
		}
		id = int64(len(t.nests)) + 1
		t.nests[k] = id
	}
	s.growths[n].nest = id
}

// nest returns the identity of the sequence of growths of the current context.
func (s *ctxModel) nest() int64 { return s.growths[len(s.growths)-1].nest }

// present returns the present set of the context growths[gp:]: the bits of its growths, or presentWide
// if a growth has no bit.
func (s *ctxModel) present(gp int) uint64 {
	var p uint64
	for _, g := range s.growths[gp:] {
		if g.bit == 0 {
			return presentWide
		}
		p |= g.bit
	}
	return p
}

// addCalled adds the set called at pos by an evaluation of a rule of the cycle to that of the call in
// progress, if that call is of the cycle and starts there.
func (s *ctxModel) addCalled(pos, cycle int64, set uint64) {
	if s.calls.cycle != 0 && s.calls.cycle == cycle && s.calls.pos == pos {
		s.calls.set |= set
	}
}

func (s *ctxModel) addDep(d ctxDep) {
	f := &s.frames[len(s.frames)-1]
	for _, x := range f.deps {
		if x.kind == d.kind && x.idx == d.idx && (d.kind != depObs || x.d == d.d) {
			return
		}
	}
	s.depUnits++
	f.deps = append(f.deps, d)
}

func (s *ctxModel) mergeDeps(ds []ctxDep) {
	if len(s.frames) == 0 {
		return
	}
	depth := s.frames[len(s.frames)-1].depth
	for _, d := range ds {
		switch {
		case d.kind == depSeed && d.idx < depth, d.kind != depSeed && d.d == depth:
			s.addDep(d)
		case d.kind == depShadow && d.idx < depth:
			s.addDep(ctxDep{kind: depSeed, idx: d.idx, val: d.val})
		}
	}
}

func (s *ctxModel) noteSeedRead(i int) {
	s.addCalled(s.growths[i].pos, s.growths[i].cycle, s.growths[i].bit)
	if len(s.frames) == 0 || i >= s.frames[len(s.frames)-1].depth {
		return
	}
	s.addDep(ctxDep{kind: depSeed, idx: i, val: s.growths[i].id})
}

func (s *ctxModel) popFrame() (ctxFrame, []ctxDep) {
	f := s.frames[len(s.frames)-1]
	s.frames = s.frames[:len(s.frames)-1]
	return f, f.deps
}

// stored converts frame dependencies to stored ones and reports whether they read a seed or observed
// a lookahead.
func (s *ctxModel) stored(ds []ctxDep) ([]ctxSDep, bool) {
	var out []ctxSDep
	read := false
	for _, d := range ds {
		if d.kind == depObs {
			out = append(out, ctxSDep{kind: depObs, site: int64(d.idx), val: d.val})
			read = true
			continue
		}
		k := s.growths[d.idx].key
		out = append(out, ctxSDep{kind: d.kind, rule: k.rule, min: k.min, val: d.val})
		read = read || d.kind == depSeed
	}
	return out, read
}

func (s *ctxModel) table(pos int64, gp int, create bool) *ctxTable {
	if n := len(s.tables); n > 0 && s.tables[n-1].pos == pos && s.tables[n-1].depth == gp {
		return s.tables[n-1]
	}
	if !create {
		return nil
	}
	t := &ctxTable{pos: pos, depth: gp, heads: map[ctxHead][]*ctxSet{}}
	s.tables = append(s.tables, t)
	return t
}

func valsKey(v []uint64) string { return fmt.Sprint(v) }

// find returns the first result of head h for the key in the table of the growths from gp at pos whose
// dependencies have the values they were stored with in the current context, and its set.
func (s *ctxModel) find(pos int64, gp int, h ctxHead, key int64) (*ctxSlot, *ctxSet) {
	t := s.table(pos, gp, false)
	if t == nil {
		return nil, nil
	}
	s.tableUnits++
next:
	for _, set := range t.heads[h] {
		s.tableUnits++
		var v []uint64
		for _, g := range set.seeds {
			i := s.gammaFind(gp, g)
			if i < 0 {
				continue next
			}
			v = append(v, s.growths[i].id)
		}
		for _, o := range set.obs {
			x := s.obsValue(pos, gp, o)
			if x == obsNone {
				continue next
			}
			v = append(v, x)
		}
		for _, slot := range set.vals[valsKey(v)] {
			s.tableUnits++
			if !h.look {
				s.tableUnits += s.keyCost(slot.key)
			}
			if slot.key == key {
				return slot, set
			}
		}
	}
	return nil, nil
}

func (s *ctxModel) obsValue(pos int64, gp int, site int64) uint64 {
	if slices.Contains(s.guard, site) {
		return obsNone
	}
	s.guard = append(s.guard, site)
	defer func() { s.guard = s.guard[:len(s.guard)-1] }()
	slot, _ := s.find(pos, gp, ctxHead{look: true, id: site, nest: s.nest()}, 0)
	if slot == nil {
		return obsNone
	}
	return slot.outcome
}

func (s *ctxModel) store(pos int64, gp int, h ctxHead, ds []ctxSDep, slot *ctxSlot) {
	var seeds []growKey
	var obs []int64
	var v, ov []uint64
	for _, d := range ds {
		switch d.kind {
		case depSeed:
			seeds, v = append(seeds, growKey{d.rule, d.min}), append(v, d.val)
		case depObs:
			obs, ov = append(obs, d.site), append(ov, d.val)
		}
	}
	v = append(v, ov...)
	t := s.table(pos, gp, true)
	s.tableUnits++
	var set *ctxSet
	for _, x := range t.heads[h] {
		s.tableUnits++
		if slices.Equal(x.seeds, seeds) && slices.Equal(x.obs, obs) {
			set = x
			break
		}
	}
	if set == nil {
		set = &ctxSet{seeds: seeds, obs: obs, vals: map[string][]*ctxSlot{}}
		t.heads[h] = append(t.heads[h], set)
	}
	slot.deps = ds
	k := valsKey(v)
	for i, x := range set.vals[k] {
		s.tableUnits++
		if !h.look {
			s.tableUnits += s.keyCost(x.key)
		}
		if x.key == slot.key {
			set.vals[k][i] = slot
			return
		}
	}
	set.vals[k] = append([]*ctxSlot{slot}, set.vals[k]...)
}

// replayDeps passes the stored dependencies ds of a result reused at pos to the innermost frame, as if
// the evaluation that produced them had run in the current context.
func (s *ctxModel) replayDeps(pos int64, gp int, ds []ctxSDep) {
	if len(s.frames) == 0 || len(ds) == 0 {
		return
	}
	depth := len(s.growths)
	var buf []ctxDep
	for _, d := range ds {
		if d.kind == depObs {
			// The lookahead calls in the current context what the evaluation of its outcome there
			// called.
			buf = append(buf, ctxDep{kind: depObs, idx: int(d.site), d: depth, val: d.val})
			buf = s.replayObs(buf, pos, gp, d.site, depth)
			continue
		}
		if i := s.gammaFind(gp, growKey{d.rule, d.min}); i >= 0 {
			buf = append(buf, ctxDep{kind: d.kind, idx: i, d: depth, val: s.growths[i].id})
		}
	}
	s.mergeDeps(buf)
}

func (s *ctxModel) replayObs(buf []ctxDep, pos int64, gp int, site int64, depth int) []ctxDep {
	if slices.Contains(s.guard, site) {
		return buf
	}
	s.guard = append(s.guard, site)
	defer func() { s.guard = s.guard[:len(s.guard)-1] }()
	slot, set := s.find(pos, gp, ctxHead{look: true, id: site, nest: s.nest()}, 0)
	if slot == nil {
		return buf
	}
	s.addCalled(pos, s.growths[gp].cycle, slot.called)
	for _, k := range set.seeds {
		if i := s.gammaFind(gp, k); i >= 0 {
			buf = append(buf, ctxDep{kind: depShadow, idx: i, d: depth, val: s.growths[i].id})
		}
	}
	for _, o := range set.obs {
		if v := s.obsValue(pos, gp, o); v != obsNone {
			buf = append(buf, ctxDep{kind: depObs, idx: int(o), d: depth, val: v})
			buf = s.replayObs(buf, pos, gp, o, depth)
		}
	}
	return buf
}

// obsOutcome encodes the outcome of a lookahead at pos that matched if ok and examined the input up to
// examined.
func obsOutcome(ok bool, pos, examined int64) uint64 {
	v := uint64(examined-pos) << 1
	if ok {
		v |= 1
	}
	return v
}

// The conformance operations that install growths and lookaheads (design 065).
const (
	CtxGrowOp      = "test.grow"
	CtxReseedOp    = "test.reseed"
	CtxUngrowOp    = "test.ungrow"
	CtxLookBeginOp = "test.lookBegin"
	CtxLookEndOp   = "test.lookEnd"
)

// allowsCtx reports whether a call of a ctx operation or of a conformance operation of the growths
// meets its precondition. Calls nest as the call protocol nests them: a frame or a lookahead ends
// before the one that encloses it, and a growth ends after every frame that began inside it.
func (m *Model) allowsCtx(o *code.Op, args []any) bool {
	s := &m.ctx
	switch o.Name {
	case "ctx.ok", "ctx.value", "ctx.end", "ctx.errs", "ctx.far", "ctx.expected", "ctx.examined", "ctx.before":
		r := ctxRes(args[0])
		return r != nil && !r.dead
	case "ctx.lookup":
		c := args[0].(*CtxState)
		return c.ctx && !c.pushed
	case "ctx.push":
		return !args[0].(*CtxState).pushed
	case "ctx.pop":
		c := args[0].(*CtxState)
		return c.pushed && c.popped < 0 && len(s.frames) == c.frame
	case "ctx.keep":
		// The result of a leader is final only when its growth ends, and the keep that follows grow.end keeps
		// the last result of the growth.
		c, r := args[0].(*CtxState), args[1].(RuleRef)
		if m.ctxRule(r).Leader && (s.grown == nil || s.grownRule != r.Index) {
			return false
		}
		return c.popped == CtxStoreCtx && !c.done
	case "ctx.done":
		c := args[0].(*CtxState)
		return c.popped >= 0 && !c.done
	case "memo.setCalled":
		return len(s.open) > 0
	case "ctx.callsEnd":
		return len(s.open) > 0 && s.open[len(s.open)-1] == args[0].(*CtxState)
	case "grow.memoStep", "grow.isolate", "grow.keepStep", "grow.grew", "grow.adoptStep", "grow.end":
		allowed, _ := m.allowsGrow(o, args)
		return allowed
	case CtxGrowOp, "grow.begin":
		r := args[0].(RuleRef)
		cr, pos := m.ctxRule(r), m.pos()
		if !cr.Leader || cr.Cycle == 0 {
			return false
		}
		if n := len(s.growths); n > 0 && s.growths[n-1].pos == pos && s.growths[n-1].cycle != cr.Cycle {
			return false
		}
		return s.gammaFind(s.gammaAt(pos, cr.Cycle), growKey{r.Index, args[1].(int64)}) < 0
	case "grow.ctx":
		return s.innermost(args[0].(*GrowState))
	case "grow.longer":
		g := args[0].(*GrowState)
		return s.innermost(g) && g.gp == g.gi
	case "grow.adopt":
		g := args[0].(*GrowState)
		return s.innermost(g) && g.gp == g.gi && m.pos() >= g.start && s.longer(g, true, m.pos())
	case CtxReseedOp:
		return len(s.growths) > 0
	case CtxUngrowOp:
		n := len(s.growths)
		return n > 0 && !slices.ContainsFunc(s.frames, func(f ctxFrame) bool { return f.depth >= n })
	case CtxLookBeginOp:
		return args[0].(int64) >= 0
	case CtxLookEndOp:
		return len(s.looks) > 0 && s.looks[len(s.looks)-1].frame == len(s.frames)
	}
	return true
}

// callCtx runs the operations of the component growth and the conformance operations of its cases.
func (m *Model) callCtx(o *code.Op, args []any) ([]any, bool) {
	s := &m.ctx
	s.tableUnits, s.depUnits, s.keyCost = 0, 0, m.keyCost
	switch o.Name {
	case CtxGrowOp:
		r := args[0].(RuleRef)
		pos := m.pos()
		s.serials++
		s.growths = append(s.growths, growthRec{pos: pos, cycle: m.ctxRule(r).Cycle, key: growKey{r.Index, args[1].(int64)},
			bit: m.growthBit(r, args[1].(int64)), num: m.growthNumber(r, args[1].(int64)), id: uint64(args[4].(int64)), serial: s.serials,
			seed: &CtxResult{ok: args[2].(bool), end: args[3].(int64), examined: args[3].(int64), from: pos}})
		if gp := s.gammaAt(pos, m.ctxRule(r).Cycle); gp < len(s.growths)-1 {
			s.nestIn(pos, gp)
		}
		return nil, true
	case "grow.begin":
		r := args[0].(RuleRef)
		pos, cr := m.pos(), m.ctxRule(r)
		s.serials++
		g := &GrowState{gi: len(s.growths), gp: s.gammaAt(pos, cr.Cycle), start: pos, serial: s.serials}
		s.growths = append(s.growths, growthRec{pos: pos, cycle: cr.Cycle, key: growKey{r.Index, args[1].(int64)},
			bit: m.growthBit(r, args[1].(int64)), num: m.growthNumber(r, args[1].(int64)), id: failSeed, serial: g.serial,
			seed: &CtxResult{end: pos, examined: pos, from: pos}})
		if g.gp < g.gi {
			s.nestIn(pos, g.gp)
		}
		return []any{g}, true
	case "grow.memoStep", "grow.isolate", "grow.keepStep", "grow.grew", "grow.adoptStep", "grow.end":
		return m.callGrow(o, args)
	case "grow.ctx":
		g := args[0].(*GrowState)
		return []any{g.gp < g.gi}, true
	case "grow.longer":
		return []any{s.longer(args[0].(*GrowState), args[1].(bool), m.pos())}, true
	case "grow.adopt":
		g := args[0].(*GrowState)
		s.seeds++
		rec := &s.growths[g.gi]
		rec.seed.dead = true
		rec.seed = &CtxResult{ok: true, end: m.pos(), value: args[1], errs: args[2], examined: m.doc.examined, from: m.doc.low}
		rec.id = failSeed + s.seeds
		m.regs[exec.Pos] = g.start
		return nil, true
	case CtxReseedOp:
		g := &s.growths[len(s.growths)-1]
		g.seed = &CtxResult{ok: args[0].(bool), end: args[1].(int64), examined: args[1].(int64), from: g.pos}
		g.id = uint64(args[2].(int64))
		return nil, true
	case CtxUngrowOp:
		i := len(s.growths) - 1
		if n := len(s.tables); n > 0 && s.tables[n-1].pos == s.growths[i].pos && s.tables[n-1].depth == i {
			s.tables = s.tables[:n-1]
		}
		s.growths = s.growths[:i]
		return nil, true
	case CtxLookBeginOp:
		pos := m.pos()
		if n := len(s.frames); n > 0 {
			f := s.frames[n-1]
			if g := len(s.growths); f.pos == pos && f.gp < g && s.growths[g-1].pos == pos && s.growths[g-1].cycle == s.growths[f.gp].cycle {
				examined := m.doc.examined
				if m.cfg.Document {
					m.doc.examined = pos
				}
				s.frames = append(s.frames, ctxFrame{pos: pos, gp: f.gp, depth: len(s.growths)})
				s.looks = append(s.looks, lookRec{site: args[0].(int64), examined: examined, frame: len(s.frames), called: s.calls.set})
				s.calls.set = 0
				return nil, true
			}
		}
		s.looks = append(s.looks, lookRec{site: -1, frame: len(s.frames)})
		return nil, true
	case CtxLookEndOp:
		l := s.looks[len(s.looks)-1]
		s.looks = s.looks[:len(s.looks)-1]
		if l.site < 0 {
			return nil, true
		}
		f, ds := s.popFrame()
		called := s.calls.set
		s.calls.set |= l.called
		examined := f.pos
		if m.cfg.Document {
			examined = m.doc.examined
			m.doc.examined = max(l.examined, m.doc.examined)
		}
		if !slices.ContainsFunc(ds, func(d ctxDep) bool { return d.kind == depSeed }) {
			s.mergeDeps(ds)
			return nil, true
		}
		val := obsOutcome(args[0].(bool), f.pos, examined)
		sd, _ := s.stored(ds)
		s.store(f.pos, f.gp, ctxHead{look: true, id: l.site, nest: s.nest()}, sd, &ctxSlot{outcome: val, called: called})
		out := []ctxDep{{kind: depObs, idx: int(l.site), d: f.depth, val: val}}
		for _, d := range ds {
			if d.kind == depSeed {
				d = ctxDep{kind: depShadow, idx: d.idx, d: f.depth, val: d.val}
			}
			out = append(out, d)
		}
		s.mergeDeps(out)
		return nil, true
	case "ctx.enter":
		r := args[0].(RuleRef)
		c := &CtxState{popped: -1}
		cr := m.ctxRule(r)
		if cr.Cycle == 0 || len(s.growths) == 0 {
			return []any{c, nil}, true
		}
		gp := s.gammaAt(m.pos(), cr.Cycle)
		c.gp = gp
		if gp == len(s.growths) {
			return []any{c, nil}, true
		}
		if cr.Leader {
			if i := s.gammaFind(gp, growKey{r.Index, args[1].(int64)}); i >= 0 {
				s.noteSeedRead(i)
				return []any{c, s.growths[i].seed}, true
			}
		}
		c.ctx = true
		c.present = s.present(gp)
		c.framed = true
		return []any{c, nil}, true
	case "ctx.found":
		return []any{ctxRes(args[0]) != nil}, true
	case "ctx.ok":
		return []any{ctxRes(args[0]).ok}, true
	case "ctx.value":
		return []any{ctxRes(args[0]).value}, true
	case "ctx.end":
		return []any{ctxRes(args[0]).end}, true
	case "ctx.errs":
		// A list of no errors has no identity of its own: the model returns the null handle for it.
		if l, _ := ctxRes(args[0]).errs.(*ErrList); l != nil && l.n > 0 {
			return []any{l}, true
		}
		return []any{nil}, true
	case "ctx.far":
		return []any{ctxRes(args[0]).far}, true
	case "ctx.expected":
		return []any{ctxRes(args[0]).kept}, true
	case "ctx.examined":
		return []any{ctxRes(args[0]).examined}, true
	case "ctx.before":
		return []any{ctxRes(args[0]).from < args[1].(int64)}, true
	case "ctx.allows":
		c, e := args[0].(*CtxState), args[1].(*Entry)
		return []any{!c.ctx || c.present&presentWide == 0 && c.present&e.called == 0}, true
	case "ctx.active":
		return []any{args[0].(*CtxState).ctx}, true
	case "ctx.lookup":
		c := args[0].(*CtxState)
		if !c.framed {
			return []any{nil}, true
		}
		r := args[1].(RuleRef)
		pos := m.pos()
		slot, _ := s.find(pos, c.gp, ctxHead{id: r.Index, min: args[2].(int64), nest: s.nest()}, args[3].(int64))
		if slot == nil || slot.res.silent && !m.silent() {
			return []any{nil}, true
		}
		s.addCalled(pos, m.ctxRule(r).Cycle, slot.called)
		s.replayDeps(pos, c.gp, slot.deps)
		return []any{slot.res}, true
	case "ctx.push":
		c := args[0].(*CtxState)
		c.pushed = true
		if c.framed {
			s.frames = append(s.frames, ctxFrame{pos: m.pos(), gp: c.gp, depth: len(s.growths)})
		}
		c.frame = len(s.frames)
		return nil, true
	case "ctx.pop":
		c := args[0].(*CtxState)
		c.popped = m.ctxPop(c)
		return []any{c.popped}, true
	case "ctx.storeMemo":
		return []any{CtxStoreMemo}, true
	case "ctx.storeCtx":
		return []any{CtxStoreCtx}, true
	case "ctx.callsBegin":
		c, r := args[0].(*CtxState), args[1].(RuleRef)
		c.outer = s.calls
		if cycle := m.ctxRule(r).Cycle; cycle != 0 {
			s.calls = callSet{set: m.growthBit(r, args[2].(int64)), pos: m.pos(), cycle: cycle}
		}
		s.open = append(s.open, c)
		return nil, true
	case "memo.setCalled":
		e := args[0].(*Entry)
		e.called = 0
		if m.ctxRule(args[1].(RuleRef)).Cycle != 0 {
			e.called = s.calls.set
		}
		return nil, true
	case "ctx.callsEnd":
		if m.ctxRule(args[1].(RuleRef)).Cycle != 0 {
			own := s.calls
			s.calls = args[0].(*CtxState).outer
			s.addCalled(own.pos, own.cycle, own.set)
		}
		s.open = s.open[:len(s.open)-1]
		return nil, true
	case "ctx.replayCalls":
		s.addCalled(m.pos(), m.ctxRule(args[0].(RuleRef)).Cycle, args[1].(*Entry).called)
		return nil, true
	case "ctx.keep":
		c, r := args[0].(*CtxState), args[1].(RuleRef)
		if m.ctxRule(r).Leader {
			// The result of a leader is a copy of the last result of its growth, with the expectations the call
			// kept: a result does not change.
			res := new(CtxResult)
			*res = *s.grown
			res.far, res.kept = args[10].(int64), args[11].(*ExpKept)
			s.grown = nil
			s.store(args[2].(int64), c.gp, ctxHead{id: r.Index, min: args[3].(int64), nest: s.nest()}, c.sd,
				&ctxSlot{res: res, key: args[4].(int64), called: s.calls.set})
			return nil, true
		}
		res := &CtxResult{ok: args[5].(bool), end: args[6].(int64), silent: args[7].(bool), value: args[8], errs: args[9],
			far: args[10].(int64), kept: args[11].(*ExpKept), examined: m.doc.examined, from: m.doc.low}
		s.store(args[2].(int64), c.gp, ctxHead{id: r.Index, min: args[3].(int64), nest: s.nest()}, c.sd,
			&ctxSlot{res: res, key: args[4].(int64), called: s.calls.set})
		return nil, true
	case "ctx.done":
		c := args[0].(*CtxState)
		c.done = true
		if c.framed {
			s.mergeDeps(c.ds)
		}
		return nil, true
	}
	return nil, false
}

// innermost reports whether g is the innermost growth in progress.
func (s *ctxModel) innermost(g *GrowState) bool {
	return g.gi == len(s.growths)-1 && s.growths[g.gi].serial == g.serial
}

// longer reports whether a step of the growth g with success ok that ends at pos matched more than its
// seed.
func (s *ctxModel) longer(g *GrowState, ok bool, pos int64) bool {
	seed := s.growths[g.gi].seed
	return ok && (!seed.ok || pos > seed.end)
}

func (m *Model) ctxPop(c *CtxState) int64 {
	if !c.ctx {
		return CtxStoreMemo
	}
	if !c.framed {
		return CtxStoreNowhere
	}
	_, c.ds = m.ctx.popFrame()
	sd, read := m.ctx.stored(c.ds)
	if !read && c.present&presentWide == 0 {
		return CtxStoreMemo
	}
	c.sd = sd
	return CtxStoreCtx
}

// clone returns a copy of s that operations change apart from s.
func (s *ctxModel) clone() ctxModel {
	c := ctxModel{growths: slices.Clone(s.growths), looks: slices.Clone(s.looks), calls: s.calls, open: slices.Clone(s.open), guard: slices.Clone(s.guard), keyCost: s.keyCost,
		serials: s.serials, seeds: s.seeds, grown: s.grown, grownRule: s.grownRule}
	for _, f := range s.frames {
		f.deps = slices.Clone(f.deps)
		c.frames = append(c.frames, f)
	}
	for _, t := range s.tables {
		u := &ctxTable{pos: t.pos, depth: t.depth, heads: map[ctxHead][]*ctxSet{}, canon: maps.Clone(t.canon), nests: maps.Clone(t.nests)}
		for h, sets := range t.heads {
			for _, set := range sets {
				x := &ctxSet{seeds: set.seeds, obs: set.obs, vals: map[string][]*ctxSlot{}}
				for k, slots := range set.vals {
					for _, slot := range slots {
						y := *slot
						x.vals[k] = append(x.vals[k], &y)
					}
				}
				u.heads[h] = append(u.heads[h], x)
			}
		}
		c.tables = append(c.tables, u)
	}
	return c
}

// ctxQuantity returns the cost quantity name of a call of the ctx operation o with args, in the state
// before the call, and false for another operation: it runs the call on a copy of the state.
func (m *Model) ctxQuantity(name string, o *code.Op, args []any) (int64, bool) {
	if o == nil {
		return 0, false
	}
	switch o.Name {
	case "grow.begin":
		if name != exec.QTable {
			return 0, false
		}
		saved := m.ctx
		m.ctx = saved.clone()
		defer func() { m.ctx = saved }()
		m.callCtx(o, args)
		return m.ctx.tableUnits, true
	case "ctx.lookup", "ctx.keep", "ctx.pop", "ctx.done":
	default:
		return 0, false
	}
	saved := m.ctx
	m.ctx = saved.clone()
	defer func() { m.ctx = saved }()
	cs := *args[0].(*CtxState)
	a := slices.Clone(args)
	a[0] = &cs
	if o.Name == "ctx.pop" && cs.framed {
		// The dependencies that the frame recorded are converted for the store.
		return int64(len(m.ctx.frames[len(m.ctx.frames)-1].deps)), name == exec.QDeps
	}
	m.callCtx(o, a)
	switch name {
	case exec.QTable:
		return m.ctx.tableUnits, true
	case exec.QDeps:
		if o.Name == "ctx.keep" {
			// The dependencies that ctx.pop ended are converted for the store.
			return int64(len(cs.ds)), true
		}
		return m.ctx.depUnits, true
	}
	return 0, false
}

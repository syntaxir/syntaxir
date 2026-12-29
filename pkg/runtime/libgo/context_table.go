package libgo

import (
	"encoding/binary"

	"syntaxir.dev/sxir/pkg/runtime/value/impl"
)

// The tables of the dependency memo of left recursion: the dependencies that evaluations in a
// context record, the context tables that keep their results by the values of those dependencies,
// and the lookup of a result there. The engine and the generated parsers share them;
// context_memo.go in each package describes the memo and holds the rest of it. Each step of their
// work calls spendMemo, which each package provides.

// failSeed is the identity of the failure that every growth starts from.
const failSeed uint64 = 1

// depKind is the kind of a dependency.
type depKind uint8

const (
	depSeed   depKind = iota // read the seed of gamma[idx], with identity val
	depObs                   // the lookahead site idx had the outcome val in the context of depth d
	depShadow                // a seed read by a lookahead that an observation at depth d stands for
)

// dep is a dependency recorded in a frame. gamma[:d] is the context of an observation; a frame
// whose context is shorter cannot check it and takes the seeds that its shadows name instead.
type dep struct {
	kind depKind
	idx  int32
	d    int32
	val  uint64
}

// depFrame records the dependencies of an evaluation at pos in the context gamma[:depth], whose
// growths at pos are gamma[gp:depth]. Its dependencies are deps[base:] while it is the innermost
// frame.
type depFrame struct {
	pos, gp, depth, base int
}

// The kinds of memoized evaluations in a context table.
const (
	ctxCall = iota
	ctxStep
	ctxLook
)

// ctxSet is the dependencies of one shape that results of a head have: the seeds they read and the
// lookaheads they observed. vals finds a result by the values of those dependencies.
type ctxSet struct {
	seeds []growKey
	obs   []int32
	vals  map[valsKey]*ctxSlot
	// wide holds the results of a set of more than maxCtxDeps dependencies.
	wide map[wideKey]*ctxSlot
}

// maxCtxDeps is the number of dependency values that a valsKey holds; a set with more dependencies
// keys its results by a wideKey.
const maxCtxDeps = 6

// valsKey is the values of the dependencies of a result, in the order of its set.
type valsKey struct {
	n uint8
	v [maxCtxDeps]uint64
}

// wideKey is the values of the dependencies of a result of a set of more than maxCtxDeps: the first
// maxCtxDeps in k and the others in rest, eight little-endian bytes each.
type wideKey struct {
	k    valsKey
	rest string
}

// add appends the value v of the next dependency to the key k, or to rest once k is full.
func (k *valsKey) add(v uint64, rest []byte) []byte {
	if k.n < maxCtxDeps {
		k.v[k.n] = v
		k.n++
		return rest
	}
	return binary.LittleEndian.AppendUint64(rest, v)
}

// first returns the first result of the set with the dependency values k and rest.
func (s *ctxSet) first(k valsKey, rest []byte) *ctxSlot {
	if len(rest) == 0 {
		return s.vals[k]
	}
	return s.wide[wideKey{k, string(rest)}]
}

// setFirst makes x the first result of the set with the dependency values k and rest, and returns
// the bytes that a key of rest takes beyond the valsKey that ctxSlotBytes counts.
func (s *ctxSet) setFirst(k valsKey, rest []byte, x *ctxSlot) uint64 {
	if len(rest) == 0 {
		s.vals[k] = x
		return 0
	}
	if s.wide == nil {
		s.wide = map[wideKey]*ctxSlot{}
	}
	s.wide[wideKey{k, string(rest)}] = x
	return wideKeyBytes + uint64(len(rest))
}

// ctxTable is the context table of the growths of one cycle at a position: what the calls and
// growth steps there memoized while such a growth is in progress. It is dropped when the first of
// those growths ends.
type ctxTable struct {
	pos   int
	depth int // the index in gamma of the first of the growths
	heads map[ctxHeadKey]*[]*ctxSet
	jumps map[jumpKey][]jumpRec
	canon map[canonKey]canonRec
	// nests holds the identities of the sequences of growths of the table, from 1 (nestIn).
	nests map[nestKey]nestID
	// bytes counts the storage the table has taken, for the memory limit (heldBytes). It goes with
	// the table when the table is dropped.
	bytes uint64
}

// pushFrame starts recording the dependencies of an evaluation at pos, in the context of the
// growths gamma[gp:] there.
func (p *Parser) pushFrame(pos, gp int) {
	p.frames = append(p.frames, depFrame{pos: pos, gp: gp, depth: len(p.gamma), base: len(p.deps)})
}

// popFrame ends the innermost frame and returns its dependencies, valid until the next push.
func (p *Parser) popFrame() (depFrame, []dep) {
	f := p.frames[len(p.frames)-1]
	p.frames = p.frames[:len(p.frames)-1]
	ds := p.deps[f.base:]
	p.deps = p.deps[:f.base]
	return f, ds
}

// addDep adds d to the innermost frame unless it holds it already.
func (p *Parser) addDep(d dep) {
	f := &p.frames[len(p.frames)-1]
	for i := f.base; i < len(p.deps); i++ {
		x := &p.deps[i]
		if x.kind == d.kind && x.idx == d.idx && (d.kind != depObs || x.d == d.d) {
			return
		}
	}
	p.spendMemo()
	p.deps = append(p.deps, d)
}

// mergeDeps passes the dependencies of a finished evaluation to the innermost frame: the seeds of
// its context, and the observations made in the same context. A shadow becomes a seed read when
// the frame cannot check the observation it belongs to.
func (p *Parser) mergeDeps(ds []dep) {
	if len(p.frames) == 0 {
		return
	}
	depth := int32(p.frames[len(p.frames)-1].depth)
	for _, d := range ds {
		switch d.kind {
		case depSeed:
			if d.idx < depth {
				p.addDep(d)
			}
		case depObs:
			if d.d == depth {
				p.addDep(d)
			}
		case depShadow:
			if d.d == depth {
				p.addDep(d)
			} else if d.idx < depth {
				p.addDep(dep{kind: depSeed, idx: d.idx, val: d.val})
			}
		}
	}
}

// growthSet is a set of growths of one cycle: the bits of its growths (growRec.growthBit), which are
// below maxGrowthBits.
type growthSet = uint32

// callSet is the called set of the memoized call in progress: the growths of the cycle whose leader
// its evaluation called at pos, the start of the call, itself or through the calls and the answers it
// took there, in lookaheads and in alternatives that failed too. The result of the call is the same
// in a context that has none of these growths, so its memo entry keeps the set (callsBegin,
// callsEnd). It is that of the innermost call of a rule of a cycle, as no other rule is on a path
// from one call of a cycle to another at a position. Outside every such call cycle is 0, and
// nothing is added.
type callSet struct {
	set        growthSet
	pos, cycle int32
}

// callsBegin starts the called set of a memoized call of a rule of the cycle at the position, num being
// the number of the growth that the call starts or reads (growthNumber) if the rule is a leader, and
// returns the called set of the enclosing call.
func (p *Parser) callsBegin(cycle, num int32, leader bool) callSet {
	outer := p.calls
	p.calls = callSet{pos: int32(p.Pos), cycle: cycle}
	if leader && num < maxGrowthBits {
		p.calls.set = 1 << num
	}
	return outer
}

// callsEnd ends the called set of a call and makes that of the enclosing call, outer, the current one,
// with what the call called if both start at one position and are of one cycle.
func (p *Parser) callsEnd(outer callSet) {
	own := p.calls
	p.calls = outer
	p.addCalled(int(own.pos), own.cycle, own.set)
}

// addCalled adds the growths s, which an evaluation of a rule of the cycle at pos called, to the called
// set of the call in progress, if that call is of the cycle and starts there.
func (p *Parser) addCalled(pos int, cycle int32, s growthSet) {
	if p.calls.pos == int32(pos) && p.calls.cycle == cycle {
		p.calls.set |= s
	}
}

// table returns the context table of the growths gamma[gp:] at pos, creating it if create is set,
// or nil.
func (p *Parser) table(pos, gp int, create bool) *ctxTable {
	if n := len(p.ctxs); n > 0 && p.ctxs[n-1].pos == pos && p.ctxs[n-1].depth == gp {
		return p.ctxs[n-1]
	}
	if !create {
		return nil
	}
	t := &ctxTable{pos: pos, depth: gp, heads: map[ctxHeadKey]*[]*ctxSet{}, bytes: ctxTableBytes}
	p.ctxs = append(p.ctxs, t)
	return t
}

// ctxFind looks up a result of head h in the context table of the growths gamma[gp:] at pos for
// the current context.
func (p *Parser) ctxFind(pos, gp int, h ctxHeadKey, env []any) *ctxSlot {
	s, _ := p.ctxFindSet(pos, gp, h, env)
	return s
}

func equalGrowKeys(a, b []growKey) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func equalSites(a, b []int32) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// reusable reports whether a memoized result evaluated inside a lookahead (silent) can be used by
// a call in the current kind of context, as for memo entries: a result computed outside a
// lookahead answers every call, and one computed inside a lookahead, which recorded no
// expectations, only calls inside one. The errors that a result recovered differ between the two
// kinds of context only in messages and positions, and a lookahead discards them at its end.
func (p *Parser) reusable(silent bool) bool {
	return !silent || p.Silent > 0
}

// sdep is a stored dependency: a seed (or shadow) by the leader's key, or an observation by site.
type sdep struct {
	kind depKind
	rule int32
	min  int32
	ms   missingBit
	site int32
	val  uint64
}

type ctxHeadKey struct {
	kind    uint8
	id, min int32
	ms      missingBit
	nest    nestID
}

type growKey struct {
	ms        missingBit
	rule, min int32
}

type jumpKey struct {
	nest nestID // of the growth
	seed uint64
}

// nestID is the identity of the sequence of growths of a context, from the first one inwards, each a
// leader at a binding level (growKey), among the contexts of one table. The results that a table keeps
// belong to one sequence, not to the set of its growths: a result kept while g grew in h answers
// nothing while h grows in g. So what the evaluation of a call counts does not depend on whether
// another call grew the same leaders in another order before. The sequence of the first growth
// alone is 0.
type nestID = uint32

// nestKey is a sequence of growths: the identity of all but the last one, and the last one.
type nestKey struct {
	outer nestID
	g     growKey
}

// nestIn gives the innermost growth, which begins in the context of the growths gamma[gp:] at pos, the
// identity of the sequence that it ends: that of an earlier growth of the table with the same sequence.
func (p *Parser) nestIn(pos, gp int) {
	i := len(p.gamma) - 1
	k := nestKey{outer: p.gamma[i-1].nest, g: p.gamma[i].gkey()}
	if p.ctxMut(ctxMutNestAlone) {
		k.outer = 0
	}
	t := p.table(pos, gp, true)
	p.spendMemo()
	if p.ctxMut(ctxMutNestSet) {
		p.gamma[i].nest = nestID(p.present(gp))
		return
	}
	id, ok := t.nests[k]
	if !ok {
		if t.nests == nil {
			t.nests = map[nestKey]nestID{}
		}
		id = nestID(len(t.nests)) + 1
		t.nests[k] = id
		t.bytes += nestBytes
	}
	p.gamma[i].nest = id
}

// nest returns the identity of the sequence of growths of the current context, whose last one is the
// innermost growth.
func (p *Parser) nest() nestID { return p.gamma[len(p.gamma)-1].nest }

// gammaAt returns the index of the first growth of the cycle at pos that the innermost growths
// there are (len(gamma) if the innermost growth is not one).
//
// Only these growths matter to a call of a rule of the cycle at pos. A call at pos inside the growth
// of a leader at pos is reached from the leader through calls at pos, so the leader reaches the
// rule and a seed the call reads is of a leader that the rule reaches: the leaders whose seeds the
// call can read are on the rule's cycle. Growths at pos are nested in an order of their cycles,
// since a growth inside the growth of a leader of another cycle at pos cannot reach that leader:
// the growths of the rule's cycle at pos are consecutive, and if the innermost growth at pos is of
// another cycle, there is none.
func (p *Parser) gammaAt(pos int, cycle int32) int {
	i := len(p.gamma)
	for i > 0 && p.gamma[i-1].at() == pos && p.gamma[i-1].cycle == cycle {
		i--
	}
	return i
}

// gammaFind returns the index of the growth of the leader with key k, from gp on, or -1. A leader
// that grows is read whatever the values of the variables (they are not part of the key).
func (p *Parser) gammaFind(gp int, k growKey) int {
	for i := len(p.gamma) - 1; i >= gp; i-- {
		if p.gamma[i].gkey() == k {
			return i
		}
	}
	return -1
}

// presentWide is the present set of a context with a growth that has no bit, one numbered
// maxGrowthBits or more in its cycle. No set of bits has it, as their bits are below maxGrowthBits. A
// memo entry holds a set of bits, so a result in such a context goes to the table of the context
// even if it read no seed (ctxPop), and no memo entry answers a call there.
const presentWide presentSet = 1 << maxGrowthBits

// growthBit returns the bit of the growth in present sets, or 0 if it has none: the bit 1<<num of
// the growths numbered below maxGrowthBits in its cycle (growthNumber). This is the one place that
// derives a growth's bit.
func (g *growRec) growthBit() presentSet {
	if g.num >= maxGrowthBits {
		return 0
	}
	return 1 << g.num
}

// present returns the present set of the context gamma[gp:]: the bits of its growths, or
// presentWide if a growth has no bit.
func (p *Parser) present(gp int) presentSet {
	var m presentSet
	for i := gp; i < len(p.gamma); i++ {
		b := p.gamma[i].growthBit()
		if b == 0 {
			return presentWide
		}
		m |= b
	}
	return m
}

// dropTable drops the context table of the growth at gamma[i] if that growth is the first at its
// position.
func (p *Parser) dropTable(i int) {
	if n := len(p.ctxs); n > 0 && p.ctxs[n-1].pos == p.gamma[i].at() && p.ctxs[n-1].depth == i {
		p.ctxs = p.ctxs[:n-1]
	}
}

// The checks of the dependency memo that the engine's tests break one at a time (Parser.ctxMut, and
// Tuning.MemoMut in the engine). The Go library breaks none.
const (
	ctxMutIgnoreSeeds      = 1 + iota // a reuse does not compare the identities of the seeds read
	ctxMutIgnoreObs                   // a reuse does not check observations
	ctxMutIgnoreCalled                // a result in the memo table is reused whatever its called set
	ctxMutNoCanonical                 // equal step results get the same identity without comparing them
	ctxMutKeepSeedResults             // a Document keeps the results that read a seed for later parses
	ctxMutJumpAnySeed                 // a jump uses observations whose outcomes read the growing seed
	ctxMutStaleReplay                 // a reuse replays the seeds its observations read where they were made
	ctxMutNoReplayObs                 // a reuse passes on only the seeds its observations read where they were made
	ctxMutCapDeps                     // a result with more than maxCtxDeps dependencies is not stored
	ctxMutNarrowPresent               // a context with a growth that has no bit records nothing
	ctxMutNarrowOutcome               // a lookahead whose examined range needs more than a word is not stored
	ctxMutStrictMissing               // a parse with missing-token insertion keeps no result in a context
	ctxMutStoreInserts                // rules that insert tokens keep their results in contexts too
	ctxMutNestAlone                   // the identity of a sequence of growths names only its last growth
	ctxMutNestSet                     // the identity of a sequence of growths is the set of its growths
	ctxMutNoReplayLookup              // a reused result of a lookup passes no dependencies to the enclosing call
	ctxMutNoStepMemo                  // a growth in a context takes no memoized step or jump and evaluates the body
	ctxMutKeepInPlace                 // the keep of a leader's result changes the result that grow.end returned
	ctxMutNoJumpReplayDeps            // a jump passes on none of the dependencies of its steps
	ctxMutNoJumpMergeExp              // a jump passes on none of the expectations of its steps
	ctxMutNoStepReplayDeps            // a memoized step passes on none of its dependencies
	ctxMutNoStepMergeExp              // a memoized step passes on none of its expectations
	ctxMutNoJumpSeedRead              // a jump does not count as a read of the seed of the growth
	ctxMutNoStepSeedRead              // a memoized step does not count as a read of the seed of the growth
	ctxMutStaleCalled                 // a reuse adds no called set of the outcomes that its observations have now
)

// The values of an observation other than outcomes (obsOutcome).
const (
	obsNone    uint64 = 1 << 63       // no outcome is memoized
	obsIgnored uint64 = 1<<63 | 1<<62 // every outcome under ctxMutIgnoreObs
	// obsWide tags the identity that intern gives an outcome whose examined range does not fit in
	// the bits of a word.
	obsWide uint64 = 1<<63 | 1<<60
)

// intern returns the identity of the outcome key: obsWide with a number from 1 that no other key has
// while a growth is in progress. It appears only in the context tables and dependencies of growths in
// progress, so the parser forgets the identities and numbers again from 1 when the last growth ends
// (the end of growth). Like the chunks of the allocators, an entry is charged to the memory used
// when it is made (useMem) and is not given back when it is forgotten: the charge is bounded by the
// compute units of the lookaheads whose outcomes make the keys.
func (p *Parser) intern(key []byte) uint64 {
	if v, ok := p.interned[string(key)]; ok {
		return v
	}
	if p.interned == nil {
		p.interned = map[string]uint64{}
	}
	p.spendMemo()
	p.internSeq++
	v := obsWide | p.internSeq
	p.interned[string(key)] = v
	p.useMem(internBytes + uint64(len(key)))
	return v
}

// stored converts frame dependencies to stored ones and reports whether they include a seed read
// or an observation.
func (p *Parser) stored(ds []dep) ([]sdep, bool) {
	if len(ds) == 0 {
		return nil, false
	}
	out := make([]sdep, 0, len(ds))
	ctx := false
	for _, d := range ds {
		p.spendMemo()
		switch d.kind {
		case depSeed, depShadow:
			k := p.gamma[d.idx].gkey()
			out = append(out, sdep{kind: d.kind, rule: k.rule, min: k.min, ms: k.ms, val: d.val})
			ctx = ctx || d.kind == depSeed
		case depObs:
			out = append(out, sdep{kind: depObs, site: d.idx, val: d.val})
			ctx = true
		}
	}
	return out, ctx
}

// replayDeps passes the stored dependencies of a reused result at pos to the innermost frame, as if the
// evaluation that produced them had run in the current context gamma[gp:]: the seeds it read with their
// current identities, and each observation with the seeds that its outcome read in the current context
// (replayObs) as well as those it read where it was made. A frame that cannot check an observation
// depends on those seeds instead.
func (p *Parser) replayDeps(pos, gp int, ds []sdep) {
	if len(p.frames) == 0 || len(ds) == 0 {
		return
	}
	depth := int32(len(p.gamma))
	buf := make([]dep, 0, len(ds))
	for _, d := range ds {
		switch d.kind {
		case depSeed, depShadow:
			i := p.gammaFind(gp, growKey{rule: d.rule, min: d.min, ms: d.ms})
			if i < 0 {
				continue
			}
			v := p.gamma[i].id
			if p.ctxMut(ctxMutStaleReplay) {
				v = d.val
			}
			buf = append(buf, dep{kind: d.kind, idx: int32(i), d: depth, val: v})
		case depObs:
			buf = append(buf, dep{kind: depObs, idx: d.site, d: depth, val: d.val})
			if !p.ctxMut(ctxMutStaleReplay) && !p.ctxMut(ctxMutNoReplayObs) {
				buf = p.replayObs(buf, pos, gp, d.site, depth)
			}
		}
	}
	p.mergeDeps(buf)
}

// replayObs appends to buf the shadows of the seeds that the outcome memoized for the lookahead
// site at pos in the current context read, and the observations it depends on with their shadows.
func (p *Parser) replayObs(buf []dep, pos, gp int, site, depth int32) []dep {
	for _, s := range p.obsGuard {
		if s == site {
			return buf
		}
	}
	p.obsGuard = append(p.obsGuard, site)
	defer func() { p.obsGuard = p.obsGuard[:len(p.obsGuard)-1] }()
	s, set := p.ctxFindSet(pos, gp, ctxHeadKey{kind: ctxLook, id: site, nest: p.nest()}, nil)
	if s == nil {
		return buf
	}
	// In this context the lookahead calls what the evaluation of this outcome called, which can be more
	// than what the evaluation that observed it called.
	if !p.ctxMut(ctxMutStaleCalled) {
		p.addCalled(pos, p.gamma[gp].cycle, s.called)
	}
	for _, k := range set.seeds {
		if i := p.gammaFind(gp, growKey{rule: k.rule, min: k.min, ms: k.ms}); i >= 0 {
			buf = append(buf, dep{kind: depShadow, idx: int32(i), d: depth, val: p.gamma[i].id})
		}
	}
	for _, o := range set.obs {
		if v := p.obsValue(pos, gp, o); v != obsNone {
			buf = append(buf, dep{kind: depObs, idx: o, d: depth, val: v})
			buf = p.replayObs(buf, pos, gp, o, depth)
		}
	}
	return buf
}

// obsOutcome encodes the outcome of a lookahead at pos, whose expression matched if ok and examined
// [from, examined): equal values are equal outcomes with equal examined ranges. An outcome whose
// range reaches 2^30 units or more from pos gets an interned identity (obsWide). ok2 is false only
// under the engine's mutant that narrows outcomes (ctxMutNarrowOutcome), for such an outcome.
func (p *Parser) obsOutcome(ok bool, pos, examined, from int) (v uint64, ok2 bool) {
	hi, lo := examined-pos, pos-from
	if hi < 0 || lo < 0 || hi >= 1<<30 || lo >= 1<<30 {
		if p.ctxMut(ctxMutNarrowOutcome) {
			return obsWide, false
		}
		key := make([]byte, 1, 17)
		if ok {
			key[0] = 1
		}
		key = binary.LittleEndian.AppendUint64(key, uint64(hi))
		key = binary.LittleEndian.AppendUint64(key, uint64(lo))
		return p.intern(key), true
	}
	v = uint64(hi)<<1 | uint64(lo)<<31
	if ok {
		v |= 1
	}
	return v, true
}

// obsValue returns the outcome memoized for the lookahead site at pos in the current context
// (obsOutcome), or obsNone.
func (p *Parser) obsValue(pos, gp int, site int32) uint64 {
	if p.ctxMut(ctxMutIgnoreObs) {
		return obsIgnored
	}
	for _, s := range p.obsGuard {
		if s == site {
			return obsNone
		}
	}
	p.obsGuard = append(p.obsGuard, site)
	defer func() { p.obsGuard = p.obsGuard[:len(p.obsGuard)-1] }()
	s := p.ctxFind(pos, gp, ctxHeadKey{kind: ctxLook, id: site, nest: p.nest()}, nil)
	if s == nil {
		return obsNone
	}
	return s.id
}

// obsFree returns the outcome memoized for the lookahead site at pos in the current context, or
// obsNone, and reports whether it was obtained without reading the seed of the growth g, directly
// or through the observations it depends on. Such an outcome is the outcome of the lookahead for
// every seed of g: an evaluation follows the same path, and reads the same seeds, as long as the
// seeds it reads are equal.
func (p *Parser) obsFree(pos, gp int, site int32, g growKey) (uint64, bool) {
	for _, s := range p.obsGuard {
		if s == site {
			return obsNone, false
		}
	}
	p.obsGuard = append(p.obsGuard, site)
	defer func() { p.obsGuard = p.obsGuard[:len(p.obsGuard)-1] }()
	s, set := p.ctxFindSet(pos, gp, ctxHeadKey{kind: ctxLook, id: site, nest: p.nest()}, nil)
	if s == nil {
		return obsNone, false
	}
	for _, k := range set.seeds {
		if k == g {
			return s.id, false
		}
	}
	for _, o := range set.obs {
		if _, free := p.obsFree(pos, gp, o, g); !free {
			return s.id, false
		}
	}
	return s.id, true
}

// ctxFindSet is ctxFind that also returns the set of the result, which lists what it depends on.
func (p *Parser) ctxFindSet(pos, gp int, h ctxHeadKey, env []any) (*ctxSlot, *ctxSet) {
	t := p.table(pos, gp, false)
	if t == nil {
		return nil, nil
	}
	p.spendMemo()
	sets := t.heads[h]
	if sets == nil {
		return nil, nil
	}
next:
	for _, s := range *sets {
		p.spendMemo()
		var k valsKey
		var rest []byte
		for _, g := range s.seeds {
			i := p.gammaFind(gp, g)
			if i < 0 {
				continue next
			}
			v := p.gamma[i].id
			if p.ctxMut(ctxMutIgnoreSeeds) {
				v = 0
			}
			rest = k.add(v, rest)
		}
		for _, o := range s.obs {
			v := p.obsValue(pos, gp, o)
			if v == obsNone {
				continue next
			}
			rest = k.add(v, rest)
		}
		for x := s.first(k, rest); x != nil; x = x.next {
			p.spendMemo()
			if env == nil && x.env == nil || p.memoKeyEqual(x.env, env) {
				return x, s
			}
		}
	}
	return nil, nil
}

// ctxStore stores slot as the result of head h in the context of the growths gamma[gp:] at pos,
// with the stored dependencies ds.
func (p *Parser) ctxStore(pos, gp int, h ctxHeadKey, ds []sdep, slot *ctxSlot) {
	var seeds []growKey
	var obs []int32
	var k valsKey
	var rest []byte
	for _, d := range ds {
		if d.kind == depShadow {
			continue
		}
		if p.ctxMut(ctxMutCapDeps) && len(seeds)+len(obs) == maxCtxDeps {
			return
		}
		if d.kind == depSeed {
			seeds = append(seeds, growKey{rule: d.rule, min: d.min, ms: d.ms})
		} else {
			obs = append(obs, d.site)
		}
	}
	// The values follow the order of the set: seeds first, then observations.
	for _, d := range ds {
		if d.kind == depSeed {
			v := d.val
			if p.ctxMut(ctxMutIgnoreSeeds) {
				v = 0
			}
			rest = k.add(v, rest)
		}
	}
	for _, d := range ds {
		if d.kind == depObs {
			v := d.val
			if p.ctxMut(ctxMutIgnoreObs) {
				v = obsIgnored
			}
			rest = k.add(v, rest)
		}
	}
	t := p.table(pos, gp, true)
	p.spendMemo()
	sets := t.heads[h]
	if sets == nil {
		sets = new([]*ctxSet)
		t.heads[h] = sets
		t.bytes += ctxHeadBytes
	}
	var set *ctxSet
	for _, s := range *sets {
		p.spendMemo()
		if equalGrowKeys(s.seeds, seeds) && equalSites(s.obs, obs) {
			set = s
			break
		}
	}
	if set == nil {
		set = &ctxSet{seeds: seeds, obs: obs, vals: map[valsKey]*ctxSlot{}}
		*sets = append(*sets, set)
		t.bytes += ctxSetBytes + uint64(len(seeds))*growKeyBytes + uint64(len(obs))*4
	}
	slot.deps = ds
	t.bytes += ctxSlotBytes + uint64(len(ds))*sdepBytes + uint64(len(slot.env))*anyBytes + uint64(len(slot.exp))*expIDBytes
	link := set.first(k, rest)
	for x := link; x != nil; x = x.next {
		p.spendMemo()
		if x.env == nil && slot.env == nil || p.memoKeyEqual(x.env, slot.env) {
			// Replace the result in place: the other kind of context (inside or outside a lookahead)
			// evaluated it again.
			nx := x.next
			*x = *slot
			x.next = nx
			return
		}
	}
	slot.next = link
	if added := set.setFirst(k, rest, slot); link == nil {
		t.bytes += added
	}
}

// ctxSlot is a result in a context table: the result, and for a growth step the identity of its
// result and what the step itself recorded (its result is a seed shared by equal results).
type ctxSlot struct {
	e              *ctxRes
	id             uint64 // the identity of a step result; the outcome of a lookahead (obsOutcome)
	far            int
	exp            []ExpID
	examined, from int
	silent         bool
	called         growthSet // the called set of the evaluation (callSet)
	env            []any
	deps           []sdep
	next           *ctxSlot
}

// jumpRec takes a growth from a seed to the seed at the end of a run of steps that read no other
// seed, with what those steps recorded.
type jumpRec struct {
	end            *ctxRes
	id             uint64
	far            int
	exp            []ExpID
	examined, from int
	silent         bool
	called         growthSet // the called set of the steps (callSet)
	deps           []sdep
}

// canonKey keys the canonical results of growth steps (canonicalSeed): the sequence of growths that the
// growth ends and the end of a successful result.
type canonKey struct {
	nest nestID
	end  int
}

// canonRec is a canonical result of a growth step and its identity as a seed.
type canonRec struct {
	e  *ctxRes
	id uint64
}

// runStep is a step of a run of a growth: the seed it started from and what it recorded.
type runStep struct {
	seed           uint64
	far            int
	exp            []ExpID
	examined, from int
	silent         bool
	called         growthSet // the called set of the steps (callSet)
	deps           []sdep
}

// nextSeedID returns a new seed identity.
func (p *Parser) nextSeedID() uint64 {
	p.seedSeq++
	return p.seedSeq + failSeed
}

// canonicalSeed returns the identity of the result e of a step of the innermost growth, at pos in the
// context of the growths gamma[gp:] there: the same as that of an earlier equal result of a growth
// of the same sequence, whose result it then returns instead of e. Only a successful result without
// errors is shared; results are equal when they examined the same range (where the parse compares
// ranges, rangeKept) and sameResult shows them equal.
func (p *Parser) canonicalSeed(pos, gp int, e *ctxRes) (*ctxRes, uint64) {
	id := p.nextSeedID()
	if !e.succeeded() || !e.errFree() {
		return e, id
	}
	t := p.table(pos, gp, true)
	if t.canon == nil {
		t.canon = map[canonKey]canonRec{}
	}
	ck := canonKey{nest: p.nest(), end: e.resultEnd()}
	p.spendMemo()
	if c, ok := t.canon[ck]; ok {
		if p.ctxMut(ctxMutNoCanonical) {
			return c.e, c.id
		}
		budget := 64
		if (!p.rangeKept() || c.e.examinedEnd() == e.examinedEnd() && c.e.examinedFrom() == e.examinedFrom()) && c.e.errFree() && p.sameResult(c.e, e, &budget) {
			return c.e, c.id
		}
	}
	if _, ok := t.canon[ck]; !ok {
		t.bytes += canonBytes
	}
	t.canon[ck] = canonRec{e: e, id: id}
	return e, id
}

// elemsEqual reports whether the elements of a, reached at the distance da, and those of b, reached
// at db, of equal lengths, are equal in order (nodesEqualAt). It walks both lists with cursors, each
// in constant time per element whether the list is flat or chunked, and without the coroutine switch
// of a pulled iterator.
func (p *Parser) elemsEqual(a *valueimpl.Data[valueimpl.Node], da int32, b *valueimpl.Data[valueimpl.Node], db int32, budget *int) bool {
	ca, cb := a.Cursor(), b.Cursor()
	for {
		x, dx, ok := ca.Next()
		if !ok {
			return true
		}
		y, dy, _ := cb.Next()
		if !p.nodesEqualAt(x, da+dx, y, db+dy, budget) {
			return false
		}
	}
}

// nodesEqual reports whether two trees are equal, comparing at most *budget pairs of distinct nodes
// (false beyond: two results that are not shown equal get different identities, which costs only
// reuse). Trees are equal by their values: kinds, resolved positions, text, the terminal and labeled
// flags, elements, whether flat or chunked, and fields; a box node equals only itself. Two values
// that denote the same reference, the same stored node at the same distance, are one value, and the
// comparison does not look inside. A shift object is not a pair: the comparison counts the pair of
// the nodes it denotes. Fresh, which says who may modify a node, is
// no part of its value.
func (p *Parser) nodesEqual(a, b *valueimpl.Node, budget *int) bool {
	return p.nodesEqualAt(a, 0, b, 0, budget)
}

// nodesEqualAt is nodesEqual for the references (a, da) and (b, db).
func (p *Parser) nodesEqualAt(a *valueimpl.Node, da int32, b *valueimpl.Node, db int32, budget *int) bool {
	a, da = valueimpl.Follow(a, da)
	b, db = valueimpl.Follow(b, db)
	if a == b && da == db {
		return true
	}
	if a == nil || b == nil {
		return false
	}
	if *budget--; *budget < 0 {
		return false
	}
	p.spendMemo()
	xa, xb := D(a), D(b)
	// The kinds compare without their layouts: a struct held as values only equals the same struct
	// converted to pairs, whose fields compare by name and value in their order below.
	if xa.Kind().Plain() != xb.Kind().Plain() || xa.Start+da != xb.Start+db || xa.End+da != xb.End+db || xa.Text() != xb.Text() ||
		xa.Terminal() != xb.Terminal() || xa.Labeled() != xb.Labeled() ||
		xa.IsBox() || xb.IsBox() ||
		xa.Len() != xb.Len() || xa.NumFields() != xb.NumFields() {
		return false
	}
	// The elements compare in order, whether each list is flat or chunked: equal lists hold equal
	// elements in either form. A chunked list is read through its cursor, in constant time per
	// element.
	ea, aflat := xa.Flat()
	eb, bflat := xb.Flat()
	if aflat && bflat {
		for i := range ea {
			if !p.nodesEqualAt(ea[i], da, eb[i], db, budget) {
				return false
			}
		}
	} else if !p.elemsEqual(xa, da, xb, db, budget) {
		return false
	}
	for i := range xa.NumFields() {
		fa, fb := xa.FieldAt(i), xb.FieldAt(i)
		if fa.Name != fb.Name {
			return false
		}
		na, aok := fa.Value.(*valueimpl.Node)
		nb, bok := fb.Value.(*valueimpl.Node)
		switch {
		case aok && bok:
			if !p.nodesEqualAt(na, da, nb, db, budget) {
				return false
			}
		case aok || bok:
			return false
		default:
			switch fa.Value.(type) {
			case nil, int, string, bool:
			default:
				return false
			}
			if fa.Value != fb.Value {
				return false
			}
		}
	}
	return true
}

// lookRec is a lookahead in progress: what its end restores (lookMark), its site (-1 for one that
// records nothing), and the examined range from before it.
type lookRec struct {
	mark           lookMark // first, so that the library's empty mark adds no padding
	site           int32
	called         growthSet // the called set of the call around the lookahead before it (callSet)
	examined, from int
}

// noteSeedRead records that the evaluation called the leader of gamma[i] and read its seed.
func (p *Parser) noteSeedRead(i int) {
	p.seedRead(i)
	g := &p.gamma[i]
	p.addCalled(g.at(), g.cycle, growthSet(g.growthBit()))
	if len(p.frames) == 0 || i >= p.frames[len(p.frames)-1].depth {
		return
	}
	p.addDep(dep{kind: depSeed, idx: int32(i), val: p.gamma[i].id})
}

// lookBegin starts a lookahead of the given site. In a context at the current position, the
// lookahead records what it reads, so that a result that depends on it records its outcome instead
// of the seeds it read (lookEnd). A site of -1 is a lookahead that can leave captures or bindings in
// effect after it (check.LookKeepsState): what it reads stays a dependency of the result around it.
func (p *Parser) lookBegin(site int) {
	if n := len(p.frames); n > 0 && site >= 0 {
		f := &p.frames[n-1]
		if g := len(p.gamma); f.pos == p.Pos && f.gp < g && p.gamma[g-1].at() == p.Pos && p.gamma[g-1].cycle == p.gamma[f.gp].cycle {
			// The examined range of the lookahead is part of its observation.
			examined, from := p.examRange()
			p.looks = append(p.looks, lookRec{mark: p.lookMark(), site: int32(site), called: p.calls.set, examined: examined, from: from})
			p.calls.set = 0
			p.setExamRange(p.Pos, p.Pos)
			p.pushFrame(p.Pos, f.gp)
			return
		}
	}
	p.looks = append(p.looks, lookRec{mark: p.lookMark(), site: -1})
}

// lookEnd ends the innermost lookahead, whose expression matched if ok. A lookahead that read a seed
// records its outcome as an observation of its site, keeps the outcome in the table of its context,
// and turns the seeds it read into shadows.
func (p *Parser) lookEnd(ok bool) {
	l := p.looks[len(p.looks)-1]
	p.looks = p.looks[:len(p.looks)-1]
	p.lookRestore(l.mark)
	site := l.site
	if site < 0 {
		return
	}
	f, ds := p.popFrame()
	called := p.calls.set
	p.calls.set |= l.called
	examined, from := p.examRange()
	p.setExamRange(max(l.examined, examined), min(l.from, from))
	read := false
	for _, d := range ds {
		if d.kind == depSeed {
			read = true
			break
		}
	}
	if !read {
		p.mergeDeps(ds)
		return
	}
	if !p.rangeKept() {
		examined, from = f.pos, f.pos
	}
	val, keep := p.obsOutcome(ok, f.pos, examined, from)
	sd, _ := p.stored(ds)
	if keep && p.recordsIn(p.present(f.gp)) {
		p.ctxStore(f.pos, f.gp, ctxHeadKey{kind: ctxLook, id: site, nest: p.nest()}, sd, &ctxSlot{id: val, called: called})
	}
	out := make([]dep, 0, len(ds)+1)
	out = append(out, dep{kind: depObs, idx: site, d: int32(f.depth), val: val})
	for _, d := range ds {
		if d.kind == depSeed {
			out = append(out, dep{kind: depShadow, idx: d.idx, d: int32(f.depth), val: d.val})
		} else {
			out = append(out, d)
		}
	}
	p.mergeDeps(out)
}

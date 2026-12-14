package state

import (
	"fmt"
	"unsafe"

	"syntaxir.dev/sxir/pkg/runtime/value"
	"syntaxir.dev/sxir/pkg/runtime/value/impl"
)

// MemoEntry is a result of the memo table. It holds in 72 bytes what every entry keeps, and refers to
// what only some keep, the record of a Document's edits and, behind it, the rare part, through x:
//
//   - the value and the outcome, the positions of the result, the rule and the binding level of its
//     key, and the values of the rule's variables, the rest of the key;
//   - the expectations at Far, in place when there is one, which every memoized failure of the
//     corpus grammars has (form);
//   - the present set of left recursion, in place when its growths are among the first 16 of their
//     cycles (form);
//   - in memoExt, the edits of a Document that the entry accounts for;
//   - in memoRare, the errors recovered in the call, a set of more than one expectation, and a present
//     set of other growths.
//
// An entry without a record reads each of its fields as zero, and a setter that writes zero to an
// absent record takes none. The records come from the table's chunks (MemoTable.allocExt) and are
// counted with them, or from the heap for an entry that no table allocated. An entry keeps its
// records when it is retired or stored again (clear), so that a table reuses them with it.
type MemoEntry struct {
	Node *valueimpl.Node
	// Next is the next entry at the same position (MemoTable key).
	Next *MemoEntry
	x    *memoExt
	// envp and envN are the values of the rule's variables at the call, the memo key: the pointer to
	// the first element of the key's slice and its length, which keep its array alive and count its
	// bytes as the slice did (EnvKey).
	envp *any
	// exp is the expectation at Far when expAt is expInline.
	exp  ExpID
	envN uint32
	End  int32
	// Examined and From are the end and start of the examined input (detecting a line start may
	// examine the preceding character, so From is the entry's position or the unit before it).
	Examined uint32
	From     int32
	// Far is the farthest failure position of the call; Exps returns the expectations there.
	Far       int32
	Rule, Min int32
	// present is the present set when form has no formWidePresent (Present).
	present uint16
	Ok      bool
	// silent reports that the result was evaluated inside a lookahead. No expectations were
	// recorded, so it is re-evaluated when referenced outside a lookahead.
	silent        bool
	missingSilent bool // insertion-disabled lookahead seed key
	// Growing reports that this is a seed of a left recursion that grows (Parser.gamma).
	Growing bool
	// Positional reports that the result depends on position values (.Start, .End). It cannot
	// be shifted past an edit.
	Positional bool
	// form says where the expectations at Far are (formExps) and whether the present set is in the
	// rare part (formWidePresent).
	form uint8
}

// The bits of MemoEntry.form: where the entry keeps its expectations at Far, and its present set.
const (
	expNone         = 0 // the empty set
	expInline       = 1 // the one expectation MemoEntry.exp
	expRare         = 2 // memoRare.expp and memoRare.expN, of more than one
	formExps        = 3 // the bits that hold one of the above
	formWidePresent = 4 // the present set is memoRare.present, not MemoEntry.present
	formBefore      = 8 // the entry examined the unit before its position: From is its position less one
)

// movesWithInput reports whether the entry stays valid when an edit before it changes the length of the
// text: whether it read no position, which pins it (memo.pin), and recovered no error.
func (e *MemoEntry) movesWithInput() bool {
	return !e.Positional && !e.recovered()
}

// recovered reports whether the entry recovered an error, which any edit before it drops it for: the
// lines and columns of the error depend on the text before it.
func (e *MemoEntry) recovered() bool {
	return !e.Recs().None()
}

// before returns how far before its position the entry examined: 1 if it examined the unit before it,
// and 0 otherwise.
func (e *MemoEntry) before() int {
	return int(e.form&formBefore) >> 3
}

// setBefore records how far before its position the entry examined (memo.examine): n is 1 if it
// examined the unit before it, and 0 otherwise, from which From and before give the position
// (memo.at). An evaluation examines at most the unit before its position, to tell a line start, so any
// other n is an internal error: the position that From and before give would be wrong, and so would
// every edit applied to the entry.
func (e *MemoEntry) setBefore(n int) {
	switch n {
	case 0:
		e.form &^= formBefore
	case 1:
		e.form |= formBefore
	default:
		panic(fmt.Sprintf("sxir: internal error: a memo entry examined %d units before its position", n))
	}
}

// memoExt holds the record of a Document's edits for a memo entry, and the rare part.
type memoExt struct {
	// rare holds the errors, the expectations and the present set when the entry has one of them.
	rare *memoRare
	// shift is how far edits have shifted the entry since its node was stored or last placed at its
	// position (shiftResult).
	shift int32
	// vgen is the number of document edits that the positions (end, examined, from, far, and its
	// slot) and shift account for. A Document applies an edit to most entries only when they are
	// looked up (AdvanceEntry).
	vgen uint32
	// seen is the number of document edits when the entry was last stored, or answered a lookup, in a
	// parse. The entry is current in the parse at Gen edits if seen is Gen; an entry of an earlier text
	// that the parse has not touched is not, and comparisons with it are Document work (keyMatches).
	seen uint32
}

// memoRare holds what few memo entries keep: the errors recovered in the call, recorded again on
// reuse; a set of more than one expectation at Far, recorded again on reuse, as the pointer to its
// first element and its length, which share the array of the kept set (Keep's arena); and the present
// set. The errors are one pointer to an error or to a list, which the top bit of expN tells apart.
type memoRare struct {
	errp unsafe.Pointer // *value.SyntaxError, or *errList if expN&sideErrList != 0
	expp *ExpID
	expN uint32
	// present is the present set of the entry when it has a bit of 16 or more (MemoEntry.Present).
	present uint32
}

// sideErrList is the bit of memoRare.expN that says errp points to an errList. An expectation set
// holds distinct expectations, numbered by int32 (ExpID), so its length never reaches it.
const sideErrList = 1 << 31

// ext returns the record of e's edits, taking one from t (or the heap, if t is nil) if e has none.
func (e *MemoEntry) ext(t *MemoTable) *memoExt {
	if e.x == nil {
		e.x = t.allocExt()
	}
	return e.x
}

// rare returns the rare part of e, taking one from t (or the heap, if t is nil) if e has none.
func (e *MemoEntry) rare(t *MemoTable) *memoRare {
	x := e.ext(t)
	if x.rare == nil {
		x.rare = t.allocRare()
	}
	return x.rare
}

// rareOrNil returns the rare part of e, or nil.
func (e *MemoEntry) rareOrNil() *memoRare {
	if e.x == nil {
		return nil
	}
	return e.x.rare
}

// clear clears e for another result, keeping its records, cleared, for it.
func (e *MemoEntry) clear() {
	x := e.x
	*e = MemoEntry{x: x}
	if x != nil {
		r := x.rare
		*x = memoExt{rare: r}
		if r != nil {
			*r = memoRare{}
		}
	}
}

// reset sets e to v, which has no records, keeping e's records, cleared, for it.
func (e *MemoEntry) reset(v MemoEntry) {
	e.clear()
	x := e.x
	*e = v
	e.x = x
}

// withExt returns e after giving it a record of edits from t if it has none, for AdvanceEntry, which
// writes the edits it applies there.
func (e *MemoEntry) withExt(t *MemoTable) *MemoEntry {
	e.ext(t)
	return e
}

// Vgen returns the number of document edits that the positions of e account for.
func (e *MemoEntry) Vgen() uint32 {
	if e.x == nil {
		return 0
	}
	return e.x.vgen
}

// Seen returns the number of document edits when the entry was last stored or answered a lookup.
func (e *MemoEntry) Seen() uint32 {
	if e.x == nil {
		return 0
	}
	return e.x.seen
}

// shift returns how far edits have shifted the entry since its node was stored or last placed.
func (e *MemoEntry) shift() int32 {
	if e.x == nil {
		return 0
	}
	return e.x.shift
}

// setVgen sets the edits that the positions of e account for to g (a store at g edits).
func (e *MemoEntry) setVgen(t *MemoTable, g uint32) {
	if g != 0 || e.x != nil {
		e.ext(t).vgen = g
	}
}

// setSeen sets the edits when the entry was last stored or answered a lookup to g.
func (e *MemoEntry) setSeen(t *MemoTable, g uint32) {
	if g != 0 || e.x != nil {
		e.ext(t).seen = g
	}
}

// Present returns the present set of e: the set of growths (growRec.growthBit), each a leader at a
// binding level, that were in progress at the position when a result of a rule of a left-recursion
// cycle was evaluated without reading their seeds. The result is reused where the growths in
// progress are among them (CallBegin). Its bits are below 32; one of 16 or more puts it in the rare
// part.
func (e *MemoEntry) Present() uint32 {
	if e.form&formWidePresent != 0 {
		return e.x.rare.present
	}
	return uint32(e.present)
}

// setPresent sets the present set of e to s.
func (e *MemoEntry) setPresent(t *MemoTable, s uint32) {
	if s <= 0xffff {
		e.present = uint16(s)
		if e.form&formWidePresent != 0 {
			e.x.rare.present = 0
			e.form &^= formWidePresent
		}
		return
	}
	e.present = 0
	e.rare(t).present = s
	e.form |= formWidePresent
}

// Recs returns the errors recovered in the call.
func (e *MemoEntry) Recs() recEntry {
	r := e.rareOrNil()
	if r == nil {
		return recEntry{}
	}
	if r.expN&sideErrList != 0 {
		return recEntry{list: (*errList)(r.errp)}
	}
	return recEntry{err: (*value.SyntaxError)(r.errp)}
}

// SetRecs sets the errors recovered in the call to rs, taking the rare part from t if e has none.
func (e *MemoEntry) SetRecs(t *MemoTable, rs recEntry) {
	if rs.err == nil && rs.list == nil && e.rareOrNil() == nil {
		return
	}
	r := e.rare(t)
	r.expN &^= sideErrList
	if rs.list != nil {
		r.errp = unsafe.Pointer(rs.list)
		r.expN |= sideErrList
	} else {
		r.errp = unsafe.Pointer(rs.err)
	}
}

// Exps returns the expectations at Far. The slice of one expectation is e's own field, so a caller
// reads it before e changes (MergeExpected copies it).
func (e *MemoEntry) Exps() []ExpID {
	switch e.form & formExps {
	case expInline:
		return unsafe.Slice(&e.exp, 1)
	case expRare:
		r := e.x.rare
		return unsafe.Slice(r.expp, r.expN&^sideErrList)
	}
	return nil
}

// SetExps sets the expectations at Far to s, taking the rare part from t for a set of more than one
// if e has none.
func (e *MemoEntry) SetExps(t *MemoTable, s []ExpID) {
	if r := e.rareOrNil(); r != nil {
		r.expp, r.expN = nil, r.expN&sideErrList
	}
	e.exp = 0
	e.form &^= formExps
	switch len(s) {
	case 0:
	case 1:
		e.exp = s[0]
		e.form |= expInline
	default:
		r := e.rare(t)
		r.expp, r.expN = unsafe.SliceData(s), r.expN&sideErrList|uint32(len(s))
		e.form |= expRare
	}
}

// EnvKey returns the values of the rule's variables at the call.
func (e *MemoEntry) EnvKey() []any {
	if e.envN != 0 {
		return unsafe.Slice(e.envp, e.envN)
	}
	return nil
}

// SetEnvKey sets the values of the rule's variables at the call to k.
func (e *MemoEntry) SetEnvKey(k []any) {
	e.envp, e.envN = nil, uint32(len(k))
	if len(k) != 0 {
		e.envp = unsafe.SliceData(k)
	}
}

// memoSideSlab allocates the records of a memo table's entries in chunks that double from one record
// up to memoChunkMax, as the entries' chunks do, and counts the bytes the allocator takes for them
// (memoExtChunkBytes, memoRareChunkBytes).
type memoSideSlab[T any] struct {
	free   []T
	chunks int
	bytes  uint64
}

// alloc returns a new record; sizes are the bytes of the chunks of the records.
func (s *memoSideSlab[T]) alloc(sizes *[len(memoChunkBytes)]uint64) *T {
	if len(s.free) == 0 {
		s.free = make([]T, memoChunkEntriesAt(s.chunks))
		s.bytes += sizes[min(s.chunks, len(sizes)-1)]
		s.chunks++
	}
	r := &s.free[0]
	s.free = s.free[1:]
	return r
}

// allocExt returns a new record of edits, from the table's chunks, or from the heap on a nil table.
func (t *MemoTable) allocExt() *memoExt {
	if t == nil {
		return new(memoExt)
	}
	return t.exts.alloc(&memoExtChunkBytes)
}

// allocRare returns a new rare part, from the table's chunks, or from the heap on a nil table.
func (t *MemoTable) allocRare() *memoRare {
	if t == nil {
		return new(memoRare)
	}
	return t.rares.alloc(&memoRareChunkBytes)
}

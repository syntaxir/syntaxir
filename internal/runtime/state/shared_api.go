package state

import (
	"math/bits"
	"unsafe"

	"syntaxir.dev/sxir/internal/runtime/nodes"
	"syntaxir.dev/sxir/pkg/runtime/value"
	valueimpl "syntaxir.dev/sxir/pkg/runtime/value/impl"
)

// The engine's names, for its other packages, of the mechanisms it shares with the library of
// generated parsers (sharedsrc). The shared files use the library's names, most of which are not
// exported.

// RecEntry is an entry of the record of recovered errors, or the errors that a result holds
// (recEntry).
type RecEntry = recEntry

// ErrList is a list of recovered errors that results and the record share (errList).
type ErrList = errList

// ErrEntry returns the entry of the error e.
func ErrEntry(e *value.SyntaxError) RecEntry { return RecEntry{err: e} }

// Len returns the number of errors of the entry.
func (e recEntry) Len() int { return e.len() }

// AppendErrors appends the errors of the entry to dst, in order.
func (e recEntry) AppendErrors(dst []*value.SyntaxError) []*value.SyntaxError {
	return appendRecErrors(dst, []RecEntry{e})
}

// Errors returns the errors of the entry, in order.
func (e recEntry) Errors() []*value.SyntaxError { return e.AppendErrors(nil) }

// List returns the list that the entry is, or nil for an error or no errors.
func (e recEntry) List() *ErrList { return e.list }

// RecoveredErrors returns the recovered errors of the record, in order.
func (p *Parser) RecoveredErrors() []*value.SyntaxError { return p.recoveredErrors() }

// NewErrList returns a list of the errors errs, each an entry of its own, as rec.since makes one. It
// is exported only as a hook for tests in other packages.
func NewErrList(errs []*value.SyntaxError) RecEntry {
	l := &ErrList{entries: make([]RecEntry, len(errs)), n: len(errs)}
	for i, e := range errs {
		l.entries[i] = RecEntry{err: e}
	}
	return RecEntry{list: l}
}

// SpendValue spends n units of value work (spendValue).
func (p *Parser) SpendValue(n int) { p.spendValue(n) }

// CompareText compares two strings bytewise, charging the comparison under a budget (compareText).
func (p *Parser) CompareText(l, r string) int { return p.compareText(l, r) }

// D returns the representation of the node n (nodes.D), under the name the shared files use.
func D(n *valueimpl.Node) *nodes.Data { return nodes.D(n) }

// Diagnosed returns how many entries of Recovered the stream has delivered to its diagnostic
// callback or tail. It is exported only as a hook for tests in other packages.
func (p *Parser) Diagnosed() int { return p.diagnosed }

// SetDiagnosed sets how many entries of Recovered the stream has delivered. It is exported only as a
// hook for tests in other packages.
func (p *Parser) SetDiagnosed(n int) { p.diagnosed = n }

// TracePanic is a panic of the trace function, with the value it panicked with.
type TracePanic = tracePanic

// SetRetained sets the bytes that a Document retains outside the memo table of the parse, which the
// memory check of c counts.
func (c *BudgetControl) SetRetained(n uint64) { c.retained = n }

// SetRelease sets release, the release of cached storage that the parse may drop rather than stop
// for memory, or clears it with nil: when the memory count passes the limit, the check calls release
// once, then counts again, and stops only if the count still passes the limit. release lowers the
// count itself, through what it releases (SetRetained). It is safe on a nil receiver.
func (c *BudgetControl) SetRelease(release func()) {
	if c != nil {
		c.release = release
	}
}

// StartFirstCalls sets the rule count of the record of first calls of a parse (FirstCall) and
// whether it records them sparsely, by visited page of positions.
func (t *MemoTable) StartFirstCalls(stride int, sparse bool) { t.stride, t.sparse = stride, sparse }

// SparseFirstCalls reports whether the record of first calls is sparse (StartFirstCalls).
func (t *MemoTable) SparseFirstCalls() bool { return t.sparse }

// FirstCallStorage returns the bytes of the storage of the record of first calls, by capacity,
// whether the parse took it into use or kept it from an earlier one.
func (t *MemoTable) FirstCallStorage() uint64 {
	f := &t.firstCalls
	n := uint64(cap(f.seen))*8 + uint64(cap(f.calls))*uint64(unsafe.Sizeof(seenCalls{})) +
		uint64(cap(f.pages))*uint64(unsafe.Sizeof(seenRulePages{}))
	for _, dir := range f.pages[:cap(f.pages)] {
		n += uint64(cap(dir.pages)) * ptrBytes
	}
	return n + uint64(cap(f.bitPages.chunks))*ptrBytes + uint64(len(f.bitPages.chunks))*uint64(unsafe.Sizeof([64][16]uint64{}))
}

// FirstCallRecord returns the (position, rule) pairs that the record of first calls holds, the
// number of its sparse page directories, and whether each rule is memoized on its first call. It is
// exported only as a hook for tests in other packages.
func (t *MemoTable) FirstCallRecord() (pairs, directories int, eager []bool) {
	f := &t.firstCalls
	for _, x := range f.seen {
		pairs += bits.OnesCount64(x)
	}
	for _, dir := range f.pages {
		for _, page := range dir.pages {
			if page != nil {
				for _, x := range page {
					pairs += bits.OnesCount64(x)
				}
			}
		}
	}
	for _, c := range f.calls {
		eager = append(eager, c.eager)
	}
	return pairs, len(f.pages), eager
}

// Gap returns the gap of the slots of t (memoGap): the slots [gap, gap+gapLen) hold no position.
func (t *MemoTable) Gap() (gap, gapLen int) { return t.gap, t.gapLen }

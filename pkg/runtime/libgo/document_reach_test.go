package libgo

import (
	"fmt"
	"strings"
	"testing"

	sxirruntime "syntaxir.dev/sxir/pkg/runtime"
	sxirinput "syntaxir.dev/sxir/pkg/runtime/input"
	valueimpl "syntaxir.dev/sxir/pkg/runtime/value/impl"
)

// reachMemo is the memo of a running parse at position 0 as these tests use it: the lookups and stores
// are those of rule 1, which only a Document memoizes, under a key of one variable.
type reachMemo struct {
	*Parser
	put func(key any) any
	get func(key any) any
	// replace stores another result under key and reports whether a lookup finds that one then.
	replace func(key any) bool
	entries func() int
	// indexed returns the number of entries in the index of the position, 0 when it has none.
	indexed func() int
	// reach returns the number of assignments that the parse has out of reach.
	reach func() uint64
}

func nodeReachMemo(p *Parser) reachMemo {
	t := &p.memo.memoTable
	return reachMemo{
		Parser: p,
		// An entry is known by its cell.
		put: func(key any) any {
			p.memoStore(1, 0, []any{key}, true, draftAt[*valueimpl.Node](0, nil, true, 0, false))
			return p.memoGet(1, 0, 0, []any{key}, true).c
		},
		get: func(key any) any {
			if e := p.memoGet(1, 0, 0, []any{key}, true); e.found() {
				return e.c
			}
			return nil
		},
		replace: func(key any) bool {
			p.memoStore(1, 0, []any{key}, true, draftAt[*valueimpl.Node](0, nil, true, 1, false))
			e := p.memoGet(1, 0, 0, []any{key}, true)
			return e.found() && e.end() == 1
		},
		entries: func() int { live, _ := t.counts(); return live },
		indexed: func() int { return len(t.index[0]) },
		reach:   func() uint64 { return t.reach },
	}
}

// reachDocument is a Document whose parse runs a function on its memo.
type reachDocument struct {
	*Document
	body func(m reachMemo)
}

func newReachDocument() *reachDocument {
	d := &reachDocument{}
	main := &Rule{Id: 0, Name: "main", Seen: -1}
	main.Body = func(p *Parser, _ int) (*valueimpl.Node, bool) { d.body(nodeReachMemo(p)); return nil, true }
	d.Document = &Document{State: testDocumentState(main, "", sxirinput.CodePoints)}
	return d
}

// run parses with body as the parse.
func (d *reachDocument) run(t *testing.T, body func(m reachMemo)) error {
	t.Helper()
	ran := false
	d.body = func(m reachMemo) { ran = true; body(m) }
	_, err := d.State.parse(parseOptions{maxDepth: defaultMaxDepth})
	if !ran {
		t.Fatalf("the body did not run: %v", err)
	}
	return err
}

// TestDocOnlyLookupPastTheFirstEntries checks that a lookup and a store of a rule that only a Document
// memoizes find the entry of their key however many entries stand before it, by the index of the
// position, whose hashes tell the assignments of equal strings apart.
func TestDocOnlyLookupPastTheFirstEntries(t *testing.T) {
	const n = 3 * memoScan
	err := newReachDocument().run(t, func(m reachMemo) {
		keys, stored := make([]any, n), make([]any, n)
		for i := range keys {
			keys[i] = m.binding("x")
			stored[i] = m.put(keys[i])
		}
		for i, key := range keys {
			if got := m.get(key); got != stored[i] {
				t.Fatalf("key %d of %d: found %v, want the entry stored under it", i, n, got != nil)
			}
		}
		if m.get(m.binding("x")) != nil {
			t.Error("another assignment of the string: found an entry")
		}
		if !m.replace(keys[0]) {
			t.Error("the store under the oldest key did not replace its entry")
		}
		if got, indexed := m.entries(), m.indexed(); got != n || indexed != n {
			t.Errorf("%d entries and %d in the index, want %d", got, indexed, n)
		}
		hashes := map[uint32]bool{}
		for _, key := range keys {
			hashes[(&memoKey{rule: 1, env: []any{key}}).hash()] = true
		}
		if len(hashes) != n {
			t.Errorf("%d hashes of %d assignments", len(hashes), n)
		}
	})
	if err != nil {
		t.Fatal(err)
	}
}

// TestEntriesOutOfReach checks that a parse removes the entries of earlier parses whose keys hold an
// assignment, in front of the first entries and behind them, before it builds an index, and keeps those
// under initial values and values of other types; also with a parse between that stamps assignments and
// stores nothing.
func TestEntriesOutOfReach(t *testing.T) {
	const stale, kept = 2 * memoScan, memoScan + 8
	for _, between := range []bool{false, true} {
		t.Run(fmt.Sprintf("between=%t", between), func(t *testing.T) {
			d := newReachDocument()
			entries := map[any]any{}
			parse := func(body func(m reachMemo)) {
				t.Helper()
				if err := d.run(t, body); err != nil {
					t.Fatal(err)
				}
			}
			parse(func(m reachMemo) {
				// Two entries that no lookup finds again for each that a later parse can find.
				for i := range max(stale, kept) {
					m.put(m.binding("x"))
					if i < kept-1 {
						entries[i] = m.put(i)
					}
				}
				entries["x"] = m.put("x")
			})
			if between {
				parse(func(m reachMemo) {
					for range memoScan {
						m.binding("x")
					}
				})
			}
			parse(func(m reachMemo) {
				own := m.binding("x")
				if m.get(own) != nil {
					t.Fatal("found an entry under an assignment of this parse before a store")
				}
				if got, indexed := m.entries(), m.indexed(); got != kept || indexed != kept {
					t.Fatalf("%d entries and %d in the index after a lookup, want %d", got, indexed, kept)
				}
				for key, e := range entries {
					if m.get(key) != e {
						t.Errorf("the entry under %v is lost", key)
					}
				}
				e := m.put(own)
				if m.get(own) != e {
					t.Error("the entry of this parse is not found")
				}
			})
		})
	}
}

// TestDocumentKeepsNoIndex checks that a parse of a Document leaves no hash index, counts no byte for
// one, and leaves no chunk of slots open.
func TestDocumentKeepsNoIndex(t *testing.T) {
	d := newReachDocument()
	err := d.run(t, func(m reachMemo) {
		for i := range 2 * memoScan {
			m.put(i)
		}
		if m.indexed() == 0 || m.memo.indexBytes == 0 {
			t.Fatal("the parse built no index")
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	m := &d.State.memo
	if m.empty() {
		t.Fatal("the Document keeps no slots")
	}
	if n := len(m.index); n != 0 || m.indexBytes != 0 {
		t.Errorf("the Document keeps %d indexes and counts %d bytes for them", n, m.indexBytes)
	}
	if n := len(m.doc.opened); n != 0 {
		t.Errorf("the Document keeps %d chunks open", n)
	}
}

// TestReachAfterStoppedParse checks the assignments out of reach after a parse that stopped before its
// end: the memo is dropped, and the next parse has every assignment stamped so far out of reach, those of
// the stopped parse included.
func TestReachAfterStoppedParse(t *testing.T) {
	stop := &sxirruntime.LimitError{}
	d := newReachDocument()
	if err := d.run(t, func(m reachMemo) {
		m.put(m.binding("x"))
		m.put("x")
	}); err != nil {
		t.Fatal(err)
	}
	var stamped uint64
	err := d.run(t, func(m reachMemo) {
		m.put(m.binding(strings.Repeat("x", 2)))
		stamped = m.Document.assignments
		panic(fatal{stop})
	})
	if err != stop {
		t.Fatalf("the stopped parse: %v", err)
	}
	before := d.State.assignments
	if before < stamped {
		t.Fatalf("%d assignments stamped, %d in the stopped parse", before, stamped)
	}
	if err := d.run(t, func(m reachMemo) {
		if m.reach() != before {
			t.Errorf("%d assignments out of reach, want %d", m.reach(), before)
		}
		own := m.binding("x")
		m.put("x") // the memo of the stopped parse is empty
		if m.get(own) != nil || m.get("x") == nil || m.entries() != 1 {
			t.Errorf("%d entries, want the one under the initial value", m.entries())
		}
	}); err != nil {
		t.Fatal(err)
	}
}

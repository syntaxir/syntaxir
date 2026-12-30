package libgo

import (
	"strings"
	"testing"

	sxirruntime "syntaxir.dev/sxir/pkg/runtime"
	sxirinput "syntaxir.dev/sxir/pkg/runtime/input"
	valueimpl "syntaxir.dev/sxir/pkg/runtime/value/impl"
)

// reachMemo is the memo of a running parse at position 0, of either form, as these tests use it: the
// lookups and stores are those of rule 1, which only a Document memoizes, under a key of one variable.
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
	m := reachMemoOf(&p.memo.memoTable, func(key []any) memoHit[*valueimpl.Node] { return p.memoGet(1, 0, 0, key, true) },
		func(key []any, d *memoDraft[*valueimpl.Node]) { p.memoStore(1, 0, key, true, d) })
	m.Parser = p
	return m
}

func typedReachMemo(p *TParser) reachMemo {
	m := reachMemoOf(&p.tmemo, func(key []any) memoHit[any] { return p.memoGet(1, 0, 0, key, true) },
		func(key []any, d *memoDraft[any]) { p.memoStore(1, 0, key, true, d) })
	m.Parser = p.Parser
	return m
}

func reachMemoOf[V comparable](t *memoTable[V], get func(key []any) memoHit[V], put func(key []any, d *memoDraft[V])) reachMemo {
	return reachMemo{
		// An entry is known by its cell.
		put: func(key any) any {
			put([]any{key}, draftAt(0, *new(V), true, 0, false))
			return get([]any{key}).c
		},
		get: func(key any) any {
			if e := get([]any{key}); e.found() {
				return e.c
			}
			return nil
		},
		replace: func(key any) bool {
			put([]any{key}, draftAt(0, *new(V), true, 1, false))
			e := get([]any{key})
			return e.found() && e.end() == 1
		},
		entries: func() int { live, _ := t.counts(); return live },
		indexed: func() int { return len(t.index[0]) },
		reach:   func() uint64 { return t.reach },
	}
}

// reachDocument is a Document whose Node and typed parses each run a function on their memo.
type reachDocument struct {
	*Document
	nodes, typed *TRule
	body         func(m reachMemo)
}

func newReachDocument() *reachDocument {
	d := &reachDocument{}
	d.nodes = &TRule{Rule: &Rule{Id: 0, Name: "main", Seen: -1}}
	d.nodes.Rule.Body = func(p *Parser, _ int) (*valueimpl.Node, bool) { d.body(nodeReachMemo(p)); return nil, true }
	d.typed = &TRule{Rule: &Rule{Id: 0, Name: "main", Seen: -1}}
	d.typed.Body = func(p *TParser, _ int) (any, bool) { d.body(typedReachMemo(p)); return nil, true }
	d.Document = &Document{State: testDocumentState(d.nodes.Rule, "", sxirinput.CodePoints)}
	d.typed.Rule.g = d.nodes.Rule.g
	return d
}

// run parses in the form, with body as the parse.
func (d *reachDocument) run(t *testing.T, form string, body func(m reachMemo)) error {
	t.Helper()
	ran := false
	d.body = func(m reachMemo) { ran = true; body(m) }
	o := parseOptions{maxDepth: defaultMaxDepth}
	var err error
	if form == "typed" {
		_, err = TypedDocumentParse(d.Document, d.typed, o, noChunks{}, nil, func(v any) any { return v })
	} else {
		_, err = d.State.parse(o)
	}
	if !ran {
		t.Fatalf("%s parse: the body did not run: %v", form, err)
	}
	return err
}

// TestDocOnlyLookupPastTheFirstEntries checks that a lookup and a store of a rule that only a Document
// memoizes find the entry of their key however many entries stand before it, by the index of the
// position, whose hashes tell the assignments of equal strings apart.
func TestDocOnlyLookupPastTheFirstEntries(t *testing.T) {
	const n = 3 * memoScan
	for _, form := range []string{"Node", "typed"} {
		t.Run(form, func(t *testing.T) {
			err := newReachDocument().run(t, form, func(m reachMemo) {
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
				hashes := map[uint64]bool{}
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
		})
	}
}

// TestEntriesOutOfReach checks that a parse removes the entries of earlier parses whose keys hold an
// assignment, in front of the first entries and behind them, before it builds an index, and keeps those
// under initial values and values of other types; whichever form the parses before had.
func TestEntriesOutOfReach(t *testing.T) {
	const stale, kept = 2 * memoScan, memoScan + 8
	for _, form := range []string{"Node", "typed"} {
		for _, between := range []string{"", "Node", "typed"} {
			t.Run(form+" after "+form+" "+between, func(t *testing.T) {
				d := newReachDocument()
				entries := map[any]any{}
				parse := func(form string, body func(m reachMemo)) {
					t.Helper()
					if err := d.run(t, form, body); err != nil {
						t.Fatal(err)
					}
				}
				parse(form, func(m reachMemo) {
					// Two entries that no lookup finds again for each that a later parse can find.
					for i := range max(stale, kept) {
						m.put(m.binding("x"))
						if i < kept-1 {
							entries[i] = m.put(i)
						}
					}
					entries["x"] = m.put("x")
				})
				if between != "" {
					// The parses of both forms stamp their assignments from one counter.
					parse(between, func(m reachMemo) {
						for range memoScan {
							m.binding("x")
						}
					})
				}
				parse(form, func(m reachMemo) {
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
}

// TestDocumentKeepsNoIndex checks that a parse of a Document, of either form, leaves no hash index, counts no
// byte for one, and leaves no chunk of slots open.
func TestDocumentKeepsNoIndex(t *testing.T) {
	for _, form := range []string{"Node", "typed"} {
		t.Run(form, func(t *testing.T) {
			d := newReachDocument()
			err := d.run(t, form, func(m reachMemo) {
				for i := range 2 * memoScan {
					m.put(i)
				}
				if m.indexed() == 0 {
					t.Fatal("the parse built no index")
				}
			})
			if err != nil {
				t.Fatal(err)
			}
			if form == "typed" {
				checkEndedParse(t, &d.State.typedMemo.(*typedDocumentState).memo)
			} else {
				checkEndedParse(t, &d.State.memo.memoTable)
			}
		})
	}
}

func checkEndedParse[V comparable](t *testing.T, m *memoTable[V]) {
	t.Helper()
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
// end: the memo of its form is dropped, and the other form's memo, which stays, holds only entries of
// assignments that the next parse of that form has out of reach.
func TestReachAfterStoppedParse(t *testing.T) {
	stop := &sxirruntime.LimitError{}
	for _, form := range []string{"Node", "typed"} {
		other := map[string]string{"Node": "typed", "typed": "Node"}[form]
		t.Run(form, func(t *testing.T) {
			d := newReachDocument()
			var stamped uint64
			for _, f := range []string{form, other} {
				if err := d.run(t, f, func(m reachMemo) {
					m.put(m.binding("x"))
					m.put("x")
				}); err != nil {
					t.Fatal(err)
				}
			}
			err := d.run(t, form, func(m reachMemo) {
				m.put(m.binding(strings.Repeat("x", 2)))
				stamped = m.Document.assignments
				panic(fatal{stop})
			})
			if err != stop {
				t.Fatalf("the stopped parse: %v", err)
			}
			for _, f := range []string{form, other} {
				before := d.State.assignments
				if before < stamped {
					t.Fatalf("%d assignments stamped, %d in the stopped parse", before, stamped)
				}
				if err := d.run(t, f, func(m reachMemo) {
					if m.reach() != before {
						t.Errorf("%s parse: %d assignments out of reach, want %d", f, m.reach(), before)
					}
					own := m.binding("x")
					if f == form {
						m.put("x") // the memo of the stopped form is empty
					}
					if m.get(own) != nil || m.get("x") == nil || m.entries() != 1 {
						t.Errorf("%s parse: %d entries, want the one under the initial value", f, m.entries())
					}
				}); err != nil {
					t.Fatal(err)
				}
			}
		})
	}
}

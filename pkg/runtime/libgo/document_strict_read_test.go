package libgo

import (
	"reflect"
	"testing"

	"syntaxir.dev/sxir/pkg/runtime/value/impl"
)

// TestStrictReadsReturnOneValue checks that the reads of a Document's strict memo in a recovery pass
// that reach one stored value return one value for the comparison of growing results, whichever entry
// they read, though the value has more than the 64 pairs that the comparison visits: two reads of one
// entry, and reads of two entries that hold the same value, as those of p and q in p = q. The value
// holds the edits since the strict pass that stored the entries, and the reads leave the entries as
// they were (spec/runtime/documents.md#recovery). A value of its own for each read, the control, is not
// found equal.
func TestStrictReadsReturnOneValue(t *testing.T) {
	const kids = 100
	rules := []*Rule{{Id: 0, Name: "p", strictId: 0}, {Id: 1, Name: "q", strictId: 1}}
	log := []documentEdit{newDocumentEdit(0, 0, 1, 1)} // one unit inserted before the entries
	side := memoSide{ok: true, from: 3, examined: 3 + kids + 1, end: 3 + kids, far: 3}

	p := &Parser{g: &grammar{}, Document: &documentState{}, strictMemo: &memoTable{}, edits: log, gen: 1}
	list := func() *valueimpl.Node {
		elems := make([]*valueimpl.Node, kids)
		for i := range elems {
			at := int32(3 + i)
			elems[i] = p.buildNode(valueimpl.NewData(valueimpl.SeqKind, at, at+1, 0))
		}
		return p.buildNodeElems(valueimpl.NewData(valueimpl.ListKind, 3, 3+kids, 0), elems)
	}
	node := list()
	entries := make([]*memoEntry, len(rules))
	for i := range rules {
		e := p.strictMemo.alloc()
		e.reset(side)
		e.node = node
		p.strictMemo.put(i, 4, 0, nil, e, nil, 8+kids)
		entries[i] = e
	}
	equal := func(a, b *valueimpl.Node) bool {
		budget := 64
		return p.sameResult(&ctxResult{node: a}, &ctxResult{node: b}, &budget)
	}
	var nodes []*valueimpl.Node
	for _, r := range []*Rule{rules[0], rules[0], rules[1]} {
		c, ok := p.strictLookup(r, nil, 4, 0, nil, false)
		if !ok || !p.documentMove(c) || c.end != 4+kids || c.node.Start() != 4 {
			t.Fatalf("the read of %s found %v with the entry %+v", r.Name, ok, c)
		}
		nodes = append(nodes, c.node)
	}
	if !equal(nodes[0], nodes[1]) || !equal(nodes[0], nodes[2]) {
		t.Errorf("the reads that reach one node are not equal: again %v, through the other entry %v", equal(nodes[0], nodes[1]), equal(nodes[0], nodes[2]))
	}
	if equal(nodes[0], p.placeAt(list(), 1)) {
		t.Error("a list of its own is found equal within the pairs of the comparison")
	}
	for i, e := range entries {
		if e.node != node || e.end != side.end || e.vgen() != 0 || e.shift() != 0 {
			t.Errorf("the reads changed the entry of %s: %+v", rules[i].Name, e)
		}
	}

	tp := &TParser{Parser: &Parser{g: &grammar{}, edits: log, gen: 1}, TypedDocument: &typedDocumentState{}}
	tlist := func() *TSeq {
		x := tp.newNodeAt("", 3, 3+kids, nil, false)
		x.Kids = tp.NewVals(kids)
		for i := range x.Kids {
			x.Kids[i] = tp.NewMatch(3+i, 4+i, "a", true)
		}
		return x
	}
	val := tlist()
	tentries := []*tmemoEntry{{val: val, memoSide: side}, {val: val, memoSide: side}}
	tentries[1].rule = 1
	tentries[0].next = tentries[1]
	tp.strictTyped = &typedDocumentState{slots: []*tmemoEntry{4: tentries[0]}}
	tequal := func(a, b any) bool {
		budget := 64
		return tp.valuesEqual(reflect.ValueOf(a), reflect.ValueOf(b), &budget)
	}
	var vals []any
	read := func(q *TParser, r *Rule) {
		c, ok := q.strictLookup(r, nil, 4, 0, nil, false)
		if !ok || !q.typedMove(c) || c.end != 4+kids {
			t.Fatalf("the typed read of %s found %v with the entry %+v", r.Name, ok, c)
		}
		vals = append(vals, c.val)
	}
	read(tp, rules[0])
	read(tp, rules[0])
	read(tp, rules[1])
	for i, v := range vals {
		if v == any(val) || !tequal(vals[0], v) {
			t.Errorf("typed read %d returns %p, the first %p, of the strict value %p", i, v, vals[0], val)
		}
	}
	if tequal(vals[0], tp.tmove(tlist(), 1)) {
		t.Error("a typed list of its own is found equal within the pairs of the comparison")
	}
	for i, e := range tentries {
		if e.val != any(val) || e.end != side.end || e.vgen() != 0 || e.shift() != 0 {
			t.Errorf("the typed reads changed the entry of %s: %+v", rules[i].Name, e)
		}
	}
}

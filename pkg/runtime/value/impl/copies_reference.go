//go:build sxir_reference_document_copies

package valueimpl

import "unsafe"

// Copies is the reference form of the shifts of a Document (record 082, the reference control of
// R230): where the default build places a reused value under a shift, a build with the tag
// sxir_reference_document_copies copies it with every range resolved. One Copies serves one parse,
// keyed by reference, the stored node and the distance, so that a stored node that two reused
// values reach at one distance is copied once: the copies are one object exactly where the default
// build has one reference, and the two builds find the same values equal.
//
// A parse of this build places no shift, so the values it copies hold none, and a copy holds none
// either: what a copy reaches at a distance of 0 is the stored node itself, as in the default build,
// and what it reaches at another distance is a copy.
type Copies struct {
	copies map[Ref[Node]]*Node
}

// Bytes returns the bytes of the keys and values of the map of the copies, as a memory limit counts
// a map.
func (c *Copies) Bytes() uint64 {
	return uint64(len(c.copies)) * uint64(unsafe.Sizeof(Ref[Node]{})+unsafe.Sizeof((*Node)(nil)))
}

// A CopyHost allocates the storage of copies from a parse and counts their work: Node returns a
// node of the data, Slots a list of n element slots, Fields an empty field list with capacity n,
// and Step counts one step of the Document's work.
type CopyHost struct {
	Node   func(Data[Node]) *Node
	Slots  func(n int) []*Node
	Fields func(n int) Fields
	Step   func()
}

// At returns the value of a slot that holds x, reached at the distance d, with every range
// resolved: x itself, or its target, at a distance of 0, and otherwise the copy of the reference,
// made once per parse. Each node it copies costs a step, and one for each element and field.
func (c *Copies) At(x *Node, d int32, h *CopyHost) *Node {
	t, d := Follow(x, d)
	if t == nil || d == 0 {
		return t
	}
	key := Ref[Node]{Node: t, Dist: d}
	if n, ok := c.copies[key]; ok {
		return n
	}
	if c.copies == nil {
		c.copies = map[Ref[Node]]*Node{}
	}
	h.Step()
	src := &t.d
	n := h.Node(Data[Node]{kind: src.kind, Start: src.Start + d, End: src.End + d, flags: src.flags &^ (payloadMask | flagValues)})
	// The copy is known before its slots are filled, so that a graph that reaches the node again
	// reaches the copy.
	c.copies[key] = n
	switch src.form() {
	case formText:
		n.d.SetText(src.Text())
	case formBox:
		n.d.setPayload(formBox, src.payload(), 0, 0)
	case formElems, formChunked:
		k := src.Len()
		elems := h.Slots(k)
		for i, r := range src.All() {
			h.Step()
			elems[i] = c.At(r.Node, r.Dist+d, h)
		}
		if src.form() == formChunked {
			n.d.SetChunked(NewChunked(elems))
		} else {
			n.d.SetElems(elems)
		}
	}
	if src.flags&flagValues != 0 {
		vs := make([]any, 0, src.n)
		for _, v := range src.values() {
			h.Step()
			if x, ok := v.(*Node); ok && x != nil {
				v = c.At(x, d, h)
			}
			vs = append(vs, v)
		}
		n.d = n.d.WithValues(vs)
	} else if sf := src.fields(); sf != nil {
		fs := h.Fields(len(sf))
		for _, f := range sf {
			h.Step()
			if v, ok := f.Value.(*Node); ok && v != nil {
				f.Value = c.At(v, d, h)
			}
			fs = append(fs, f)
		}
		n.d.SetFields(fs)
	}
	return n
}

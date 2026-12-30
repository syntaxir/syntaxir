package libgo

import (
	"fmt"
	"sync"
	"sync/atomic"
	"unsafe"

	sxirruntime "syntaxir.dev/sxir/pkg/runtime"
	sxirinput "syntaxir.dev/sxir/pkg/runtime/input"
	sxirvalue "syntaxir.dev/sxir/pkg/runtime/value"
	"syntaxir.dev/sxir/pkg/runtime/value/impl"
)

// The typed library, appended to generated parsers made with sxir gen -types. It parses like the
// library in lib.go, but builds the values of the grammar's types directly, as Go values,
// instead of Node trees: the value of an expression is an any holding a pointer to a struct
// type, *TMatch (a string node), *TError (an error value), *TMissing (a missing value), an int, string or
// bool, nil,
// or a *TSeq: a tuple node, a list node, or a tuple or list value. Values other than
// nodes need no carrier, as they do in Node trees. Every step mirrors lib.go, so the result is
// that of converting the Node tree that Parse returns.
//
// TParser embeds the parser and redefines the methods that handle values; the generated
// methods of the typed rules (trules) run on it.

// TNode is a node whose Value has type T: a string node (TNode[string]) holds the text a
// literal, a character class, ., a #atomic or _ matched, and a tuple or list node holds its
// elements. A node of a statically unknown value is a TNode[any] whose Value is a string, or a
// []any of the elements of a tuple or list.
//
// TNode is for generated parsers; not a stable API.
type TNode[T any] struct {
	Value T
	sxirinput.Span
}

func (n *TNode[T]) TSpan() (int, int)       { return n.Range() }
func (n *TNode[T]) TSetSpan(start, end int) { n.Span = tspan(start, end) }

// tspan returns the span [start, end). Positions fit in int32: the input limit is 2^31−1 position units
// (LimitInput), so the conversion never truncates.
func tspan(start, end int) sxirinput.Span {
	return sxirinput.Span{Start: int32(start), End: int32(end)}
}

// TValue is a TNode without its range: the nodes of a parser generated with spanless-values. Its
// Value comes first, as TNode's does, so that a *TNode[T] seen as a *TValue[T] (TView) is the node of
// the same value without the range that its cell keeps.
//
// TValue is for generated parsers; not a stable API.
type TValue[T any] struct {
	Value T
}

// TView returns the node n without its range, which is n's own first field.
//
// TView is for generated parsers; not a stable API.
func TView[T any](n *TNode[T]) *TValue[T] { return (*TValue[T])(unsafe.Pointer(n)) }

// TErrorValue is the data of the input that error recovery (#recover) skipped: its range and the
// message. The types package of a parser declares the type of the same fields that users see
// (Error), so TPub hands out a TErrorValue as that type.
//
// TErrorValue is for generated parsers; not a stable API.
type TErrorValue struct {
	sxirinput.Span
	Message string
}

func (e *TErrorValue) TSpan() (int, int)       { return e.Range() }
func (e *TErrorValue) TSetSpan(start, end int) { e.Span = tspan(start, end) }

// TMissingValue is the data of a literal that #missing inserted: its empty range, the text it inserts
// (expected) and the message of the syntax error of the insertion. The types package of a parser of a
// grammar with #missing declares the type of the same fields that users see (Missing), so TPub hands
// out a TMissingValue as that type.
//
// TMissingValue is for generated parsers; not a stable API.
type TMissingValue struct {
	sxirinput.Span
	Expected string
	Message  string
}

func (m *TMissingValue) TSpan() (int, int)       { return m.Range() }
func (m *TMissingValue) TSetSpan(start, end int) { m.Span = tspan(start, end) }

// TMatch is a match cell: a string node while the parse works on it, its text, its range, whether
// it is marked (see Data.Fresh), the index of its named node type (TRegisterNodeType; 0 for a plain
// string node) and its published node. Match cells are scratch of the parse: an ordinary parse takes
// them from an arena of the pooled parser, which the next parse reuses. The result never holds a
// cell. Publication (TPubIn, TMatchAs, TPubMatch) hands the result a copy of the cell's node, made
// on the first publication from the per-parse storage of the generated code (TPubStore) and
// remembered in the cell, so a match handed to the result twice is one value there. The positions
// are 32 bits: the input of every parse is at most 2^31-1 units.
//
// TMatch is for generated parsers; not a stable API.
type TMatch struct {
	Value      string
	start, end int32
	fresh      bool
	Nt         uint16
	pub        *TNode[string] // the published node, nil until the first publication
}

func (m *TMatch) TSpan() (int, int) { return int(m.start), int(m.end) }

// TSetSpan sets the range of m, and of its published node if it has one, so that the order of
// publication and the end of the rule that made m does not matter.
//
// The published node may be one that an earlier result holds: a cell of a typed Document's memo entry
// keeps its node from parse to parse. The library therefore respans only the values that a rule made
// (the structs it records in Created and the sequences of ActionHull), never a match cell after its
// rule returned; a change that respans cells must first give such a cell a node of its own.
func (m *TMatch) TSetSpan(start, end int) {
	m.start, m.end = int32(start), int32(end)
	if m.pub != nil {
		m.pub.Start, m.pub.End = m.start, m.end
	}
}

// span returns the range of m.
func (m *TMatch) span() sxirinput.Span { return sxirinput.Span{Start: m.start, End: m.end} }

// TMatchV is TMatch without a range: the match cell of a parser whose values have none and whose
// actions never read the range of a string node (spanless-values). Its range reads as empty. Its
// published node is a TValue[string], or, for a parser with Ranged hooks, the view of a TNode[string]
// with an empty range.
//
// TMatchV is for generated parsers; not a stable API.
type TMatchV struct {
	TValue[string]
	fresh bool
	Nt    uint16
	pub   *TValue[string]
}

// TPubStore is the storage of the nodes that publication hands to the result of a parse: the
// generated code's chunks of the parse (tslabs), under the storage settings of its struct values.
//
// TPubStore is for generated parsers; not a stable API.
type TPubStore interface {
	TAllocMatch() *TNode[string]
	TAllocMatchValue() *TValue[string]
}

// publish returns the node of m that the result holds, made from the storage a (a TPubStore, or nil
// for a node allocated by itself) on the first publication.
func (m *TMatch) publish(a any) *TNode[string] {
	if m.pub == nil {
		var n *TNode[string]
		if s, ok := a.(TPubStore); ok {
			n = s.TAllocMatch()
		} else {
			n = new(TNode[string])
		}
		*n = TNode[string]{m.Value, m.span()}
		m.pub = n
	}
	return m.pub
}

// publish returns the node of m that the result holds (see TMatch.publish): for Ranged hooks, the
// view of a node with an empty range.
func (m *TMatchV) publish(a any, ranged bool) *TValue[string] {
	if m.pub == nil {
		s, _ := a.(TPubStore)
		if ranged {
			var n *TNode[string]
			if s != nil {
				n = s.TAllocMatch()
			} else {
				n = new(TNode[string])
			}
			*n = TNode[string]{Value: m.Value}
			m.pub = TView(n)
		} else {
			var n *TValue[string]
			if s != nil {
				n = s.TAllocMatchValue()
			} else {
				n = new(TValue[string])
			}
			*n = m.TValue
			m.pub = n
		}
	}
	return m.pub
}

// tnodeType is a registered named node type: its name, and pub, which returns the public form of
// a value x of the type with the generated code's chunks a (a *tslabs, or nil).
type tnodeType struct {
	name string
	pub  func(a any, x TVal) any
}

// tnodeTypes holds the registered named node types of all grammars by their index (nt) in TMatch
// and TSeq; index 0 is no named node type. Registration copies the table, so readers never
// lock.
var (
	tnodeTypes   atomic.Pointer[[]tnodeType]
	tnodeTypesMu sync.Mutex
)

// TRegisterNodeType registers a named node type of a grammar and returns its index. Types of
// different grammars have different indexes even when their names are the same.
//
// TRegisterNodeType is for generated parsers; not a stable API.
func TRegisterNodeType(name string, pub func(a any, x TVal) any) uint16 {
	tnodeTypesMu.Lock()
	defer tnodeTypesMu.Unlock()
	old := []tnodeType{{}}
	if p := tnodeTypes.Load(); p != nil {
		old = *p
	}
	if len(old) > 1<<16-1 {
		panic("too many named node types")
	}
	types := append(old[:len(old):len(old)], tnodeType{name, pub})
	tnodeTypes.Store(&types)
	return uint16(len(types) - 1)
}

// tnodeTypeOf returns the registered named node type nt (not 0).
func tnodeTypeOf(nt uint16) *tnodeType {
	return &(*tnodeTypes.Load())[nt]
}

// TError is for generated parsers; not a stable API.
type TError struct {
	TErrorValue
	fresh bool
}

// TMissing is a missing value while the typed library handles it, as TError is an error value.
//
// TMissing is for generated parsers; not a stable API.
type TMissing struct {
	TMissingValue
	fresh bool
}

// NewTMissing returns a missing value of the insertion of the literal expected at the position
// start, whose syntax error has the message. own is whether it is the value of its rule or operand line
// (Shaper.Own).
//
// NewTMissing is for generated parsers; not a stable API.
func NewTMissing(start int, expected, message string, own bool) *TMissing {
	return &TMissing{TMissingValue{Span: tspan(start, start), Expected: expected, Message: message}, own}
}

// NewTMissing is the function NewTMissing at the offset start of the parse.
//
// NewTMissing is for generated parsers; not a stable API.
func (p *TParser) NewTMissing(start int, expected, message string, own bool) *TMissing {
	return NewTMissing(p.position(start), expected, message, own)
}

// NewTError returns an error value for the input range [start, end) of positions that recovery
// skipped. own is whether it is the value of its rule or operand line (Shaper.Own).
//
// NewTError is for generated parsers; not a stable API.
func NewTError(start, end int, message string, own bool) *TError {
	return &TError{TErrorValue{Span: tspan(start, end), Message: message}, own}
}

// NewTError is the function NewTError over the offsets [start, end) of the parse.
//
// NewTError is for generated parsers; not a stable API.
func (p *TParser) NewTError(start, end int, message string, own bool) *TError {
	return NewTError(p.position(start), p.position(end), message, own)
}

// TPub returns the public form of a value: *TNode[string] and the types package's *Error and *Missing for TMatch,
// TError and TMissing, a
// *TNode[any] for a tuple or list node and a []any for a tuple or list value, with the public
// forms of their elements.
//
// TPub is for generated parsers; not a stable API.
func TPub(h *TPubHooks, v any) any { return TPubIn(h, nil, v) }

// TPubIn is TPub with the generated code's chunks a (a *tslabs, or nil), which the public forms of
// values of named node types (tnodeType.pub) are made from and remembered in.
//
// TPubIn is for generated parsers; not a stable API.
func TPubIn(h *TPubHooks, a any, v any) any {
	switch x := v.(type) {
	case *TMatch:
		if x.Nt != 0 {
			return tnodeTypeOf(x.Nt).pub(a, x)
		}
		return h.Match(x.publish(a))
	case *TMatchV:
		if x.Nt != 0 {
			return tnodeTypeOf(x.Nt).pub(a, x)
		}
		return h.MatchV(x.publish(a, h.Ranged))
	case *TError:
		return h.Error(&x.TErrorValue)
	case *TMissing:
		return h.Missing(&x.TMissingValue)
	case *TSeq:
		if x.nt != 0 {
			return tnodeTypeOf(x.nt).pub(a, x)
		}
		return tpubElems(h, a, x)
	}
	return v
}

// TPubHooks makes the public forms of the values the typed library builds that the generated
// package defines types for: a string node, an error value, a missing value and a node of a statically
// unknown value are public values of the package's own types, which implement the package's unions.
// Missing is nil for a grammar without #missing, whose parses build no missing value.
// Back is the inverse: it returns the library's form of such a public value, and any other value
// unchanged.
//
// TPubHooks is for generated parsers; not a stable API.
type TPubHooks struct {
	Match  func(*TNode[string]) any
	MatchV func(*TValue[string]) any // a parser without ranges: Match is not called
	NodeV  func(*TValue[any]) any    // a parser without ranges: Node is not called
	// Ranged is set for a parser without ranges in its values whose actions may read the range of a node: every
	// node that it hands out is the TView of a TNode (a cell, or a TNode[any] made for the value), so that TBack
	// can return the node with the range that its cell keeps.
	Ranged  bool
	Error   func(*TErrorValue) any
	Missing func(*TMissingValue) any
	Node    func(*TNode[any]) any
	Back    func(any) any
}

// tpubElems returns the public form of a tuple or list node, or a tuple or list value, x as a
// plain node or value (also for a node of a named node type).
func tpubElems(h *TPubHooks, a any, x *TSeq) any {
	elems := tpubKids(h, a, x)
	if x.Typ == TypeTupleValue || x.Typ == TypeListValue {
		return elems
	}
	if h.NodeV != nil {
		if h.Ranged {
			return h.NodeV(TView(&TNode[any]{elems, x.Span}))
		}
		return h.NodeV(&TValue[any]{elems})
	}
	return h.Node(&TNode[any]{elems, x.Span})
}

// tpubKids returns the public forms of the elements of x.
func tpubKids(h *TPubHooks, a any, x *TSeq) []any {
	elems := make([]any, len(x.Kids))
	for i, k := range x.Kids {
		elems[i] = TPubIn(h, a, k)
	}
	return elems
}

// TPubNode returns the public form of a node of a statically unknown value: a TNode[any], also for
// a node of a named node type, as the node it was converted from.
//
// TPubNode is for generated parsers; not a stable API.
func TPubNode(h *TPubHooks, v any) *TNode[any] { return TPubNodeIn(h, nil, v) }

// TPubNodeIn is TPubNode with the chunks a (see TPubIn).
//
// TPubNodeIn is for generated parsers; not a stable API.
func TPubNodeIn(h *TPubHooks, a any, v any) *TNode[any] {
	switch x := v.(type) {
	case *TMatch:
		return &TNode[any]{x.Value, x.span()}
	case *TMatchV:
		return &TNode[any]{Value: x.Value}
	case *TSeq:
		if x.Typ != TypeTupleValue && x.Typ != TypeListValue {
			return &TNode[any]{tpubKids(h, a, x), x.Span}
		}
	}
	return nil
}

// TPubNodeV is TPubNode for a parser without ranges: the node has none.
//
// TPubNodeV is for generated parsers; not a stable API.
func TPubNodeV(h *TPubHooks, v any) *TValue[any] { return TPubNodeVIn(h, nil, v) }

// TPubNodeVIn is TPubNodeV with the chunks a (see TPubIn).
//
// TPubNodeVIn is for generated parsers; not a stable API.
func TPubNodeVIn(h *TPubHooks, a any, v any) *TValue[any] {
	// node returns the node of value with the range sp as a node without it: the view of a TNode[any] that
	// keeps the range, in a parser whose actions may read the range of a node (TPubHooks.Ranged).
	node := func(value any, sp sxirinput.Span) *TValue[any] {
		if h.Ranged {
			return TView(&TNode[any]{value, sp})
		}
		return &TValue[any]{value}
	}
	switch x := v.(type) {
	case *TMatch:
		return node(x.Value, x.span())
	case *TMatchV:
		return node(x.Value, sxirinput.Span{})
	case *TSeq:
		if x.Typ != TypeTupleValue && x.Typ != TypeListValue {
			return node(tpubKids(h, a, x), x.Span)
		}
	}
	return nil
}

// TMatchAs returns the public form of x, a string node of a named node type whose Go type N is
// struct{ TNode[string] }: N has the layout of TNode[string] (the types package declares it so, and the
// parser package refers to the schema constant of the types package it was generated with, so a parser
// and a types package of different schemas do not compile together), so the public value is x's
// published node, made from the storage a (TPubStore), seen as an N: a value of the named type. A node
// so publishes as one value wherever it appears, as a plain string node does.
//
// TMatchAs is for generated parsers; not a stable API.
func TMatchAs[N any](a any, x *TMatch) *N {
	return (*N)(unsafe.Pointer(x.publish(a)))
}

// TCallState is the state of the memoized part of a rule call that CallMemoBegin saves for CallMemoEnd, which
// its caller holds between them while it runs the body of the rule.
//
// TCallState is for generated parsers; not a stable API.
type TCallState struct {
	start   int
	key     []any
	ctx     ctxCallState
	rec     int
	exp     ExpMark
	missing int
}

// TNodeAs returns n, a string node that the storage of a parse allocated (TPubStore), as the node of a named
// string node type N, which has the layout of TNode[string].
//
// TNodeAs is for generated parsers; not a stable API.
func TNodeAs[N any](n *TNode[string]) *N {
	return (*N)(unsafe.Pointer(n))
}

// TMatchAsV is TMatchAs for the string node of a parser without ranges: N has the layout of
// TValue[string]. In a parser with Ranged hooks every node handed out must be the view of a node that keeps its
// range (TBack casts it back), so a cell without one is given a node with an empty range: the printer
// generates no such cell where an action can reach a range, so this keeps the invariant if it ever happens.
//
// TMatchAsV is for generated parsers; not a stable API.
func TMatchAsV[N any](h *TPubHooks, a any, x *TMatchV) *N {
	return (*N)(unsafe.Pointer(x.publish(a, h.Ranged)))
}

// TMatchView is TMatchAs for a parser whose values have no ranges but whose actions read the range of a
// string node: the cell is a TMatch, and N, which has the layout of TValue[string], is the view of its
// node without the range (TView).
//
// TMatchView is for generated parsers; not a stable API.
func TMatchView[N any](a any, x *TMatch) *N {
	return (*N)(unsafe.Pointer(x.publish(a)))
}

// TPubMatch returns the published node of v, a plain string node, from the storage a (TPubStore).
//
// TPubMatch is for generated parsers; not a stable API.
func TPubMatch(a any, v any) *TNode[string] {
	if x, ok := v.(*TMatch); ok {
		return x.publish(a)
	}
	return nil
}

// TPubMatchV is TPubMatch for a parser without ranges. In a parser with Ranged hooks the node is the view of a
// node that keeps its range (see TMatchAsV).
//
// TPubMatchV is for generated parsers; not a stable API.
func TPubMatchV(h *TPubHooks, a any, v any) *TValue[string] {
	switch x := v.(type) {
	case *TMatchV:
		return x.publish(a, h.Ranged)
	case *TMatch:
		return TView(x.publish(a))
	}
	return nil
}

// TPubError is for generated parsers; not a stable API.
func TPubError(v any) *TErrorValue {
	if x, ok := v.(*TError); ok {
		return &x.TErrorValue
	}
	return nil
}

// TPubMissing is for generated parsers; not a stable API.
func TPubMissing(v any) *TMissingValue {
	if x, ok := v.(*TMissing); ok {
		return &x.TMissingValue
	}
	return nil
}

// budgetControlSetter is implemented by the output values a typed parse hands its budget control to
// (the generated converters).
//
// SetBudgetControl is for generated parsers; not a stable API.
type budgetControlSetter interface{ SetBudgetControl(*BudgetControl) }

// typedDocumentStorage is implemented by the storage of the typed values of a generated parser, for a
// typed Document parse. OwnValues makes it allocate each value that follows by itself.
type typedDocumentStorage interface {
	budgetControlSetter
	OwnValues()
}

// TVal is a node value of the typed library: a value of a struct type, *TMatch,
// *TError, *TMissing or *TSeq.
//
// TVal is for generated parsers; not a stable API.
type TVal interface {
	TSpan() (int, int)
	TSetSpan(start, end int)
	TName() string                  // type name
	TText() (string, bool)          // text of a string node or a recovered value
	TKids() []any                   // children of a CST node
	TField(name string) (any, bool) // field value, and whether the type has the field (structs)
	TStruct() bool                  // a struct type
	TFresh() bool                   // the mark of a node that its rule or operand line owns (valueimpl.Data.Fresh)
	// TSetFresh sets the mark. It writes only a node whose mark changes: a memo entry or an earlier
	// tree, which another goroutine may read, can hold any node without the mark.
	TSetFresh(bool)
}

func (m *TMatch) TName() string {
	if m.Nt != 0 {
		return tnodeTypeOf(m.Nt).name
	}
	return "string"
}
func (m *TMatch) TText() (string, bool)     { return m.Value, true }
func (m *TMatch) TKids() []any              { return nil }
func (m *TMatch) TField(string) (any, bool) { return nil, true }
func (m *TMatch) TStruct() bool             { return false }
func (m *TMatch) TFresh() bool              { return m.fresh }
func (m *TMatch) TSetFresh(f bool) {
	if m.fresh != f {
		m.fresh = f
	}
}
func (m *TMatchV) TName() string {
	if m.Nt != 0 {
		return tnodeTypeOf(m.Nt).name
	}
	return "string"
}
func (m *TMatchV) TText() (string, bool)     { return m.Value, true }
func (m *TMatchV) TKids() []any              { return nil }
func (m *TMatchV) TField(string) (any, bool) { return nil, true }
func (m *TMatchV) TStruct() bool             { return false }
func (m *TMatchV) TFresh() bool              { return m.fresh }
func (m *TMatchV) TSetFresh(f bool) {
	if m.fresh != f {
		m.fresh = f
	}
}
func (m *TMatchV) TSpan() (int, int)    { return 0, 0 }
func (m *TMatchV) TSetSpan(int, int)    {}
func (e *TError) TName() string         { return "error" }
func (e *TError) TText() (string, bool) { return e.Message, true }
func (e *TError) TKids() []any          { return nil }
func (e *TError) TStruct() bool         { return false }
func (e *TError) TFresh() bool          { return e.fresh }
func (e *TError) TSetFresh(f bool) {
	if e.fresh != f {
		e.fresh = f
	}
}
func (e *TError) TField(name string) (any, bool) {
	if name == "message" {
		return e.Message, true
	}
	return nil, true
}

func (m *TMissing) TName() string { return "missing" }

// isTMissing reports whether the node value n is a missing value (node.isMissing).
func isTMissing(n TVal) bool {
	_, ok := n.(*TMissing)
	return ok
}

// TText is the text of the empty range of the insertion, which the value holds as an error value
// holds its message: it is a terminal.
func (m *TMissing) TText() (string, bool) { return "", true }
func (m *TMissing) TKids() []any          { return nil }
func (m *TMissing) TStruct() bool         { return false }
func (m *TMissing) TFresh() bool          { return m.fresh }
func (m *TMissing) TSetFresh(f bool) {
	if m.fresh != f {
		m.fresh = f
	}
}
func (m *TMissing) TField(name string) (any, bool) {
	switch name {
	case "expected":
		return m.Expected, true
	case "message":
		return m.Message, true
	}
	return nil, true
}

// TSeq is a tuple node, a list node, a tuple value (TypeTupleValue) or a list value
// (TypeListValue) of the typed library. A tuple node's fields are its captures. A tuple or list
// node of a named node type has nt, as TMatch does; typ stays "tuple" or "list".
//
// TSeq is for generated parsers; not a stable API.
type TSeq struct {
	sxirinput.Span
	Typ    string
	Kids   []any
	fields []tfield
	fresh  bool
	nt     uint16
}

type tfield struct {
	name string
	val  any
}

func (n *TSeq) TName() string {
	if n.nt != 0 {
		return tnodeTypeOf(n.nt).name
	}
	return n.Typ
}
func (n *TSeq) TSpan() (int, int)       { return n.Range() }
func (n *TSeq) TSetSpan(start, end int) { n.Span = tspan(start, end) }
func (n *TSeq) TText() (string, bool)   { return "", false }
func (n *TSeq) TKids() []any            { return n.Kids }
func (n *TSeq) TStruct() bool           { return false }
func (n *TSeq) TFresh() bool            { return n.fresh }
func (n *TSeq) TSetFresh(f bool) {
	if n.fresh != f {
		n.fresh = f
	}
}
func (n *TSeq) TField(name string) (any, bool) {
	for _, f := range n.fields {
		if f.name == name {
			return f.val, true
		}
	}
	return nil, true
}

func (n *TSeq) set(name string, v any) {
	for i := range n.fields {
		if n.fields[i].name == name {
			n.fields[i].val = v
			return
		}
	}
	n.fields = append(n.fields, tfield{name, v})
}

// tshape is Node.shape for the values of the typed library that are TVal.
func tshape(n TVal) valueimpl.Shape {
	switch x := n.(type) {
	case *TError, *TMissing:
		return valueimpl.ShapeError
	case *TSeq:
		switch x.Typ {
		case "list":
			return valueimpl.ShapeList
		case TypeTupleValue:
			return valueimpl.ShapeTupleValue
		case TypeListValue:
			return valueimpl.ShapeListValue
		}
		return valueimpl.ShapeTuple
	}
	if n.TStruct() {
		return valueimpl.ShapeStruct
	}
	return valueimpl.ShapeString
}

// AsTval returns v as a node value, or nil. Values never hold nil pointers: nil is always the
// untyped nil.
//
// AsTval is for generated parsers; not a stable API.
func AsTval(v any) TVal {
	n, _ := v.(TVal)
	return n
}

// tisNode reports whether n is a node of the value model (a string node, a tuple or list node,
// or an error value) rather than a struct or a list or tuple value; see Node.isNode.
func tisNode(n TVal) bool {
	if t, ok := n.(*TSeq); ok {
		return t.Typ == "tuple" || t.Typ == "list"
	}
	return !n.TStruct()
}

// nodeValue returns the Value of the node n: its text for a string node or an error value, and a
// tuple or list value sharing its elements otherwise (see parser.nodeValue).
func (p *TParser) nodeValue(n TVal) any {
	if text, ok := n.TText(); ok {
		return text
	}
	s, e := n.TSpan()
	typ := TypeTupleValue
	if t, ok := n.(*TSeq); ok && t.Typ == "list" {
		typ = TypeListValue
	}
	return p.newNodeAt(typ, s, e, n.TKids(), false)
}

// --- Rules ---

// RuleSpec is the compact form of the analysis results of a rule, which generated parsers keep as
// static data. Its Id is its position in the table. Scope and Vars index the string lists given to
// NewRules, 0 for none; a nil Value is the zero Shaper. Seen is the Seen field of the Rule plus one, so
// that the zero value is the -1 of a rule whose memoization is not deferred.
//
// For generated parsers; not a stable API.
type RuleSpec struct {
	Name  string
	Value *Shaper
	Flags uint16
	Seen  int32
	Scope uint16
	Vars  uint16
}

// The flags of a RuleSpec set the fields of a Rule of the same names.
const (
	RuleMemo uint16 = 1 << iota
	RuleLeader
	RuleNovalue
	RuleDocMemo
	RuleSplice
	RuleRec
	RulePositional
	RuleMissing
	RuleFreshFrame
	RuleRecovers
	RuleAdoptable
	RuleAdoptableIns
	RuleAnswersDeferred
	RuleAnswersDeferredIns
)

// RuleExtra holds the fields of the Rule with the Id that are rarely set.
//
// For generated parsers; not a stable API.
type RuleExtra struct {
	Id         int
	Where      string
	NodeType   string
	OpNodeType string
	Cycle      int32
}

// NewRules builds the rule table of the specs, with the string lists their Scope and Vars index and
// the rare fields in extras. The entries have the fields of RuleSpec and RuleExtra in their order,
// in types of the caller, so that generated code can write them without field names (go vet
// accepts unkeyed fields only for a type of the same package).
//
// For generated parsers; not a stable API.
func NewRules[S ~struct {
	Name  string
	Value *Shaper
	Flags uint16
	Seen  int32
	Scope uint16
	Vars  uint16
}, E ~struct {
	Id         int
	Where      string
	NodeType   string
	OpNodeType string
	Cycle      int32
}](specs []S, strs [][]string, extras []E) []*Rule {
	table := make([]Rule, len(specs))
	rules := make([]*Rule, len(specs))
	for i, spec := range specs {
		s := RuleSpec(spec)
		r := &table[i]
		rules[i] = r
		r.Id, r.strictId, r.Name, r.Seen = i, i, s.Name, int(s.Seen)-1
		if s.Value != nil {
			r.Value = *s.Value
		}
		r.Memo, r.Leader, r.Novalue = s.Flags&RuleMemo != 0, s.Flags&RuleLeader != 0, s.Flags&RuleNovalue != 0
		r.DocMemo, r.Splice, r.Rec = s.Flags&RuleDocMemo != 0, s.Flags&RuleSplice != 0, s.Flags&RuleRec != 0
		r.Positional, r.Missing, r.FreshFrame = s.Flags&RulePositional != 0, s.Flags&RuleMissing != 0, s.Flags&RuleFreshFrame != 0
		r.Recovers = s.Flags&RuleRecovers != 0
		r.adoptable, r.adoptableIns = s.Flags&RuleAdoptable != 0, s.Flags&RuleAdoptableIns != 0
		r.deferredAnswers, r.deferredAnswersIns = s.Flags&RuleAnswersDeferred != 0, s.Flags&RuleAnswersDeferredIns != 0
		r.Scope, r.Vars = strs[s.Scope], strs[s.Vars]
	}
	for _, extra := range extras {
		e := RuleExtra(extra)
		r := rules[e.Id]
		r.Where, r.NodeType, r.OpNodeType, r.Cycle = e.Where, e.NodeType, e.OpNodeType, e.Cycle
	}
	return rules
}

// NewTRules returns the typed rules that share the analysis results of rules, one for one.
//
// For generated parsers; not a stable API.
func NewTRules(rules []*Rule) []*TRule {
	table := make([]TRule, len(rules))
	trules := make([]*TRule, len(rules))
	for i, r := range rules {
		table[i].Rule = r
		trules[i] = &table[i]
	}
	return trules
}

// TraceTRules returns the traced copies of the typed rules, one for one, as TraceRules does for rules:
// the generated code sets their Body, OperatorsRule and Entry. A copy shares the analysis results
// of its rule (Rule). A typed rule has one traced copy, as a rule has (TraceRules).
//
// TraceTRules is for generated parsers; not a stable API.
func TraceTRules(trules []*TRule) []*TRule {
	table := make([]TRule, len(trules))
	traced := make([]*TRule, len(trules))
	for i, r := range trules {
		if t, ok := tracedCopies.Load(r); ok {
			traced[i] = t.(*TRule)
			continue
		}
		t := &table[i]
		*t = *r
		t.Body, t.OperatorsRule, t.Entry = nil, nil, nil
		tracedCopies.Store(r, t)
		tracedCopies.Store(t, t)
		traced[i] = t
	}
	return traced
}

// forParse returns the typed rule that the parse p runs for r: its traced copy in an observed parse.
func (r *TRule) forParse(p *Parser) *TRule {
	if p.Observation == nil {
		return r
	}
	t, ok := tracedCopies.Load(r)
	if !ok {
		panic("internal error: an observed parse of a rule without a traced copy")
	}
	return t.(*TRule)
}

// TRule is a rule of the typed library: the rule's analysis results and its typed body.
//
// TRule is for generated parsers; not a stable API.
type TRule struct {
	*Rule
	Body          func(p *TParser, min int) (any, bool)
	Action        func(c *TActCtx) (any, any) // as Rule.Action
	OperatorsRule *TOperatorsRule
	// Entry is the generated method that calls the rule as call(r, 0) does (u<id> or s<id>). The
	// generated parser sets it only for the start rules, which TParse runs through it; every other
	// rule is called through the generated methods that name it. A flat rule (one the generator prints
	// as one function) has no body or action and is called only through it.
	Entry func(p *TParser) (any, bool)
	// Nt is the registered index of the named node type the rule's value is converted to
	// (rule.NodeType), or 0.
	Nt uint16
	// OpNt is the registered index of the named node type every operator node of an Operators
	// Rule is converted to (rule.OpNodeType), or 0.
	OpNt uint16
	// ins is the typed rule of the same name in the typed table of the insertion program, which a
	// parse with missing-token insertion enabled runs instead (SetTInsertion, forMissing); nil for a
	// grammar without #missing and in the typed table of the insertion program itself.
	ins *TRule
	// top is the stream body of a typed start rule with a #stream repetition, which the top call of a
	// parse runs (SetTStreamBody, callTop): the stream body itself for the stream body, and nil for a
	// rule without one.
	top *TRule
	// strict is the typed rule of the same name in the typed table of the strict program, which the
	// strict pass of a typed parse runs instead (SetTStrict, forPass); nil for a grammar whose strict
	// pass runs the rules of its program, and in the typed table of the strict program itself.
	strict *TRule
}

// SetTInsertion makes each typed rule of trules run as the typed rule of ins, the typed table of the
// insertion program of their grammar, whose rule its rule runs in the parses with missing-token
// insertion enabled (SetInsertion, which the parser sets up first), in the typed parses of that kind
// (forMissing).
//
// SetTInsertion is for generated parsers; not a stable API.
func SetTInsertion(trules, ins []*TRule) {
	for _, r := range trules {
		v := r.Rule.ins
		if v == nil || v.Id >= len(ins) || ins[v.Id].Rule != v {
			panic(fmt.Sprintf("internal error: the typed insertion table has no rule %s", r.Name))
		}
		r.ins = ins[v.Id]
	}
}

// forMissing returns the typed rule that a parse with the options o runs for r, as Rule.forMissing
// does for a rule: that of the typed table of the insertion program when o enables missing-token
// insertion of a grammar that uses #missing, and r otherwise.
func (r *TRule) forMissing(o parseOptions) *TRule {
	if usedFeatures&featureMissing != 0 && o.missingTokens > 0 && r.ins != nil {
		return r.ins
	}
	return r
}

// TAs returns v as a T, or the zero T (nil) if it is not one.
//
// TAs is for generated parsers; not a stable API.
func TAs[T any](v any) T {
	t, _ := v.(T)
	return t
}

// TPtr and TDeref return the value of a field of a pointer type as a value of the typed library.
//
// TPtr is for generated parsers; not a stable API.
func TPtr[T any](p *T) any {
	if p == nil {
		return nil
	}
	return p
}

// TBack returns the value of a field of an open type (a string node, a tuple or list node, an
// error or missing value, a union, node or any) as a value of the typed library: the inverse of
// TPub, except that a tuple or list node becomes a tuple node and a []any a tuple value.
//
// TBack is for generated parsers; not a stable API.
func TBack(h *TPubHooks, v any) any {
	v = h.Back(v)
	switch x := v.(type) {
	case *TNode[string]:
		if x == nil {
			return nil
		}
		return &TMatch{Value: x.Value, start: int32(x.Start), end: int32(x.End), pub: x}
	case *TValue[string]:
		if x == nil {
			return nil
		}
		if h.Ranged {
			// The node is the view of a cell that keeps its range (TPubHooks.Ranged).
			n := (*TNode[string])(unsafe.Pointer(x))
			return &TMatch{Value: n.Value, start: int32(n.Start), end: int32(n.End), pub: n}
		}
		return &TMatchV{TValue: *x, pub: x}
	case *TErrorValue:
		if x == nil {
			return nil
		}
		return &TError{TErrorValue: *x}
	case *TMissingValue:
		if x == nil {
			return nil
		}
		return &TMissing{TMissingValue: *x}
	case *TValue[any]:
		if x == nil {
			return nil
		}
		if h.Ranged {
			return TBack(h, (*TNode[any])(unsafe.Pointer(x)))
		}
		switch y := x.Value.(type) {
		case string:
			return &TMatchV{TValue: TValue[string]{y}}
		case []any:
			return &TSeq{Typ: "tuple", Kids: tbackAll(h, y)}
		}
		return nil
	case *TNode[any]:
		if x == nil {
			return nil
		}
		switch y := x.Value.(type) {
		case string:
			return &TMatch{Value: y, start: int32(x.Start), end: int32(x.End)}
		case []any:
			return &TSeq{Span: x.Span, Typ: "tuple", Kids: tbackAll(h, y)}
		}
		return nil
	case []any:
		return &TSeq{Typ: TypeTupleValue, Kids: tbackAll(h, x)}
	}
	return v
}

// TKid returns element i of a tuple's elements (nil if there is none).
//
// TKid is for generated parsers; not a stable API.
func TKid(kids []any, i int) any {
	if i < len(kids) {
		return kids[i]
	}
	return nil
}

// tnodeValue returns the Value of a tuple or list node as a tuple or list value.
func tnodeValue(n *TSeq) any {
	typ := TypeTupleValue
	if n.Typ == "list" {
		typ = TypeListValue
	}
	return &TSeq{Span: n.Span, Typ: typ, Kids: n.Kids}
}

func tbackAll(h *TPubHooks, vs []any) []any {
	out := make([]any, len(vs))
	for i, v := range vs {
		out[i] = TBack(h, v)
	}
	return out
}

// TDeref is for generated parsers; not a stable API.
func TDeref[T any](p *T) any {
	if p == nil {
		return nil
	}
	return *p
}

// TListOf returns a list value of kids, for reading a list field of a struct in an action.
//
// TListOf is for generated parsers; not a stable API.
func TListOf(kids []any) any {
	n := &TSeq{Typ: TypeListValue, Kids: kids}
	first := true
	for _, it := range kids {
		t := AsTval(it)
		if t == nil {
			continue
		}
		s, e := t.TSpan()
		if first || int32(s) < n.Start {
			n.Start = int32(s)
		}
		if first || int32(e) > n.End {
			n.End = int32(e)
		}
		first = false
	}
	return n
}

// TParse parses the whole input with the typed rule r, and returns the result converted by conv
// (before the parser's scratch memory, which the result may be in, is cleared). ext holds the
// generated code's chunks.
//
// TParse is for generated parsers; not a stable API.
func TParse[T any](r *TRule, input string, opts []sxirruntime.ParseOption, ext any, conv func(any) T) (T, error) {
	o, err := ResolveOptions(r.g, opts)
	if err != nil {
		var zero T
		return zero, err
	}
	return TParseResolved(r, input, o, ext, conv)
}

// TParseResolved consumes options already applied by the public entry point.
//
// TParseResolved is for generated parsers; not a stable API.
func TParseResolved[T any](r *TRule, input string, o parseOptions, ext any, conv func(any) T) (res T, err error) {
	defer recoverParse(&res, &err)
	o = prepareText(o, input)
	return tparsePrepared(r, input, nil, o, ext, conv)
}

// tparsePrepared is TParseResolved with the options o prepared, for the input string, or the input
// of src if src is not nil (a reader parse), in the passes of the parse (recovery_passes.go).
func tparsePrepared[T any](r *TRule, input string, src *ReaderSource, o parseOptions, ext any, conv func(any) T) (res T, err error) {
	first, recovers := planPasses(r.Rule, o)
	p := acquireTParser()
	defer func() { p.releaseTParser() }() // the parser of the last pass
	p.startTParse(o, ext)
	if target, ok := ext.(budgetControlSetter); ok && o.control.memoryControl() != nil {
		defer target.SetBudgetControl(nil)
	}
	p.keepCheckpoints(r.forPass(o, first), recovers)
	v, err := p.runSource(r, input, src, o, ext, first, nil)
	if strictErr, ok := err.(*sxirvalue.SyntaxError); ok && recovers && !p.stopped {
		p.stopReleased()
		q := acquireTParser()
		values := q.handStrictEntries(p, r.forPass(o, passRecovery).Rule, o)
		resumes := q.resumeAt(p.Parser) >= 0
		keeps := resumes || values
		if keeps {
			q.keepStrictPass(p)
		}
		if src != nil {
			p.moveReaderInput(q.Parser)
		}
		o.control.releasePass()
		if rp, ok := ext.(passReleaser); ok {
			rp.ReleasePass()
		}
		units := p.endPassUnits()
		p.Ext = nil // the scratch stacks lent to ext stay there for the recovery pass
		if keeps {
			// The values of the checkpoint and of the handed entries are in the scratch memory of the
			// strict pass, which the result of the recovery pass holds: it is released with the
			// parser of the last pass.
			defer p.releaseTParser()
		} else {
			p.releaseTParser()
		}
		p = q
		p.startTParse(o, ext)
		p.StrictError = strictErr
		v, err = p.runSource(r, input, src, o, ext, passRecovery, units)
		if _, limit := err.(*missingLimitStop); limit || !p.stopped {
			var ok bool
			if err, ok = passOutcome(strictErr, err); !ok {
				v = nil
			}
		}
	}
	if v == nil {
		return res, err
	}
	o.control.Check()
	res = conv(v)
	o.control.Check()
	return res, err
}

// acquireTParser returns a typed parser for a pass, from tpool when it keeps one.
func acquireTParser() *TParser {
	var p *TParser
	if scratchPools {
		p, _ = tpool.Get().(*TParser)
	}
	if p == nil {
		p = &TParser{Parser: &Parser{}}
	}
	return p
}

// releaseTParser ends the pass of p and returns p to tpool.
func (p *TParser) releaseTParser() {
	if !scratchPools {
		p.Observation.release()
		return
	}
	p.recycle()
	tpool.Put(p)
}

// startTParse sets up p for a pass of a typed parse with the prepared options o and the chunks ext of
// the generated code, which the passes of the parse share.
func (p *TParser) startTParse(o parseOptions, ext any) {
	p.setControl(o.control)
	o.control.attachTypedMemory(p, ext)
	if s, ok := ext.(StackSet); ok && p.stacks != nil {
		s.LendStacks(p.stacks)
	}
	p.stacks = nil
	p.Observation = newObservation(&o.observe, p.Parser, nil)
	if c := o.control.memoryControl(); c != nil {
		if target, ok := ext.(budgetControlSetter); ok {
			target.SetBudgetControl(c)
		}
	}
}

// run parses the whole input, a string, with the typed rule r in a pass of the kind k.
func (p *TParser) run(r *TRule, input string, o parseOptions, ext any, k passKind) (any, error) {
	return p.runSource(r, input, nil, o, ext, k, nil)
}

// runSource parses the whole input with the typed rule r in a pass of the kind k: the string input,
// or the input of src if src is not nil. The recovery pass, which follows a strict pass whose counter
// ended as prev, takes the input of a reader parse that moveReaderInput moved to it, and continues
// the counter (continueUnits).
func (p *TParser) runSource(r *TRule, input string, src *ReaderSource, o parseOptions, ext any, k passKind, prev *passUnits) (v any, err error) {
	p.stopped = false
	p.MaxDepth = o.maxDepth
	p.Ext = ext
	r = r.forPass(o, k)
	p.setGrammar(r.g) // the grammar of the table that the pass runs
	p.Expectations = o.expectations
	switch {
	case p.Document != nil:
		p.useDocumentInput(p.Document)
	case src == nil:
		p.setSource(input, o.unit)
	}
	p.setTracking()
	p.setDeferMemo()
	p.startPass(o, k)
	r = r.forParse(p.Parser)
	p.memo.sparse = p.memo.stride > 64 && sparseInput(p.n, src)
	defer func() {
		if x := recover(); x != nil {
			switch x := x.(type) {
			case fatal:
				v, err, p.stopped = nil, x.err, true
			default:
				panic(x)
			}
		}
	}()
	var ok bool
	if prev != nil {
		p.continueUnits(prev)
	} else {
		p.startUnits(o)
		if c := p.Control.memoryControl(); c != nil {
			c.memoryRise() // the count at the start of the parse
		}
	}
	defer p.reportUnits()
	if src != nil && prev == nil {
		p.setReaderSource(src, o)
	}
	v, ok = p.callTop(r)
	atEnd := ok && p.AtEndOrdinary()
	p.endUnits(!atEnd)
	if p.units.memo != nil {
		p.reportMemo(p.memoLines())
	}
	// Normal completion polls even for a nil typed value. Fatal unwinding
	// returns through the recovery above without replacing its established error.
	p.Control.Check()
	if atEnd {
		if len(p.Recovered) > 0 {
			errors := p.recoveredErrors()
			p.chargeValues(len(errors))
			p.Control.Check()
			return v, sxirvalue.SyntaxErrors(errors)
		}
		return v, nil
	}
	e := p.passError(ok)
	p.Control.Check()
	return nil, e
}

// tpool keeps parsers of the typed library, with their scratch memory, for later parses. What a
// parse returns never refers to that memory: CST nodes, value lists, frames and memo entries are
// consumed by the parse itself (typed values come from the generated code's chunks, ext).
var tpool sync.Pool

// recycle ends the parse's observation and clears the parser for the next parse, keeping of its
// scratch memory what fits the scratch budget (keepBudget): the memo, the arenas, the record of
// first calls, the working stacks, the expectation buffers, the storage of the position index and the
// states of the run sites, in that order.
func (p *TParser) recycle() {
	q := p.Parser
	q.Observation.release()
	b := newKeepBudget()
	memoSlots := keepStack(&b, p.memoSlots, ptrBytes)
	p.memoSlab.reset(&b)
	p.memoSides = memoSides{} // the cleared entries refer to none of its records
	p.nodes.reset(&b)
	p.vals.reset(&b)
	p.cframes.reset(&b)
	p.fields.reset(&b)
	p.matches.reset(&b)
	p.matchesV.reset(&b)
	memo := memoTable{firstCalls: q.memo.firstCalls}
	memo.firstCalls.reset(&b)
	trail := keepStack(&b, p.Trail, uint64(unsafe.Sizeof(tundo{})))
	kids := keepStack(&b, p.KidStack, anyBytes)
	saved := keepStack(&b, p.Saved, anyBytes)
	var stacks any
	if s, ok := p.Ext.(StackSet); ok {
		stacks = s.KeepStacks(&b)
	}
	exp := keepFlat(&b, q.exp, expIDBytes)
	arena := keepFlat(&b, q.arena, expIDBytes)
	idx := q.idx.keep(&b)
	cold := keepRunCold(&b, q.runCold)
	*q = Parser{idx: idx, exp: exp, arena: arena, runCold: cold}
	q.memo = memo
	*p = TParser{Parser: q, Trail: trail, KidStack: kids, Saved: saved, memoSlots: memoSlots,
		nodes: p.nodes, vals: p.vals, cframes: p.cframes, fields: p.fields, memoSlab: p.memoSlab, matches: p.matches, matchesV: p.matchesV, stacks: stacks}
}

// arena allocates values of type T in chunks that are kept from one parse to the next (tpool):
// reset clears what was used and starts again at the first chunk. S sizes the chunks (chunkSizes).
type arena[T any, S chunkSizes] struct {
	chunks [][]T
	ci     int // the chunk in use
	off    int // the next free element in it
	before int // the elements of the chunks before the one in use
	// large counts the elements of the slices allocated on their own (bytes).
	large int
	// own gives every slice storage of its own (TParser.startOwnValues). Such an arena has no chunk.
	own bool
}

// chunkSizes gives the size of an arena's next chunk from the elements of the chunks before it. The size
// depends only on the chunk's place in the arena, so a chunk kept from an earlier parse has the size the
// parse would have given it, and the Memory count of a parse does not depend on what the parser did before.
type chunkSizes interface{ size(before int) int }

// tarena is an arena whose chunks hold tchunk values each.
type tarena[T any] = arena[T, fixedChunks]

// cellArena is an arena of match cells. Its first chunk is nodeChunk cells, and the chunks after it grow
// with the cells before them (chunkLimit): a small parse counts one small chunk, and a large one allocates
// logarithmically many.
type cellArena[T any] = arena[T, growingChunks]

type fixedChunks struct{}

func (fixedChunks) size(int) int { return tchunk }

type growingChunks struct{}

func (growingChunks) size(before int) int { return chunkLimit(nodeChunk, before) }

const tchunk = 512

// slice returns n zero elements (capacity n).
func (a *arena[T, S]) slice(n int) []T {
	if n > tchunk/4 {
		a.large += n
		return make([]T, n)
	}
	if a.ci < len(a.chunks) && a.off+n > len(a.chunks[a.ci]) {
		a.before += len(a.chunks[a.ci])
		a.ci++
		a.off = 0
	}
	if a.ci == len(a.chunks) {
		if a.own {
			a.large += n
			return make([]T, n)
		}
		var s S
		a.chunks = append(a.chunks, make([]T, max(n, s.size(a.before))))
	}
	s := a.chunks[a.ci][a.off : a.off+n : a.off+n]
	a.off += n
	return s
}

func (a *arena[T, S]) one() *T { return &a.slice(1)[0] }

// reset empties the arena for the next parse. It keeps the leading chunks that fit the budget b after
// their directory, decided before any clearing (keepBudget), and clears of them only those the parse reached; the
// other chunks are dropped uncleared.
func (a *arena[T, S]) reset(b *keepBudget) {
	var zero T
	if !b.keep(uint64(cap(a.chunks)) * uint64(unsafe.Sizeof(a.chunks[:0]))) {
		*a = arena[T, S]{}
		return
	}
	k := 0
	for k < len(a.chunks) && b.keep(uint64(len(a.chunks[k]))*uint64(unsafe.Sizeof(zero))) {
		k++
	}
	for _, c := range a.chunks[:min(k, a.ci+1)] {
		clear(c)
	}
	clear(a.chunks[k:cap(a.chunks)])
	a.chunks = a.chunks[:k]
	a.ci, a.off, a.before, a.large = 0, 0, 0, 0
}

// TParser is the parser state of the typed library.
//
// TParser is for generated parsers; not a stable API.
type TParser struct {
	*Parser
	Ext      any    // the generated code's allocation chunks
	Where    string // the rule whose action is being evaluated
	Frame    *TCaptureFrame
	Trail    []tundo
	Created  []TVal // struct values made by the action being evaluated
	KidStack []any
	ac       TActCtx
	Saved    []any
	// tpeaks are the high-water marks of the stacks above, as peaks are of the node parser's.
	tpeaks stackPeaks
	// holder is the storage of the generated parser that holds working stacks beside KidStack, nil if it has none
	// or the parse has no finite Memory limit. heldPeak is the most bytes that they and KidStack have held
	// at one moment (noteHeld).
	holder   THolder
	heldPeak uint64
	// Scratch memory, kept for the next parse (recycle).
	stacks   any // the scratch stacks of the generated parser (StackSet)
	nodes    tarena[TSeq]
	vals     tarena[any]
	fields   tarena[tfield]
	memoSlab tarena[tmemoEntry]
	// memoSides holds the records of the entries of memoSlab (memoSide.x).
	memoSides memoSides
	matches   cellArena[TMatch]  // the match cells: scratch, the result holds their published nodes
	matchesV  cellArena[TMatchV] // the match cells of a parser whose values have no ranges
	memoSlots []*tmemoEntry      // memo entries by position (chains)
	// memoIndexes are the hash indexes of the positions whose chain is longer than a lookup walks
	// (memoScan). They belong to one parse: a typed Document keeps its chains, not its indexes.
	memoIndexes map[int]memoIndex[tmemoEntry]
	// memoIndexBytes counts the bytes of memoIndexes, for the memory limit.
	memoIndexBytes uint64
	// memoGap is the gap of memoSlots, which a typed Document parse takes from the Document with the
	// slots (typedDocumentState); a parse from scratch has none.
	memoGap memoGap
	// strictTyped is the typed memo of the strict pass that the recovery pass of a typed Document reads
	// for the pass-independent rules (strictLookup), or the chains of the typed entries that the strict
	// pass of a batch parse handed to its recovery pass (handStrictEntries), with the slots only; nil in
	// every other parse. strictIndexes are the hash indexes of its long chains, which belong to the
	// pass as memoIndexes do, with their bytes.
	strictTyped      *typedDocumentState
	strictIndexes    map[int]memoIndex[tmemoEntry]
	strictIndexBytes uint64
	// stopped reports that the last run ended with a fatal stop (a limit, the context or the memory
	// count) rather than a result or a syntax error, whatever type the stop's error has.
	stopped bool
	// TypedDocument is set only by typed Document parses (TypedDocumentParse).
	TypedDocument *typedDocumentState
	// truns and tlastRuns are the repetition runs recorded in this typed Document parse and the
	// previous one, and tfreeRuns the runs kept for the next that starts, as runs, lastRuns and
	// freeRuns are for a Node parse (document_runs.go); truns is nil outside a typed Document parse.
	truns, tlastRuns map[runKey]*trunRecord
	tfreeRuns        []*TRunState
	// move is the move of a value that edits moved, and mover copies the struct values of the
	// grammar for it (TMove), in a typed Document parse.
	move  TMove
	mover TMover
	// cframes is the capture-frame stack.
	cframes tframeStack
	// CutFailed reports that a candidate of the last longest failed after a cut. It is last, so
	// that it moves no other field. It and the next two shadow the fields of Parser of the same
	// names: the typed Operators Rule functions and the typed carry read and write these.
	CutFailed bool
	// AfterEmpty reports that the next expression is the right operand of an infix operator applied
	// without consuming input. It sits in the padding after CutFailed.
	AfterEmpty bool
	// NudBound is the binding level above which no operator can follow the start of the expression
	// that the last start parsed.
	NudBound int
	// TCarry is the carry of the running activation of an Operators Rule (TOperatorsRuleCarry).
	TCarry TOperatorsRuleCarry
	// TSettled is Settled of Parser for the typed functions.
	TSettled TOperatorsRuleAttempt
}

// TCaptureFrame is for generated parsers; not a stable API.
type TCaptureFrame struct{ Vals []any }

// FreeFrame ends the frame f, which nothing refers to any more. The storage of the frame taken last serves
// the next one at once; any other goes back when its call ends (RewindFrames).
func (p *TParser) FreeFrame(f *TCaptureFrame) { p.cframes.free(f) }

// EmptyTFrame is for generated parsers; not a stable API.
var EmptyTFrame = &TCaptureFrame{}

type tundo struct {
	f    *TCaptureFrame
	slot int
	old  any
}

func (p *TParser) Mark() Mark {
	return Mark{Pos: p.Pos, env: p.Env, Trail: len(p.Trail), Recovered: len(p.Recovered), Missing: p.MissingLen()}
}

// UndoCaptures is UndoCaptures of Parser for the typed functions.
func (p *TParser) UndoCaptures(trail int) {
	p.undoCaptures(trail)
	p.DropTrail(trail)
}

// DropTrail discards undo history whose effects are already restored or whose
// frame is returning. Clear its references before truncating the backing slice.
func (p *TParser) DropTrail(base int) {
	clear(p.Trail[base:])
	p.Trail = cutStack(&p.tpeaks.trail, p.Trail, base)
}

// SetCapture stores v in the capture slot. v is a value of the grammar's value model, never a function
// value: the library does not check it, because the code of a generated parser makes values only by
// lowered action expressions, and a lowered action expression never yields a function. Like every exported symbol of this
// package it is not a stable API.
func (p *TParser) SetCapture(slot int, v any) {
	p.Trail = append(p.Trail, tundo{f: p.Frame, slot: slot, old: p.Frame.Vals[slot]})
	p.Frame.Vals[slot] = v
}

// --- Allocation ---

// NewNode returns a node that the parse builds over the offsets [start, end). It charges nothing: the
// values that the parse builds are not an item of the cost (spec/runtime/parsing.md#cost). own marks the
// value of a rule or operand line (Shaper.Own), here and in NewMatch.
func (p *TParser) NewNode(typ string, start, end int, kids []any, own bool) *TSeq {
	return p.newNodeAt(typ, p.position(start), p.position(end), kids, own)
}

// newNodeAt is NewNode over the positions [start, end).
func (p *TParser) newNodeAt(typ string, start, end int, kids []any, own bool) *TSeq {
	n := p.nodes.one()
	*n = TSeq{Span: tspan(start, end), Typ: typ, Kids: kids, fresh: own}
	return n
}

// NewMatch returns a match cell that the parse builds over the offsets [start, end), from the parser's
// arena of cells. It charges nothing, as NewNode.
func (p *TParser) NewMatch(start, end int, text string, own bool) *TMatch {
	return p.newMatchAt(p.position(start), p.position(end), text, own)
}

// newMatchAt is NewMatch over the positions [start, end).
func (p *TParser) newMatchAt(start, end int, text string, own bool) *TMatch {
	m := p.matches.one()
	*m = TMatch{Value: text, start: int32(start), end: int32(end), fresh: own}
	return m
}

// NewMatchV is NewMatch for a parser whose values have no ranges.
func (p *TParser) NewMatchV(start, end int, text string, own bool) *TMatchV {
	m := p.matchesV.one()
	*m = TMatchV{TValue: TValue[string]{text}, fresh: own}
	return m
}

// NewNodeOrdinary is NewNode in an ordinary parse.
func (p *TParser) NewNodeOrdinary(typ string, start, end int, kids []any, own bool) *TSeq {
	n := p.nodes.one()
	start, end = p.position(start), p.position(end)
	*n = TSeq{Span: tspan(start, end), Typ: typ, Kids: kids, fresh: own}
	return n
}

// NewMatchOrdinary is NewMatch in an ordinary parse.
func (p *TParser) NewMatchOrdinary(start, end int, text string, own bool) *TMatch {
	start, end = p.position(start), p.position(end)
	m := p.matches.one()
	*m = TMatch{Value: text, start: int32(start), end: int32(end), fresh: own}
	return m
}

// NewMatchOrdinaryV is NewMatchOrdinary for a parser whose values have no ranges.
func (p *TParser) NewMatchOrdinaryV(start, end int, text string, own bool) *TMatchV {
	return p.NewMatchV(start, end, text, own)
}

// NewVals returns a value list of length and capacity n.
func (p *TParser) NewVals(n int) []any {
	if n == 0 {
		return []any{}
	}
	return p.vals.slice(n)
}

func (p *TParser) tfields(n int) []tfield {
	return p.fields.slice(n)[:0]
}

// Kids returns p.KidStack[base:] as a value list and pops it. It charges nothing, as Parser.Kids.
func (p *TParser) Kids(base int) []any {
	ks := p.NewVals(len(p.KidStack) - base)
	p.noteStacks()
	copy(ks, p.KidStack[base:])
	clear(p.KidStack[base:])
	p.KidStack = cutStack(&p.tpeaks.kids, p.KidStack, base)
	return ks
}

// DropKids pops p.KidStack[base:].
//
// DropKids is for generated parsers; not a stable API.
func (p *TParser) DropKids(base int) {
	p.noteStacks()
	clear(p.KidStack[base:])
	p.KidStack = cutStack(&p.tpeaks.kids, p.KidStack, base)
}

// SaveFrame saves the values of the frame f, for a reset that restores them (frame.save), recording the
// high-water mark of the stack of saved values (stackPeaks).
//
// SaveFrame is for generated parsers; not a stable API.
func (p *TParser) SaveFrame(f *TCaptureFrame) {
	p.Saved = append(cutStack(&p.tpeaks.saved, p.Saved, 0), f.Vals...)
}

func (p *TParser) NewFrame(n int) *TCaptureFrame {
	if n == 0 {
		return EmptyTFrame
	}
	return p.slotFrame(n)
}

// OpenFrame returns a capture frame with n slots as NewFrame does, except that a frame of no slots is
// a frame of its own if fresh (FreshFrame). fresh is false for n > 0, and is read only for n == 0.
func (p *TParser) OpenFrame(n int, fresh bool) *TCaptureFrame {
	if n == 0 {
		if fresh {
			return p.slotFrame(0)
		}
		return EmptyTFrame
	}
	return p.slotFrame(n)
}

// FreshFrame returns a capture frame of no slots of its own, rather than the shared EmptyTFrame, for a
// scope whose frames the setting empty-scopes leaves fresh.
func (p *TParser) FreshFrame() *TCaptureFrame { return p.slotFrame(0) }

// slotFrame takes a capture frame with n slots.
func (p *TParser) slotFrame(n int) *TCaptureFrame { return p.cframes.open(n) }

// --- Memo ---

// The memo of typed results (TParser.memoSlots, chains of entries by position) is keyed like
// memoTable, whose FirstCall bookkeeping the typed library shares.
type tmemoEntry struct {
	val  any
	next *tmemoEntry
	memoSide
}

// withExt returns e after giving it a record of edits from s if it has none, for advanceTEntry, which
// writes the edits it applies there.
func (e *tmemoEntry) withExt(s *memoSides) *tmemoEntry {
	e.ext(s)
	return e
}

func (p *TParser) memoGet(rule, pos, min int, env []any, docOnly bool) *tmemoEntry {
	p.use(featureMemo)
	if p.memoControlled() {
		return p.memoGetControlled(p.ownChains(), rule, pos, min, env, docOnly)
	}
	pos = p.memoGap.slot(pos)
	if pos >= len(p.memoSlots) {
		return nil
	}
	e, n := p.memoSlots[pos], 0
	for ; e != nil && n < memoScan; e, n = e.next, n+1 {
		if e.rule == int32(rule) && e.min == int32(min) && sameValues(e.key(), env) {
			return e
		}
	}
	if e == nil {
		return nil
	}
	h, _ := memoKeyHash(int32(rule), int32(min), false, env)
	_, x := p.memoIndexAt(pos).probe(h, func(x *tmemoEntry) bool {
		return x.rule == int32(rule) && x.min == int32(min) && sameValues(x.key(), env)
	})
	return x
}

// memoIndexAt returns the hash index of the chain at the slot i, building it on first use.
func (p *TParser) memoIndexAt(i int) memoIndex[tmemoEntry] {
	return indexAt(&p.memoIndexes, &p.memoIndexBytes, i, p.memoSlots[i], func(e *tmemoEntry) *tmemoEntry { return e.next }, tentryHash)
}

// tentryHash is keyHash for the key of e.
func tentryHash(e *tmemoEntry) uint64 { return keyHash(e.rule, e.min, e.key()) }

// tmemoChains is a typed memo as a lookup walks it: its chains by position, with their gap, and the
// hash indexes of its long chains with their bytes.
type tmemoChains struct {
	slots      []*tmemoEntry
	gap        memoGap
	indexes    *map[int]memoIndex[tmemoEntry]
	indexBytes *uint64
}

// ownChains returns the memo of the parse.
func (p *TParser) ownChains() tmemoChains {
	return tmemoChains{p.memoSlots, p.memoGap, &p.memoIndexes, &p.memoIndexBytes}
}

// memoGetControlled is memoGet under a memory limit, in the memo m of the parse. As in
// Parser.memoGetControlled, the lookup charges nothing: the call paid for the lookup of its key
// (keySize).
func (p *TParser) memoGetControlled(m tmemoChains, rule, pos, min int, key []any, ident bool) *tmemoEntry {
	return p.memoGetIn(m, rule, pos, min, key, ident, false, false)
}

// memoGetIn is Parser.memoGetIn in the memo m: that of the parse, or the strict memo that the
// recovery pass of a typed Document or batch parse reads (strictLookup).
func (p *TParser) memoGetIn(m tmemoChains, rule, pos, min int, key []any, ident, strict, bounded bool) *tmemoEntry {
	// ident is set for a rule that only a Document parse memoizes: the lookup compares the assignments of
	// the strings of keys (identEqual).
	// The walk unlinks the stale entries (unlinkStale), as Parser.memoGetIn does.
	i := m.gap.slot(pos)
	if i >= len(m.slots) {
		return nil
	}
	link := p.unlinkStale(&m.slots[i], memoScan, strict)
	for e := m.slots[i]; e != nil && e != *link; e = e.next {
		if e.rule == int32(rule) && e.min == int32(min) && p.keyMatches(e.key(), key, ident) {
			return e
		}
	}
	if bounded {
		return nil
	}
	ix := p.memoChainIndex(m, i, link, strict)
	if ix == nil {
		return nil
	}
	_, x := ix.probe(keyHash(int32(rule), int32(min), key), func(x *tmemoEntry) bool {
		return x.rule == int32(rule) && x.min == int32(min) && p.keyMatches(x.key(), key, ident)
	})
	return x
}

// memoChainIndex is Parser.memoChainIndex for the typed memo m, whose indexes are fields of the parser.
func (p *TParser) memoChainIndex(m tmemoChains, i int, link **tmemoEntry, strict bool) memoIndex[tmemoEntry] {
	if *link == nil {
		return nil
	}
	if ix := (*m.indexes)[i]; ix != nil {
		return ix
	}
	if p.unlinkStale(link, -1, strict); *link == nil {
		return nil
	}
	return indexAt(m.indexes, m.indexBytes, i, m.slots[i], func(e *tmemoEntry) *tmemoEntry { return e.next }, tentryHash)
}

// AnswersDeferred is Parser.AnswersDeferred for the typed library, which reads the typed memo of the
// strict pass (strictTyped).
//
// AnswersDeferred is for generated parsers; not a stable API.
func (p *TParser) AnswersDeferred(r *Rule) bool { return p.strictTyped != nil && p.answersDeferred(r) }

// DeferredAnswer is Parser.DeferredAnswer for the typed library.
//
// DeferredAnswer is for generated parsers; not a stable API.
func (p *TParser) DeferredAnswer(r *Rule, min int) (v any, ok, hit bool) {
	e := p.strictAnswer(r, p.Pos, min, p.memoEnv(r))
	if e == nil {
		return nil, false, false
	}
	p.Observation.memoHit()
	p.documentTouch(int(e.examined))
	p.MergeExpected(int(e.far), e.exps())
	if !e.ok {
		return nil, false, true
	}
	p.Pos = int(e.end)
	return e.val, true, true
}

// strictChains returns the typed memo of the strict pass that a recovery pass reads (strictTyped),
// with indexes of its own (strictIndexes).
func (p *TParser) strictChains() tmemoChains {
	return tmemoChains{p.strictTyped.slots, p.strictTyped.memoGap, &p.strictIndexes, &p.strictIndexBytes}
}

// strictAnswer is Parser.strictAnswer for the typed entries that a batch parse handed over.
func (p *TParser) strictAnswer(r *Rule, pos, min int, key []any) *tmemoEntry {
	if s := p.memoGetIn(p.strictChains(), r.strictId, pos, min, key, false, true, false); s != nil && (!s.silent || p.Silent > 0) {
		return s
	}
	return nil
}

// strictLookup is Parser.strictLookup for the recovery pass of a typed Document or batch parse, which
// reads the typed memo of the strict pass (strictTyped). In a Document the edits are applied to a copy
// of the entry (strictAdvanced), whose value the call moves (typedMove).
func (p *TParser) strictLookup(r *Rule, e *tmemoEntry, pos, min int, key []any, docOnly bool) (*tmemoEntry, bool) {
	if p.TypedDocument != nil {
		if p.readsStrict(r) {
			if s := p.memoGetIn(p.strictChains(), r.strictId, pos, min, key, docOnly, true, true); s != nil {
				if c, ok := p.strictAdvanced(s); ok {
					return c, true
				}
			}
		}
		return e, false
	}
	if e == nil && adopts(r, p.Inserting()) {
		if s := p.strictAnswer(r, pos, min, key); s != nil {
			return p.adopt(r, s, pos, min, key), true
		}
	}
	return e, false
}

// adopt is Parser.adopt for a typed entry. Its value stays in the storage of the strict pass, which the
// parse keeps until it ends (keepStrictPass).
func (p *TParser) adopt(r *Rule, s *tmemoEntry, pos, min int, key []any) *tmemoEntry {
	e := p.memoSlab.one()
	e.val, e.next = s.val, nil
	e.reset(memoSide{ok: s.ok, end: s.end, silent: p.Silent > 0})
	e = p.memoPut(r.Id, pos, min, key, false, e)
	e.far = int32(pos)
	if !e.silent {
		e.far = s.far
		e.setExps(&p.memoSides, s.exps())
	}
	e.examined, e.from = s.examined, s.from
	return e
}

// strictAdvanced is Parser.strictAdvanced for a typed entry. The call moves the copy's value
// (typedMove), and the moves of a parse copy each stored value once (TMove), so two reads that reach
// one stored value give one copy of it.
func (p *TParser) strictAdvanced(s *tmemoEntry) (*tmemoEntry, bool) {
	if s.vgen() == p.gen && s.shift() == 0 {
		return s, true
	}
	c := new(tmemoEntry)
	*c = *s
	c.next, c.x = nil, new(memoExt)
	if s.x != nil {
		*c.x = *s.x
	}
	return c, c.vgen() == p.gen || p.advanceEntry(c, p.edits)
}

// lagged is Parser.lagged for a typed entry.
func (p *TParser) lagged(e *tmemoEntry) bool {
	return p.gen-e.vgen() > pendingEditLimit
}

// unlinkStale is Parser.unlinkStale for the typed memo. An entry it removes is not reused: the slab
// that holds it belongs to the parse that stored it; it is released (releaseTEntry).
func (p *TParser) unlinkStale(link **tmemoEntry, limit int, strict bool) **tmemoEntry {
	for kept := 0; *link != nil && kept != limit; {
		e := *link
		if !p.lagged(e) && (strict || !p.outOfReach(e.key())) {
			link, kept = &e.next, kept+1
			continue
		}
		*link = e.next
		releaseTEntry(e)
	}
	return link
}

// releaseTEntry clears a typed entry that left the memo, as memoTable.retire does for an entry of
// Nodes. The entry is not reused, but the slab that holds it stays alive while any other entry in it
// does, and an entry that kept its value would keep the values of the parse that stored it alive.
func releaseTEntry(e *tmemoEntry) { *e = tmemoEntry{} } // its records go with it

// memoPut stores e under the key, unless the join with the entry stored there keeps that entry
// (joinStored), and returns the entry it keeps.
func (p *TParser) memoPut(rule, pos, min int, env []any, docOnly bool, e *tmemoEntry) *tmemoEntry {
	if p.memoControlled() {
		return p.memoPutControlled(rule, pos, min, env, docOnly, e)
	}
	i := p.memoGap.slot(pos)
	if i >= len(p.memoSlots) {
		p.memoSlots, _ = growSlots(p.memoSlots, i, p.memoPositions())
	}
	same := func(x *tmemoEntry) bool {
		return x.rule == int32(rule) && x.min == int32(min) && sameValues(x.key(), env)
	}
	link := &p.memoSlots[i]
	for n := 0; *link != nil && n < memoScan; link, n = &(*link).next, n+1 {
		if x := *link; same(x) {
			if p.joinStored(x, e) == x {
				return x
			}
			e.rule, e.min = int32(rule), int32(min)
			e.setKey(env)
			if ix := p.memoIndexes[i]; ix != nil {
				h, _ := memoKeyHash(x.rule, x.min, false, x.key())
				slot, _ := ix.probe(h, func(y *tmemoEntry) bool { return y == x })
				ix[slot] = e
			}
			e.next = x.next
			*link = e
			if x != e {
				releaseTEntry(x)
			}
			return e
		}
	}
	if *link != nil {
		// A long chain: the index finds the entry to replace, and a walk finds its link.
		ix := p.memoIndexAt(i)
		h, _ := memoKeyHash(int32(rule), int32(min), false, env)
		slot, x := ix.probe(h, same)
		if x != nil && p.joinStored(x, e) == x {
			return x
		}
		e.rule, e.min = int32(rule), int32(min)
		e.setKey(env)
		ix[slot] = e
		if x == nil {
			p.memoIndexBytes += memoIndexEntryBytes
		}
		if x != nil {
			link = &p.memoSlots[i]
			for *link != x {
				link = &(*link).next
			}
			e.next = x.next
			*link = e
			if x != e {
				releaseTEntry(x)
			}
			return e
		}
	}
	e.rule, e.min = int32(rule), int32(min)
	e.setKey(env)
	e.next = p.memoSlots[i]
	p.memoSlots[i] = e
	return e
}

// joinStored is Parser.joinStored for a typed parse. The kept entry x takes the moved copy of its
// value if edits moved it (typedMove).
func (p *TParser) joinStored(x, e *tmemoEntry) *tmemoEntry {
	if x == e || x.vgen() != p.gen && !advanceTEntry(x.withExt(&p.memoSides), p.edits) || !p.typedMove(x) {
		return e
	}
	if !x.silent && e.silent {
		x.setReadSeed(x.readSeed() || e.readSeed())
		return x
	}
	e.setPresentSet(&p.memoSides, x.presentSet())
	e.setReadSeed(e.readSeed() || x.readSeed())
	return e
}

// memoPutControlled is memoPut under a memory limit. As in Parser.memoPutControlled, the store
// charges nothing, and its walk unlinks the stale entries (unlinkStale).
func (p *TParser) memoPutControlled(rule, pos, min int, key []any, ident bool, e *tmemoEntry) *tmemoEntry {
	i := p.memoGap.slot(pos)
	slots := p.memoSlots
	if i >= len(slots) {
		// Growing the slot array charges no unit (it grows to positions of counted calls, by
		// doubling up to the whole input).
		var added int
		slots, added = growSlots(slots, i, p.memoPositions())
		p.memUsed += uint64(added) * ptrBytes
	}
	link := &slots[i]
	var replaced *tmemoEntry
	same := func(x *tmemoEntry) bool {
		return x == e || x.rule == int32(rule) && x.min == int32(min) && p.keyMatches(x.key(), key, ident)
	}
	end := p.unlinkStale(link, memoScan, false)
	for x := *link; x != nil && link != end; link, x = &x.next, x.next {
		if same(x) {
			replaced = x
			break
		}
	}
	var ix memoIndex[tmemoEntry]
	var ixSlot uint64
	if replaced == nil {
		// Past the first entries of a long chain, the index finds the entry to replace.
		ix = p.memoChainIndex(p.ownChains(), i, link, false)
	}
	if ix != nil {
		ixSlot, replaced = ix.probe(keyHash(int32(rule), int32(min), key), same)
		if replaced != nil {
			link = &slots[i]
			for *link != replaced {
				link = &(*link).next
			}
		}
	} else if replaced != nil {
		// The entry replaced among the first of a long chain is indexed too.
		if ix = p.memoIndexes[i]; ix != nil {
			ixSlot, _ = ix.probe(keyHash(replaced.rule, replaced.min, replaced.key()), func(y *tmemoEntry) bool { return y == replaced })
		}
	}
	if replaced != nil && p.joinStored(replaced, e) == replaced {
		return replaced
	}
	p.memoSlots = slots
	e.rule, e.min = int32(rule), int32(min)
	e.setKey(key)
	if ix != nil {
		n := len(ix)
		ix[ixSlot] = e
		p.memoIndexBytes += uint64(len(ix)-n) * memoIndexEntryBytes
	}
	if replaced != nil {
		e.next = replaced.next
		*link = e
		if replaced != e {
			releaseTEntry(replaced)
		}
		return e
	}
	e.next = slots[i]
	slots[i] = e
	return e
}

// --- Typed Document memo ---

// typedDocumentState owns private typed memo values of a typed Document (TypedDocumentParse). The
// fresh invocation arenas that contain those values must never be reset or returned to the batch
// pool. Its table has the form of memoTable: the slots with their gap, whose entries a lookup applies
// the edits of the Document's log to (advanceTEntry).
type typedDocumentState struct {
	slots []*tmemoEntry
	memoGap
	// runs are the repetition runs that the last parse recorded, after runGen edits, which the next
	// parse resumes, as the runs of a Document's Node parses (documentState.runs).
	runs   map[runKey]*trunRecord
	runGen uint32
}

// splice applies the last edit of log to the memo (memo.splice), as memoTable.splice does. No parse
// runs during an edit (Document.parsing rejects it), and results hold values, not memo entries or
// chains, so no TParser or result refers to the chains while they change. The value of an entry that
// an edit moves moves when it is reused (typedMove).
func (d *typedDocumentState) splice(log []documentEdit) {
	ed := log[len(log)-1]
	type kept struct {
		e   *tmemoEntry
		pos int
	}
	var stay []kept
	for pos := int(ed.start); pos <= int(ed.end); pos++ {
		i := d.slot(pos)
		if i >= len(d.slots) {
			break
		}
		for e := d.slots[i]; e != nil; {
			next, stays := e.next, false
			// The entry accounts for the edits before this one first, at its slot; this one then keeps
			// it at its position or moves it by the delta. No parse runs, so an entry without a record
			// of edits takes one from the heap; the next parse counts it with the entry
			// (retainedBytes).
			if advanceTEntry(e, log[:len(log)-1]) {
				to := pos
				if int(e.examined) > int(ed.start) {
					to += int(ed.delta)
				}
				if advanceTEntry(e, log) {
					stay, stays = append(stay, kept{e, to}), true
				}
			}
			if !stays {
				releaseTEntry(e)
			}
			e = next
		}
		d.slots[i] = nil
	}
	d.slots, _ = moveGap(&d.memoGap, d.slots, int(ed.start), int(ed.end), int(ed.delta))
	for _, k := range stay {
		i := d.slot(k.pos)
		k.e.next = d.slots[i]
		d.slots[i] = k.e
	}
}

// basicValue reports whether v holds no positions: nil, a boolean, a number or a string.
func basicValue(v any) bool {
	switch v.(type) {
	case nil, bool, string, int, int8, int16, int32, int64, uint, uint8, uint16, uint32, uint64, uintptr,
		float32, float64, complex64, complex128:
		return true
	}
	return false
}

// --- Rule calls ---

func (p *TParser) Call(r *TRule, min int) (any, bool) {
	if usedFeatures&featureObserve != 0 && p.Observation != nil {
		return p.callObserved(r, min)
	}
	return p.callBody(r, min)
}

func (p *TParser) invoke(r *TRule, min int) (any, bool) {
	if p.TypedDocument != nil {
		p.Document.stats.Evaluated++
	}
	frames := p.FrameTop()
	f := p.OpenFrame(len(r.Scope), r.FreshFrame)
	prevFrame, prevEnv, prevCut, trail := p.Frame, p.Env, p.Cut, len(p.Trail)
	p.Frame, p.Cut = f, false
	if r.Rec {
		p.Enter()
	}
	start := p.Pos
	p.Observation.Evaluated()
	v, ok := r.Body(p, min)
	if r.Rec {
		p.Depth--
	}
	p.Frame, p.Cut = prevFrame, prevCut
	p.DropTrail(trail)
	if ok {
		v = p.Finish(r, f, v, start)
	}
	p.Env = prevEnv
	p.FreeFrame(f)
	p.RewindFrames(frames)
	return v, ok
}

// InvokePlain is Parser.InvokePlain for the typed library.
func (p *TParser) InvokePlain(r *TRule, min int) (any, bool) {
	p.callUnit(r.Rec)
	if usedFeatures&featureObserve != 0 && p.Observation != nil {
		return p.invokePlainObserved(r, min)
	}
	return p.invokePlainBody(r, min)
}

// invokePlainBody is InvokePlain without observation.
func (p *TParser) invokePlainBody(r *TRule, min int) (any, bool) {
	if p.TypedDocument != nil {
		p.Document.stats.Evaluated++
	}
	start, rec, trail, mm := p.Pos, len(p.Recovered), len(p.Trail), p.MissingLen()
	prevEnv, prevCut, frames := p.Env, p.Cut, p.FrameTop()
	p.Cut = false
	if r.Rec {
		p.Enter()
	}
	p.Observation.Evaluated()
	v, ok := r.Body(p, min)
	if r.Rec {
		p.Depth--
	}
	p.Cut = prevCut
	p.DropTrail(trail)
	if ok {
		v = p.Finish(r, EmptyTFrame, v, start)
	} else {
		p.Pos = start
		p.Recovered = cutStack(&p.peaks.recovered, p.Recovered, rec)
		p.ResetMissing(mm)
	}
	p.Env = prevEnv
	p.RewindFrames(frames)
	return v, ok
}

// Finish makes the rule's value from the value of its body, and checks it against the rule's
// declared type if needed.
func (p *TParser) Finish(r *TRule, f *TCaptureFrame, v any, start int) any {
	var body any
	if r.Nt != 0 && r.Action == nil {
		body = TFreshNode(v)
	}
	v = p.finishValue(r, f, v, start)
	if r.Nt != 0 {
		v = p.TConvertResultOwned(r, v, body)
	}
	return v
}

// TFreshNode returns v if it is a marked string, tuple or list node, and otherwise nil. Taken from
// the value of a rule's body before the rule finishes it, it is the node the body made and nothing
// else holds yet (see TConvertResultOwned).
//
// TFreshNode is for generated parsers; not a stable API.
func TFreshNode(v any) any {
	switch x := v.(type) {
	case *TMatch:
		if x.fresh {
			return x
		}
	case *TMatchV:
		if x.fresh {
			return x
		}
	case *TSeq:
		if x.fresh && (x.Typ == "tuple" || x.Typ == "list") {
			return x
		}
	}
	return nil
}

// TConvertResultOwned converts v, the value of rule r, to the rule's named node type, like
// TConvertResult. If v is body, the marked node of the rule's body (TFreshNode), the rule returns
// the node it made itself, which nothing else holds, so it gets the type in place instead of
// being copied: the copy tconvert makes keeps a node that others hold as it is.
func (p *TParser) TConvertResultOwned(r *TRule, v, body any) any {
	if body != nil && v == body {
		switch x := v.(type) {
		case *TMatch:
			x.Nt = r.Nt
			return x
		case *TMatchV:
			x.Nt = r.Nt
			return x
		case *TSeq:
			x.nt = r.Nt
			return x
		}
	}
	return p.TConvertResult(r, v)
}

// tnamed reports whether n is a node of a named node type.
func tnamed(n TVal) bool {
	switch x := n.(type) {
	case *TMatch:
		return x.Nt != 0
	case *TMatchV:
		return x.Nt != 0
	case *TSeq:
		return x.nt != 0
	}
	return false
}

// tconvert is nodeTypeKinds.Convert for the values of the typed library: it returns the node of
// the named node type nt that v converts to (a copy of v with the same range and content, or v
// itself if it already has the type), and reports false if v is not a string, tuple or list node.
func (p *TParser) tconvert(nt uint16, v any) (any, bool) {
	n, ok := tnodeOf(v)
	if !ok || !tnodeHasBase(n) {
		return nil, false
	}
	return p.tretype(n, nt), true
}

// tnodeHasBase is the operation node.hasBase in the typed library: it reports whether n is a string,
// tuple or list node, of a named node type or not.
func tnodeHasBase(n TVal) bool {
	switch x := n.(type) {
	case *TMatch, *TMatchV:
		return true
	case *TSeq:
		return x.Typ == "tuple" || x.Typ == "list"
	}
	return false
}

// tretype is the operation node.convert in the typed library: it returns n, a string, tuple or list
// node, as a node of the named node type nt: a copy of n with the same range and content, or n
// itself if it already has the type.
func (p *TParser) tretype(n TVal, nt uint16) any {
	switch x := n.(type) {
	case *TMatch:
		if x.Nt == nt {
			return x
		}
		return &TMatch{Value: x.Value, start: x.start, end: x.end, Nt: nt}
	case *TMatchV:
		if x.Nt == nt {
			return x
		}
		return &TMatchV{TValue: x.TValue, Nt: nt}
	}
	x := n.(*TSeq)
	if x.nt == nt {
		return x
	}
	c := p.nodes.one()
	*c = *x
	c.nt, c.fresh = nt, false
	c.fields = append([]tfield(nil), x.fields...)
	return c
}

// TConvertResult converts v, the value of rule r, to the rule's named node type.
func (p *TParser) TConvertResult(r *TRule, v any) any {
	n, ok := p.tconvert(r.Nt, v)
	if !ok {
		panic(fatal{fmt.Errorf("cannot convert %s to %s in result of rule %s", ttypeName(v), r.NodeType, r.where())})
	}
	return n
}

// TSetNodeType gives v, a string, tuple or list node that back made, the named node type nt.
//
// TSetNodeType is for generated parsers; not a stable API.
func TSetNodeType(v any, nt uint16) any {
	switch x := v.(type) {
	case *TMatch:
		x.Nt = nt
	case *TMatchV:
		x.Nt = nt
	case *TSeq:
		x.nt = nt
	}
	return v
}

func (p *TParser) finishValue(r *TRule, f *TCaptureFrame, v any, start int) any {
	if r.Novalue {
		return nil
	}
	if r.Action != nil {
		c := p.UseCtx(TActCtx{P: p, F: f, Start: start, End: p.Pos, Cbase: len(p.Created)})
		if r.OperatorsRule != nil {
			c.Value = v
		}
		return c.Result(r.Action, r.where())
	}
	if r.Splice {
		return v
	}
	v = p.ScopeValue(r.Value, v, start)
	if len(r.Scope) > 0 {
		v = p.AttachCaptures(v, r.Scope, f.Vals, start, p.Pos, true)
	}
	n := AsTval(v)
	if n == nil {
		// A value other than a node passes through as it is: the result of an action, of an
		// Operators Rule's lines or of a rule the body calls, such as an alternative of a
		// left-recursion leader. The engine passes it on in a box.
		return v
	}
	n.TSetFresh(false)
	return n
}

// AttachCaptures attaches the non-nil captures vals (named names) as fields of the value v by the rule of
// Parser.AttachCaptures: in place to the tuple of the scope, and to a new tuple around any other value.
func (p *TParser) AttachCaptures(v any, names []string, vals []any, start, end int, own bool) any {
	n := AsTval(v)
	found := false
	t, isTuple := n.(*TSeq)
	wrap := !isTuple || t.Typ != "tuple" || t.nt != 0 || own && !t.TFresh()
	for _, c := range vals {
		if c != nil {
			found = true
		}
		if c != nil && n != nil && c == any(n) {
			wrap = true
		}
	}
	if !found {
		return v
	}
	if wrap {
		kids := p.NewVals(1)
		kids[0] = v
		t = p.NewNode("tuple", start, end, kids, own)
	}
	if t.fields == nil {
		t.fields = p.tfields(len(names))
	}
	for i, name := range names {
		if vals[i] != nil {
			t.set(name, vals[i])
		}
	}
	return t
}

// --- Shapes of values (see lib.go) ---

// shapeTuple returns the tuple node of the result v of a match of [start, p.Pos).
func (p *TParser) shapeTuple(s Shaper, v any, start int) any {
	if s.Elems {
		if n, _ := v.(*TSeq); s.Shared && n != nil {
			return p.newNodeAt("tuple", int(n.Start), int(n.End), n.Kids, s.Own)
		}
		return v
	}
	var kids []any
	if s.K == 1 {
		kids = p.NewVals(1)
		kids[0] = v
	}
	return p.NewNode("tuple", start, p.Pos, kids, s.Own)
}

// tone returns the one element of the result v.
func tone(s Shaper, v any) any {
	if s.Elems {
		n, _ := v.(*TSeq)
		if n == nil || len(n.Kids) == 0 {
			return nil
		}
		return n.Kids[0]
	}
	return v
}

// ShapeSingle returns the value of the result v where the expression takes one element; ok is
// false when it has no value.
func (p *TParser) ShapeSingle(s Shaper, v any, start int) (any, bool) {
	switch s.Mode {
	case singlePass:
		return tone(s, v), true
	case singleTuple:
		return p.shapeTuple(s, v, start), true
	}
	return nil, false
}

// ShapeCapture is ShapeSingle for a capture or a recovered expression, whose value is the unit
// node of the range matched when the expression has no value.
func (p *TParser) ShapeCapture(s Shaper, v any, start int) any {
	v, ok := p.ShapeSingle(s, v, start)
	if !ok {
		v = p.NewNode("tuple", start, p.Pos, nil, s.Own)
	}
	return v
}

// ScopeValue returns the value of a scope whose body matched [start, p.Pos) with the result v.
func (p *TParser) ScopeValue(s Shaper, v any, start int) any {
	if s.Tuple {
		return p.shapeTuple(s, v, start)
	}
	return tone(s, v)
}

// --- Terminals ---

func (p *TParser) MatchLiteral(rs []rune, text string, desc ExpID, build bool) (any, bool) {
	start := p.Pos
	if _, ok := p.Parser.MatchLiteral(rs, text, desc, false); !ok {
		return nil, false
	}
	if !build {
		return nil, true
	}
	return p.NewMatch(start, p.Pos, p.LiteralText(start, text), false), true
}

// MatchLiteralReplacement is MatchLiteral for a literal that has U+FFFD (see
// Parser.MatchLiteralReplacement).
func (p *TParser) MatchLiteralReplacement(rs []rune, text string, desc ExpID, build bool) (any, bool) {
	start := p.Pos
	if _, ok := p.Parser.MatchLiteralReplacement(rs, text, desc, false); !ok {
		return nil, false
	}
	if !build {
		return nil, true
	}
	return p.NewMatch(start, p.Pos, p.LiteralText(start, text), false), true
}

// MatchLiteralFold is MatchLiteral for a case-insensitive literal (see Parser.MatchLiteralFold).
func (p *TParser) MatchLiteralFold(rs []rune, desc ExpID, build bool) (any, bool) {
	start := p.Pos
	if _, ok := p.Parser.MatchLiteralFold(rs, desc, false); !ok {
		return nil, false
	}
	if !build {
		return nil, true
	}
	return p.NewMatch(start, p.Pos, p.Text(start, p.Pos), false), true
}

// MatchLiteralOrdinary is MatchLiteral in an ordinary parse.
func (p *TParser) MatchLiteralOrdinary(rs []rune, text string, desc ExpID, build bool) (any, bool) {
	start := p.Pos
	if _, ok := p.Parser.MatchLiteralOrdinary(rs, text, desc, false); !ok {
		return nil, false
	}
	if !build {
		return nil, true
	}
	return p.NewMatchOrdinary(start, p.Pos, p.LiteralText(start, text), false), true
}

// MatchLiteralReplacementOrdinary is MatchLiteralReplacement in an ordinary parse.
func (p *TParser) MatchLiteralReplacementOrdinary(rs []rune, text string, desc ExpID, build bool) (any, bool) {
	start := p.Pos
	if _, ok := p.Parser.MatchLiteralReplacementOrdinary(rs, text, desc, false); !ok {
		return nil, false
	}
	if !build {
		return nil, true
	}
	return p.NewMatchOrdinary(start, p.Pos, p.LiteralText(start, text), false), true
}

// MatchAnyOrdinary is MatchAny in an ordinary parse.
func (p *TParser) MatchAnyOrdinary(build bool) (any, bool) {
	_, size, ok := p.PeekOrdinary()
	if !ok {
		p.Expect(p.Pos, IdAny)
		return nil, false
	}
	return p.Single(size, build)
}

func (p *TParser) MatchAny(build bool) (any, bool) {
	_, size, ok := p.Peek()
	if !ok {
		p.Expect(p.Pos, IdAny)
		return nil, false
	}
	return p.Single(size, build)
}

func (p *TParser) Single(size int, build bool) (any, bool) {
	start := p.Pos
	p.Pos += size
	if !build {
		return nil, true
	}
	return p.NewMatch(start, p.Pos, p.Text(start, p.Pos), false), true
}

func (p *TParser) Anchor(ok bool, desc ExpID) (any, bool) {
	if ok {
		return nil, true
	}
	p.Expect(p.Pos, desc)
	return nil, false
}

// --- Attributes ---

type tmatcher = func(p *TParser) (any, bool)

func (p *TParser) tracked(m tmatcher) (v any, ok bool, far int, expected []ExpID) {
	mark := p.Isolate(p.Pos)
	v, ok = m(p)
	far, expected = p.Unisolate(mark)
	return v, ok, far, expected
}

func (p *TParser) ErrorAttr(m tmatcher, msg ExpID) (any, bool) {
	v, ok, far, expected := p.tracked(m)
	if ok {
		p.MergeExpected(far, expected)
		return v, true
	}
	p.Expect(far, msg)
	return nil, false
}

func (p *TParser) DiagnosticAttr(m tmatcher, name ExpID) (any, bool) {
	v, ok, far, expected := p.tracked(m)
	if ok {
		p.MergeExpected(far, expected)
		return v, true
	}
	p.MergeExpected(far, RenamedExpected(p.Parser, expected, name))
	return nil, false
}

func (p *TParser) RecoverAttr(m, skip tmatcher, build bool) (any, bool) {
	p.use(featureRecovery)
	m0 := p.Mark()
	v, ok, far, expected := p.tracked(m)
	if ok {
		p.MergeExpected(far, expected)
		return v, true
	}
	expected = p.Keep(expected)
	p.Reset(m0)
	if _, ok := skip(p); !ok || p.Pos == m0.Pos {
		p.Reset(m0)
		p.MergeExpected(far, expected)
		return nil, false
	}
	e := p.MakeError(far, expected)
	p.Units++ // the syntax error built, a compute unit
	p.PushRecovered(e)
	if !build {
		return nil, true
	}
	return &TError{TErrorValue{Span: tspan(p.position(m0.Pos), p.position(p.Pos)), Message: e.Error()}, true}, true
}

// --- Actions and predicates ---

// TActCtx is the context of evaluating an action or a predicate (ActCtx in the typed library).
//
// TActCtx is for generated parsers; not a stable API.
type TActCtx struct {
	P *TParser
	F *TCaptureFrame
	// Start and End are the range of the rule: in offsets as UseCtx takes the context, until Range
	// converts them to positions on the first read, and in positions once conv is set. Generated code
	// reads them through Range.
	Start, End   int
	conv         bool
	Cbase        int
	Lhs, Rhs, Op any
	Value        any // the folded value of an Operators Rule, in its whole-rule action
	// built, bs and be are the build range (span), once setSpan has set it.
	built  bool
	bs, be int
}

// UseCtx places the evaluation context c, whose range is in offsets, in the parser's single context,
// and returns it. The range is converted to positions only when the evaluation reads it (Range), so
// an action that reads no range converts nothing.
func (p *TParser) UseCtx(c TActCtx) *TActCtx {
	p.ac = c
	return &p.ac
}

// useCtxAt is UseCtx for a context whose range is in positions.
func (p *TParser) useCtxAt(c TActCtx) *TActCtx {
	c.conv = true
	p.ac = c
	return &p.ac
}

// Range returns the range of the rule of c in positions, converting it from offsets on the first
// read.
//
// Range is for generated parsers; not a stable API.
func (c *TActCtx) Range() (start, end int) {
	if !c.conv {
		c.Start, c.End, c.conv = c.P.position(c.Start), c.P.position(c.End), true
	}
	return c.Start, c.End
}

// Result evaluates an action, whose result is a value of the grammar's value model and never a function
// value; the library does not check it (see SetCapture). Its errors fail the parse: tparse reports them with the rule
// name, which result records in p.Where instead of deferring a recovery for each action.
func (c *TActCtx) Result(action func(*TActCtx) (any, any), where string) (n any) {
	prev := c.P.Where
	c.P.Where = where
	v, f := action(c)
	if f != nil {
		c.P.actionFailed(where, f)
	}
	n = c.Finish(v)
	c.P.Where = prev
	return n
}

// Finish checks and finishes the value v of an action (see result; v is never a function value, see
// SetCapture): a struct the action made
// takes the rule's range. A node of the body that the action returns is final and not marked
// (Shaper.Own). A value other than a node needs no carrier here.
func (c *TActCtx) Finish(v any) any {
	t := AsTval(v)
	if t != nil {
		for _, x := range c.P.Created[c.Cbase:] {
			if x == t {
				t.TSetSpan(c.Range())
				break
			}
		}
	}
	c.P.DropCreated(c.Cbase)
	if v == nil {
		return nil
	}
	if t == nil {
		return v
	}
	return t
}

// DropCreated drops the values that the action being evaluated made from base on.
//
// DropCreated is for generated parsers; not a stable API.
func (p *TParser) DropCreated(base int) {
	clear(p.Created[base:])
	p.Created = cutStack(&p.tpeaks.created, p.Created, base)
}

// ActionRaise ends the parse with the failure f of the action that the generated rule evaluates in
// place, as Result does for an action that fails.
//
// ActionRaise is for generated parsers; not a stable API.
func (c *TActCtx) ActionRaise(f any) {
	c.P.actionFailed(c.P.Where, f)
}

// tvalOrNil is the typed library's nodeOrNil: values are already any, with the untyped nil.
func tvalOrNil(v any) any { return v }

func (c *TActCtx) Cap(slot int) any { return tvalOrNil(c.F.Vals[slot]) }

// Var returns the value of the variable in slot i.
func (c *TActCtx) Var(slot int) any { return c.P.variable(slot) }

// ttypeName is typeName for values of the typed library.
func ttypeName(v any) string {
	switch v.(type) {
	case nil:
		return "nil"
	case int:
		return "int"
	case string:
		return "string"
	case bool:
		return "bool"
	}
	if t, ok := v.(TVal); ok {
		if tnamed(t) {
			return t.TName()
		}
		return valueTypeName(tshape(t), t.TName(), len(t.TKids()))
	}
	return fmt.Sprintf("%T", v)
}

// MadeOf finishes a struct value n made by an action from the field values it was made of: n takes
// the range that covers the field values that are nodes, or the range of the rule if there is none
// (see NewStruct). The variadic list stays on the stack of the generated constructor.
//
// MadeOf is for generated parsers; not a stable API.
func (c *TActCtx) MadeOf(n TVal, fields ...any) any {
	first := true
	for _, f := range fields {
		first = c.P.ActionCover(n, f, first)
	}
	c.P.ActionMade(c, n, first)
	return n
}

func (c *TActCtx) NewList(items []any) any {
	kids := c.P.NewVals(len(items))
	copySpend(c.P.Parser, kids, items)
	return c.listNode(kids)
}

// listNode returns a list value with the child list kids (which it takes over). Its range, which
// the value model does not show, covers the elements that are nodes.
func (c *TActCtx) listNode(kids []any) TVal { return c.P.ActionHull(c, false, kids) }

// newSeq is the operation val.seq: the value that the action expression makes.
func (c *TActCtx) newSeq(tuple bool, kids []any) TVal {
	typ := TypeListValue
	if tuple {
		typ = TypeTupleValue
	}
	return c.P.NewNode(typ, 0, 0, kids, false)
}

// tstrFields is implemented by the generated struct types: TStrField returns the value of a
// string field without boxing it.
//
// TStrField is for generated parsers; not a stable API.
type tstrFields interface {
	TStrField(name string) (string, bool)
}

// ActionFieldOperand reads x.name as ActionMember does, keeping a string field of a struct unboxed, and
// returns the failure of the read.
//
// ActionFieldOperand is for generated parsers; not a stable API.
func (c *TActCtx) ActionFieldOperand(x any, name string) (TOperand, any) {
	if n, ok := x.(tstrFields); ok {
		if s, ok := n.TStrField(name); ok {
			return TOperand{Str: s, IsStr: true}, nil
		}
	}
	kind, field := memberKind(name)
	v, e := c.P.ActionMember(c, kind, x, name, field)
	return TOperand{V: v}, e
}

// ActionCompare applies a comparison operator as ActionBinary does, comparing two strings directly, and
// returns the failure of the comparison.
//
// ActionCompare is for generated parsers; not a stable API.
func (c *TActCtx) ActionCompare(op int, l, r TOperand) (any, any) {
	if !l.IsStr {
		l.Str, l.IsStr = l.V.(string)
	}
	if !r.IsStr {
		r.Str, r.IsStr = r.V.(string)
	}
	if l.IsStr && r.IsStr {
		if v, ok := c.P.compareStrings(op, l.Str, r.Str); ok {
			return v, nil
		}
	}
	return c.P.ActionBinary(op, l.value(), r.value())
}

// memberZero is the operation node.zero: a typed struct holds every field of its type, and makes the zero
// value of a list or struct field that it holds as nil (unset) when it is read.
func (p *TParser) memberZero(c *TActCtx, n TVal, name string) (any, bool) {
	if z, ok := n.(tzeroFields); ok {
		return z.TZeroField(c, name)
	}
	return nil, false
}

// tzeroFields is implemented by the generated struct types: TZeroField returns the zero value of a list
// or struct field that the value leaves unset (a nil slice or pointer), which a read makes then.
//
// TZeroField is for generated parsers; not a stable API.
type tzeroFields interface {
	TZeroField(c *TActCtx, name string) (any, bool)
}

// --- Operators Rule expressions ---

// TOperatorsRule is for generated parsers; not a stable API.
type TOperatorsRule struct {
	Skip     tmatcher
	Operands []*TOperatorsRuleLine
	Prefix   []*TOperatorsRuleOp
	Led      []*TOperatorsRuleOp
	// PrefixTable and LedTable are the dispatch tables of Prefix and Led, nil for a list without one.
	PrefixTable, LedTable *OperatorsRuleTable
}

// TOperatorsRuleLine is for generated parsers; not a stable API.
type TOperatorsRuleLine struct {
	Scope []string
	// FreshFrame makes the frame of a match one of its own although Scope is empty (Rule.FreshFrame).
	FreshFrame bool
	// Span makes the value of an operator line's operator the match node of the operator's range,
	// built when the operator is applied: the line is span-valued, and its match builds nothing.
	Span bool
	// OpUnused reports that the action of a span-valued line does not read the operator's value:
	// the application builds no operator node.
	OpUnused bool
	M        tmatcher
	Action   func(*TActCtx) (any, any)
	// Value makes the value of an operand line without an action, and of an operator line's
	// operator, from the value of the line's expression.
	Value Shaper
}

// TOperatorsRuleOp is for generated parsers; not a stable API.
type TOperatorsRuleOp struct {
	Id    int
	Kind  string
	Assoc string
	Level int
	Line  *TOperatorsRuleLine
	// Skip holds the expectations that the line records when it fails at its first terminals, for
	// an operator that a row of its list's dispatch table leaves out.
	Skip []ExpID
}

// TOperatorsRuleAttempt is OperatorsRuleAttempt in the typed library.
//
// TOperatorsRuleAttempt is for generated parsers; not a stable API.
type TOperatorsRuleAttempt struct {
	Op         *TOperatorsRuleOp
	Frame      *TCaptureFrame
	V          any
	Start, End int
	Env        *Env
	Cut        bool
	Errs       recEntry
	// Ins is the insertions of the match in the missing-token mode, which selecting it records again.
	Ins missingSeed
}

// TOperatorsRuleCarry is the carry of an activation of an Operators Rule in the typed library
// (OperatorsRuleCarry).
//
// TOperatorsRuleCarry is for generated parsers; not a stable API.
type TOperatorsRuleCarry struct {
	a                  TOperatorsRuleAttempt
	pos, depth, newest int
	env                *Env
	cutFailed, valid   bool
	FailOp             *TOperatorsRuleOp
	FailMin            int
}

// canTakeCarry is the canTakeCarry of the node library for the typed carry.
func (p *TParser) canTakeCarry(newest int) bool {
	c := &p.TCarry
	return c.valid && c.pos == p.Pos && p.Depth <= c.depth && c.newest == newest && c.env == p.Env
}

// TakeCarry is the TakeCarry of the node library for the typed carry.
func (p *TParser) TakeCarry(newest int) (TOperatorsRuleAttempt, bool) {
	if !p.canTakeCarry(newest) {
		return TOperatorsRuleAttempt{}, false
	}
	c := &p.TCarry
	p.CutFailed = c.cutFailed
	return c.a, true
}

// KeepCarry is the KeepCarry of the node library for the typed carry.
func (p *TParser) KeepCarry(m Mark, a TOperatorsRuleAttempt, newest int) {
	p.TCarry = TOperatorsRuleCarry{a: a, pos: m.Pos, depth: p.Depth, newest: newest, env: m.env, cutFailed: p.CutFailed, valid: true}
}

// BacktrackCarry is the BacktrackCarry of the node library for the typed carry.
func (p *TParser) BacktrackCarry(pos int) {
	if p.TCarry.valid && p.TCarry.pos > pos {
		p.TCarry = TOperatorsRuleCarry{}
	}
}

func (p *TParser) LineResult(r *TRule, l *TOperatorsRuleLine, f *TCaptureFrame, v any, start int) any {
	if r.Novalue {
		return nil
	}
	return p.lineValue(r, l, f, v, start)
}

func (p *TParser) lineValue(r *TRule, l *TOperatorsRuleLine, f *TCaptureFrame, v any, start int) any {
	if l.Action != nil {
		c := p.UseCtx(TActCtx{P: p, F: f, Start: start, End: p.Pos, Cbase: len(p.Created)})
		return c.Result(l.Action, r.where())
	}
	v = p.ScopeValue(l.Value, v, start)
	if len(l.Scope) > 0 {
		v = p.AttachCaptures(v, l.Scope, f.Vals, start, p.Pos, true)
	}
	if n := AsTval(v); n != nil {
		n.TSetFresh(false)
		return n
	}
	// A value other than a node, such as the result of a rule's action, stays as it is.
	return v
}

// OperatorsRuleBuild applies the operator of a to lhs, which starts at the offset lstart if it is not a
// node, and rhs. Besides the value it returns the offset where the value starts, as operatorsRuleNud
// does.
func (p *TParser) OperatorsRuleBuild(r *TRule, a *TOperatorsRuleAttempt, lhs any, lstart int, rhs any) (any, int) {
	p.use(featureOperators)
	if r.Novalue {
		return nil, a.Start
	}
	// The range of the application, in positions: from the start of lhs, which starts at the offset
	// lstart, or of the operator.
	start, end := p.position(a.Start), p.position(p.Pos)
	if l := AsTval(lhs); l != nil {
		start, _ = l.TSpan()
	} else if lhs != nil {
		start = p.position(lstart)
	}
	if a.Op.Kind == "postfix" {
		end = p.position(a.End)
	}
	l := a.Op.Line
	// The operator's value is its one element, or the node of its tuple, which has the line's
	// captures. A span-valued line's operator is the match of its range.
	var opv any
	ok := true
	if l.Span {
		// Where the action does not read the operator's value, nothing reads the match, and it is
		// not built.
		if !l.OpUnused {
			opv = p.NewMatch(a.Start, a.End, p.Text(a.Start, a.End), false)
		}
	} else {
		opv, ok = p.ShapeSingle(l.Value, a.V, a.Start)
	}
	if !ok {
		opv = p.NewNode("tuple", a.Start, a.End, nil, false)
	}
	if l.Value.Mode == singleTuple && len(l.Scope) > 0 {
		opv = p.AttachCaptures(opv, l.Scope, a.Frame.Vals, a.Start, a.End, false)
	}
	if l.Action != nil {
		c := p.useCtxAt(TActCtx{P: p, F: a.Frame, Start: start, End: end, Cbase: len(p.Created),
			Op: opv, Lhs: lhs, Rhs: rhs})
		v := c.Result(l.Action, r.where())
		if r.OpNt != 0 {
			v = p.convertOperator(r, v)
		}
		return v, p.offsetOf(start)
	}
	// Without an action, the application is the node of the tuple (lhs, op, rhs) of the line's
	// kind, with those captures.
	var kids []any
	var fields []tfield
	switch a.Op.Kind {
	case "prefix":
		kids = p.NewVals(2)
		kids[0], kids[1] = opv, rhs
		fields = []tfield{{"op", opv}, {"rhs", rhs}}
	case "postfix":
		kids = p.NewVals(2)
		kids[0], kids[1] = lhs, opv
		fields = []tfield{{"lhs", lhs}, {"op", opv}}
	default:
		kids = p.NewVals(3)
		kids[0], kids[1], kids[2] = lhs, opv, rhs
		fields = []tfield{{"lhs", lhs}, {"op", opv}, {"rhs", rhs}}
	}
	n := p.newNodeAt("tuple", start, end, kids, false)
	n.fields = fields
	n.nt = r.OpNt // made with the named node type of the operators, if any
	return n, p.offsetOf(start)
}

// convertOperator converts v, the value of an operator of rule r, to the named node type of the
// rule's operators.
func (p *TParser) convertOperator(r *TRule, v any) any {
	n, ok := p.tconvert(r.OpNt, v)
	if !ok {
		panic(fatal{fmt.Errorf("cannot convert %s to %s in result of rule %s", ttypeName(v), r.OpNodeType, r.where())})
	}
	return n
}

// PushKid gathers v. It charges nothing: the values that the parse gathers are not an item of the cost.
func (p *TParser) PushKid(v any) { p.KidStack = append(p.KidStack, v) }
func (p *TParser) setValueField(n *TSeq, name string, v any) {
	n.set(name, v)
}

// undoCaptures is frame.undo, which charges nothing: captures are not an item of the cost.
func (p *TParser) undoCaptures(from int) {
	for i := len(p.Trail) - 1; i >= from; i-- {
		u := p.Trail[i]
		u.f.Vals[u.slot] = u.old
	}
}

func (p *TParser) valueField(n TVal, name string) (any, bool) {
	return n.TField(name)
}

// ListField materializes a typed struct's list field during an action read.
// The ordinary TField path remains independent of a parser or budget controller.
func (p *TParser) ListField(kids []any) any {
	n := &TSeq{Typ: TypeListValue, Kids: kids}
	first := true
	for _, it := range kids {
		t := AsTval(it)
		if t == nil {
			continue
		}
		start, end := t.TSpan()
		if first || int32(start) < n.Start {
			n.Start = int32(start)
		}
		if first || int32(end) > n.End {
			n.End = int32(end)
		}
		first = false
	}
	return n
}

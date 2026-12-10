// Package valueimpl is the implementation of value.Node that the runtime packages, the engine and
// the generated Go parsers share: the stored nodes that value.Node handles refer to, their data,
// kinds and fields, and the code that builds and reads them. It is not an API and not stable. Programs use
// the methods of value.Node. Generated code depends on this package through the library protocol
// version, which its ProtocolN constant names.
package valueimpl

import (
	"sort"
	"sync"
)

// Protocol55 is declared because this package serves the node representation introduced by
// protocol version 55 of the Go library of generated parsers (syntaxir.dev/sxir/pkg/runtime/libgo).
// The package declares exactly this one constant, and the library refers to it, so that a copy of
// the library embedded in a generated parser builds only against a core that serves its
// representation. When the representation changes (testdata/representation.golden records it, and
// a test fails when the two differ), this constant is replaced by the one of the protocol version
// that makes the change.
const Protocol55 = 55

// Names of the reserved node types.
const (
	TypeString  = "string"  // a node whose value is its text (literal, character class, atomic, and so on)
	TypeTuple   = "tuple"   // a sequence, or an operator of an operators rule without an action
	TypeList    = "list"    // a repetition
	TypeMissing = "missing" // literal inserted at an empty source range
	TypeError   = "error"   // range skipped by error recovery

	// Kinds of the value model that are not nodes. Their names cannot be type names.
	typeBox        = "(box)"   // a value other than a node, carried where a node pointer is expected
	TypeTupleValue = "(tuple)" // a tuple value: the Value of a tuple node
	TypeListValue  = "(list)"  // a list value: the Value of a list node, or a list made by an action
	typeShift      = "(shift)" // a shift: a stored node that a reuse placed under a distance (Shift)
)

// Data is the representation of a node. N is Node, which holds a Data as its only field, so that a
// *Node converts to a *Data[Node] and back.
type Data[N any] struct {
	// kind holds the type and rule names (Type, Rule). Nodes share it: names are interned.
	kind *Kind
	// Start and End are the range in the input, in the parse's position unit (End is exclusive).
	Start, End int32
	// text is the string value of a string node.
	text string
	// children are the elements of a flat tuple or list value; the element methods (Len, Elem,
	// All) read them, and those of a chunked list. An optional that did not match is a nil element.
	children []*N
	// fields are the struct fields and captures. Each value is a *N, int, string, bool, or nil.
	fields Fields

	// flags are the flags of the node (Flags): whether it is fresh, a terminal, and whether its
	// captures are output. One byte holds them, so that a constructor stores them as it gets them.
	flags Flags
	// chunked reports that box holds the tree of the elements of a chunked list or list value
	// (SetChunked). It is the one test of the form of the elements, so that the element methods
	// read neither the shape nor the dynamic type of box; it fills padding, so the node keeps its size.
	chunked bool
	// box is the value of an action that is not a node (a box node). A list or list value node does
	// not hold one: there the field holds the tree of a chunked list (chunked), which only the element
	// methods read.
	box any
}

// Flags are the flags of a node, which NewData and NewString set and the accessors read: FlagFresh,
// FlagTerminal and FlagLabeled.
type Flags uint8

const (
	FlagFresh    Flags = 1 << iota // the node is fresh (Data.Fresh)
	FlagTerminal                   // the node is a terminal (Data.Terminal)
	FlagLabeled                    // the node's captures are output (Data.Labeled)
)

// FlagIf returns f if cond holds, and no flag otherwise.
func FlagIf(cond bool, f Flags) Flags {
	if cond {
		return f
	}
	return 0
}

// NewData returns the data of a node of kind k with the range [start, end) and the flags f, with no
// text, elements, fields or box value.
func NewData(k *Kind, start, end int32, f Flags) Data[Node] {
	return Data[Node]{kind: k, Start: start, End: end, flags: f}
}

// NewString returns the data of a string node of kind k with the range [start, end), the text s and
// the flags f.
func NewString(k *Kind, start, end int32, s string, f Flags) Data[Node] {
	return Data[Node]{kind: k, Start: start, End: end, text: s, flags: f}
}

// WithText returns d with the text s.
func (d Data[N]) WithText(s string) Data[N] {
	d.text = s
	return d
}

// WithFields returns d with the fields fs.
func (d Data[N]) WithFields(fs Fields) Data[N] {
	d.fields = fs
	return d
}

// WithBox returns d with the box value v.
func (d Data[N]) WithBox(v any) Data[N] {
	d.SetBox(v)
	return d
}

// Kind returns the kind of the node: its type and rule names.
func (d *Data[N]) Kind() *Kind { return d.kind }

// SetKind sets the kind of the node to k.
func (d *Data[N]) SetKind(k *Kind) { d.kind = k }

// Text returns the string value of a string node.
func (d *Data[N]) Text() string { return d.text }

// SetText sets the string value of a string node to s.
func (d *Data[N]) SetText(s string) { d.text = s }

// Fields returns the struct fields and captures of the node. A caller may write the values of the
// fields it returns in place; a list that grows goes back through SetFields or SetField.
func (d *Data[N]) Fields() Fields { return d.fields }

// SetFields sets the fields and captures of the node to fs.
func (d *Data[N]) SetFields(fs Fields) { d.fields = fs }

// SetField sets the field name of the node to v, adding it if absent (SetField).
func (d *Data[N]) SetField(name string, v any) { SetField(&d.fields, name, v) }

// Box returns the value of a box node, the value of an action that is not a node, and nil for any
// other node.
func (d *Data[N]) Box() any {
	if d.chunked {
		return nil
	}
	return d.box
}

// SetBox sets the value of a box node to v.
func (d *Data[N]) SetBox(v any) { d.box, d.chunked = v, false }

// Fresh reports that the node was created in the rule body currently being evaluated and has not
// yet been returned to any rule. That rule may freely modify a fresh node.
func (d *Data[N]) Fresh() bool { return d.flags&FlagFresh != 0 }

// SetFresh sets whether the node is fresh.
func (d *Data[N]) SetFresh(b bool) { d.flags = d.flags&^FlagFresh | FlagIf(b, FlagFresh) }

// Terminal reports that the node is a terminal.
func (d *Data[N]) Terminal() bool { return d.flags&FlagTerminal != 0 }

// SetTerminal sets whether the node is a terminal.
func (d *Data[N]) SetTerminal(b bool) { d.flags = d.flags&^FlagTerminal | FlagIf(b, FlagTerminal) }

// Labeled reports that the captures in the fields are output (source information was requested).
func (d *Data[N]) Labeled() bool { return d.flags&FlagLabeled != 0 }

// SetLabeled sets whether the captures in the fields are output.
func (d *Data[N]) SetLabeled(b bool) { d.flags = d.flags&^FlagLabeled | FlagIf(b, FlagLabeled) }

// Kind is the pair of type and rule names of nodes. Kinds are interned (KindOf), so that a node
// holds one pointer for both names.
type Kind struct {
	Type, Rule string
	Reserved   int // the index of a reserved type in reservedTypes with no rule, or -1
	// Base is the index in reservedTypes of what the nodes are: the reserved type itself, with or
	// without a rule, or for a named node type the string, tuple or list node it converts. It is
	// -1 for a struct.
	Base int
}

// TypeName returns the type name of k, or "" for a nil kind.
func (k *Kind) TypeName() string {
	if k == nil {
		return ""
	}
	return k.Type
}

// IsNodeType reports whether k is the kind of a named node type.
func (k *Kind) IsNodeType() bool {
	return k != nil && k.Base >= 0 && k.Type != reservedTypes[k.Base]
}

// RuleName returns the rule name of k, or "" for a nil kind.
func (k *Kind) RuleName() string {
	if k == nil {
		return ""
	}
	return k.Rule
}

var reservedTypes = [...]string{TypeString, TypeTuple, TypeList, TypeError, TypeMissing, typeBox, TypeTupleValue, TypeListValue, typeShift}

// The indexes in reservedTypes of the bases of node kinds.
const (
	BaseString = iota
	BaseTuple
	BaseList
	BaseError
	BaseMissing
)

// Kinds of the reserved types without a rule.
var (
	MatchKind   = KindOf(TypeString, "")
	SeqKind     = KindOf(TypeTuple, "")
	ListKind    = KindOf(TypeList, "")
	ErrorKind   = KindOf(TypeError, "")
	MissingKind = KindOf(TypeMissing, "")

	BoxKind        = KindOf(typeBox, "")
	TupleValueKind = KindOf(TypeTupleValue, "")
	ListValueKind  = KindOf(TypeListValue, "")
	// ShiftKind is the kind of shift objects (Shift). No rule names it, and the kind of no node of a
	// parse outside a Document is it.
	ShiftKind = KindOf(typeShift, "")
)

var kinds sync.Map // [2]string → *Kind

// KindOf returns the interned kind of the type and rule names. It is meant for compilation and
// loading; parsing uses kinds prepared then.
func KindOf(typ, rule string) *Kind {
	key := [2]string{typ, rule}
	if k, ok := kinds.Load(key); ok {
		return k.(*Kind)
	}
	k := &Kind{Type: typ, Rule: rule, Reserved: -1, Base: -1}
	for i, t := range reservedTypes {
		if t == typ {
			k.Base = i
			if rule == "" {
				k.Reserved = i
			}
		}
	}
	actual, _ := kinds.LoadOrStore(key, k)
	return actual.(*Kind)
}

// NodeTypeKind returns the interned kind of the nodes of the named node type typ that convert a
// node of the base (BaseString, BaseTuple or BaseList). It has no rule.
func NodeTypeKind(typ string, base int) *Kind {
	// The key cannot be that of a rule, whose name has no NUL.
	key := [2]string{typ, "\x00" + reservedTypes[base]}
	k, ok := kinds.Load(key)
	if !ok {
		k, _ = kinds.LoadOrStore(key, &Kind{Type: typ, Reserved: -1, Base: base})
	}
	return k.(*Kind)
}

// RuleKinds are the kinds of a rule's nodes: those of the reserved types, which the rule gives its
// name to (finish).
type RuleKinds struct {
	reserved [len(reservedTypes)]*Kind
}

// NewRuleKinds returns the kinds of the nodes of the rule.
func NewRuleKinds(rule string) RuleKinds {
	var rk RuleKinds
	for i, t := range reservedTypes {
		rk.reserved[i] = KindOf(t, rule)
	}
	return rk
}

// Named returns the kind k with the rule's name. A node of a named node type keeps no rule.
func (rk *RuleKinds) Named(k *Kind, rule string) *Kind {
	if k.Reserved >= 0 {
		return rk.reserved[k.Reserved]
	}
	if k.Base >= 0 {
		return k
	}
	return KindOf(k.Type, rule)
}

// NodeField is a field of a node (a struct field or a capture).
type NodeField struct {
	Name  string
	Value any
}

// Fields is the list of a node's fields. Each name appears at most once.
type Fields []NodeField

// Get returns the value of the field name.
func (fs Fields) Get(name string) (any, bool) {
	for i := range fs {
		if fs[i].Name == name {
			return fs[i].Value, true
		}
	}
	return nil, false
}

// SetField sets the field name of fs to v (adding it if absent).
func SetField(fs *Fields, name string, v any) {
	for i := range *fs {
		if (*fs)[i].Name == name {
			(*fs)[i].Value = v
			return
		}
	}
	*fs = append(*fs, NodeField{name, v})
}

// Sorted returns a copy sorted lexicographically by name.
func (fs Fields) Sorted() Fields {
	c := append(Fields(nil), fs...)
	sort.Slice(c, func(i, j int) bool { return c[i].Name < c[j].Name })
	return c
}

// Shape is what a node stands for in the value model.
type Shape uint8

const (
	ShapeString     Shape = iota // a node whose value is a string (Text)
	ShapeTuple                   // a node whose value is a tuple (Children)
	ShapeList                    // a node whose value is a list (Children)
	ShapeError                   // an error value of recovery (Error or Missing)
	ShapeBox                     // a box carrying a value other than a node
	ShapeTupleValue              // a tuple value (Children)
	ShapeListValue               // a list value (Children)
	ShapeStruct                  // a struct value (Fields)
	ShapeShift                   // a shift object, which stands for its target under a distance (Shift)
)

// baseShapes are the shapes of the nodes of the kinds of each base (Kind.Base).
var baseShapes = [len(reservedTypes)]Shape{ShapeString, ShapeTuple, ShapeList, ShapeError, ShapeError, ShapeBox, ShapeTupleValue, ShapeListValue, ShapeShift}

// ShapeOfKind returns what a node of the kind stands for, given whether it is a terminal.
func ShapeOfKind(k *Kind, terminal bool) Shape {
	if k != nil && k.Base >= 0 {
		return baseShapes[k.Base]
	}
	if terminal {
		return ShapeString
	}
	return ShapeStruct
}

// CaptureLocation is where a capture of a node is: a path of tuple indexes into the node's
// value, or, for a capture whose value is not an element (one in a positive lookahead), its value.
type CaptureLocation struct {
	Name  string
	Path  []int
	Side  bool
	Value any
}

// CaptureLocations returns the locations of the captures of the tuple node d, in name order. A
// capture is located by the identity of its value among the elements of d's tuple and of the
// tuples nested in it, nearest first; a capture that did not match is left out.
func CaptureLocations(d *Data[Node]) []CaptureLocation {
	var out []CaptureLocation
	for _, f := range d.fields.Sorted() {
		v, ok := f.Value.(*Node)
		if !ok || v == nil {
			if f.Value != nil {
				out = append(out, CaptureLocation{Name: f.Name, Side: true, Value: f.Value})
			}
			continue
		}
		if path, found := ElementPath(d, v); found {
			out = append(out, CaptureLocation{Name: f.Name, Path: path})
		} else {
			out = append(out, CaptureLocation{Name: f.Name, Side: true, Value: v})
		}
	}
	return out
}

// ElementPath returns the path of the slot value x, read in the tuple node d, among the elements
// of d and of the tuple nodes nested in it, breadth first. Identity is the reference: an element
// is x when it denotes the same stored node at the same distance, whether either slot holds the
// node or a shift object of it.
func ElementPath(d *Data[Node], x *Node) ([]int, bool) {
	type item struct {
		d    *Data[Node]
		dist int32
		path []int
	}
	xt, xd := Follow(x, 0)
	queue := []item{{d, 0, nil}}
	for len(queue) > 0 {
		it := queue[0]
		queue = queue[1:]
		for i, r := range it.d.All() {
			c, cd := Follow(r.Node, it.dist+r.Dist)
			if c == nil {
				continue
			}
			path := append(append([]int{}, it.path...), i)
			if c == xt && cd == xd {
				return path, true
			}
			if ShapeOfKind(c.d.kind, c.d.Terminal()) == ShapeTuple && c.d.kind.RuleName() == "" {
				queue = append(queue, item{&c.d, cd, path})
			}
		}
	}
	return nil, false
}

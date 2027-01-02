// Package core is the Core IR of SyntaxIR: typed parsing expressions whose observable effects are
// explicit, built once from a checked grammar (design 062). Optimizations are rewrites of Core IR
// with stated preconditions, and each target lowers from it.
//
// A Module holds the rules of one program variant with what they share: the interned
// expectations and character classes, the checked types, the declared variables and the call
// graph. A rule's body is a tree of Nodes; each node carries Attrs: whether its value is wanted,
// its value shape and the budget it spends, set when it is built, and whether it is nullable, its
// first terminal and a summary of its effects, computed by Analyze. Actions, predicates and
// bindings are action expressions, whose names are resolved to capture slots, lambda parameters, Operators
// Rule locals and variables, and which carry their checked types.
//
// The package depends on nothing of the engine: checked types are handles the engine makes
// (Type), and the handles of a cast (Cast.Check, Cast.Key) carry what only a backend needs.
//
// The package stays one package: its nodes, analyses and rewrites share the unexported form of a
// Module, and a split would add exported surface between them.
package core

import "syntaxir.dev/sxir/internal/cancel"

// Module is a program variant in Core IR.
type Module struct {
	// Rules holds the rules by ID, value-free twins included.
	Rules []*Rule
	// Starts holds the IDs of the start rules.
	Starts []int
	// Exps holds the expectations that nodes record, by ExpID.
	Exps []string
	// Classes holds the character classes of the nodes: equal classes are one Class.
	Classes []*Class
	// Types holds the named types of the grammar by name.
	Types map[string]Type
	// Statics holds the static value types of the module in the order of their names: the struct types,
	// the string node types and the joins of them that the value of a rule, or a field of one of them, has.
	// It is empty unless Typed.
	Statics []*Static
	// Vars holds the declared variables, in declaration order.
	Vars []*VarDecl
	// Calls holds, for each rule, the rules its body calls (Call nodes), in increasing order.
	Calls [][]int
	// SCC holds, for each rule, its strongly connected component of the call graph: rules call
	// each other, directly or not, exactly when they are in the same component.
	SCC []int
	// Cyclic reports, for each component, that its rules are on a cycle of calls: it has more
	// than one rule, or its rule calls itself.
	Cyclic []bool
	// Typed reports that the module carries the checked types of the program: every action expression but a
	// lambda, every capture slot and every rule's value have one.
	Typed bool
	// Control is the control of the work that builds the module (the parse that first needs it),
	// or nil. The analysis, the passes and Verify poll it for each rule they visit, so that cancelled
	// work stops inside them; a cancellation unwinds as cancel.Cancellation.
	Control *cancel.Control
	// LastID is the greatest node ID of the module (Number, NewID).
	LastID NodeID
	// LastActionExprID is the greatest action expression ID of the module (Number).
	LastActionExprID ActionExprID
	// Origin is the origin map of the module: the grammar expression that each node was built from,
	// by node ID, and the action expression of the grammar that each action expression was built
	// from, by its ID, which elaborate records when asked; empty if it was not. It is read only after
	// the build, so copies of the module share it (Clone).
	Origin Origin
}

// Static is a static value type: a struct type, a string node type (a node type whose value is a string and
// which has no captures: a named one, or the plain node[string] of the captures of terminals, classes and
// #atomic expressions, named PlainString), a join of struct types and named string node types, or the type of
// a list that is a field of a struct type. Every value of a rule or of a field with the static type is a
// struct or a node of the type or of a member of the join, or such a list. No rule has the static type of a
// list.
type Static struct {
	// Name is the name of the struct type or the named string node type, PlainString, or the members of the
	// join as the type prints them.
	Name string
	// String says that the type is a string node type.
	String bool
	// Fields are the fields of a struct type, in the order it declares them.
	Fields []StaticField
	// Members are the names of the struct types and string node types of a join; nil for any other type.
	Members []string
	// List says that the type is a list, and Elem is the static value type of its elements, or empty if
	// they have none.
	List bool
	Elem string
	// Type is the checked type.
	Type Type
}

// PlainString is the name of the static value type of the string node type without a name, node[string]: the
// value of a capture of a terminal, a class or an #atomic expression.
const PlainString = "node[string]"

// StaticField is a field of a struct type: Static is the name of its static value type, or empty if
// it has none.
type StaticField struct{ Name, Static string }

// Type is a checked type: a handle that the engine makes and the backends read. Core compares
// handles only for identity.
type Type any

// VarDecl is a declared variable.
type VarDecl struct {
	Name string
	Type Type
	// Init is the initial value: an int, a string, a bool or nil.
	Init any
}

// ExpID identifies an expectation of the module (Module.Exps).
type ExpID int

// Rule is a rule of a module.
type Rule struct {
	ID   int
	Name string
	// Where names the rule in the message of a failed action.
	Where string
	// Type is the checked type of the rule's value, or nil if it is not known (a value-free
	// twin).
	Type Type
	// Static is the name of the static value type of the rule's value (Module.Statics), or empty if it
	// has none.
	Static string
	// List is the name of the type of the rule's value if that is the type of a list that some struct
	// type of Module.Statics has as a field, otherwise empty.
	List string
	// Body is the expression the rule matches; an *OperatorsRule for an Operators Rule.
	Body Node
	// Want reports that the body's value is used: false for a value-free twin and for a rule
	// whose action reads only captures.
	Want bool
	// Scope holds the rule's capture slots, in slot order.
	Scope []Slot
	// FreshFrame reports that each evaluation of the body opens a frame of its own although the
	// scope has no slots, instead of the one empty frame that the frames of no slots share (the
	// setting empty-scopes off at the rule).
	FreshFrame bool
	// Finish is how the rule makes its value from its body's value and its captures.
	Finish Finish
	Policy Policy
	// Twin is the value-free twin of the rule, if it has one.
	Twin *Rule
}

// Slot is a capture slot of a scope.
type Slot struct {
	Name string
	// Type is the checked type of the captured value, or nil if the capture has no value type
	// (a capture that never builds one, as in a value-free twin).
	Type Type
	// Text marks a text slot of a rule's own scope: every capture that sets it is a text capture
	// (Capture.Text), so that a function may hold the range of the match in the slot, which the rule's
	// actions and predicates read only as its text. It is a fact of the program, which no setting
	// changes; the backend chooses the text slots that its functions hold as ranges.
	Text bool
}

// SlotNames returns the names of the slots, in order.
func SlotNames(s []Slot) []string {
	if s == nil {
		return nil
	}
	names := make([]string, len(s))
	for i, x := range s {
		names[i] = x.Name
	}
	return names
}

// Policy is how a rule is called.
type Policy struct {
	// Memo reports that ordinary parses memoize the rule; Transient that only Documents do.
	Memo, Transient bool
	// Plain reports that the rule is never memoized outside Documents and has no captures.
	Plain bool
	// Threshold reports a threshold rule (corepass.ThresholdRules), which is never plain: its body
	// tests where its repetitions end whether the evaluation is long (flow.reach), and its calls keep
	// the evaluations that are as threshold entries.
	Threshold bool
	// Direct reports a threshold rule without captures whose printed calls may evaluate the body
	// directly inside the threshold call, as the call of a plain rule does, instead of through the
	// call protocol: the same lookups, stores and units, without a capture frame. Only a backend
	// that prints the calls of a rule reads it.
	Direct bool
	// StoreAll makes every evaluation of the threshold rule long, so that each stores: the
	// experiment control of the threshold policy (elaborate.ThresholdStoreAll).
	StoreAll bool
	// Step reports a step rule of a direct left recursion (elaborate.DecideSteps): a rule called only
	// from the body of a leader, whose body begins with the left call of the leader. Outside
	// Documents, observed parses and token insertion, its call from the leader's body leaves out the
	// generic call protocol, and its left call is answered from the growth of the leader in progress.
	Step bool
	// Rec reports that the rule is on a cycle of the call graph: its entries count against the
	// nesting limit.
	Rec bool
	// Leader reports a left-recursion leader, whose growth the runtime owns.
	Leader bool
	// Splice reports a rule that makes no node of its own.
	Splice bool
	// NoValue reports a value-free twin.
	NoValue bool
	// Seen is the rule's index among the rules memoized from their second call, or -1.
	Seen int
	// Vars are the variables the rule or its callees read.
	Vars []string
}

// FinishKind selects how a rule makes its value.
type FinishKind uint8

const (
	// FinishNone: the value is nil (a value-free twin).
	FinishNone FinishKind = iota
	// FinishAction: the value is the Action expression.
	FinishAction
	// FinishSplice: the value is the body's value, which the rule does not wrap.
	FinishSplice
	// FinishScope: the value is the scope value of the body, with the captures attached.
	FinishScope
)

// Finish is how a rule makes its value.
type Finish struct {
	Kind   FinishKind
	Action ActionExpr
	// Shape is the shape of the body's value (FinishScope).
	Shape Shape
	// NodeType, if not "", is the named node type the value is converted to.
	NodeType string
}

// Shape is the static shape of the value of an expression (the runtime's Shaper).
type Shape struct {
	// Elems reports that the expression's value is the tuple node of its elements.
	Elems bool
	// K is the number of valued elements.
	K int
	// Mode is how the value where it takes one element is made.
	Mode SingleMode
	// Tuple reports that the value of a scope with this body is the tuple node.
	Tuple bool
	// Shared reports that the tuple node is shared through a splice rule's memo entry.
	Shared bool
	// Scope is what the expression gives where the body of a rule, of a repetition or of an operand line
	// makes the tuple of the value of the rule, the iteration or the operand in its parts (check.ShapeCache.BodyTuple).
	Scope ScopePart
}

// Element returns the shape from which the value of an iteration or an operand is made whose body has the
// shape s: s itself, or, for a body that gives the tuple of that value in its parts, that of a sequence, whose
// value is the tuple node as it is.
func (s Shape) Element() Shape {
	if s.Scope == ScopeOwn {
		return Shape{Elems: true, K: 1, Mode: SingleTuple, Tuple: true}
	}
	return s
}

// ScopePart is how a part of the body of a rule, of a repetition or of an operand line gives the tuple of
// the value of the rule, the iteration or the operand.
type ScopePart uint8

const (
	// ScopeNone: the part is not one that gives the tuple, or is a sequence, whose value is the tuple.
	ScopeNone ScopePart = iota
	// ScopeOwn: the choice, option, label or recovery gives the tuple that its own parts give. What it
	// gives without a match of its body, the nil of an option or the error of a recovery, is wrapped in
	// a tuple of one element.
	ScopeOwn
	// ScopeWrap: the value of the part, nil if it has none, is wrapped in a tuple of one element where
	// it takes one element.
	ScopeWrap
)

// ScopePasses reports that the value of a scope whose body has the shape s is the node that the body
// made, not a tuple made around it or a copy of it.
func (s Shape) ScopePasses() bool { return s.passes(s.Tuple) }

// singlePasses is ScopePasses for the value of an expression of the shape s where it takes one element.
// A value that is wrapped in the tuple of the rule (ScopeWrap) is an element of that tuple.
func (s Shape) singlePasses() bool {
	return s.Scope != ScopeWrap && s.Mode != SingleNone && s.passes(s.Mode == SingleTuple)
}

func (s Shape) passes(tuple bool) bool {
	if tuple {
		return s.Elems && !s.Shared
	}
	return !s.Elems
}

// SingleMode is how the value of an expression is made where it takes one element (an
// alternative, the operand of an option, a captured or recovered expression).
type SingleMode uint8

const (
	// SingleNone: no value.
	SingleNone SingleMode = iota
	// SinglePass: the value of the element itself.
	SinglePass
	// SingleTuple: the tuple node of the elements.
	SingleTuple
)

// Class is a character class.
type Class struct {
	Ranges  []Range
	Negated bool
	// Exp is the expectation the class records on failure.
	Exp ExpID
}

// Range is an inclusive range of code points.
type Range struct{ Lo, Hi rune }

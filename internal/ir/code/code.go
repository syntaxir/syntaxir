// Package code is the structured code that Exec IR is written in (design 065): modules of
// operations and functions over them, with no operation of its own. The operations of the parser VM
// that every target implements are declared by internal/ir/code/exec, and the compositions that
// drive them by internal/ir/code/exec/compose.
//
// A Module declares the parser VM. Its abstract state is a set of Components (the memo table, the
// budget, ...) and Registers (scalar state such as the position). An Op is an operation of the
// parser VM: a transition of the abstract state with a signature, a behavior contract, the
// precondition that its callers guarantee, the components it reads and writes, a bound on its work,
// and the features it belongs to. An Op states what happens, not how: each
// target implements it in its own language, and the conformance suite checks the implementation
// against the contract. Handles are opaque values that operations return and take, such as a memo
// entry.
//
// A Func is a composition: structured control over operations, other functions and scalar values.
// A Block has a label, and an Exit to it continues after the block; a Loop repeats its body until a
// Break or an Exit leaves it, and a Continue starts its next iteration; an If branches. Locals are
// scalars and handles; data structures live inside operations, where targets choose them. A Func
// has no exceptions: an operation marked NoReturn ends the parse when it does not return (for
// example when the budget is exhausted). Statements after an Exit, Break, Continue or Return are
// unreachable; Exec IR may hold them, and a backend leaves them out.
//
// Modules are built with the functions of build.go, checked by Verify, listed by String and run by
// Run, which executes a Func against a Machine that implements the operations. Run is how Go runs
// conformance cases against reference models and bound implementations.
package code

import (
	"fmt"
	"reflect"
	"slices"
)

// Kind is the kind of a Type.
type Kind uint8

const (
	KInvalid Kind = iota
	// KBool is a truth value.
	KBool
	// KInt is a position or a count: at least 32 bits and exact up to 2^53 on every target.
	KInt
	// KI32, KU32 and KU64 are sized integers with defined wraparound, for packed fields and counters.
	KI32
	KU32
	KU64
	// KHandle is an opaque value of a declared HandleType.
	KHandle
	// KStatic is a value of a declared StaticType, held in the form that the target gives values of
	// that type.
	KStatic
	// KMark is a height of the scratch stack of a list type, and KRange the elements between two
	// heights of it: Handle names the StaticType of the list.
	KMark
	KRange
	// KStr is a value of a static type of the offsets form (Module.Offsets), of which no node is made yet:
	// of a string node type (StaticType.String), the two offsets of its match; of a join that holds one, such
	// offsets with the string node type, or a value of another member. Handle names the StaticType.
	KStr
)

// Type is the type of a value: a scalar kind, a handle with the name of its HandleType, or a static
// value type with the name of its StaticType. As a parameter or a result of an operation with a typing
// rule (Op.Typing), KStatic with no name stands for a type that the rule checks.
type Type struct {
	Kind   Kind
	Handle string
}

// The scalar types.
var (
	TBool = Type{Kind: KBool}
	TInt  = Type{Kind: KInt}
	TI32  = Type{Kind: KI32}
	TU32  = Type{Kind: KU32}
	TU64  = Type{Kind: KU64}
)

// THandle returns the type of handles of the HandleType name.
func THandle(name string) Type { return Type{Kind: KHandle, Handle: name} }

// TStatic returns the type of values of the StaticType name.
func TStatic(name string) Type { return Type{Kind: KStatic, Handle: name} }

// TMark returns the type of the heights of the scratch stack of the list type name, and TRange that of
// the ranges of its elements.
func TMark(name string) Type  { return Type{Kind: KMark, Handle: name} }
func TRange(name string) Type { return Type{Kind: KRange, Handle: name} }

// TStr returns the type of a value of the static type name in the offsets form (Module.Offsets).
func TStr(name string) Type { return Type{Kind: KStr, Handle: name} }

// TChecked stands, in the signature of an operation with a typing rule, for a type that the rule
// checks (a parameter) or gives (a result).
var TChecked = Type{Kind: KStatic}

func (t Type) String() string {
	switch t.Kind {
	case KBool:
		return "bool"
	case KInt:
		return "int"
	case KI32:
		return "i32"
	case KU32:
		return "u32"
	case KU64:
		return "u64"
	case KHandle, KStatic:
		if t == TChecked {
			return "checked"
		}
		return t.Handle
	case KMark:
		return "mark<" + t.Handle + ">"
	case KRange:
		return "range<" + t.Handle + ">"
	case KStr:
		return "str<" + t.Handle + ">"
	}
	return "invalid"
}

// integer reports whether t is one of the integer types.
func (t Type) integer() bool { return t.Kind >= KInt && t.Kind <= KU64 }

// Module is a parser VM declaration with its compositions.
type Module struct {
	Name string
	// Stage names the stage of Code IR that the module is at ("flow", "exec"), or is empty for a
	// module of no stage (the declarations of a dialect, a conformance case). Dialects are the
	// dialects whose operations are legal at the stage: Verify rejects a module of a stage that
	// declares an operation of another dialect, so that a conversion's postcondition (no operation
	// of the dialect it converts from remains) is checked by verifying its result.
	Stage    string
	Dialects []string
	// Features are the boolean constants that a function can be specialized for (budget,
	// document, ...).
	Features   []string
	Components []*Component
	Registers  []*Register
	Handles    []*HandleType
	// Statics are the static value types of the module, which its operations with typing rules and
	// the registers of its functions name.
	Statics []*StaticType
	Ops     []*Op
	Funcs   []*Func
	// Attrs holds the attributes that a dialect gives the module, such as the tables that the
	// immediates of grammar code index (prim.Tables). No pass changes them, so a copy of the module
	// (Clone) shares them.
	Attrs any
}

// Component is a part of the abstract state that only the operations declaring it may write.
type Component struct {
	Name string
	Doc  string
}

// Register is a scalar of the abstract state, such as the position.
type Register struct {
	Name string
	Type Type
	Doc  string
}

// HandleType is a type of opaque values. Its Component is the state component whose operations
// make its values.
type HandleType struct {
	Name      string
	Component string
	Doc       string
	// Callable, if not nil, makes the values of the type code that a Call with Fn applies: it states
	// the types of the arguments and of the results of that application. The type is how a target holds
	// code that Exec IR does not write as a function of the module (an action expression of a predicate or a binding).
	Callable *Signature
}

// StaticType is a type of values whose form the target fixes when it prints the code, rather than a
// handle that the runtime inspects: a struct type with the types of its fields, a join of struct types,
// or a list with the type of its elements. A handle type and a static type of one name are different types.
type StaticType struct {
	Name string
	// Fields are the fields of a struct type, in the order of its declaration. The type of a field is
	// a static type of the module, or the handle type of the values of the runtime for a field whose
	// store converts them.
	Fields []Param
	// Members are the names of the struct types and string node types that a join holds; nil for any other
	// type.
	Members []string
	// Elem is the type of the elements of a list, a static type or the handle type of the values of the
	// runtime as for a field; its Kind is KInvalid for any other type.
	Elem Type
	// String says that the type is a string node type: a named node type of the grammar whose value is a
	// string and which has no captures. A register of the type holds the node, and one of TStr the offsets
	// of the match that it is made of.
	String bool
	// Held says that the registers of a join that holds a string node type hold its values in the offsets form
	// (Module.Offsets), of which no node is made until a store or a box needs one; false for any other type.
	Held bool
	// Source is the type of the language that the target names the form of the values by.
	Source any
}

// IsList reports whether t is a list type.
func (t *StaticType) IsList() bool { return t.Elem.Kind != KInvalid }

// Holds reports whether every value of the static type x is one of t: they are the same type, or t is a
// join that holds x, or every member of the join x.
func (t *StaticType) Holds(x *StaticType) bool {
	if t.Name == x.Name {
		return true
	}
	if t.Members == nil {
		return false
	}
	if x.Members == nil {
		return slices.Contains(t.Members, x.Name)
	}
	for _, m := range x.Members {
		if !slices.Contains(t.Members, m) {
			return false
		}
	}
	return true
}

// Static returns the static value type name that m declares, or nil.
func (m *Module) Static(name string) *StaticType {
	for _, t := range m.Statics {
		if t.Name == name {
			return t
		}
	}
	return nil
}

// Offsets reports whether a register of the static type name holds its values in the offsets form (TStr):
// name is a string node type, or a held join (StaticType.Held), whose values a register may hold as the
// offsets of the match of a string node, of which no node is made yet.
func (m *Module) Offsets(name string) bool {
	t := m.Static(name)
	return t != nil && (t.String || t.Held && m.HoldsString(t))
}

// HoldsString reports whether the static type t is a join that holds a string node type.
func (m *Module) HoldsString(t *StaticType) bool {
	return slices.ContainsFunc(t.Members, func(n string) bool {
		s := m.Static(n)
		return s != nil && s.String
	})
}

// Signature is the parameter and result types of the application of a callable handle.
type Signature struct {
	Params  []Type
	Results []Type
}

// Param is a named parameter of an operation or a function.
type Param struct {
	Name string
	Type Type
}

// Op is an operation of the parser VM.
type Op struct {
	Name string
	// Component is the state component the operation belongs to.
	Component string
	Params    []Param
	// Variadic reports that the last parameter repeats: a call passes zero or more arguments of its
	// type in its place.
	Variadic bool
	Results  []Type
	// Reads and Writes are the components and registers the operation reads and writes. An operation
	// may write only its own component and registers; a primitive one, which stands for the work of
	// several components of the runtime, may write theirs too, so that passes see every state it
	// changes.
	Reads, Writes []string
	// Features are the features the operation exists in; a function may call it only if it is
	// specialized for all of them. Empty means every build.
	Features []string
	// NoReturn reports that the operation may end the parse instead of returning (an interruption).
	NoReturn bool
	// Contract is the behavior every implementation provides, in prose.
	Contract string
	// Requires is the precondition that callers guarantee; behavior outside it is unspecified, and
	// the conformance suite does not generate it.
	Requires string
	// Cost bounds the work of one call (Cost).
	Cost Cost
	// Laws are facts about the operation that passes may use.
	Laws []string
	// Kind is how the operation's behavior is specified and checked.
	Kind OpKind
	// Dialect is the dialect that declares the operation ("flow", "action", "exec"), or empty for an
	// operation that a module declares for itself (a conformance case's helpers). A module of a
	// stage (Module.Stage) declares only operations of the dialects legal at it.
	Dialect string
	// Imm describes the immediate operand of the operation, a static datum of the call that is not
	// a value of Code IR (a literal, a character class, an expectation, an action expression of the grammar), or
	// is empty when the operation takes none. A call of the operation holds it in Call.Imm, which
	// backends read and passes keep.
	Imm string
	// ImmType, if not nil, is the Go type of the immediate operand: Verify checks that Call.Imm has
	// it (or implements it, for an interface type).
	ImmType reflect.Type
	// Typing, if not nil, is the typing rule of the operation beyond its signature: given the types of
	// the arguments of the call c in the module m, which have the types of the parameters other than
	// TChecked, it returns the types of the results, or an error if the call has no type. Verify
	// applies it to each call.
	Typing func(m *Module, c *Call, args []Type) ([]Type, error)
	// FormatImm, if not nil, returns the immediate operand of a call as listings of the module print
	// it (FuncStringIn); otherwise they print it with %v.
	FormatImm func(imm any) string
}

// OpKind is how the behavior of an operation is specified and checked.
type OpKind uint8

const (
	// OpModeled is an operation with a reference model and conformance cases.
	OpModeled OpKind = iota
	// OpHost is an operation with a contract and a cost bound but no reference model, because its
	// effect lies outside the abstract machine's state or is not observable in the parse result:
	// input buffers, memory the parse lets go of, callbacks and cancellation. It has no conformance
	// cases; the bound is checked against the work that the target charges under the budget feature.
	OpHost
	// OpPrimitive is a leaf of grammar code that each target prints in place, in its own form: it
	// has a contract and a cost bound, and the conformance and printed tests bind it per target.
	OpPrimitive
)

var opKindNames = [...]string{"op", "host op", "primitive op"}

func (k OpKind) String() string { return opKindNames[k] }

// Cost bounds the work of one call of an operation, in steps: at most Const plus, for each term, Coef
// times the value of its Quantity. A quantity is an abstract measure of the state before the call,
// such as the number of entries at a position, which the reference model of the component computes.
// A target with the budget feature charges its budget for that work: its charges are its own,
// deterministic for a given target and within the bound (design 065, decision 9). Work is not a
// compute unit (spec/runtime/parsing.md#compute-units): a parse that counts compute units counts the
// events that the compositions count and those that an operation's contract says it counts, and
// nothing for the rest of the work, which the bound keeps within a constant of the grammar for each
// event.
type Cost struct {
	Const int
	Terms []CostTerm
}

// CostTerm is one term of a Cost.
type CostTerm struct {
	Coef     int
	Quantity string
}

func (c Cost) String() string {
	s := fmt.Sprint(c.Const)
	for _, t := range c.Terms {
		s += fmt.Sprintf(" + %d*%s", t.Coef, t.Quantity)
	}
	return s
}

// Func is a composition: a function of Exec IR.
type Func struct {
	Name    string
	Params  []Param
	Results []Type
	// Locals are declared at the function's entry, with the zero value of their type (false, 0,
	// the null handle), and are visible in the whole body. Code lowered from a lower level
	// declares its variables here; compositions declare theirs with Let where they are needed.
	Locals []Param
	// Features are the features the function is specialized for.
	Features []string
	Body     *Block
	// Doc describes the function; backends print it as the comment of the printed function.
	Doc string
	// NoInline asks backends that can to keep the function out of its callers' bodies, so that a
	// caller's guard stays small enough to inline and the function runs only when the guard fails.
	NoInline bool
	// Derived, if not nil, says that a pass made the function from another one of the module, so that a
	// backend names the pass and that function as the source of the printed function.
	Derived *Derived
	// Attrs holds the attributes that a dialect gives the function (the Flow dialect's function
	// attributes); the base keeps them and does not read them.
	Attrs any
}

// Derived names where a function that a pass made comes from: the pass and the function of the module
// whose body it holds a part of.
type Derived struct{ Pass, From string }

// Stmt is a statement.
type Stmt interface{ stmt() }

// Block is a sequence of statements. An Exit to its Label (if not empty) continues after it.
type Block struct {
	Label string
	Stmts []Stmt
}

// Loop repeats Body. A Break or an Exit to Label leaves it; a Continue to Label starts the next
// iteration. Init, if not nil, runs once before the loop; Cond, if not nil, is checked before each
// iteration, and the loop ends when it does not hold; Post, if not nil, runs after each iteration,
// including one that a Continue ends.
type Loop struct {
	Label string
	Init  *Set
	Cond  Expr
	Post  *Set
	Body  *Block
}

// If runs Init, if not nil, and then Then when Cond holds, and Else (which may be nil) otherwise.
type If struct {
	Init       *Set
	Cond       Expr
	Then, Else *Block
}

// Let declares new locals Names with the values of Value: one name for an expression, as many as
// the results of a call.
type Let struct {
	Names []string
	Value Expr
}

// Set assigns the places Dst: with one value per place, the values in order (all are evaluated
// first); with one call of as many results as places, its results.
type Set struct {
	Dst    []Place
	Values []Expr
}

// Place is what a Set assigns: a local, a register if Reg, or nothing if Name is empty (the value
// is discarded).
type Place struct {
	Name string
	Reg  bool
}

// Comment is a comment for readers of printed code; it does nothing.
type Comment struct{ Text string }

// Do calls an operation or a function for its effects and discards its results.
type Do struct{ Call *Call }

// Exit continues after the enclosing block labeled Label.
type Exit struct{ Label string }

// Break leaves the enclosing loop labeled Label; Continue starts its next iteration.
type Break struct{ Label string }
type Continue struct{ Label string }

// Return returns from the function with Values.
type Return struct{ Values []Expr }

// Protect runs Body and then Finally, its cleanup, however Body ends: when it runs to its end,
// when it returns, and when an operation ends the parse (an Interrupt) or the host unwinds through
// it. A Protect is the last statement of its function's body, so that its cleanup runs as the
// function ends, after the values of a return are computed. The cleanup holds no exit, break,
// continue, return, loop, nested Protect or Assert; it assigns only its own locals, reads no
// register, and calls no function and no operation that reads or writes a register or may end the
// parse. It reads the parameters and the locals declared before the Protect, not those of Body. A
// target prints it as its form of unwinding cleanup (a deferred call in Go, try and finally in
// TypeScript).
type Protect struct {
	Body, Finally *Block
}

// Assert fails a conformance case when Cond does not hold. Compositions do not use it.
type Assert struct {
	Cond Expr
	Msg  string
}

func (*Block) stmt()    {}
func (*Loop) stmt()     {}
func (*If) stmt()       {}
func (*Let) stmt()      {}
func (*Set) stmt()      {}
func (*Do) stmt()       {}
func (*Exit) stmt()     {}
func (*Break) stmt()    {}
func (*Continue) stmt() {}
func (*Return) stmt()   {}
func (*Assert) stmt()   {}
func (*Protect) stmt()  {}
func (*Comment) stmt()  {}

// Expr is an expression.
type Expr interface{ expr() }

// Const is a constant: Value holds a bool for KBool, an int64 for KInt, an int32 for KI32, a
// uint32 for KU32 and a uint64 for KU64. The only constant of a handle type is the null handle,
// whose Value is nil; a static value type has none.
type Const struct {
	Type  Type
	Value any
}

// Local reads a local or a parameter.
type Local struct{ Name string }

// Reg reads a register.
type Reg struct{ Name string }

// Feature is the value of a feature constant in the function's specialization.
type Feature struct{ Name string }

// Unary is a unary operator: "!" on bool, "-" on integers.
type Unary struct {
	Op string
	X  Expr
}

// Binary is a binary operator. Arithmetic ("+", "-", "*", "/", "%") takes two integers of one type
// and wraps at its width, and "/" and "%" truncate toward zero; the bit operators ("&", "|", "^",
// "<<", ">>") take two integers of one sized type (i32, u32, u64), because int has no fixed width;
// comparisons ("==", "!=", "<", "<=", ">", ">=") give bool, and "==" and "!=" also compare bools and
// handles; "&&" and "||" take bools and short-circuit. A division or remainder by zero and a shift
// count that is negative or not less than the width are unspecified: a program must not reach them,
// and backends may differ there (Go panics on a zero divisor, JavaScript does not).
type Binary struct {
	Op   string
	X, Y Expr
}

// Convert converts an integer to another integer type, wrapping at the target's width.
type Convert struct {
	To Type
	X  Expr
}

// Call calls the operation or function Callee. As an expression it must have exactly one result,
// except as the value of a Let or a Set with as many names or places as results. Imm is the
// immediate operand of an operation that declares one (Op.Imm).
//
// A Call with Fn applies the value of Fn, an expression of a callable handle type (HandleType.Callable),
// to Args, and has Callee and Imm empty. It is not an operation: it declares no contract and does no
// work itself, so that the work of an application, what it counts and what it may end the parse with
// are those of the code of the value. It reads and writes what that code does, which is a function of the
// module's parser state only through the operations the code calls.
type Call struct {
	Callee string
	Args   []Expr
	Imm    any
	Fn     Expr
}

func (*Const) expr()   {}
func (*Local) expr()   {}
func (*Reg) expr()     {}
func (*Feature) expr() {}
func (*Unary) expr()   {}
func (*Binary) expr()  {}
func (*Convert) expr() {}
func (*Call) expr()    {}

// name returns the callee of c for messages: its name, or "application" for an application.
func (c *Call) name() string {
	if c.Fn != nil {
		return "application"
	}
	return c.Callee
}

// Op returns the operation named name, or nil.
func (m *Module) Op(name string) *Op {
	for _, o := range m.Ops {
		if o.Name == name {
			return o
		}
	}
	return nil
}

// Func returns the function named name, or nil.
func (m *Module) Func(name string) *Func {
	for _, f := range m.Funcs {
		if f.Name == name {
			return f
		}
	}
	return nil
}

// HandleType returns the handle type named name, or nil.
func (m *Module) HandleType(name string) *HandleType { return m.handle(name) }

func (m *Module) register(name string) *Register {
	for _, r := range m.Registers {
		if r.Name == name {
			return r
		}
	}
	return nil
}

func (m *Module) handle(name string) *HandleType {
	for _, h := range m.Handles {
		if h.Name == name {
			return h
		}
	}
	return nil
}

func (m *Module) component(name string) *Component {
	for _, c := range m.Components {
		if c.Name == name {
			return c
		}
	}
	return nil
}

func (m *Module) hasFeature(name string) bool {
	for _, f := range m.Features {
		if f == name {
			return true
		}
	}
	return false
}

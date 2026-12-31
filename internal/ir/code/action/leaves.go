package action

import (
	"fmt"
	"reflect"
	"strconv"
	"strings"

	"syntaxir.dev/sxir/internal/ir/code"
)

// Runtime is the component of the leaves of action expressions: the state of the target's runtime that an action expression reads
// and writes besides its values, which are the captures, locals and variables in scope, the budget,
// and the parse that a failure ends.
const Runtime = "runtime"

// Operand is the handle type of an operand of action.compare.
const Operand = "Operand"

// Room is the handle type of the places of the elements of a list or a tuple whose number the action
// expression knows before it makes the value (verifyRooms).
const Room = "Room"

// Names of the leaves of action expressions: the operations that the lowering of an action expression calls besides
// the compositions of the abstract machine. Each is a primitive operation that a target prints in place.
const (
	OpActionConst        = "action.const"
	OpActionRead         = "action.read"
	OpActionReadText     = "action.readText"
	OpActionName         = "action.name"
	OpActionField        = "action.field"
	OpActionNodeType     = "action.nodeType"
	OpActionCastType     = "action.castType"
	OpActionRaise        = "action.raise"
	OpActionCastError    = "action.castError"
	OpActionTextEqual    = "action.textEqual"
	OpActionFromStr      = "action.fromStr"
	OpActionStruct       = "action.struct"
	OpActionSetField     = "action.setField"
	OpActionFromObj      = "action.fromObj"
	OpActionCopyList     = "action.copyList"
	OpActionShareList    = "action.shareList"
	OpActionElemsAbove   = "action.elemsAbove"
	OpActionKeep         = "action.keep"
	OpActionKids         = "action.kids"
	OpActionCount        = "action.count"
	OpActionRoom         = "action.room"
	OpActionPut          = "action.put"
	OpActionPutItems     = "action.putItems"
	OpActionFilled       = "action.filled"
	OpActionFieldOperand = "action.fieldOperand"
	OpActionOperand      = "action.operand"
	OpActionCompare      = "action.compare"
	OpActionUncontrolled = "action.uncontrolled"
	OpActionTextIn       = "action.textIn"
	// OpActionNew is the prefix of action.newN, the call of the constructor of a struct type with N
	// declared fields (NewOp).
	OpActionNew = "action.new"
)

// Const is the immediate operand of action.const: an int, a string, a bool or nil.
type Const struct{ Value any }

func (c Const) String() string {
	if s, ok := c.Value.(string); ok {
		return strconv.Quote(s)
	}
	return fmt.Sprint(c.Value)
}

// ReadKind is what action.read reads.
type ReadKind uint8

const (
	// ReadCapture reads a capture of the rule.
	ReadCapture ReadKind = iota
	// ReadLocal reads a local name of the action expression.
	ReadLocal
	// ReadVar reads a variable of the grammar.
	ReadVar
)

// Read is the immediate operand of action.read: the capture, local or variable it reads.
type Read struct {
	Kind ReadKind
	Name string
}

func (r Read) String() string {
	if r.Kind == ReadVar {
		return "var " + r.Name
	}
	return "$" + r.Name
}

// Field is the immediate operand of action.field: the name of a member (Name) and the name of the field or
// capture that it reads (Field), which is Name without the $ of a capture.
type Field struct{ Name, Field string }

func (f Field) String() string { return f.Field + " of " + f.Name }

// Cast is the immediate operand of action.castType and action.castError: the checked type of a cast, in the
// form the front end gives it (Check), the key by which the program names it (Key), and the position of
// the cast in the grammar.
type Cast struct {
	Check, Key any
	Line, Col  int
}

func (c Cast) String() string { return fmt.Sprintf("cast %d:%d", c.Line, c.Col) }

// New is the immediate operand of action.struct and action.newN: a struct literal's type, the number of
// fields it gives, and whether the struct is the result of its rule or line (its range is the rule's).
// Layout is the names of the fields in the order the literal writes them, each once: the layout of the
// kind of the struct, whose nodes hold the values of the fields without their names while the writes
// follow it.
// Elems, in the operand of action.newN of a final struct, has bit i set for a declared field i that is given
// as the elements of a list value that only the constructor reads (NewOp); it is 0 otherwise.
type New struct {
	Type   string
	Layout []string
	Fields int
	Final  bool
	Elems  uint64
}

func (n New) String() string {
	s := n.Type
	if len(n.Layout) > 0 {
		s += "{" + strings.Join(n.Layout, ", ") + "}"
	}
	if n.Elems == 0 {
		return s
	}
	var fields []string
	for i := range 64 {
		if n.Elems&(1<<i) != 0 {
			fields = append(fields, strconv.Itoa(i))
		}
	}
	return s + " (elements of fields " + strings.Join(fields, ", ") + ")"
}

var immTypes = map[string]reflect.Type{
	OpActionConst: reflect.TypeFor[Const](), OpActionRead: reflect.TypeFor[Read](), OpActionReadText: reflect.TypeFor[Read](), OpActionName: reflect.TypeFor[string](),
	OpActionField: reflect.TypeFor[Field](), OpActionNodeType: reflect.TypeFor[string](), OpActionCastType: reflect.TypeFor[Cast](),
	OpActionCastError: reflect.TypeFor[Cast](), OpActionStruct: reflect.TypeFor[New](), OpActionSetField: reflect.TypeFor[string](),
	OpActionFieldOperand: reflect.TypeFor[string](), OpActionCompare: reflect.TypeFor[string](), OpActionTextIn: reflect.TypeFor[[]string](),
}

// DeclareLeaves adds the component Runtime, the handle type Operand and the leaves of action expressions to m, which
// declares the rest of the dialect (Declare).
func DeclareLeaves(m *code.Module) {
	m.AddComponent(Runtime, "The state of the target's runtime that the leaves of action expressions read and write.")
	datum, failT := code.THandle(Datum), code.THandle(Fail)
	str := code.THandle(Str)
	reads := []string{Runtime}
	op := func(o *code.Op) {
		o.Component, o.Kind, o.Dialect = Runtime, code.OpPrimitive, Dialect
		m.AddOp(o)
	}
	op(&code.Op{Name: OpActionConst, ImmType: immTypes[OpActionConst], Results: []code.Type{datum}, Imm: "the constant (Const)",
		Contract: "Returns the constant in Imm."})
	op(&code.Op{Name: OpActionRead, ImmType: immTypes[OpActionRead], Results: []code.Type{datum}, Reads: reads, Imm: "the capture, local or variable (Read)",
		Contract: "Returns the value of the capture, the local or the variable in Imm, as the target reads a leaf of an action."})
	op(&code.Op{Name: OpActionReadText, ImmType: immTypes[OpActionReadText], Results: []code.Type{str}, Reads: reads, Imm: "the capture (Read)",
		Contract: "Returns the text of the capture in Imm, which sets a text slot (core.Slot.Text): the target holds the range of the match in the slot and reads the input of the range, without a value, as text reads the value it stands for."})
	op(&code.Op{Name: OpActionName, ImmType: immTypes[OpActionName], Results: []code.Type{code.THandle(Name)}, Imm: "the name (a string)",
		Contract: "Returns the name in Imm."})
	op(&code.Op{Name: OpActionField, ImmType: immTypes[OpActionField], Results: []code.Type{code.THandle(Name)}, Imm: "the member and the name it reads (Field)",
		Contract: "Returns the name of the field or the capture that the member in Imm reads. A target whose comparisons of names charge less for the same string data than for equal bytes cuts it from the name of the member, as its evaluation of action expressions does, so that the charge does not depend on whether equal literals share their data."})
	op(&code.Op{Name: OpActionNodeType, ImmType: immTypes[OpActionNodeType], Results: []code.Type{code.THandle(NodeType)}, Reads: reads, Imm: "the name of the node type (a string)",
		Contract: "Returns the named node type in Imm."})
	op(&code.Op{Name: OpActionCastType, ImmType: immTypes[OpActionCastType], Results: []code.Type{code.THandle(FType)}, Imm: "the cast (Cast)",
		Contract: "Returns the checked type of the cast in Imm."})
	op(&code.Op{Name: OpActionRaise, ImmType: immTypes[OpActionRaise], Params: []code.Param{code.P("f", failT)}, Reads: reads, Writes: reads, NoReturn: true,
		Contract: "Ends the parse with the failure f of an action expression evaluated in place of an action (the lowering evaluates it in place), as the failure of an action does."})
	op(&code.Op{Name: OpActionCastError, ImmType: immTypes[OpActionCastError], Params: []code.Param{code.P("v", datum)}, Results: []code.Type{failT}, Reads: reads, Writes: reads,
		Imm: "the cast (Cast)", Contract: "Returns the failure of the cast in Imm of the value v."})
	op(&code.Op{Name: OpActionTextEqual, ImmType: immTypes[OpActionTextEqual], Params: []code.Param{code.P("l", str), code.P("r", str)}, Results: []code.Type{code.TBool},
		Reads: reads, Writes: reads, Contract: "Returns whether the strings l and r are equal, comparing them as == compares two strings."})
	op(&code.Op{Name: OpActionFromStr, ImmType: immTypes[OpActionFromStr], Params: []code.Param{code.P("s", str)}, Results: []code.Type{datum},
		Contract: "Returns the string s as a value."})
	obj, seq := code.THandle(Obj), code.THandle(Seq)
	op(&code.Op{Name: OpActionFromObj, ImmType: immTypes[OpActionFromObj], Params: []code.Param{code.P("n", obj)}, Results: []code.Type{datum},
		Contract: "Returns the struct, list value or tuple value n as a value."})
	op(&code.Op{Name: OpActionStruct, ImmType: immTypes[OpActionStruct], Results: []code.Type{obj}, Reads: reads, Writes: reads, NoReturn: true, Imm: "the struct literal (New)",
		Contract: "Returns a new struct of the type of the literal in Imm with no field set and an empty range, with room for the fields the literal gives."})
	op(&code.Op{Name: OpActionSetField, ImmType: immTypes[OpActionSetField], Params: []code.Param{code.P("n", obj), code.P("v", datum)}, Reads: reads, Writes: reads, NoReturn: true,
		Imm:      "the name of the field (a string)",
		Contract: "Sets the field in Imm of the struct n, which an action expression is making, to v. A target that bounds the work charges for the fields it scans and the bytes of the names it compares."})
	op(&code.Op{Name: OpActionCopyList, ImmType: immTypes[OpActionCopyList], Params: []code.Param{code.P("items", seq)}, Results: []code.Type{datum}, Reads: reads, Writes: reads,
		Contract: "Returns a new list value of the elements items, which items returned, as they are; a target that bounds the work charges for copying them."})
	op(&code.Op{Name: OpActionShareList, ImmType: immTypes[OpActionShareList], Params: []code.Param{code.P("items", seq)}, Results: []code.Type{datum}, Reads: reads, Writes: reads,
		Contract: "Returns a new list value of the elements items, which items returned, as hull does, without counting them: the list and the value that items read can hold the elements in one place, since no operation changes them there."})
	m.AddHandle(Room, Runtime, "The places of the elements of a list or a tuple that an action expression makes with a number of elements it knows before. Only the operations that fill it and action.filled take it; what a place holds is the target's.")
	room := code.THandle(Room)
	op(&code.Op{Name: OpActionCount, ImmType: immTypes[OpActionCount], Params: []code.Param{code.P("v", datum)}, Results: []code.Type{code.TInt}, Reads: reads,
		Contract: "Returns the number of the elements that items returns of v, and 0 where items fails. It counts no compute unit."})
	op(&code.Op{Name: OpActionRoom, ImmType: immTypes[OpActionRoom], Params: []code.Param{code.P("n", code.TInt)}, Results: []code.Type{room}, Reads: reads, Writes: reads, NoReturn: true,
		Contract: "Returns a new room of n places, none of them filled. It takes the memory of the elements of a list of n elements, which hull takes no more, and counts no compute unit. An n over the maximum length of a list ends the parse as hull does for a list of so many elements, before the memory is taken."})
	op(&code.Op{Name: OpActionPut, ImmType: immTypes[OpActionPut], Params: []code.Param{code.P("r", room), code.P("e", code.THandle(Elem))}, Reads: reads, Writes: reads,
		Contract: "Fills the next place of r with e. It takes no memory and counts no compute unit."})
	op(&code.Op{Name: OpActionPutItems, ImmType: immTypes[OpActionPutItems], Params: []code.Param{code.P("r", room), code.P("items", seq)}, Reads: reads, Writes: reads, NoReturn: true,
		Contract: "Fills the next places of r with the elements items, which items returned, in order and as they are. It takes no memory and counts no compute unit; a target that otherwise bounds the work charges for copying them, as act.pushAll does."})
	op(&code.Op{Name: OpActionFilled, ImmType: immTypes[OpActionFilled], Params: []code.Param{code.P("r", room)}, Results: []code.Type{seq}, Reads: reads,
		Contract: "Returns the elements in r, every place of which is filled, for hull to take over."})
	m.AddHandle(Operand, Runtime, "An operand of a comparison: a value, or a string field read without making a value of it.")
	operand := code.THandle(Operand)
	op(&code.Op{Name: OpActionFieldOperand, ImmType: immTypes[OpActionFieldOperand], Params: []code.Param{code.P("x", datum)}, Results: []code.Type{operand, failT}, Reads: reads, Writes: []string{Runtime, Made},
		Imm: "the name of the member (a string)", Contract: "Reads the field in Imm of x as member does, and returns it as an operand and the failure of the read; a string field stays a string, with no value made of it."})
	op(&code.Op{Name: OpActionOperand, ImmType: immTypes[OpActionOperand], Params: []code.Param{code.P("v", datum)}, Results: []code.Type{operand},
		Contract: "Returns the value v as an operand."})
	op(&code.Op{Name: OpActionCompare, ImmType: immTypes[OpActionCompare], Params: []code.Param{code.P("l", operand), code.P("r", operand)}, Results: []code.Type{datum, failT}, Reads: reads, Writes: reads,
		Imm: "the comparison operator (a string)", Contract: "Applies the comparison in Imm to l and r as binary does, comparing two strings directly, and returns the value and the failure."})
	op(&code.Op{Name: OpActionUncontrolled, ImmType: immTypes[OpActionUncontrolled], Results: []code.Type{code.TBool}, Reads: reads,
		Contract: "Returns whether the parse runs without limit controls."})
	op(&code.Op{Name: OpActionTextIn, ImmType: immTypes[OpActionTextIn], Params: []code.Param{code.P("s", str)}, Results: []code.Type{code.TBool},
		Imm: "the literals (a []string of distinct strings)", Contract: "Returns whether s is one of the literals in Imm, charging nothing."})
}

// NewOp returns action.newN, the call of the constructor of a struct type with n declared fields, which a
// target that has constructors (the typed Go library) prints as one call. With elems (New.Elems) not 0 it
// is action.newNeM, M the hexadecimal elems, which takes each field of a bit of elems as the elements of a
// list value (a Seq) instead of the value.
func NewOp(n int, elems uint64) *code.Op {
	params := make([]code.Param, n)
	for i := range params {
		params[i] = code.P("f"+strconv.Itoa(i), code.THandle(Datum))
		if elems&(1<<i) != 0 {
			params[i] = code.P("f"+strconv.Itoa(i), code.THandle(Seq))
		}
	}
	contract := "Returns the struct that the literal in Imm makes of the field values, given in the order its type declares them; nil for a field the literal does not give. It records the struct after the values made, as act.made does, unless the struct is the action's result (New.Final)."
	if elems != 0 {
		contract += " A field of a bit of Elems is given as the elements of the list value that the literal of the final struct makes of them and nothing else reads: the target converts the elements to the field, or makes the list value of them as hull does but charging nothing, since the lowering charged its logical units where the list value was made."
	}
	return &code.Op{Name: NewOpName(n, elems), Component: Runtime, Kind: code.OpPrimitive, Dialect: Dialect,
		Params: params, Results: []code.Type{code.THandle(Datum)}, Reads: []string{Runtime}, Writes: []string{Runtime, Made},
		Imm: "the struct literal (New)", ImmType: reflect.TypeFor[New](),
		Contract: contract}
}

// NewOpName returns the name of NewOp(n, elems).
func NewOpName(n int, elems uint64) string {
	name := OpActionNew + strconv.Itoa(n)
	if elems != 0 {
		name += "e" + strconv.FormatUint(elems, 16)
	}
	return name
}

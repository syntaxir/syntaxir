// Package tval is the dialect of the operations on registers of static value types (design record
// 102): the constructor of a struct, the read of a capture, the join, the call of a typed action
// function, the lists whose elements a rule gathers on a scratch stack, and the boundary to and from
// the values that the runtime inspects.
//
// A static value type (code.StaticType) is a struct type of the grammar, a join of struct types or the
// type of a list field. A register of a struct type or a join holds the published value in the form that
// the target gives the type: in Go, a pointer to the struct or the interface of the join. The elements
// of a list are gathered on the scratch stack of its type, in the form that the list holds them, between
// two heights that registers keep (mark and range), and one copy of exact size makes the list. The operations of the typed table that take or
// give a value of the runtime keep their types: a register of a static type meets such a value only
// through Box and Unbox, which the verifier checks with the typing rules of the operations.
package tval

import (
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"

	"syntaxir.dev/sxir/internal/ir/code"
	"syntaxir.dev/sxir/internal/ir/code/action"
	"syntaxir.dev/sxir/internal/ir/code/exec/prim"
)

// Dialect is the dialect of the operations, and Component the state component they belong to: the
// result storage of the typed values. Stacks is the component of the scratch stacks, and TScratch the
// handle type of the storage that holds both.
const (
	Dialect   = "tval"
	Component = "tval"
	Stacks    = "scratch"
	TScratch  = "scratch"
)

// The operations.
const (
	// OpNew makes a struct with the range of the rule's body (action module).
	OpNew = "tval.new"
	// OpCapture reads a capture held in a register of a static type (action module).
	OpCapture = "tval.capture"
	// OpUp is a value of a static type as a value of a join that holds the type (both modules).
	OpUp = "tval.up"
	// OpBox is the value of the runtime that a value of a static type is (both modules).
	OpBox = "tval.box"
	// OpUnbox is a value of the runtime as a value of a static type (Exec module).
	OpUnbox = "tval.unbox"
	// OpEval evaluates the typed function of a rule's action (Exec module).
	OpEval = "tval.eval"

	// OpScratch is the storage of the scratch stacks of the parse (Exec module).
	OpScratch = "tval.scratch"
	// OpMark is the height of a scratch stack (Exec module).
	OpMark = "tval.mark"
	// OpPush pushes an element (Exec module).
	OpPush = "tval.push"
	// OpRange is the elements above a height (Exec module).
	OpRange = "tval.range"
	// OpCut drops the elements above a height (Exec module).
	OpCut = "tval.cut"
	// OpPart reads the elements that a capture gives a list (action module).
	OpPart = "tval.part"
	// OpLen is the number of elements of a range (action module).
	OpLen = "tval.len"
	// OpEnd is the height at which a range ends (Exec module).
	OpEnd = "tval.end"
	// OpJoin is the range of the elements of ranges that follow each other (action module).
	OpJoin = "tval.join"
	// OpMade counts the units of a list that the function leaves as a range (action module).
	OpMade = "tval.made"
	// OpCheck checks the length of a list that the function makes of ranges (action module).
	OpCheck = "tval.check"
	// OpTake makes a list of the elements of ranges (action module).
	OpTake = "tval.take"

	// OpOffsets is a value of a string node type as the offsets of its match (Exec module).
	OpOffsets = "tval.offsets"
	// OpStr makes the node of a value held as offsets (Exec module).
	OpStr = "tval.str"
	// OpHold is a value of a join that holds a string node type in the offsets form (Exec module).
	OpHold = "tval.hold"
)

// Part is the immediate of part: the capture, the list type whose scratch stack holds its elements, and
// whether the capture is the one element (One) or a list of them. Whole says that the list that the function makes
// of the part is the capture itself, which is null where the capture is, rather than a new list of its elements.
type Part struct {
	Name, List string
	One, Whole bool
}

func (p Part) String() string {
	if p.One {
		return "$" + p.Name + " in " + p.List
	}
	return "$" + p.Name + "... in " + p.List
}

// Type is the immediate of up and unbox: the name of the static type of the result.
type Type string

// Offsets is the immediate of offsets: the name of the string node type and, where the match is that of a literal
// (Literal), its text, which a target that would copy the text of the input takes in place of a copy.
type Offsets struct {
	Type    string
	Literal bool
	Text    string
}

func (o Offsets) String() string {
	if o.Literal {
		return fmt.Sprintf("%s %q", o.Type, o.Text)
	}
	return o.Type
}

// Capture is the immediate of capture: the capture and the name of its static type.
type Capture struct{ Name, Type string }

func (c Capture) String() string { return "$" + c.Name + " " + c.Type }

// New is the immediate of new: the struct literal of the constructor that it stands for
// (action.newN), whose fields it takes in the order the type declares them.
type New struct{ action.New }

// Eval is the immediate of eval: the action as runtime.eval names it, the static type of its value, and the
// type that it reads each capture in, in the order of Names: the name of a static type, or empty for a value
// of the runtime. It is the signature of the typed function, which CheckCalls compares with the function.
type Eval struct {
	prim.Action
	Type     string
	Captures []string
	// Parts, if not empty, are the captures whose elements the function takes from scratch stacks
	// (action.Site.Lists), in the order in which the caller pushed them.
	Parts []Part
	// Called are those of Parts whose elements the calls of list rules left there.
	Called []string
}

// Check names the captures whose lists are among the elements that OpCheck counts; the others are single elements.
type Check struct{ Lists []string }

// Bounded reports whether the input bounds the number of the elements that c counts below the maximum list length:
// those of one repetition of the rule itself, with single elements. A repetition has at most one element for each unit
// of the input, which has fewer than 2^31, and one that matches nothing. Two repetitions, which may match the same
// input in lookaheads, can have more than 2^32−1 elements, and so can the list of another rule with an element more.
func (e Eval) Bounded(c Check) bool {
	return len(c.Lists) == 1 && !slices.Contains(e.Called, c.Lists[0])
}

// Declare adds the component and the operations to m, whose values of the runtime are of the handle
// type dyn, and whose context of an action of the handle type ctx if it evaluates actions. It
// declares the static types that the module already holds nothing about; the caller adds them.
func Declare(m *code.Module, dyn, ctx string) {
	m.AddComponent(Component, "The storage of the typed values of the result.")
	value := code.THandle(dyn)
	rw := []string{Component}
	op := func(o *code.Op) {
		o.Component, o.Kind, o.Dialect = Component, code.OpPrimitive, Dialect
		m.AddOp(o)
	}
	checked := code.TChecked
	m.AddComponent(Stacks, "The scratch stacks of the elements of lists, one for each list type.")
	stack := func(o *code.Op) {
		o.Component, o.Kind, o.Dialect = Stacks, code.OpPrimitive, Dialect
		m.AddOp(o)
	}
	op(&code.Op{Name: OpUp, Params: []code.Param{code.P("x", checked)}, Results: []code.Type{checked}, Typing: typeUp,
		Imm: "the join (Type)", ImmType: reflect.TypeFor[Type](),
		Contract: "Returns x as a value of the join in Imm, which holds its type: the same value. A value x held in the offsets form (code.Module.Offsets) is the value of the join in that form, which keeps its offsets and their string node type and makes no node."})
	op(&code.Op{Name: OpBox, Params: []code.Param{code.P("x", checked)}, Results: []code.Type{value}, Typing: typeBox(value),
		Contract: "Returns the value of the runtime that x is: the published value itself, which the runtime reads as it reads every struct. A value of a string node type held as offsets is the match cell of the runtime that the rule's own end makes of the same input, with the node type: the cell of the memo entry that handed the offsets out, or a new cell for each box. A published string node, and a join that may hold one, also in the offsets form, have no such value: the runtime reads the cell, which the published node no longer has."})
	if ctx == "" {
		op(&code.Op{Name: OpNew, Params: []code.Param{code.P("f", checked)}, Variadic: true, Results: []code.Type{checked}, Typing: typeNew(value),
			Writes: rw, NoReturn: true, Imm: "the struct literal (New)", ImmType: reflect.TypeFor[New](),
			Contract: "Returns a new struct of the type of the literal in Imm, made of the field values, given in the order the type declares them, with the range of the rule's body: from the position at which the rule was entered to the current position. A field of a static type takes its value as it is. Any other field converts its value to the form of the field, as action.newN does; a field of a bit of Elems takes the elements of a list. It evaluates nothing and counts no unit. A target may check for an interruption while it converts."})
		op(&code.Op{Name: OpCapture, Results: []code.Type{checked}, Typing: typeCapture,
			Imm: "the capture and its type (Capture)", ImmType: reflect.TypeFor[Capture](),
			Contract: "Returns the value of the capture in Imm, which the caller of the function holds in a register of its static type."})
		stack(&code.Op{Name: OpPart, Results: []code.Type{checked}, Typing: typePart,
			Imm: "the capture and the list type (Part)", ImmType: reflect.TypeFor[Part](),
			Contract: "Returns the elements that the capture in Imm gives a list, which the caller of the function gathered on the scratch stack of the list type: the capture itself, or the elements of the list that it is."})
		stack(&code.Op{Name: OpLen, Params: []code.Param{code.P("r", checked)}, Results: []code.Type{code.TInt}, Typing: typeLen,
			Contract: "Returns the number of elements of the range r."})
		stack(&code.Op{Name: OpJoin, Params: []code.Param{code.P("r", checked)}, Variadic: true, Results: []code.Type{checked}, Typing: typeJoin,
			Contract: "Returns the range of the elements of the ranges r, in their order. Each range starts where the one before it ends."})
		stack(&code.Op{Name: OpMade, Params: []code.Param{code.P("n", code.TInt)}, Reads: []string{Stacks}, Writes: rw, NoReturn: true,
			Contract: "Counts the units that making a list counts, n, in a function that gives the range of its elements in place of the list. A target that bounds no work does nothing."})
		stack(&code.Op{Name: OpCheck, Params: []code.Param{code.P("n", code.TInt)}, NoReturn: true, Reads: []string{Stacks}, Writes: rw,
			Imm: "the captured lists among the elements (Check)", ImmType: reflect.TypeFor[Check](),
			Contract: "Fails the parse with LimitLength if n, the number of the elements that a list has so far, is more than the maximum list length, as list.check does: only then does it count the n units of the list. A target may leave it out where the input bounds n (Eval.Bounded)."})
		stack(&code.Op{Name: OpTake, Params: []code.Param{code.P("r", checked)}, Variadic: true, Results: []code.Type{checked}, Typing: typeTake,
			Reads: []string{Stacks}, Writes: rw, Imm: "the list type (Type)", ImmType: reflect.TypeFor[Type](),
			Contract: "Returns a new list of exactly the elements of the ranges r, in their order. Each range starts where the one before it ends, and no element was pushed or dropped below the end of the last since it was made. It evaluates nothing and counts no unit."})
		return
	}
	op(&code.Op{Name: OpUnbox, Params: []code.Param{code.P("x", value)}, Results: []code.Type{checked}, Typing: typeUnbox,
		Writes: rw, NoReturn: true, Imm: "the type (Type)", ImmType: reflect.TypeFor[Type](),
		Contract: "Returns the value x of the runtime, whose type the checker proved to be the type in Imm, as a value of that type, in the offsets form for a join that has it (code.Module.Offsets), which holds the value of the target's type. A string node is published. A struct that the target holds in a working form, to complete it in the result, stays in that form: the caller may still fail. A value of another type, or null, is an error of the compiler, which the target reports by stopping the program."})
	scratch := m.AddHandle(TScratch, Stacks, "The storage of the scratch stacks of a parse.")
	stack(&code.Op{Name: OpScratch, Results: []code.Type{scratch}, Contract: "Returns the storage of the scratch stacks of the parse."})
	stack(&code.Op{Name: OpMark, Params: []code.Param{code.P("s", scratch)}, Results: []code.Type{checked}, Typing: typeMark, Reads: []string{Stacks},
		Imm: "the list type (Type)", ImmType: reflect.TypeFor[Type](),
		Contract: "Returns the height of the scratch stack of the list type in Imm."})
	stack(&code.Op{Name: OpPush, Params: []code.Param{code.P("s", scratch), code.P("x", checked)}, Typing: typePush(value), Reads: []string{Stacks}, Writes: []string{Stacks, Component}, NoReturn: true,
		Imm: "the list type (Type)", ImmType: reflect.TypeFor[Type](),
		Contract: "Pushes x on the scratch stack of the list type in Imm. A value of the runtime is converted to the form of the elements, as the list converts its elements. It evaluates nothing and counts no unit."})
	stack(&code.Op{Name: OpRange, Params: []code.Param{code.P("s", scratch), code.P("m", checked)}, Results: []code.Type{checked}, Typing: typeRange, Reads: []string{Stacks},
		Contract: "Returns the elements of the scratch stack of m above the height m."})
	stack(&code.Op{Name: OpCut, Params: []code.Param{code.P("s", scratch), code.P("m", checked)}, Typing: typeCut, Reads: []string{Stacks}, Writes: []string{Stacks},
		Contract: "Drops the elements of the scratch stack of m above the height m."})
	op(&code.Op{Name: OpOffsets, Params: []code.Param{code.P("s", code.TInt), code.P("e", code.TInt)}, Results: []code.Type{checked}, Typing: typeOffsets,
		Writes: rw, NoReturn: true,
		Imm: "the string node type and the text of a literal (Offsets)", ImmType: reflect.TypeFor[Offsets](),
		Contract: "Returns the value of the string node type in Imm that the input between the offsets s and e makes, held as the two offsets or as its match cell: it makes no node and counts no unit. On an input whose texts are copies, a target makes the match cell of the runtime here, as the runtime does at the match, and holds it in place of the offsets, as a memo entry's cell: the text of the input between them, or the text in Imm, which equals it, for a literal. The cell and the copy take memory, which may end the parse."})
	op(&code.Op{Name: OpStr, Params: []code.Param{code.P("x", checked)}, Results: []code.Type{checked}, Typing: typeStr,
		Writes: rw, NoReturn: true,
		Contract: "Returns the value x held in the offsets form as the value of its static type, in result storage. Offsets of a string node make its node: the text of the input between them, and their range through the position conversion of the parse; offsets that a memo entry handed out make the node of its match cell, which publication shares. A join gives the node of the offsets that it holds, or its value of another member. It evaluates nothing and counts no unit."})
	op(&code.Op{Name: OpHold, Params: []code.Param{code.P("x", checked)}, Results: []code.Type{checked}, Typing: typeHold,
		Contract: "Returns x, a value of a join that holds a string node type, in the offsets form (code.Module.Offsets) in which a register of the join holds it: the same value, which no offsets stand for."})
	stack(&code.Op{Name: OpEnd, Params: []code.Param{code.P("r", checked)}, Results: []code.Type{checked}, Typing: typeEnd,
		Contract: "Returns the height at which the range r ends."})
	eval := m.Op(prim.OpEval)
	op(&code.Op{Name: OpEval, Params: []code.Param{code.P("c", code.THandle(ctx)), code.P("start", code.TInt), code.P("x", checked)}, Variadic: true,
		Results: []code.Type{checked}, Typing: typeEval(value), Reads: append(append([]string{}, eval.Reads...), Component), Writes: append(append([]string{}, eval.Writes...), Component),
		NoReturn: true, Imm: "the action and the type of its value (Eval)", ImmType: reflect.TypeFor[Eval](),
		Contract: "Evaluates the typed function of the action in Imm (action.Site.Static) over the captures x, one for each name in Imm, in a rule entered at start, and returns its value. Its value, its units and their checks, and its failure are those of runtime.eval of the action. The context c is null for a function that reads none (ReadsContext); start is read only by a function that makes a struct and reads no context. With Parts in Imm the function is that of action.Site.Lists, the captures that Parts names are ranges, and the last argument is the storage of the scratch stacks."})
}

// static returns the static type that t names in m, or an error.
func static(m *code.Module, t code.Type) (*code.StaticType, error) {
	if t.Kind == code.KStatic {
		if s := m.Static(t.Handle); s != nil {
			return s, nil
		}
	}
	return nil, fmt.Errorf("a value of type %s, not of a static type", t)
}

func typeUp(m *code.Module, c *code.Call, args []code.Type) ([]code.Type, error) {
	var x *code.StaticType
	if args[0].Kind == code.KStr {
		if !m.Offsets(args[0].Handle) {
			return nil, fmt.Errorf("%s is not a type of the offsets form", args[0])
		}
		x = m.Static(args[0].Handle)
	} else {
		var err error
		if x, err = static(m, args[0]); err != nil {
			return nil, err
		}
	}
	to := m.Static(string(c.Imm.(Type)))
	if to == nil || to.Members == nil {
		return nil, fmt.Errorf("%s is not a join of the module", c.Imm)
	}
	if !to.Holds(x) {
		return nil, fmt.Errorf("the join %s does not hold %s", to.Name, x.Name)
	}
	if args[0].Kind == code.KStr {
		return []code.Type{code.TStr(to.Name)}, nil
	}
	return []code.Type{code.TStatic(to.Name)}, nil
}

// register returns the type of a register of the static type name of m as the one result of a call: the offsets
// form of a type that has it, or the static type.
func register(m *code.Module, name string) []code.Type {
	if m.Offsets(name) {
		return []code.Type{code.TStr(name)}
	}
	return []code.Type{code.TStatic(name)}
}

func typeBox(value code.Type) func(*code.Module, *code.Call, []code.Type) ([]code.Type, error) {
	return func(m *code.Module, _ *code.Call, args []code.Type) ([]code.Type, error) {
		if args[0].Kind == code.KStr {
			if _, err := stringNode(m, args[0].Handle); err != nil {
				return nil, fmt.Errorf("%s may hold a published string node, which the runtime does not read", args[0].Handle)
			}
		} else if t, err := static(m, args[0]); err != nil {
			return nil, err
		} else if HoldsNode(m, t) {
			return nil, fmt.Errorf("%s may hold a published string node, which the runtime does not read", t.Name)
		}
		return []code.Type{value}, nil
	}
}

// HoldsNode reports whether a value of the static type t of m may be a published string node: t is a string
// node type, or a join that holds one.
func HoldsNode(m *code.Module, t *code.StaticType) bool {
	if t.String {
		return true
	}
	for _, n := range t.Members {
		if s := m.Static(n); s != nil && s.String {
			return true
		}
	}
	return false
}

// stringNode returns the string node type name of m, or an error.
func stringNode(m *code.Module, name string) (*code.StaticType, error) {
	if s := m.Static(name); s != nil && s.String {
		return s, nil
	}
	return nil, fmt.Errorf("%s is not a string node type of the module", name)
}

func typeOffsets(m *code.Module, c *code.Call, _ []code.Type) ([]code.Type, error) {
	s, err := stringNode(m, c.Imm.(Offsets).Type)
	if err != nil {
		return nil, err
	}
	return []code.Type{code.TStr(s.Name)}, nil
}

func typeStr(m *code.Module, _ *code.Call, args []code.Type) ([]code.Type, error) {
	if args[0].Kind != code.KStr || !m.Offsets(args[0].Handle) {
		return nil, fmt.Errorf("a value of type %s, not one held in the offsets form", args[0])
	}
	return []code.Type{code.TStatic(args[0].Handle)}, nil
}

func typeHold(m *code.Module, _ *code.Call, args []code.Type) ([]code.Type, error) {
	t, err := static(m, args[0])
	if err != nil {
		return nil, err
	}
	if t.String || !m.Offsets(t.Name) {
		return nil, fmt.Errorf("%s is not a held join", t.Name)
	}
	return []code.Type{code.TStr(t.Name)}, nil
}

func typeUnbox(m *code.Module, c *code.Call, _ []code.Type) ([]code.Type, error) {
	name := string(c.Imm.(Type))
	if s := m.Static(name); s != nil && !s.String && m.Offsets(name) {
		return []code.Type{code.TStr(name)}, nil
	}
	return named(m, name)
}

func typeCapture(m *code.Module, c *code.Call, _ []code.Type) ([]code.Type, error) {
	return named(m, c.Imm.(Capture).Type)
}

// named returns the static type name of m as the one result of a call.
func named(m *code.Module, name string) ([]code.Type, error) {
	if m.Static(name) == nil {
		return nil, fmt.Errorf("undeclared static type %q", name)
	}
	return []code.Type{code.TStatic(name)}, nil
}

// result returns the type of the result of a function whose value has the static type name of m: that type,
// a range of the elements of a list type, or the offsets form of a type that has it (code.Module.Offsets).
func result(m *code.Module, name string) ([]code.Type, error) {
	if s := m.Static(name); s != nil && s.IsList() {
		return []code.Type{code.TRange(name)}, nil
	} else if s != nil && m.Offsets(name) {
		return []code.Type{code.TStr(name)}, nil
	}
	return named(m, name)
}

// typeNew checks the fields of a constructor: one for each declared field of the struct type, a value of
// the field's static type, a value of the runtime for a field that converts it, or the elements of a
// list for a field of a bit of Elems.
func typeNew(value code.Type) func(*code.Module, *code.Call, []code.Type) ([]code.Type, error) {
	return func(m *code.Module, c *code.Call, args []code.Type) ([]code.Type, error) {
		n := c.Imm.(New)
		t := m.Static(n.Type)
		if t == nil || t.Members != nil || t.String {
			return nil, fmt.Errorf("%s is not a struct type of the module", n.Type)
		}
		if len(args) != len(t.Fields) {
			return nil, fmt.Errorf("%d fields of %s, which declares %d", len(args), t.Name, len(t.Fields))
		}
		for i, a := range args {
			f := t.Fields[i]
			switch {
			case i < 64 && n.Elems&(1<<i) != 0:
				if a != code.THandle(action.Seq) {
					return nil, fmt.Errorf("field %s of %s: type %s, not the elements of a list", f.Name, t.Name, a)
				}
			case a != value && a != f.Type:
				return nil, fmt.Errorf("field %s of %s: type %s, want %s", f.Name, t.Name, a, f.Type)
			}
		}
		return []code.Type{code.TStatic(t.Name)}, nil
	}
}

func typeEval(value code.Type) func(*code.Module, *code.Call, []code.Type) ([]code.Type, error) {
	return func(m *code.Module, c *code.Call, args []code.Type) ([]code.Type, error) {
		e := c.Imm.(Eval)
		if len(e.Parts) > 0 {
			last := len(args) - 1
			if args[last] != code.THandle(TScratch) {
				return nil, fmt.Errorf("the last argument has the type %s, not %s", args[last], TScratch)
			}
			args = args[:last]
		}
		if n := len(args) - 2; n != len(e.Names) || n != len(e.Captures) {
			return nil, fmt.Errorf("%d captures and %d capture types, want %d", n, len(e.Captures), len(e.Names))
		}
		for i, a := range args[2:] {
			want := value
			if t := e.Captures[i]; t != "" {
				want = code.TStatic(t)
			}
			for _, p := range e.Parts {
				if p.Name == e.Names[i] {
					want = code.TRange(p.List)
				}
			}
			if a != want {
				return nil, fmt.Errorf("capture %s: type %s, want %s", e.Names[i], a, want)
			}
		}
		if s := m.Static(e.Type); s != nil && s.Members != nil {
			// The typed function of an action gives a value of a join as the value: a register of a held join
			// takes it through tval.hold.
			return named(m, e.Type)
		}
		return result(m, e.Type)
	}
}

// CheckCalls checks the calls of the Exec module m against what they call, which the typing rules of the
// operations, which see one module and take the types that a call names, cannot see: the typed function of the
// action of each eval, in the Action module actions, gives a value of the type that the call names and reads each
// capture in the type that the call gives it, and the function that gives the value of the rule of each call of a rule, which body
// returns (nil for a rule without one), gives it in the static type that the call names, or in none. It checks
// the use of the scratch stacks too (checkStacks), which depends on what the calls leave there.
func CheckCalls(m, actions *code.Module, body func(rule int) *code.Func) error {
	var typed, lists map[int]*code.Func
	if actions != nil {
		_, _, typed = action.SiteFuncs(actions)
		lists = action.ListFuncs(actions)
	}
	var errs []error
	for _, f := range m.Funcs {
		if err := checkStacks(m, f); err != nil {
			errs = append(errs, fmt.Errorf("func %s: %w", f.Name, err))
		}
		code.Walk(f.Body, nil, func(x code.Expr) {
			c, ok := x.(*code.Call)
			if !ok {
				return
			}
			var err error
			switch imm := c.Imm.(type) {
			case Eval:
				if len(imm.Parts) > 0 {
					err = checkEval(imm, lists[imm.Action.Action])
				} else {
					err = checkEval(imm, typed[imm.Action.Action])
				}
			case prim.RuleCall:
				if got := resultType(body(imm.Rule)); got != imm.Static {
					err = fmt.Errorf("the rule %d gives %s, not %s", imm.Rule, typeName(got), typeName(imm.Static))
				}
			}
			if err != nil {
				errs = append(errs, fmt.Errorf("func %s: call of %s: %w", f.Name, c.Callee, err))
			}
		})
	}
	return errors.Join(errs...)
}

// checkEval checks the call e of the typed function f of its action.
func checkEval(e Eval, f *code.Func) error {
	if f == nil {
		return fmt.Errorf("the action %d has no typed function", e.Action.Action)
	}
	if got := action.SiteOf(f).Static; got != e.Type {
		return fmt.Errorf("the action %d gives %s, not %s", e.Action.Action, typeName(got), typeName(e.Type))
	}
	reads := Captures(f)
	for i, name := range e.Names {
		if i < len(e.Captures) && reads[name] != e.Captures[i] {
			return fmt.Errorf("the action %d reads the capture %s as %s, not %s", e.Action.Action, name, typeName(reads[name]), typeName(e.Captures[i]))
		}
	}
	if parts := Parts(f); !slices.Equal(parts, e.Parts) {
		return fmt.Errorf("the action %d takes the parts %v, not %v", e.Action.Action, parts, e.Parts)
	}
	return nil
}

// resultType returns the name of the static type of the result of the function f of a rule, or "".
func resultType(f *code.Func) string {
	if f == nil {
		return ""
	}
	a := prim.AttrsOf(f)
	for _, l := range f.Locals {
		if a != nil && a.Result != "" && l.Name == a.Result && (l.Type.Kind == code.KStatic || l.Type.Kind == code.KRange || l.Type.Kind == code.KStr) {
			return l.Type.Handle
		}
	}
	return ""
}

func typeName(t string) string {
	if t == "" {
		return "a value of the runtime"
	}
	return "a value of " + t
}

// CallRule returns the operation runtime.callRule of a table whose rules may return values of static
// types: o with the typing rule that the first result has the static type that the call names
// (prim.RuleCall.Static), if it names one, or is a range of it if it is a list type.
func CallRule(o *code.Op) *code.Op {
	x := *o
	x.Typing = func(m *code.Module, c *code.Call, _ []code.Type) ([]code.Type, error) {
		out := append([]code.Type{}, o.Results...)
		if t := c.Imm.(prim.RuleCall).Static; t != "" {
			s, err := result(m, t)
			if err != nil {
				return nil, err
			}
			out[0] = s[0]
		}
		return out, nil
	}
	return &x
}

// IsOp reports whether name is an operation of the dialect.
func IsOp(name string) bool { return strings.HasPrefix(name, Dialect+".") }

// ReadsContext reports whether the typed function f (action.Site.Typed) reads the context of the action:
// it has an operation other than the reads of captures, the constants and the operations of this package.
// The caller of any other function opens no context for it. The units of a function (units.add) are those of the
// parse, and need none.
func ReadsContext(f *code.Func) bool {
	reads := false
	code.Walk(f.Body, nil, func(e code.Expr) {
		c, ok := e.(*code.Call)
		if !ok || IsOp(c.Callee) {
			return
		}
		switch c.Callee {
		case action.OpActionConst, action.OpActionReadText, "units.add":
		case action.OpActionRead:
			reads = reads || c.Imm.(action.Read).Kind == action.ReadVar
		default:
			reads = true
		}
	})
	return reads
}

// Makes reports whether the typed function f makes a struct (OpNew), which has the range of the rule.
func Makes(f *code.Func) bool {
	makes := false
	code.Walk(f.Body, nil, func(e code.Expr) {
		c, ok := e.(*code.Call)
		makes = makes || ok && c.Callee == OpNew
	})
	return makes
}

// GivesRange reports whether the typed function f gives the range of the elements of a list (action.Site.List).
func GivesRange(f *code.Func) bool {
	s := action.SiteOf(f)
	return slices.ContainsFunc(f.Locals, func(p code.Param) bool { return p.Name == s.Result && p.Type.Kind == code.KRange })
}

// MakesResult reports whether the typed function f gives nothing but structs that it makes (OpNew), whose range is
// the one that its caller gives it. Another value that it gives was made elsewhere, with a range of its own.
func MakesResult(f *code.Func) bool {
	result, made := action.SiteOf(f).Result, true
	code.Walk(f.Body, func(s code.Stmt) {
		set, ok := s.(*code.Set)
		if !ok {
			return
		}
		for i, d := range set.Dst {
			if d.Reg || d.Name != result {
				continue
			}
			c, _ := set.Values[min(i, len(set.Values)-1)].(*code.Call)
			if c != nil && c.Callee == OpUp {
				c, _ = c.Args[0].(*code.Call)
			}
			made = made && c != nil && c.Callee == OpNew
		}
	}, nil)
	return made
}

// Captures returns the static types of the captures that the typed function f reads typed (OpCapture), by
// their names.
func Captures(f *code.Func) map[string]string {
	out := map[string]string{}
	code.Walk(f.Body, nil, func(e code.Expr) {
		if c, ok := e.(*code.Call); ok && c.Callee == OpCapture {
			x := c.Imm.(Capture)
			out[x.Name] = x.Type
		}
	})
	return out
}

// Parts returns the captures whose elements the typed function f takes from scratch stacks (OpPart), in the order of
// the takes and joins that read them, which is the order in which the caller pushes them.
func Parts(f *code.Func) []Part {
	lets := map[string]Part{}
	code.Walk(f.Body, func(s code.Stmt) {
		if l, ok := s.(*code.Let); ok && len(l.Names) == 1 {
			if c, ok := l.Value.(*code.Call); ok && c.Callee == OpPart {
				lets[l.Names[0]] = c.Imm.(Part)
			}
		}
	}, nil)
	var out []Part
	code.Walk(f.Body, nil, func(e code.Expr) {
		if c, ok := e.(*code.Call); ok && (c.Callee == OpTake || c.Callee == OpJoin) {
			for _, a := range c.Args {
				if l, ok := a.(*code.Local); ok {
					if p, ok := lets[l.Name]; ok {
						out = append(out, p)
					}
				}
			}
		}
	})
	return out
}

// list returns the list type that t, a mark or a range as kind says, is of, or an error.
func list(m *code.Module, t code.Type, kind code.Kind) (*code.StaticType, error) {
	if s := m.Static(t.Handle); t.Kind == kind && s != nil && s.IsList() {
		return s, nil
	}
	want := "a height"
	if kind == code.KRange {
		want = "a range"
	}
	return nil, fmt.Errorf("a value of type %s, not %s of a scratch stack", t, want)
}

// listNamed returns the list type name of m, or an error.
func listNamed(m *code.Module, name string) (*code.StaticType, error) {
	if s := m.Static(name); s != nil && s.IsList() {
		return s, nil
	}
	return nil, fmt.Errorf("%s is not a list type of the module", name)
}

func typeMark(m *code.Module, c *code.Call, _ []code.Type) ([]code.Type, error) {
	s, err := listNamed(m, string(c.Imm.(Type)))
	if err != nil {
		return nil, err
	}
	return []code.Type{code.TMark(s.Name)}, nil
}

func typePush(value code.Type) func(*code.Module, *code.Call, []code.Type) ([]code.Type, error) {
	return func(m *code.Module, c *code.Call, args []code.Type) ([]code.Type, error) {
		s, err := listNamed(m, string(c.Imm.(Type)))
		if err != nil {
			return nil, err
		}
		if args[1] != value && args[1] != s.Elem {
			return nil, fmt.Errorf("an element of type %s, want %s", args[1], s.Elem)
		}
		return nil, nil
	}
}

func typeRange(m *code.Module, _ *code.Call, args []code.Type) ([]code.Type, error) {
	s, err := list(m, args[1], code.KMark)
	if err != nil {
		return nil, err
	}
	return []code.Type{code.TRange(s.Name)}, nil
}

func typeCut(m *code.Module, _ *code.Call, args []code.Type) ([]code.Type, error) {
	_, err := list(m, args[1], code.KMark)
	return nil, err
}

func typeEnd(m *code.Module, _ *code.Call, args []code.Type) ([]code.Type, error) {
	s, err := list(m, args[0], code.KRange)
	if err != nil {
		return nil, err
	}
	return []code.Type{code.TMark(s.Name)}, nil
}

func typeJoin(m *code.Module, _ *code.Call, args []code.Type) ([]code.Type, error) {
	if len(args) == 0 {
		return nil, errors.New("no range")
	}
	s, err := list(m, args[0], code.KRange)
	if err != nil {
		return nil, err
	}
	for _, a := range args[1:] {
		if a != args[0] {
			return nil, fmt.Errorf("a value of type %s, want %s", a, args[0])
		}
	}
	return []code.Type{code.TRange(s.Name)}, nil
}

func typePart(m *code.Module, c *code.Call, _ []code.Type) ([]code.Type, error) {
	s, err := listNamed(m, c.Imm.(Part).List)
	if err != nil {
		return nil, err
	}
	return []code.Type{code.TRange(s.Name)}, nil
}

func typeLen(m *code.Module, _ *code.Call, args []code.Type) ([]code.Type, error) {
	if _, err := list(m, args[0], code.KRange); err != nil {
		return nil, err
	}
	return []code.Type{code.TInt}, nil
}

func typeTake(m *code.Module, c *code.Call, args []code.Type) ([]code.Type, error) {
	s, err := listNamed(m, string(c.Imm.(Type)))
	if err != nil {
		return nil, err
	}
	for _, a := range args {
		if a != code.TRange(s.Name) {
			return nil, fmt.Errorf("a value of type %s, want %s", a, code.TRange(s.Name))
		}
	}
	return []code.Type{code.TStatic(s.Name)}, nil
}

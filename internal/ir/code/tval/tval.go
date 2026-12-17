// Package tval is the dialect of the operations on registers of static value types (design record
// 102): the constructor of a struct, the read of a capture, the join, the call of a typed action
// function, and the boundary to and from the values that the runtime inspects.
//
// A static value type (code.StaticType) is a struct type of the grammar or a join of struct types. A
// register of one holds the published value in the form that the target gives the type: in Go, a
// pointer to the struct or the interface of the join. The operations of the typed table that take or
// give a value of the runtime keep their types: a register of a static type meets such a value only
// through Box and Unbox, which the verifier checks with the typing rules of the operations.
package tval

import (
	"fmt"
	"reflect"
	"strings"

	"syntaxir.dev/sxir/internal/ir/code"
	"syntaxir.dev/sxir/internal/ir/code/action"
	"syntaxir.dev/sxir/internal/ir/code/exec/prim"
)

// Dialect is the dialect of the operations, and Component the state component they belong to: the
// result storage of the typed values.
const (
	Dialect   = "tval"
	Component = "tval"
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
)

// Type is the immediate of up and unbox: the name of the static type of the result.
type Type string

// Capture is the immediate of capture: the capture and the name of its static type.
type Capture struct{ Name, Type string }

func (c Capture) String() string { return "$" + c.Name + " " + c.Type }

// New is the immediate of new: the struct literal of the constructor that it stands for
// (action.newN), whose fields it takes in the order the type declares them.
type New struct{ action.New }

// Eval is the immediate of eval: the action as runtime.eval names it, and the static type of its
// value.
type Eval struct {
	prim.Action
	Type string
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
	op(&code.Op{Name: OpUp, Params: []code.Param{code.P("x", checked)}, Results: []code.Type{checked}, Typing: typeUp,
		Imm: "the join (Type)", ImmType: reflect.TypeFor[Type](),
		Contract: "Returns x as a value of the join in Imm, which holds its type: the same value."})
	op(&code.Op{Name: OpBox, Params: []code.Param{code.P("x", checked)}, Results: []code.Type{value}, Typing: typeBox(value),
		Contract: "Returns the value of the runtime that x is: the published value itself, which the runtime reads as it reads every struct."})
	if ctx == "" {
		op(&code.Op{Name: OpNew, Params: []code.Param{code.P("f", checked)}, Variadic: true, Results: []code.Type{checked}, Typing: typeNew(value),
			Writes: rw, NoReturn: true, Imm: "the struct literal (New)", ImmType: reflect.TypeFor[New](),
			Contract: "Returns a new struct of the type of the literal in Imm, made of the field values, given in the order the type declares them, with the range of the rule's body: from the position at which the rule was entered to the current position. A field of a static type takes its value as it is. Any other field converts its value to the form of the field, as action.newN does; a field of a bit of Elems takes the elements of a list. It evaluates nothing and counts no unit. A target may check for an interruption while it converts."})
		op(&code.Op{Name: OpCapture, Results: []code.Type{checked}, Typing: typeCapture,
			Imm: "the capture and its type (Capture)", ImmType: reflect.TypeFor[Capture](),
			Contract: "Returns the value of the capture in Imm, which the caller of the function holds in a register of its static type."})
		return
	}
	op(&code.Op{Name: OpUnbox, Params: []code.Param{code.P("x", value)}, Results: []code.Type{checked}, Typing: typeUnbox,
		Writes: rw, NoReturn: true, Imm: "the type (Type)", ImmType: reflect.TypeFor[Type](),
		Contract: "Returns the value x of the runtime, whose type the checker proved to be the type in Imm, as a value of that type."})
	eval := m.Op(prim.OpEval)
	op(&code.Op{Name: OpEval, Params: []code.Param{code.P("c", code.THandle(ctx)), code.P("start", code.TInt), code.P("x", checked)}, Variadic: true,
		Results: []code.Type{checked}, Typing: typeEval(value), Reads: append(append([]string{}, eval.Reads...), Component), Writes: append(append([]string{}, eval.Writes...), Component),
		NoReturn: true, Imm: "the action and the type of its value (Eval)", ImmType: reflect.TypeFor[Eval](),
		Contract: "Evaluates the typed function of the action in Imm (action.Site.Static) over the captures x, one for each name in Imm, in a rule entered at start, and returns its value. Its value, its units and their checks, and its failure are those of runtime.eval of the action. The context c is null for a function that reads none (ReadsContext); start is read only by a function that makes a struct and reads no context."})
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
	x, err := static(m, args[0])
	if err != nil {
		return nil, err
	}
	to := m.Static(string(c.Imm.(Type)))
	if to == nil || to.Members == nil {
		return nil, fmt.Errorf("%s is not a join of the module", c.Imm)
	}
	if !to.Holds(x) {
		return nil, fmt.Errorf("the join %s does not hold %s", to.Name, x.Name)
	}
	return []code.Type{code.TStatic(to.Name)}, nil
}

func typeBox(value code.Type) func(*code.Module, *code.Call, []code.Type) ([]code.Type, error) {
	return func(m *code.Module, _ *code.Call, args []code.Type) ([]code.Type, error) {
		if _, err := static(m, args[0]); err != nil {
			return nil, err
		}
		return []code.Type{value}, nil
	}
}

func typeUnbox(m *code.Module, c *code.Call, _ []code.Type) ([]code.Type, error) {
	return named(m, string(c.Imm.(Type)))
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

// typeNew checks the fields of a constructor: one for each declared field of the struct type, a value of
// the field's static type, a value of the runtime for a field that converts it, or the elements of a
// list for a field of a bit of Elems.
func typeNew(value code.Type) func(*code.Module, *code.Call, []code.Type) ([]code.Type, error) {
	return func(m *code.Module, c *code.Call, args []code.Type) ([]code.Type, error) {
		n := c.Imm.(New)
		t := m.Static(n.Type)
		if t == nil || t.Members != nil {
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
		if n := len(args) - 2; n != len(e.Names) {
			return nil, fmt.Errorf("%d captures, want %d", n, len(e.Names))
		}
		for i, a := range args[2:] {
			if a != value && a.Kind != code.KStatic {
				return nil, fmt.Errorf("capture %s: type %s, not a value", e.Names[i], a)
			}
		}
		return named(m, e.Type)
	}
}

// CallRule returns the operation runtime.callRule of a table whose rules may return values of static
// types: o with the typing rule that the first result has the static type that the call names
// (prim.RuleCall.Static), if it names one.
func CallRule(o *code.Op) *code.Op {
	x := *o
	x.Typing = func(m *code.Module, c *code.Call, _ []code.Type) ([]code.Type, error) {
		out := append([]code.Type{}, o.Results...)
		if t := c.Imm.(prim.RuleCall).Static; t != "" {
			s, err := named(m, t)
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
// The caller of any other function opens no context for it.
func ReadsContext(f *code.Func) bool {
	reads := false
	code.Walk(f.Body, nil, func(e code.Expr) {
		c, ok := e.(*code.Call)
		if !ok || IsOp(c.Callee) {
			return
		}
		switch c.Callee {
		case action.OpActionConst, action.OpActionReadText:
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

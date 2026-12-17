package typedlower

import (
	"slices"

	"syntaxir.dev/sxir/internal/ir/code"
	"syntaxir.dev/sxir/internal/ir/code/action"
	"syntaxir.dev/sxir/internal/ir/code/tval"
	"syntaxir.dev/sxir/internal/pass"
	"syntaxir.dev/sxir/internal/pass/pipe"
)

// PassActions is the name of the step typed-actions, and the other names are its counters: the typed
// functions that it added, and those that take the elements of their lists from scratch stacks.
const (
	PassActions     = "typed-actions"
	CounterVariants = "variants"
	CounterLists    = "lists"
)

// Actions returns the step typed-actions, which runs after the step named after, that adds the functions in
// place of the actions: for each such function whose value is a struct that it makes last, or a capture of the
// rule, and whose rule has a static value type, the module gets a second one (action.Site.Typed) that
// gives the value as a value of that type. A read of a capture that only fields of one static type take
// is a typed read (tval.capture); every other part of the action stays as it is, and the store of a
// field converts its value as it did.
func Actions(typed pipe.FeatureID, isTyped func(*pipe.Ctx[code.At[code.Action]]) bool, after string) *pipe.Pass[code.At[code.Action], code.At[code.Action]] {
	return pipe.New(pipe.Def[code.At[code.Action], code.At[code.Action]]{
		Decl: pipe.Decl{Name: PassActions, Required: true, After: []string{after}, Features: []pipe.FeatureID{typed}, Params: []string{TypedLowering},
			Counters:   []string{CounterVariants, CounterLists},
			Obligation: "Each typed function gives the value that the function in place gives, in the form of its static type, with the units and the failures of that function."},
		In: code.ActionStage, Out: code.ActionStage,
		Run: func(c *pipe.Ctx[code.At[code.Action]], u code.At[code.Action]) (code.At[code.Action], pass.PreservedSet, error) {
			if c.Value(TypedLowering) == 0 || !isTyped(c) {
				return u, pass.PreserveAll(), nil
			}
			m := u.Module()
			reads := fieldReads(m)
			var add, lists []*code.Func
			for _, f := range m.Funcs {
				s := action.SiteOf(f)
				if s == nil || s.Result == "" || s.Typed {
					continue
				}
				if m.Static(s.List) != nil {
					if h := rangeVariant(m, f, s); h != nil {
						lists = append(lists, h)
					}
				}
				if m.Static(s.Static) == nil {
					continue
				}
				if g := variant(m, f, s); g != nil {
					add = append(add, g)
					if h := listVariant(m, g, reads); h != nil {
						lists = append(lists, h)
					}
				}
			}
			if len(add) == 0 {
				return u, pass.PreserveAll(), nil
			}
			m.Dialects = append(slices.Clone(m.Dialects), tval.Dialect)
			slices.Sort(m.Dialects)
			tval.Declare(m, action.Datum, "")
			m.Funcs = append(append(m.Funcs, add...), lists...)
			c.Count(CounterVariants, len(add))
			c.Count(CounterLists, len(lists))
			return u, pass.PreserveNone(), nil
		},
	})
}

// variant returns the typed function of the function in place f with the attributes s, or nil if the
// value of f is neither a struct that its last statements make nor a capture.
func variant(m *code.Module, f *code.Func, s *action.Site) *code.Func {
	g := code.CloneFunc(f)
	g.Name = f.Name + "_typed"
	at := *s
	at.Typed = true
	g.Attrs = &at
	stmts := g.Body.Stmts
	last, ok := stmts[len(stmts)-1].(*code.Set)
	if !ok || len(last.Dst) != 1 || last.Dst[0].Name != s.Result || len(last.Values) != 1 {
		return nil
	}
	to := m.Static(s.Static)
	value := last.Values[0]
	if l, ok := value.(*code.Local); ok && len(stmts) > 1 {
		// The value is made by the definition before the assignment, which nothing else reads.
		def, ok := stmts[len(stmts)-2].(*code.Let)
		if !ok || len(def.Names) != 1 || def.Names[0] != l.Name {
			return nil
		}
		value = def.Value
		stmts = stmts[:len(stmts)-1]
	}
	c, ok := value.(*code.Call)
	if !ok {
		return nil
	}
	if r, ok := captureRead(c); ok {
		if len(stmts) != 1 {
			return nil
		}
		value = code.CI(tval.OpCapture, tval.Capture{Name: r, Type: to.Name})
	} else if lit, ok := c.Imm.(action.New); ok && lit.Final && c.Callee == action.NewOpName(len(c.Args), lit.Elems) {
		t := m.Static(lit.Type)
		if t == nil || len(t.Fields) != len(c.Args) || !to.Holds(t) {
			return nil
		}
		typeReads(m, g, c, lit, t)
		value = code.CI(tval.OpNew, tval.New{New: lit}, c.Args...)
		if t.Name != to.Name {
			value = code.CI(tval.OpUp, tval.Type(to.Name), value)
		}
	} else {
		return nil
	}
	last.Values[0] = value
	stmts[len(stmts)-1] = last
	g.Body.Stmts = stmts
	for i, l := range g.Locals {
		if l.Name == s.Result {
			g.Locals[i].Type = code.TStatic(to.Name)
		}
	}
	return g
}

// captureRead returns the name of the capture that the call c reads, or false if it reads none.
func captureRead(c *code.Call) (string, bool) {
	r, ok := c.Imm.(action.Read)
	if !ok || c.Callee != action.OpActionRead || r.Kind == action.ReadVar {
		return "", false
	}
	return r.Name, true
}

// typeReads makes the reads of captures that are fields of the constructor c of the type t typed reads:
// those of a capture whose every read in f is a field of c of one static type.
func typeReads(m *code.Module, f *code.Func, c *code.Call, lit action.New, t *code.StaticType) {
	reads := map[string]int{}
	code.Walk(f.Body, nil, func(e code.Expr) {
		if x, ok := e.(*code.Call); ok {
			if r, ok := x.Imm.(action.Read); ok {
				reads[r.Name]++
			}
		}
	})
	fields := map[string][]int{}
	for i, a := range c.Args {
		if x, ok := a.(*code.Call); ok && i < 64 && lit.Elems&(1<<i) == 0 && isValue(m, t.Fields[i].Type) {
			if name, ok := captureRead(x); ok {
				fields[name] = append(fields[name], i)
			}
		}
	}
	for name, at := range fields {
		typ := t.Fields[at[0]].Type
		if len(at) != reads[name] || slices.ContainsFunc(at, func(i int) bool { return t.Fields[i].Type != typ }) {
			continue
		}
		for _, i := range at {
			c.Args[i] = code.CI(tval.OpCapture, tval.Capture{Name: name, Type: typ.Handle})
		}
	}
}

// isValue reports whether registers hold values of the type t of m: a static type other than a list.
func isValue(m *code.Module, t code.Type) bool {
	return t.Kind == code.KStatic && !m.Static(t.Handle).IsList()
}

package pass

import (
	"syntaxir.dev/sxir/internal/ir/code"
	"syntaxir.dev/sxir/internal/ir/code/action"
	"syntaxir.dev/sxir/internal/middleend/actionpass"
	"syntaxir.dev/sxir/internal/pass"
	"syntaxir.dev/sxir/internal/pass/pipe"
)

// The passes of the Action module of a Go table.
//
// The typed table of a Go parser compares a field of a value without boxing it (field-compare); the
// Node and recognizer tables do not (TypedFeature). The steps that make a struct value by the
// constructor of its type and that evaluate the action of a flat rule in place are shared by the
// targets with typed tables (actionpass.StructCall, actionpass.InPlace).

// ActionUnit is the unit of an Action pass: an Action module, or one that holds the function of
// one site (code.ActionFuncs).
type ActionUnit = code.At[code.Action]

// TypedFeature reports that the actions of the table build the values of the typed runtime
// (actionpass.TypedFeature).
var TypedFeature = actionpass.TypedFeature

// PassFieldCompare is the name of the Action pass field-compare of Go.
const PassFieldCompare = "field-compare"

func init() {
	pass.Register(pass.Flag{Name: PassFieldCompare, Kind: pass.KindActionPass, Default: 1,
		Doc:       "typed Go compares fields in the actions and predicates of typed rules without boxing string fields",
		Tradeoff:  "Fewer allocations, no cost",
		Mechanism: "M120", Record: 136, Backends: pass.On(pass.BackendTypedGo),
		Witnesses: []string{"typed text fields"}})
}

// siteOf returns the function of a unit of one site and its attributes.
func siteOf(u ActionUnit) (*code.Func, *action.Site) {
	f := u.Module().Funcs[0]
	return f, action.SiteOf(f)
}

// FieldCompare is the pass field-compare: in the typed table, a comparison (==, !=, <, <=, >, >=)
// of which an operand reads a field of a value, x.F, is a call of action.compare on operands, the
// field read by action.fieldOperand and any other operand made one by action.operand, so that a
// string field is compared without making a value of it.
var FieldCompare = pipe.New(pipe.Def[ActionUnit, ActionUnit]{
	Decl: pipe.Decl{Name: PassFieldCompare, Features: []pipe.FeatureID{TypedFeature.ID()},
		Obligation: "Each comparison has the value and the failure of the comparison of its operands' values."},
	In: code.ActionStage, Out: code.ActionStage,
	Applies: func(c *pipe.Ctx[ActionUnit]) bool { return pipe.Feature(c, TypedFeature) },
	Run: func(_ *pipe.Ctx[ActionUnit], u ActionUnit) (ActionUnit, pass.PreservedSet, error) {
		f, _ := siteOf(u)
		if fieldCompare(f) == 0 {
			return u, pass.PreserveAll(), nil
		}
		return u, pass.PreserveNone(), nil
	},
})

// comparison reports whether op is the code of a comparison operator of binary (action.BinaryOps).
func comparison(op int64) bool {
	if op < 0 || int(op) >= len(action.BinaryOps) {
		return false
	}
	switch action.BinaryOps[op] {
	case "==", "!=", "<", "<=", ">", ">=":
		return true
	}
	return false
}

// fieldCompare rewrites the comparisons of f that read a field and returns their number.
func fieldCompare(f *code.Func) int {
	// The definitions of the locals that the reads of members let with their failures.
	members := map[string]*code.Let{}
	code.Walk(f.Body, func(s code.Stmt) {
		if l, ok := s.(*code.Let); ok && len(l.Names) == 2 {
			if c, ok := l.Value.(*code.Call); ok && c.Callee == "member" && len(c.Args) == 5 {
				members[l.Names[0]] = l
			}
		}
	}, nil)
	// fieldRead returns the definition of the read x.F that the operand e holds, if it reads a field.
	fieldRead := func(e code.Expr) *code.Let {
		x, ok := e.(*code.Local)
		if !ok {
			return nil
		}
		l := members[x.Name]
		if l == nil {
			return nil
		}
		name, ok := l.Value.(*code.Call).Args[3].(*code.Call)
		if !ok || name.Callee != action.OpActionName {
			return nil
		}
		s, _ := name.Imm.(string)
		if s != "" && s[0] == '$' {
			return nil
		}
		return l
	}
	nm := action.NewNamer(f)
	rename := map[string]string{}
	n := 0
	code.Walk(f.Body, func(s code.Stmt) {
		l, ok := s.(*code.Let)
		if !ok || len(l.Names) != 2 {
			return
		}
		c, ok := l.Value.(*code.Call)
		if !ok || c.Callee != "binary" || len(c.Args) != 3 {
			return
		}
		op, ok := c.Args[0].(*code.Const)
		if !ok {
			return
		}
		v, ok := op.Value.(int64)
		if !ok || !comparison(v) {
			return
		}
		lx, ly := fieldRead(c.Args[1]), fieldRead(c.Args[2])
		if lx == nil && ly == nil {
			return
		}
		operand := func(e code.Expr, read *code.Let) code.Expr {
			if read == nil {
				return code.C(action.OpActionOperand, e)
			}
			m := read.Value.(*code.Call)
			k := nm.Next()
			to, tf := action.LocalName("to", k), action.LocalName("tf", k)
			rename[read.Names[0]], rename[read.Names[1]] = to, tf
			read.Names = []string{to, tf}
			read.Value = &code.Call{Callee: action.OpActionFieldOperand, Args: []code.Expr{m.Args[2]}, Imm: m.Args[3].(*code.Call).Imm}
			return code.L(to)
		}
		x, y := operand(c.Args[1], lx), operand(c.Args[2], ly)
		l.Value = &code.Call{Callee: action.OpActionCompare, Args: []code.Expr{x, y}, Imm: action.BinaryOps[v]}
		n++
	}, nil)
	if n > 0 {
		action.Rename(f, rename)
	}
	return n
}

package pass

import (
	"strconv"
	"strings"

	"syntaxir.dev/sxir/internal/ir/code"
	"syntaxir.dev/sxir/internal/ir/code/action"
	"syntaxir.dev/sxir/internal/pass"
	"syntaxir.dev/sxir/internal/pass/pipe"
)

// PassListFields is the name of the pass go-list-fields.
const PassListFields = "go-list-fields"

// LogicalFeature reports that the parses of the table count logical compute units (design record 076), whose
// hull charges a unit for each element of the list or tuple it makes.
var LogicalFeature = pipe.NewFeature("logical-units", strconv.FormatBool, strconv.ParseBool)

func init() {
	pass.Register(pass.Flag{Name: PassListFields, Kind: pass.KindActionPass, Default: 1,
		Doc:       "typed Go converts a list that a final struct literal makes of its elements for one of its fields from the elements, without making the list value",
		Tradeoff:  "No list value, range or type check for each such field, no cost",
		Mechanism: "A350", Record: 189, Backends: pass.On(pass.BackendTypedGo),
		Witnesses: []string{"typed list fields"}})
}

// ListFields is the pass go-list-fields: in the typed table, a field of a final struct (action.New.Final)
// whose value is the list value that hull makes of the elements above a mark, which nothing else reads, is
// given to the constructor as the elements (action.New.Elems, action.NewOp): the hull is gone, and in a parse
// that counts logical units, units.since charges its units for the elements where it made them, before
// action.elemsAbove takes them. The target converts the elements to the field, or makes the list value of
// them where the field needs it.
var ListFields = pipe.New(pipe.Def[ActionUnit, ActionUnit]{
	Decl: pipe.Decl{Name: PassListFields, Features: []pipe.FeatureID{TypedFeature.ID(), LogicalFeature.ID()},
		Obligation: "Each struct makes the struct of the field values it made before, and the same units are charged at the same points."},
	In: code.ActionStage, Out: code.ActionStage,
	Applies: func(c *pipe.Ctx[ActionUnit]) bool { return pipe.Feature(c, TypedFeature) },
	Run: func(c *pipe.Ctx[ActionUnit], u ActionUnit) (ActionUnit, pass.PreservedSet, error) {
		f, _ := siteOf(u)
		if listFields(u.Module(), f, pipe.Feature(c, LogicalFeature)) == 0 {
			return u, pass.PreserveAll(), nil
		}
		return u, pass.PreserveNone(), nil
	},
})

// listFields gives the fields of the final structs of f that are lists made only for them as their elements,
// and returns how many it gave so.
func listFields(m *code.Module, f *code.Func, logical bool) int {
	uses := map[string]int{}
	code.Walk(f.Body, nil, func(e code.Expr) {
		if l, ok := e.(*code.Local); ok {
			uses[l.Name]++
		}
	})
	n := 0
	code.EachList(f.Body, func(stmts []code.Stmt) []code.Stmt {
		lets := map[string]int{}
		for k, s := range stmts {
			if l, ok := s.(*code.Let); ok && len(l.Names) == 1 {
				lets[l.Names[0]] = k
			}
		}
		drop := map[int]bool{}
		charge := map[int]string{}
		for _, s := range stmts {
			l, ok := s.(*code.Let)
			if !ok || len(l.Names) != 1 {
				continue
			}
			call, ok := l.Value.(*code.Call)
			if !ok || !strings.HasPrefix(call.Callee, action.OpActionNew) {
				continue
			}
			lit, ok := call.Imm.(action.New)
			if !ok || !lit.Final || lit.Elems != 0 || call.Callee != action.NewOpName(len(call.Args), 0) {
				continue
			}
			for i, arg := range call.Args {
				if i >= 64 {
					break
				}
				kids, mark, gone, ok := listArg(stmts, lets, uses, arg)
				if !ok {
					continue
				}
				call.Args[i] = code.L(kids)
				lit.Elems |= 1 << i
				for _, k := range gone {
					drop[k] = true
				}
				if logical {
					charge[lets[kids]] = mark
				}
			}
			if lit.Elems == 0 {
				continue
			}
			call.Imm = lit
			call.Callee = action.NewOpName(len(call.Args), lit.Elems)
			if m.Op(call.Callee) == nil {
				m.AddOp(action.NewOp(len(call.Args), lit.Elems))
			}
			n++
		}
		if len(drop) == 0 && len(charge) == 0 {
			return stmts
		}
		var out []code.Stmt
		for k, s := range stmts {
			if mark, ok := charge[k]; ok {
				// The units that hull charged for the elements, counted before elemsAbove takes them.
				out = append(out, &code.Do{Call: code.C("units.since", code.L(mark))})
			}
			if !drop[k] {
				out = append(out, s)
			}
		}
		return out
	})
	return n
}

// listArg reports whether the argument arg of a constructor in stmts is the list value that hull makes of the
// elements above a mark, read only there: fromObj of the hull, directly or through a local. It returns the
// local of the elements (action.elemsAbove), the local of the mark and the statements that are no longer
// needed: the let of the hull, and that of the local.
func listArg(stmts []code.Stmt, lets map[string]int, uses map[string]int, arg code.Expr) (string, string, []int, bool) {
	var gone []int
	if l, ok := arg.(*code.Local); ok {
		k, ok := lets[l.Name]
		if !ok || uses[l.Name] != 1 {
			return "", "", nil, false
		}
		gone = append(gone, k)
		arg = stmts[k].(*code.Let).Value
	}
	obj, ok := arg.(*code.Call)
	if !ok || obj.Callee != action.OpActionFromObj || len(obj.Args) != 1 {
		return "", "", nil, false
	}
	tn, ok := obj.Args[0].(*code.Local)
	if !ok || uses[tn.Name] != 1 {
		return "", "", nil, false
	}
	h, ok := lets[tn.Name]
	if !ok {
		return "", "", nil, false
	}
	hull, ok := stmts[h].(*code.Let).Value.(*code.Call)
	if !ok || hull.Callee != "hull" || len(hull.Args) != 3 {
		return "", "", nil, false
	}
	if tuple, ok := hull.Args[1].(*code.Const); !ok || tuple.Value != false {
		return "", "", nil, false
	}
	tk, ok := hull.Args[2].(*code.Local)
	if !ok || uses[tk.Name] != 1 {
		return "", "", nil, false
	}
	g, ok := lets[tk.Name]
	if !ok || g > h {
		return "", "", nil, false
	}
	above, ok := stmts[g].(*code.Let).Value.(*code.Call)
	if !ok || above.Callee != action.OpActionElemsAbove || len(above.Args) != 1 {
		return "", "", nil, false
	}
	tm, ok := above.Args[0].(*code.Local)
	if !ok {
		return "", "", nil, false
	}
	return tk.Name, tm.Name, append(gone, h), true
}

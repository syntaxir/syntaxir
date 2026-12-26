package check

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"syntaxir.dev/sxir/internal/cancel"
	"syntaxir.dev/sxir/internal/diagnostic"
	"syntaxir.dev/sxir/internal/frontend/types"
	"syntaxir.dev/sxir/internal/runtime/program"
	"syntaxir.dev/sxir/pkg/grammar/ast"
)

// NodeMemberNames are the members of a node, and the removed ones that the checker reports: they are
// not captures, which are read with x.$name.
var NodeMemberNames = map[string]bool{"Start": true, "End": true, "Value": true, "startPos": true, "endPos": true, "children": true}

// ProjectionField reports whether the member name, read of the element of a map call, reads a capture
// of the element that a projection can stand for, and returns the capture: e.$f and e.f read the same
// capture f, while the members of a node (Start, End, ...) are not captures.
func ProjectionField(name string) (string, bool) {
	if !strings.HasPrefix(name, "$") && NodeMemberNames[name] {
		return "", false
	}
	return strings.TrimPrefix(name, "$"), true
}

// builtins maps built-in functions to their number of arguments (-1 for variadic).
var builtins = map[string]int{
	"len": 1, "text": 1, "foldl": 3, "foldr": 3, "map": 2, "list": -1, "concat": -1, "filter": 2,
}

// BuiltinNames returns the names of the built-in functions, sorted.
func BuiltinNames() []string {
	return slices.Sorted(maps.Keys(builtins))
}

// ActionExprChecker checks the value expressions of one program, reporting to Errs.
type ActionExprChecker struct {
	Control *cancel.Control
	Checker *Checker
	Errs    *diagnostic.ErrorList
}

// OperatorsRuleValue is the local name of the final folded value of an Operators Rule in its
// whole-rule action.
const OperatorsRuleValue = program.OperatorsRuleValue

func (c *ActionExprChecker) errorf(pos ast.Pos, format string, args ...any) {
	*c.Errs = append(*c.Errs, &diagnostic.Error{Pos: pos, Msg: fmt.Sprintf(format, args...)})
}

// CheckActionExpr resolves the names in a value expression and reports statically detectable errors.
func (c *ActionExprChecker) CheckActionExpr(t ast.ActionExpr, s *Scope, locals []string) {
	c.Control.Poll()
	switch t := t.(type) {
	case *ast.CaptureRef:
		if slices.Contains(locals, t.Name) {
			return
		}
		if !s.Has(t.Name) {
			if s.InEnclosing(t.Name) {
				c.errorf(t.Diagnostic(), "capture $%s is not visible in a repetition element, which sees only its own captures; define a variable from it before the repetition", t.Name)
				return
			}
			if t.Name == OperatorsRuleValue {
				// The name is a local only in the whole-rule action of an Operators Rule.
				c.errorf(t.Diagnostic(), "$%s is only available in the whole-rule action of an Operators Rule", t.Name)
				return
			}
			c.errorf(t.Diagnostic(), "undefined capture $%s", t.Name)
		}
	case *ast.VarRef:
		if c.Checker.Vars.Lookup(t.Name) == nil {
			c.errorf(t.Diagnostic(), "undefined variable %s; declare it with var %s at the top level", t.Name, t.Name)
		}
	case *ast.FieldAccess:
		c.CheckActionExpr(t.X, s, locals)
	case *ast.Constructor:
		for _, x := range t.Args {
			c.CheckActionExpr(x, s, locals)
		}
		if _, ok := c.Checker.NodeTypeOf(t.Type); ok {
			if len(t.Fields) != 0 || len(t.Args) != 1 {
				c.errorf(t.Diagnostic(), "a node type constructor takes one value: write %s{x}", t.Type)
			}
			for _, fi := range t.Fields {
				c.CheckActionExpr(fi.Value, s, locals)
			}
			return
		}
		_, st := c.Checker.StructType(t.Type)
		if st == nil {
			c.errorf(t.Diagnostic(), "%s is not a struct type or a node type", t.Type)
		} else if len(t.Args) != 0 {
			if f := FieldOf(st, "Text"); f != nil && len(t.Args) == 1 {
				c.errorf(t.Diagnostic(), "a struct constructor names its fields: write %s{Text: ...}", t.Type)
			} else {
				c.errorf(t.Diagnostic(), "a struct constructor names its fields: write %s{Field: value}", t.Type)
			}
		}
		seen := map[string]bool{}
		for _, fi := range t.Fields {
			if seen[fi.Name] {
				c.errorf(fi.Diagnostic(), "duplicate field %s", fi.Name)
			}
			seen[fi.Name] = true
			if st != nil && FieldOf(st, fi.Name) == nil {
				c.errorf(fi.Diagnostic(), "%s has no field %s", t.Type, fi.Name)
			}
			c.CheckActionExpr(fi.Value, s, locals)
		}
	case *ast.ListConstructor:
		k := &TypeResolver{control: c.Control, Checker: c.Checker, errs: c.Errs, report: true}
		reported := len(*c.Errs)
		elem := k.Resolve(t.Elem)
		if len(*c.Errs) > reported || k.sawUnsupported {
			// The element type is in error already.
		} else if elem == types.TyNever {
			c.errorf(t.Diagnostic(), "the list element has type _|_, which has no values")
		} else if !concreteListElement(elem) {
			c.errorf(t.Diagnostic(), "list constructors require a concrete element type, got %s", elem)
		}
		for _, item := range t.Items {
			c.CheckActionExpr(item, s, locals)
		}
	case *ast.TupleLit:
		for _, x := range t.Elems {
			c.CheckActionExpr(x, s, locals)
		}
	case *ast.Call:
		n, ok := builtins[t.Func]
		if !ok {
			c.errorf(t.Diagnostic(), "unknown function %s", t.Func)
		} else if n >= 0 && n != len(t.Args) {
			c.errorf(t.Diagnostic(), "%s takes %d arguments, got %d", t.Func, n, len(t.Args))
		}
		for _, a := range t.Args {
			c.CheckActionExpr(a, s, locals)
		}
	case *ast.Lambda:
		c.CheckActionExpr(t.Body, s, append(append([]string(nil), locals...), t.Params...))
	case *ast.Binary:
		c.CheckActionExpr(t.L, s, locals)
		c.CheckActionExpr(t.R, s, locals)
	case *ast.Unary:
		c.CheckActionExpr(t.X, s, locals)
	case *ast.Cast:
		k := &TypeResolver{control: c.Control, Checker: c.Checker, errs: c.Errs, report: true}
		k.resolveLocation(t.Type, t.Diagnostic(), "the cast")
		c.CheckActionExpr(t.X, s, locals)
	case *ast.Bind:
		c.errorf(t.Diagnostic(), "binding %s := ... is only allowed as a whole predicate", t.Name)
	}
}

// FieldOf returns the field name of the struct type st, or nil if st has no such field.
func FieldOf(st *ast.TypeDef, name string) *ast.Field {
	for _, f := range DefFields(st) {
		if f.Name == name {
			return f
		}
	}
	return nil
}

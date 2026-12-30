package common

import (
	"syntaxir.dev/sxir/internal/frontend/astinspect"
	"syntaxir.dev/sxir/internal/frontend/check"
	"syntaxir.dev/sxir/internal/frontend/types"
	"syntaxir.dev/sxir/pkg/grammar/ast"
)

// RangeDemand says where the typed values of a grammar generated with spanless-values need the range of
// a string node while the parse runs. The values that a parser returns hold no range then, but an action
// may read one (the members .Start and .End of a value that may be a node, and text of a tuple or list node, whose text is the
// input its range covers), so the parser keeps it where a read can reach it and nowhere else. The Go printer
// uses this decision; the TypeScript printer will use the same analysis.
//
// The analysis is by rule: the string nodes that a rule builds are made inside its body, and each use of
// a value that may hold one, in the actions of the rule, is one of
//
//   - local: the argument of text, which returns the node's text and needs no range;
//   - a width: the argument of len, which needs the width of the node's range (see below);
//   - a read: the operand of .Start or .End, which needs the node's range;
//   - an escape: any other use of a value that may hold a node (stored in a field or a list, passed to a
//     call or a lambda, returned), and the value of a rule that has no action, which is the node it matched.
//     The node may then reach a read anywhere, also through the field it was stored in, so it keeps its
//     range if the grammar has a read at all.
//
// A rule's string nodes keep their range if one of its actions reads it, or if a value escapes and some
// action of the grammar reads a range. Flows that cannot be bounded statically (a field of an open type,
// a lambda over a list of nodes, a node of an unknown type) are escapes, so they keep the range of the rules
// that make the node and are never guessed.
//
// The len of a string node is the width of its range. Counting the characters of the text instead would take time
// for the length of the match at each evaluation, which the time of an evaluation does not allow (the match of a
// text is a slice of the input, whatever its length). So the node keeps the width, and only where a len reads it:
// the analysis follows the argument of each len to the matches that make it, through the captures of the rule and the
// values of the rules they call (Widths). An argument that it cannot follow (a field, a variable, an element of a
// list) counts as a read of the range.
type RangeDemand struct {
	reads  bool
	widths map[*ast.RuleDef]*Widths
	defs   map[string]*ast.RuleDef
	local  map[*ast.RuleDef]bool // the rule reads the range of one of its own nodes
	escape map[*ast.RuleDef]bool // a value of the rule that may hold a node escapes
}

// Widths says which string nodes made in the body of a rule keep the width of their range.
type Widths struct {
	Captures map[string]bool // those that the captures of these names hold
	Result   bool            // the one that is the rule's value, in a rule without an action
}

// NewRangeDemand analyses the actions of the checked program p.
func NewRangeDemand(p *Program) *RangeDemand {
	d := &RangeDemand{local: map[*ast.RuleDef]bool{}, escape: map[*ast.RuleDef]bool{},
		widths: map[*ast.RuleDef]*Widths{}, defs: map[string]*ast.RuleDef{}}
	if p.Typed == nil {
		d.reads = true
		for _, r := range p.RuleList {
			d.local[r.Def] = true
		}
		return d
	}
	rec := p.Check.ValueRecord()
	for _, r := range p.RuleList {
		d.defs[r.Name] = r.Def
	}
	for _, r := range p.RuleList {
		def := r.Def
		a := rangeAnalysis{d: d, def: def, rec: rec}
		if def.Action == nil && !r.Novalue {
			d.escape[def] = true // the value of the rule is the node its body matched
		}
		for _, x := range DefActions(def) {
			a.walk(x, false)
		}
	}
	return d
}

// Reads reports whether any action of the grammar may read the range of a node.
func (d *RangeDemand) Reads() bool { return d.reads }

// KeepsRanges reports whether the string nodes that the rule r builds keep their range while the parse runs.
func (d *RangeDemand) KeepsRanges(r *Rule) bool {
	return d.local[r.Def] || (d.reads && d.escape[r.Def])
}

// Widths returns the string nodes made in the body of the rule r that keep the width of their range, or nil if none
// does.
func (d *RangeDemand) Widths(r *Rule) *Widths { return d.widths[r.Def] }

// widthsOf returns the entry of the rule def, made on first use.
func (d *RangeDemand) widthsOf(def *ast.RuleDef) *Widths {
	w := d.widths[def]
	if w == nil {
		w = &Widths{Captures: map[string]bool{}}
		d.widths[def] = w
	}
	return w
}

// measure marks the string nodes that the action expression x of the rule def may give as ones whose width a len
// reads. It reports false if x may give a node that it cannot follow to the match that makes it.
func (d *RangeDemand) measure(def *ast.RuleDef, x ast.ActionExpr) bool {
	switch x := x.(type) {
	case *ast.ActionGroup:
		return d.measure(def, x.Action)
	case *ast.Block:
		return len(x.Statements) > 0 && d.measure(def, x.Statements[len(x.Statements)-1])
	case *ast.Cast:
		return d.measure(def, x.X)
	case *ast.IntLit, *ast.StringLit, *ast.BoolLit, *ast.NilLit, *ast.TupleLit, *ast.ListConstructor:
		return true // no string node
	case *ast.CaptureRef:
		return !x.Param && d.measureCapture(def, x.Name)
	}
	return false
}

// measureCapture is measure for the captures name of the rule def.
func (d *RangeDemand) measureCapture(def *ast.RuleDef, name string) bool {
	w := d.widthsOf(def)
	if w.Captures[name] {
		return true // followed already, or a rule on the way calls itself
	}
	w.Captures[name] = true
	found, ok := false, true
	astinspect.WalkExpr(def.Expr, func(e ast.Expr) {
		if c, is := e.(*ast.Capture); is && c.Name == name {
			found = true
			ok = d.measureExpr(def, c.Expr) && ok
		}
	})
	return found && ok // the operands of an Operators Rule are no captures
}

// measureExpr is measure for the value of the expression e of the rule def. A match that e makes itself needs no
// mark: the caller marked the capture, or the result, that holds it.
func (d *RangeDemand) measureExpr(def *ast.RuleDef, e ast.Expr) bool {
	all := func(es []ast.Expr) bool {
		ok := true
		for _, e := range es {
			ok = d.measureExpr(def, e) && ok
		}
		return ok
	}
	switch e := e.(type) {
	case *ast.Literal, *ast.CharClass, *ast.Any, *ast.Atomic:
		return true
	case *ast.Repeat, *ast.And, *ast.Not, *ast.Discard, *ast.Cut, *ast.Top, *ast.Bottom, *ast.BeginInput, *ast.EndInput,
		*ast.BeginLine, *ast.EndLine, *ast.Predicate:
		return true // a list node, or no value
	case *ast.Group:
		return d.measureExpr(def, e.Expr)
	case *ast.Attributed:
		return d.measureExpr(def, e.Expr)
	case *ast.Capture:
		return d.measureExpr(def, e.Expr)
	case *ast.Optional:
		return d.measureExpr(def, e.Expr)
	case *ast.Seq:
		return all(e.Items)
	case *ast.Choice:
		return all(e.Alts)
	case *ast.InlineAction:
		if e.Action == nil {
			return d.measureExpr(def, e.Expr)
		}
		return d.measure(def, e.Action)
	case *ast.Ref:
		callee := d.defs[e.Name]
		if callee == nil {
			return false
		}
		if callee.Action != nil {
			return d.measure(callee, callee.Action)
		}
		if w := d.widthsOf(callee); !w.Result {
			w.Result = true
			return d.measureExpr(callee, callee.Expr)
		}
		return true
	}
	return false
}

type rangeAnalysis struct {
	d   *RangeDemand
	def *ast.RuleDef
	rec *check.ValueRecord
}

// walk classifies the uses of the values in the action expression x; consumed reports that x is the argument
// of text or len or the operand of a range member, which needs no more of it than that.
func (a *rangeAnalysis) walk(x ast.ActionExpr, consumed bool) {
	switch x := x.(type) {
	case nil:
		return
	case *ast.CaptureRef:
		if !consumed && a.mayHoldNode(x) {
			a.d.escape[a.def] = true
		}
	case *ast.FieldAccess:
		if (x.Name == "Start" || x.Name == "End") && a.rec.MayReadNodeMember(x) {
			a.d.reads = true
			if _, ok := x.X.(*ast.CaptureRef); ok {
				a.d.local[a.def] = true
			}
			a.walk(x.X, true)
			return
		}
		a.walk(x.X, false)
	case *ast.Call:
		if x.Func == "text" && len(x.Args) == 1 {
			if a.rec == nil || !stringLike(a.rec, a.rec.ActionExprs[x.Args[0]]) {
				a.d.reads = true // the text of a tuple or list node is the input its range covers
			}
			a.walk(x.Args[0], true)
			return
		}
		if x.Func == "len" && len(x.Args) == 1 {
			if a.rec.MayMeasureStringNode(x) && !a.d.measure(a.def, x.Args[0]) {
				a.d.reads = true
				if _, ok := x.Args[0].(*ast.CaptureRef); ok {
					a.d.local[a.def] = true
				}
			}
			a.walk(x.Args[0], true)
			return
		}
		for _, arg := range x.Args {
			a.walk(arg, false)
		}
	default:
		for _, c := range actionChildren(x) {
			a.walk(c, false)
		}
	}
}

// mayHoldNode reports whether the value of the reference x may be or hold a node: every type but a basic
// scalar and a struct.
func (a *rangeAnalysis) mayHoldNode(x ast.ActionExpr) bool {
	if a.rec == nil {
		return true
	}
	t, ok := a.rec.ActionExprs[x]
	if !ok {
		return true
	}
	return holdsNode(t)
}

func holdsNode(t types.Ty) bool {
	switch t := t.(type) {
	case types.BasicTy:
		return t != types.TyInt && t != types.TyBool && t != types.TyString && t != types.TyNil
	case types.NamedTy:
		return false
	case types.OptTy:
		return holdsNode(t.Elem)
	}
	return true
}

// stringLike reports whether every value of type x is a string, a string node, a recovered value or nil: a
// value whose text is the value itself or that keeps a range of its own.
func stringLike(rec *check.ValueRecord, x types.Ty) bool {
	switch x := x.(type) {
	case types.BasicTy:
		return x == types.TyString || x == types.TyNil || x == types.TyErr
	case types.NamedTy:
		return x == types.TyMissing
	case types.OptTy:
		return stringLike(rec, x.Elem)
	case types.NodeTy:
		return x.Underlying().Value == types.TyString
	case types.RuleTy:
		v, ok := rec.Rules[x.Name]
		return ok && stringLike(rec, v)
	case types.JoinTy:
		for _, a := range x.Alts {
			if !stringLike(rec, a) {
				return false
			}
		}
		return len(x.Alts) > 0
	}
	return false
}

// DefActions returns the action expressions of the rule definition def: those of its predicates, inline
// actions and Operators Rule lines, and its own action.
func DefActions(def *ast.RuleDef) []ast.ActionExpr {
	var out []ast.ActionExpr
	var expr func(e ast.Expr)
	expr = func(e ast.Expr) {
		astinspect.WalkExpr(e, func(x ast.Expr) {
			switch x := x.(type) {
			case *ast.Predicate:
				out = append(out, x.Action)
			case *ast.InlineAction:
				if x.Action != nil {
					out = append(out, x.Action)
				}
			case *ast.OperatorsRule:
				for _, o := range x.Operands {
					expr(o.Expr)
					if o.Action != nil {
						out = append(out, o.Action)
					}
				}
				for _, l := range x.Levels {
					for _, op := range l.Operators {
						expr(op.Expr)
						if op.Action != nil {
							out = append(out, op.Action)
						}
					}
				}
			}
		})
	}
	expr(def.Expr)
	if def.Action != nil {
		out = append(out, def.Action)
	}
	return out
}

// actionChildren returns the direct subexpressions of the action expression x (astinspect.WalkAction visits
// all of them in preorder).
func actionChildren(x ast.ActionExpr) []ast.ActionExpr {
	switch t := x.(type) {
	case *ast.ActionGroup:
		return []ast.ActionExpr{t.Action}
	case *ast.Block:
		out := make([]ast.ActionExpr, len(t.Statements))
		for i, s := range t.Statements {
			out[i] = s
		}
		return out
	case *ast.Constructor:
		var out []ast.ActionExpr
		for _, f := range t.Fields {
			out = append(out, f.Value)
		}
		return append(out, t.Args...)
	case *ast.TupleLit:
		return t.Elems
	case *ast.ListConstructor:
		return t.Items
	case *ast.Lambda:
		return []ast.ActionExpr{t.Body}
	case *ast.Binary:
		return []ast.ActionExpr{t.L, t.R}
	case *ast.Unary:
		return []ast.ActionExpr{t.X}
	case *ast.Cast:
		return []ast.ActionExpr{t.X}
	case *ast.Bind:
		return []ast.ActionExpr{t.Value}
	}
	return nil
}

package print

import (
	"fmt"
	"strconv"
	"strings"

	"syntaxir.dev/sxir/internal/frontend/check"
	"syntaxir.dev/sxir/internal/frontend/types"
	"syntaxir.dev/sxir/internal/ir/code"
	"syntaxir.dev/sxir/internal/ir/code/action"
	"syntaxir.dev/sxir/internal/ir/code/exec"
	"syntaxir.dev/sxir/internal/ir/code/tval"
)

// Action expressions printed from Exec IR.
//
// Every action expression is printed from its function in the Action module of the table, which the Action segment of
// the pipeline lowered and transformed: the calls of the compositions of the library (ActionBinary, ...) with the
// failure of each checked after it, and the leaves, which read the captures and variables of the action.

// The library methods that print the operations action.nodeType (of the Node library) and
// action.castError.
const (
	rtActionNodeType   = "ActionNodeType"
	rtActionCastFailed = "ActionCastFailed"
	rtActionStruct     = "ActionStruct"
	rtActionSetField   = "ActionSetField"
)

// actionBody returns the body of a function that returns the value of the action expression of the action
// site i and its failure, printed from its function in the Action module of the table. The scope s and the locals
// resolve the leaves (leaf).
func (g *Generator) actionBody(i int, s *check.Scope, locals map[string]string) string {
	m, f := g.SiteFunc(i, false)
	return g.siteBody(m, f, s, locals)
}

// actionStmts returns the statements that compute the value of the action of the rule at the action site i into a
// local that they declare, and the name of the local, printed from the function in place of the action
// (action.Site.Result), whose failure ends the parse. The locals of the computation are scoped to a block. If
// sole, the action is the only one that the printed function holds: the local keeps the name of the site, so that
// the functions of rules with equal actions have equal texts and are printed once (Generator.MethodName).
func (g *Generator) actionStmts(i int, s *check.Scope, locals map[string]string, sole bool) (string, string) {
	m, f := g.SiteFunc(i, true)
	res := action.SiteOf(f).Result
	if !sole {
		// One function prints the actions of several flat rules in place: each assigns a local of its own.
		f = code.CloneFunc(f)
		res = fmt.Sprintf("tr%d", g.LoweredActions)
		action.Rename(f, map[string]string{action.SiteOf(f).Result: res})
	}
	return g.actionText(m, f, res, g.actionTarget(s, locals)), res
}

// actionText returns the statements of actionStmts for the function f of the module m, which assigns its value to
// res, printed with the target t.
func (g *Generator) actionText(m *code.Module, f *code.Func, res string, t *Target) string {
	typ := "any"
	if action.MakesResult(f) {
		typ = "*StoredNode"
	}
	body := Body(m, f, t, nil)
	g.LoweredActions++
	return fmt.Sprintf("var %s %s\n{\n%s}\n", res, typ, body.Text)
}

// typedActionStmts is actionStmts for the typed function of the action at the site i (action.Site.Typed), in a
// rule entered at the offset start: the local has the static type of the value. If scratch, the storage of the
// scratch stacks, is not empty, the function is the one that takes the elements of lists from them
// (action.Site.Lists).
func (g *Generator) typedActionStmts(i int, start, scratch string) (string, string) {
	m, f := g.TypedSiteFunc(i, scratch != "")
	g.scratch = scratch
	defer func() { g.scratch = "" }() // an action printed later can be a function that has only its context
	at := action.SiteOf(f)
	res := fmt.Sprintf("tr%d", g.LoweredActions)
	f = code.CloneFunc(f)
	action.Rename(f, map[string]string{at.Result: res})
	blankInnerParts(f)
	if g.staticStart = start; tval.ReadsContext(f) {
		g.staticStart = ""
	}
	typ := g.pickRange(m, at.Static)
	return fmt.Sprintf("var %s %s\n{\n%s}\n", res, typ, g.siteBody(m, f, check.NewScope(), nil)), res
}

// blankInnerParts gives the parts (tval.part) that only tval.take and tval.join read, between their first and their last
// range, to the blank identifier. The printed form of the two names only the first and the last range, and a local that
// nothing names is an error in Go, the local of the part as that of the range in the rule.
func blankInnerParts(f *code.Func) {
	inner := map[code.Expr]bool{}
	code.Walk(f.Body, nil, func(e code.Expr) {
		if c, ok := e.(*code.Call); ok && (c.Callee == tval.OpTake || c.Callee == tval.OpJoin) && len(c.Args) > 2 {
			for _, a := range c.Args[1 : len(c.Args)-1] {
				inner[a] = true
			}
		}
	})
	if len(inner) == 0 {
		return
	}
	named := map[string]bool{}
	code.Walk(f.Body, nil, func(e code.Expr) {
		if x, ok := e.(*code.Local); ok && !inner[e] {
			named[x.Name] = true
		}
	})
	parts := map[string]*code.Call{}
	code.EachList(f.Body, func(stmts []code.Stmt) []code.Stmt {
		for i, s := range stmts {
			let, ok := s.(*code.Let)
			if !ok || len(let.Names) != 1 || named[let.Names[0]] {
				continue
			}
			if c, ok := let.Value.(*code.Call); ok && c.Callee == tval.OpPart {
				parts[let.Names[0]] = c
				stmts[i] = &code.Set{Dst: []code.Place{{}}, Values: []code.Expr{c}}
			}
		}
		return stmts
	})
	code.RewriteExprs(f.Body, func(e code.Expr) code.Expr {
		if x, ok := e.(*code.Local); ok && parts[x.Name] != nil {
			return parts[x.Name]
		}
		return e
	})
}

// siteBody prints the body of the function f of the Action module m.
func (g *Generator) siteBody(m *code.Module, f *code.Func, s *check.Scope, locals map[string]string) string {
	res := Body(m, f, g.actionTarget(s, locals), nil)
	g.LoweredActions++
	return res.Text
}

// leaf returns the expression that reads the capture (or, if variable is set, the variable) name of
// an action: a local that holds it (a parameter or $lhs, $rhs and $op, which may hold boxes that
// stand for their values), the local that a frame printed in place keeps it in, or the slot of the
// scope s.
func (g *Generator) leaf(name string, variable bool, s *check.Scope, locals map[string]string) string {
	if variable {
		return fmt.Sprintf("c.Var(%d)", g.Prog.Vars.Index(name))
	}
	if l, ok := locals[name]; ok {
		return g.pick("UnboxValue(", "(") + l + ")"
	}
	if g.caps != nil {
		return g.caps[name]
	}
	return fmt.Sprintf("c.Cap(%d)", s.Slots[name])
}

// actionTarget returns the Go implementation of the operations of a lowered action expression whose leaves the scope
// s and the locals resolve.
func (g *Generator) actionTarget(s *check.Scope, locals map[string]string) *Target {
	handles := map[string]string{exec.Datum: "any", action.Fail: "any", action.Str: "string", action.Name: "string",
		action.Act: "*" + g.ctxType(), action.FType: "*FieldType", action.NodeType: g.pick("*nodeTypeKinds", "uint16"),
		action.Seq: g.pick("[]*StoredNode", "[]any"), action.Reader: g.pick("ElemReader", "[]any"), action.Elem: g.pick("*StoredNode", "any"), action.Obj: g.pick("*StoredNode", "TVal"), action.Operand: "TOperand"}
	return &Target{
		Control: g.params.Control,
		Handle:  func(name string) string { return handles[name] },
		FuncName: func(name string) string {
			n, ok := ActionExports[name]
			if !ok {
				panic("gogen: the library does not export the composition " + name)
			}
			if g.Logical && name == "hull" {
				// The list or tuple built counts one unit for each element.
				n += "Logical"
			}
			return "c.P." + n
		},
		Op: func(c *code.Call, a []string) string {
			switch c.Callee {
			case tval.OpCapture:
				return g.caps[c.Imm.(tval.Capture).Name]
			case tval.OpUp:
				return g.staticUp(g.Exec.IR.Actions.Module(), c, a[0])
			case tval.OpBox:
				return g.runtimeValue(a[0])
			case tval.OpPart:
				return g.caps[c.Imm.(tval.Part).Name]
			case tval.OpLen:
				return a[0] + ".Len()"
			case tval.OpJoin:
				return fmt.Sprintf("StackRange{Start: %s.Start, End: %s.End}", a[0], a[len(a)-1])
			case tval.OpMade:
				if !g.Logical {
					return "_ = " + a[0]
				}
				return "p.UnitsSized(" + a[0] + ")"
			case tval.OpTake:
				list := string(c.Imm.(tval.Type))
				n := a[0] + ".Len()"
				if len(a) > 1 {
					n = a[len(a)-1] + ".End-" + a[0] + ".Start"
				}
				if elem := g.stringElem(g.Exec.IR.Actions.Module(), list); elem != "" {
					return fmt.Sprintf("%s(p, astSlice(&%s.%sChunk, %s), %s.Start)", g.typedGen.strTake(g.listName(list), elem), g.scratch, g.listName(list), n, a[0])
				}
				return fmt.Sprintf("%s.%s.Take(astSlice(&%[1]s.%[3]sChunk, %[4]s), %[5]s.Start)", g.scratch, g.stackOf(list), g.listName(list), n, a[0])
			case tval.OpNew:
				return g.typedGen.staticNew(c, a, g.staticStart, g.staticAt)
			case action.OpActionConst:
				switch v := c.Imm.(action.Const).Value.(type) {
				case nil:
					return "any(nil)"
				case string:
					return "any(" + strconv.Quote(v) + ")"
				default:
					return fmt.Sprintf("any(%v)", v)
				}
			case action.OpActionRead:
				x := c.Imm.(action.Read)
				return g.leaf(x.Name, x.Kind == action.ReadVar, s, locals)
			case action.OpActionReadText:
				// The argument of a text slot is the text of its range (flow.textOf), a string.
				return g.caps[c.Imm.(action.Read).Name]
			case action.OpActionName:
				return strconv.Quote(c.Imm.(string))
			case action.OpActionField:
				return strconv.Quote(c.Imm.(action.Field).Field)
			case action.OpActionNodeType:
				if g.typed() {
					return g.nodeTypeID(c.Imm.(string))
				}
				return "c.P." + rtActionNodeType + "(" + strconv.Quote(c.Imm.(string)) + ")"
			case action.OpActionCastType:
				return g.castTypeVar(c.Imm.(action.Cast))
			case action.OpActionRaise:
				if !g.typed() {
					return fmt.Sprintf("c.RuleFailed(%s, %s)", g.ruleRow(g.Cur.ID), a[0])
				}
				return "c.ActionRaise(" + a[0] + ")"
			case "act.setSpan":
				return "c.ActionSetSpan(" + a[1] + ", " + a[2] + ")"
			case action.OpActionCastError:
				x := c.Imm.(action.Cast)
				return fmt.Sprintf("c.%s(%s, %s, %d, %d)", rtActionCastFailed, a[0], g.castTypeVar(x), x.Line, x.Col)
			case action.OpActionTextEqual:
				return "c.P." + g.pickLogical("TextEqual") + "(" + a[0] + ", " + a[1] + ")"
			case action.OpActionFromStr:
				return g.runtimeValue(a[0])
			case action.OpActionFromObj, "val.fromBool":
				return "any(" + a[0] + ")"
			case "action.kids":
				return "len(c.P.KidStack)"
			case action.OpActionElemsAbove:
				return "c.P.Kids(" + a[0] + ")"
			case "units.add":
				if g.scratch != "" {
					return "p.UnitsSized(" + a[0] + ")" // the function opens no context
				}
				return "c.P.UnitsSized(" + a[0] + ")"
			case "units.items":
				return "c.P.UnitsOfItems(" + a[0] + ", " + a[1] + ")"
			case "units.since":
				return "c.P.UnitsSized(len(c.P.KidStack) - " + a[0] + ")"
			case "seq.step":
				// Only the visits of logical units step (ActionOptions.Visits): each is one unit.
				return "c.P.Units++"
			case "reader.len":
				if g.typed() {
					return "len(" + a[0] + ")"
				}
				return a[0] + ".Size()"
			case "reader.at":
				if g.typed() {
					return a[0] + "[" + a[1] + "]"
				}
				return "c.P.ActionElem(" + a[0] + ", " + a[1] + ")"
			case "reader.fromEnd":
				if g.typed() {
					return fmt.Sprintf("%s[len(%[1]s)-1-%s]", a[0], a[1])
				}
				return fmt.Sprintf("c.P.ActionElem(%s, %[1]s.Size()-1-%s)", a[0], a[1])
			case "elem.value":
				return g.pick("UnboxNode(", "(") + a[0] + ")"
			case "val.unbox":
				// A parameter may hold a box, which stands for its value.
				return g.pick("UnboxValue(", "(") + a[0] + ")"
			case "act.push":
				return "c.P.KidStack = append(c.P.KidStack, " + a[1] + ")"
			case "act.pushAll":
				return "c.P.ActionPushAll(" + a[1] + ")"
			case action.OpActionFieldOperand:
				return fmt.Sprintf("c.ActionFieldOperand(%s, %q)", a[0], c.Imm.(string))
			case action.OpActionOperand:
				return "TOperand{V: " + a[0] + "}"
			case action.OpActionCompare:
				return fmt.Sprintf("c.ActionCompare(%s.%s, %s, %s)", libAlias, action.OperatorIdent(c.Imm.(string), false, false), a[0], a[1])
			case action.OpActionUncontrolled:
				return "c.P.Control == nil"
			case action.OpActionTextIn:
				var eqs []string
				for _, lit := range c.Imm.([]string) {
					eqs = append(eqs, a[0]+" == "+strconv.Quote(lit))
				}
				return "(" + strings.Join(eqs, " || ") + ")"
			case action.OpActionCopyList:
				return g.pick("any(c."+g.pickLogical("NewList")+"(", "(c."+g.pickLogical("NewList")+"(") + a[0] + "))"
			case action.OpActionStruct:
				t := c.Imm.(action.New)
				return fmt.Sprintf("c.%s(%s, %d)", rtActionStruct, g.structKind(t), t.Fields)
			case action.OpActionSetField:
				return fmt.Sprintf("c.%s(%s, %q, %s)", rtActionSetField, a[0], c.Imm.(string), a[1])
			}
			if t, ok := c.Imm.(action.New); ok && strings.HasPrefix(c.Callee, action.OpActionNew) {
				if t.Elems != 0 {
					return g.typedGen.elemsNew(t, a)
				}
				// The typed library calls the constructor of the type (tmk_T, see typedLib).
				return "tmk_" + t.Type + "(" + strings.Join(append([]string{"c", strconv.FormatBool(t.Final)}, a...), ", ") + ")"
			}
			panic("gogen: action operation " + c.Callee)
		},
		Stmt: func(c *code.Call, a []string, dst []string, define bool) (string, bool) {
			if c.Callee != action.OpActionTextIn || len(dst) != 1 || dst[0] == "_" {
				return "", false
			}
			// One switch over the literals, which the Go compiler can dispatch on the length and
			// the bytes of the text instead of comparing it with each literal in turn.
			cases := make([]string, len(c.Imm.([]string)))
			for i, lit := range c.Imm.([]string) {
				cases[i] = strconv.Quote(lit)
			}
			init := " = "
			if define {
				init = " := "
			}
			return dst[0] + init + "false\nswitch " + a[0] + " {\ncase " + strings.Join(cases, ", ") + ":\n\t" + dst[0] + " = true\n}", true
		},
		Prec: goPrec,
		Name: actionConstName,
		Pure: func(c *code.Call) bool {
			switch c.Callee {
			case action.OpActionConst, action.OpActionName, action.OpActionField, action.OpActionFromStr, "val.fromBool", action.OpActionReadText,
				"val.unbox", "reader.len", action.OpActionOperand, action.OpActionTextIn:
				return true
			}
			return false
		},
	}
}

// loweredActionNames returns the names of the library functions and methods that only lowered action expressions
// call: the compositions of libgo.GoActionExports and the operations of the leaves that the library
// exports for them.
func loweredActionNames() []string {
	// ActionHullLogical is ActionHull under logical units (design record 076).
	names := []string{rtActionNodeType, rtActionCastFailed, rtActionStruct, rtActionSetField, "ActionRaise", "ActionSetSpan", "ActionFieldOperand", "ActionCompare", "ActionHullLogical", "ActionElem", "ActionPushAll"}
	for _, n := range ActionExports {
		names = append(names, n)
	}
	return names
}

// structKind returns the name of the package variable that holds the kind, with its layout, of the
// struct literal t (action.New), declaring it on first use.
func (g *Generator) structKind(t action.New) string {
	key := "structKind\x00" + t.Type + "\x00" + strings.Join(t.Layout, "\x00")
	if g.varNames == nil {
		g.varNames = map[string]string{}
	}
	if name := g.varNames[key]; name != "" {
		return name
	}
	name := g.Name("structKind")
	g.varNames[key] = name
	args := []string{strconv.Quote(t.Type)}
	for _, l := range t.Layout {
		args = append(args, strconv.Quote(l))
	}
	fmt.Fprintf(&g.Vars, "var %s = StructKind(%s)\n", name, strings.Join(args, ", "))
	return name
}

// castTypeVar returns the variable of the checked type of the cast x.
func (g *Generator) castTypeVar(x action.Cast) string {
	return g.FieldTypeVar(x.Key, x.Check.(types.Ty), func(v string, t *types.FieldType) string {
		return fmt.Sprintf("var %s = %s\n", v, goFieldType(t))
	})
}

// actionConstName returns the constant of the library that names the code v that the composition callee
// takes as its argument number arg: the operator of binary, unary and logic, and the kind of a member
// read.
func actionConstName(callee string, arg int, v int64) (string, bool) {
	var names []string
	switch {
	case callee == "binary" && arg == 0:
		names = action.BinaryNames
	case callee == "unary" && arg == 0:
		names = action.UnaryNames
	case callee == "logic" && arg == 0:
		names = action.LogicalNames
	case callee == "member" && arg == 1:
		if v < 0 || int(v) >= len(action.MemberKinds) {
			return "", false
		}
		return libAlias + ".Member" + action.MemberKinds[v].Name, true
	default:
		return "", false
	}
	if v < 0 || int(v) >= len(names) {
		return "", false
	}
	return libAlias + "." + action.Ident(names[v]), true
}

// runtimeValue returns a Go expression of v, a value of a static type, as a value of the runtime. The typed
// library counts the box of a string that it makes there (TBoxed).
func (g *Generator) runtimeValue(v string) string {
	switch {
	case !g.typed():
		return "any(" + v + ")"
	case g.scratch != "":
		return "TBoxed(p, " + v + ")" // the function opens no context
	}
	return "TBoxed(c.P, " + v + ")"
}

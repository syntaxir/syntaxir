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
)

// Action expressions printed from the Action module.
//
// Every action site is printed from its function of the table's Action module (plandata.TableIR.Actions),
// which the Action segment lowered and optimized, as the statements of a function: the calls of the
// compositions of the library's Parser (actionBinary, ...) with the failure of each checked after it,
// the logical compute units of the values it builds and the elements it visits under limit controls,
// and the leaves, which read the captures and variables of the action.

// actionStmts returns the statements of a function that returns the value of the action site i,
// printed from its function of the Action module. The scope s and the locals resolve the leaves (leaf).
func (g *Generator) actionStmts(i int, s *check.Scope, locals map[string]string) string {
	m, f := g.SiteFunc(i, false)
	text, err := Statements(m, f, g.actionTarget(s, locals), 1)
	if err != nil {
		panic(fmt.Errorf("rule %s: %w", g.Cur.Name, err))
	}
	g.LoweredActions++
	return text
}

// actionInPlace returns the statements that evaluate the action site i in place in a flat function of
// a typed table, whose captures caps maps to the locals that hold them (prim.OpEval), and the local
// that they assign its value to: the site's function that assigns its result (action.SiteResult),
// with the result renamed so that each action printed in a function has a local of its own. A
// failure of the action ends the parse (TActx.raise).
func (g *Generator) actionInPlace(i int, caps map[string]string) (string, string) {
	m, f := g.SiteFunc(i, true)
	res := fmt.Sprintf("tr%d", g.LoweredActions)
	f = code.CloneFunc(f)
	action.Rename(f, map[string]string{action.SiteOf(f).Result: res})
	prev := g.caps
	g.caps = caps
	defer func() { g.caps = prev }()
	text, err := StatementsWithLocals(m, f, g.actionTarget(check.NewScope(), nil), 0)
	if err != nil {
		panic(fmt.Errorf("rule %s: %w", g.Cur.Name, err))
	}
	g.LoweredActions++
	return text, res
}

// actionFunc returns the function that evaluates the action site i, declared with the name name.
func (g *Generator) actionFunc(name string, i int, s *check.Scope, locals map[string]string) string {
	body := g.actionStmts(i, s, locals)
	return fmt.Sprintf("function %s(%s: %s): [Value, Value] {\n%s}\n\n", name, tsActxParam(body), g.ctxType(), body)
}

// ctxType returns the type of the evaluation context of an action of the table being generated: the
// typed library's TActx in a typed table, and Actx otherwise.
func (g *Generator) ctxType() string {
	if g.typed() {
		return "TActx"
	}
	return "Actx"
}

// predicateFunc returns the arrow function of the predicate of the action site i.
func (g *Generator) predicateFunc(i int, s *check.Scope) string {
	body := g.actionStmts(i, s, nil)
	param := tsActxParam(body)
	if g.typed() {
		// The predicate of a typed table takes the typed library's context, not the Actx that the
		// parser's predicate gives its argument by context.
		param += ": " + g.ctxType()
	}
	return fmt.Sprintf("(%s): [Value, Value] => {\n%s}", param, body)
}

// leaf returns the expression that reads the capture (or, if variable is set, the variable) name of
// an action: a local that holds it (a parameter or $lhs, $rhs and $op, which in the Node library may
// hold boxes that stand for their values), the local of a flat function of a typed table that holds
// it (Generator.caps; a capture it does not pass is unset), or the slot of the scope s.
func (g *Generator) leaf(name string, variable bool, s *check.Scope, locals map[string]string) string {
	if variable {
		return fmt.Sprintf("c.variable(%d)", g.Prog.Vars.Index(name))
	}
	if l, ok := locals[name]; ok {
		if g.typed() {
			return l
		}
		return "unboxValue(" + l + ")"
	}
	if g.caps != nil {
		if l, ok := g.caps[name]; ok {
			return l
		}
		return "null"
	}
	return fmt.Sprintf("c.cap(%d)", s.Slots[name])
}

// actionTarget returns the TypeScript implementation of the operations of a lowered action expression whose leaves
// the scope s and the locals resolve.
func (g *Generator) actionTarget(s *check.Scope, locals map[string]string) *Target {
	return &Target{
		Control: g.control,
		Stmt: func(c *code.Call, a []string, dst []string, decl string) (string, bool) {
			if c.Callee != action.OpActionTextIn || len(dst) != 1 || dst[0] == "_" {
				return "", false
			}
			// One switch over the literals instead of a comparison with each literal in turn.
			cases := ""
			for _, lit := range c.Imm.([]string) {
				cases += "case " + TsString(lit) + ": "
			}
			if decl != "" {
				decl = "let "
			}
			return decl + dst[0] + " = false;\nswitch (" + a[0] + ") { " + cases + dst[0] + " = true; }", true
		},
		Self:   "c.p",
		Handle: g.actionHandle,
		FuncName: func(name string) string {
			if g.Logical && name == "hull" {
				// The list or tuple built counts one unit for each element.
				return tsActionMethod(name) + "Logical"
			}
			return tsActionMethod(name)
		},
		Reg: func(name string) string { panic("tsgen: a lowered action expression reads the register " + name) },
		Op: func(c *code.Call, a []string) string {
			switch c.Callee {
			case action.OpActionConst:
				switch v := c.Imm.(action.Const).Value.(type) {
				case nil:
					return "null"
				case string:
					return TsString(v)
				case int:
					return tsInt(v)
				default:
					return fmt.Sprint(v)
				}
			case action.OpActionRead:
				x := c.Imm.(action.Read)
				return g.leaf(x.Name, x.Kind == action.ReadVar, s, locals)
			case action.OpActionReadText:
				// The argument of a text slot of a flat function of a typed table is the text of its range
				// (flow.textOf), a string.
				if l, ok := g.caps[c.Imm.(action.Read).Name]; ok {
					return l
				}
				admitted("a text slot read outside a flat function of a typed table")
			case action.OpActionName, action.OpActionNodeType:
				return TsString(c.Imm.(string))
			case action.OpActionField:
				return TsString(c.Imm.(action.Field).Field)
			case action.OpActionCastType:
				return g.castTypeVar(c.Imm.(action.Cast))
			case action.OpActionUncontrolled:
				return "c.p.control === null"
			case "act.setSpan":
				return "c.setSpan(" + a[1] + ", " + a[2] + ")"
			case action.OpActionTextIn:
				var eqs []string
				for _, lit := range c.Imm.([]string) {
					eqs = append(eqs, a[0]+" === "+TsString(lit))
				}
				return "(" + strings.Join(eqs, " || ") + ")"
			case action.OpActionCastError:
				x := c.Imm.(action.Cast)
				return fmt.Sprintf("%s(c, %s, %s, %d, %d)", g.castFailure(), a[0], g.castTypeVar(x), x.Line, x.Col)
			case action.OpActionTextEqual:
				// == of two strings, which counts the units of the comparison as binary does.
				return fmt.Sprintf("c.p.%s(%d, %s, %s)[0] === true", tsActionMethod("binary"), action.BinaryCode("=="), a[0], a[1])
			case action.OpActionFromStr, action.OpActionFromObj, "val.fromBool":
				return a[0]
			case "seq.step":
				// An element that map, filter or fold visits.
				return "c.p.units++"
			case "units.add":
				return "c.p.unitsSized(" + a[0] + ")"
			case "units.items":
				return "c.p.unitsOfItems(" + a[0] + ", " + a[1] + ")"
			case "units.since":
				return "c.p.unitsSized(c.p.kidStack.length - " + a[0] + ")"
			case "action.kids":
				return "c.p.kidStack.length"
			case "seq.len":
				return a[0] + ".length"
			case "val.unbox":
				// A parameter may hold a box, which stands for its value; the typed library has none.
				if g.typed() {
					return a[0]
				}
				return "unboxValue(" + a[0] + ")"
			case action.OpActionRaise:
				// The failure of an action printed in place ends the parse (TActx.raise).
				return "c.raise(" + a[0] + ")"
			case action.OpActionKeep:
				return fmt.Sprintf("c.p.kidStack.push(%s[%s]!)", a[0], a[1])
			case action.OpActionCopyList:
				if g.Logical {
					return "c.newListLogical(" + a[0] + ")"
				}
				return "c.newList(" + a[0] + ")"
			case action.OpActionElemsAbove:
				return "c.p.elemsAbove(" + a[0] + ")"
			case action.OpActionStruct:
				return "c.actionStruct(" + TsString(c.Imm.(action.New).Type) + ")"
			case action.OpActionSetField:
				return fmt.Sprintf("c.actionSetField(%s, %s, %s)", a[0], TsString(c.Imm.(string)), a[1])
			}
			if t, ok := c.Imm.(action.New); ok && strings.HasPrefix(c.Callee, action.OpActionNew) && g.typed() {
				// The typed library calls the constructor of the type (typedConstructors).
				return g.typedConstructor(t.Type) + "(" + strings.Join(append([]string{"c", strconv.FormatBool(t.Final)}, a...), ", ") + ")"
			}
			panic("tsgen: action operation " + c.Callee)
		},
	}
}

// actionHandle returns the TypeScript type of the handle type name in a lowered action expression: in a
// typed table, a value is one of the typed library (TV) and the context its TActx.
func (g *Generator) actionHandle(name string) string {
	if g.typed() {
		switch name {
		case exec.Datum, action.Obj, action.Elem:
			return "TV"
		case action.Seq:
			return "readonly TV[]"
		case action.Act:
			return "TActx"
		}
	}
	return tsHandle(name)
}

// castTypeVar returns the constant of the checked type of the cast x.
func (g *Generator) castTypeVar(x action.Cast) string {
	return g.FieldTypeVar(x.Key, x.Check.(types.Ty), tsFieldTypeDecl)
}

// castFailure returns the check function of the casts of the table being generated (fieldCheckSource):
// castFailure, or in a typed table tcastFailure, which names the types of the typed library's values.
func (g *Generator) castFailure() string {
	if g.typed() {
		return "tcastFailure"
	}
	return "castFailure"
}

// tsCastFailure returns the check function name of fieldCheckSource, with the context of the type ctx,
// which names the type of a value with the function typeName.
func tsCastFailure(name, ctx, typeName string) string {
	return strings.TrimSpace(`
// ` + name + ` returns the failure of a cast of v to t, a type that v does not fit.
function ` + name + `(c: ` + ctx + `, v: Value, t: FieldType, gline: number, gcol: number): string {
  const e = c.p.makeError(c.start, []);
  return (` + "`cannot cast ${" + typeName + "(v)} to ${t.text} at input position ${c.start} (line ${e.line}, column ${e.col})${gline > 0 ? `; cast at grammar position ${gline}:${gcol}` : \"\"}`" + `);
}`)
}

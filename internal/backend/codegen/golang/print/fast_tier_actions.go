package print

import (
	"fmt"
	"slices"
	"strings"

	"syntaxir.dev/sxir/internal/frontend/check"
	"syntaxir.dev/sxir/internal/ir/code"
	"syntaxir.dev/sxir/internal/ir/code/action"
	"syntaxir.dev/sxir/internal/ir/code/exec/prim"
)

// Actions of the fast tier of Parse that make their value directly.
//
// The general form of an action holds each value as an any and each list on the stack of the children, and it checks
// the failure of each step. Most of that is decided where the value of each capture is known. A value is plain if it
// is nil or a node that is no box, whose elements, if it has any, are one slice, and that no shift stands for. The
// tier finds the plain values from what is assigned to the locals and from what the rules return (plainValues). Three
// parts of an action then have a direct form, each under its own condition:
//
//   - A list of elements and of the elements of lists (gathered), if every value that it takes is a plain capture:
//     such a value never fails to be an element or a list, and is no scalar to box. The elements go once, into the
//     slice of the list. The units are counted by the same events in the same order.
//   - The struct that is the result (built). Its values go into the node with the range of the rule. They are in the
//     order of its layout, which is the order of the names in its literal, and a literal names no field twice.
//   - A result that is a plain capture or a list made directly, which the end of the rule returns as it is.
//
// An action that needs its context for nothing else opens none. An action outside these conditions is printed as in
// the exact tier. The rewritten function is a copy of the function of the action, with operations of this file.
const (
	opDirectList   = "direct.list"   // its immediate is a directList
	opDirectStruct = "direct.struct" // its immediate is an action.New
)

// directList is a list that an action makes of plain captures.
type directList struct{ steps []directStep }

// directStep is a step of a directList: an event of units, or a capture that the list takes.
type directStep struct {
	units int64  // the units of the event, for each element of the capture if it has a name
	name  string // the local that holds the capture
	items bool   // the list takes the elements of the capture
}

// directAction is the action at the end of a rule in its direct form.
type directAction struct {
	m    *code.Module
	f    *code.Func
	from string // the start of the range of the rule
	// final reports that the action returns the value of the rule.
	final bool
}

// localsSet returns the values that the statements of b assign to each local, nil for a result of a call of several.
func localsSet(b *code.Block) map[string][]code.Expr {
	out := map[string][]code.Expr{}
	code.Walk(b, func(st code.Stmt) {
		switch s := st.(type) {
		case *code.Set:
			for i, d := range s.Dst {
				if d.Reg || d.Name == "" {
					continue
				}
				var x code.Expr
				if len(s.Dst) == len(s.Values) {
					x = s.Values[i]
				} else if c, ok := s.Values[0].(*code.Call); ok && c.Callee == prim.OpCallRule && i == 0 {
					x = c
				}
				out[d.Name] = append(out[d.Name], x)
			}
		case *code.Let:
			for _, name := range s.Names {
				var x code.Expr
				if len(s.Names) == 1 {
					x = s.Value
				}
				out[name] = append(out[name], x)
			}
		}
	}, nil)
	return out
}

// plainValues finds the locals of the functions fns that hold plain values only (fastNode.plain): the greatest set
// that agrees with every assignment, where a call of a rule gives what the function of the rule returns.
func (g *Generator) plainValues(fns []*fastNode) {
	rules := map[int]*fastNode{}
	sets := map[*fastNode]map[string][]code.Expr{}
	for _, n := range fns {
		rules[n.r.ID] = n
		n.plain = map[string]bool{}
		for _, l := range n.f.Locals {
			n.plain[l.Name] = true
		}
		sets[n] = localsSet(n.f.Body)
	}
	for changed := true; changed; {
		changed = false
		for _, n := range fns {
			for name, values := range sets[n] {
				if n.plain[name] && slices.ContainsFunc(values, func(x code.Expr) bool { return !g.plainValue(n, rules, x) }) {
					n.plain[name] = false
					changed = true
				}
			}
		}
	}
}

// plainValue reports whether the value of x in the function n is plain.
func (g *Generator) plainValue(n *fastNode, rules map[int]*fastNode, x code.Expr) bool {
	switch x := x.(type) {
	case *code.Const:
		return x.Value == nil
	case *code.Local:
		return n.plain[x.Name]
	case *code.Call:
		switch x.Callee {
		case prim.OpNewTerminalNode, prim.OpNewBranchNode, prim.OpTextValue, prim.OpFinishMade:
			return true
		case prim.OpFinishScope, prim.OpAttachFrame, prim.OpConvertResult:
			// The value itself, a node made of it for its fields or its node type, or nothing.
			return g.plainValue(n, rules, x.Args[0])
		case prim.OpCallRule:
			callee := rules[g.RuleOf(x.Imm.(prim.RuleCall).Rule).ID]
			return callee != nil && callee.plainResult()
		case prim.OpFinishRead:
			eval, ok := x.Args[0].(*code.Call)
			if !ok || eval.Callee != prim.OpEval {
				return false
			}
			_, f := g.SiteFunc(eval.Imm.(prim.Action).Action, true)
			c := actionResult(f)
			if c == nil {
				return false
			}
			if name, ok := captureOf(eval, c); ok {
				return n.plain[name]
			}
			return c.Callee == "hull" || c.Callee == action.OpActionCopyList // a list that the action made
		}
	}
	return false
}

// plainResult reports whether every value that the function returns is plain.
func (n *fastNode) plainResult() bool {
	plain := true
	code.Walk(n.f.Body, func(st code.Stmt) {
		if s, ok := st.(*code.Return); ok {
			switch x := s.Values[0].(type) {
			case *code.Const:
			case *code.Local:
				plain = plain && n.plain[x.Name]
			default:
				plain = false
			}
		}
	}, nil)
	return plain
}

// actionResult returns the call whose result the function f of an action ends with, seen through locals that are assigned
// once and through the value of an object, or nil if it ends otherwise.
func actionResult(f *code.Func) *code.Call {
	x := lastSet(f)
	if x == nil {
		return nil
	}
	sets := localsSet(f.Body)
	for v := x.Values[0]; ; {
		switch e := v.(type) {
		case *code.Local:
			if len(sets[e.Name]) != 1 {
				return nil
			}
			v = sets[e.Name][0]
		case *code.Call:
			if e.Callee != action.OpActionFromObj {
				return e
			}
			v = e.Args[0]
		default:
			return nil
		}
	}
}

// lastSet returns the last statement of f if it is the only assignment of the result of the action.
func lastSet(f *code.Func) *code.Set {
	res := action.SiteOf(f).Result
	if len(f.Body.Stmts) == 0 || len(localsSet(f.Body)[res]) != 1 {
		return nil
	}
	s, ok := f.Body.Stmts[len(f.Body.Stmts)-1].(*code.Set)
	if !ok || len(s.Dst) != 1 || len(s.Values) != 1 || s.Dst[0].Name != res {
		return nil
	}
	return s
}

// captureOf returns the local that holds the capture that x reads in the action that eval evaluates.
func captureOf(eval *code.Call, x code.Expr) (string, bool) {
	c, ok := x.(*code.Call)
	if !ok || c.Callee != action.OpActionRead {
		return "", false
	}
	r := c.Imm.(action.Read)
	i := slices.Index(eval.Imm.(prim.Action).Names, r.Name)
	if r.Kind != action.ReadCapture || i < 0 || i+1 >= len(eval.Args) {
		return "", false
	}
	l, ok := eval.Args[i+1].(*code.Local)
	if !ok {
		return "", false
	}
	return l.Name, true
}

// directEnd gives the action at the end of the rule its direct form, if a part of it has one.
func (n *fastNode) directEnd() {
	var finish, eval *code.Call
	created := false
	code.Walk(n.f.Body, nil, func(e code.Expr) {
		c, ok := e.(*code.Call)
		if !ok {
			return
		}
		switch c.Callee {
		case prim.OpFinishMade, prim.OpFinishRead:
			if x, ok := c.Args[0].(*code.Call); ok && x.Callee == prim.OpEval {
				finish, eval = c, x
			}
		case prim.OpDropCreated:
			created = true
		}
	})
	if finish == nil {
		return
	}
	plain := func(x code.Expr) (string, bool) {
		name, ok := captureOf(eval, x)
		return name, ok && (n.plain[name] || !fastNodeLowerings["actPlain"])
	}
	m, f := n.g.SiteFunc(eval.Imm.(prim.Action).Action, true)
	if c := actionResult(f); c != nil && finish.Callee == prim.OpFinishRead && len(f.Body.Stmts) == 1 {
		if name, ok := plain(c); ok {
			n.returnCapture(finish, name)
			return
		}
	}
	f = code.CloneFunc(f)
	d := &directAction{f: f, from: fmt.Sprintf("int32(%s-%s)", finish.Args[1].(*code.Local).Name, finish.Args[2].(*code.Local).Name)}
	lists := gathered(f, plain)
	switch last := lastSet(f); {
	case last == nil:
	case finish.Callee == prim.OpFinishMade:
		d.final = built(f)
	default:
		if c := actionResult(f); c != nil && c.Callee == opDirectList {
			d.final = true
			returnObject(f, last)
		}
	}
	if !lists && !d.final {
		return
	}
	own := *m
	own.Ops = append(slices.Clip(m.Ops), &code.Op{Name: opDirectList}, &code.Op{Name: opDirectStruct})
	d.m = &own
	n.direct = d
	if !created && (!readsContext(f) || !fastNodeLowerings["actCtx"]) {
		n.dropContext()
	}
}

// returnCapture makes the end of the rule return the plain value of the local name in place of the result of the
// call finish.
func (n *fastNode) returnCapture(finish *code.Call, name string) {
	code.EachList(n.f.Body, func(list []code.Stmt) []code.Stmt {
		for _, st := range list {
			if s, ok := st.(*code.Set); ok && len(s.Values) == 1 && s.Values[0] == code.Expr(finish) {
				s.Values[0] = local(name)
				return list
			}
		}
		return list
	})
	n.dropContext()
}

// dropContext leaves out the context of the action.
func (n *fastNode) dropContext() {
	code.EachList(n.f.Body, func(list []code.Stmt) []code.Stmt {
		return slices.DeleteFunc(list, func(st code.Stmt) bool {
			s, ok := st.(*code.Set)
			if !ok || len(s.Values) != 1 {
				return false
			}
			c, ok := s.Values[0].(*code.Call)
			return ok && c.Callee == prim.OpUseCtx
		})
	})
}

// readsContext reports whether the text of the function f of an action names its context.
func readsContext(f *code.Func) bool {
	reads := false
	code.Walk(f.Body, nil, func(e code.Expr) {
		if c, ok := e.(*code.Call); ok {
			switch c.Callee {
			case opDirectList, opDirectStruct, action.OpActionFromObj, action.OpActionConst, action.OpActionName, action.OpActionField:
			case action.OpActionRead:
				reads = reads || c.Imm.(action.Read).Kind != action.ReadCapture
			default:
				reads = true
			}
		}
	})
	return reads
}

// returnObject makes the function f return the object of its list, which its last statement assigns as a value.
func returnObject(f *code.Func, last *code.Set) {
	for i := range f.Locals {
		if f.Locals[i].Name == last.Dst[0].Name {
			f.Locals[i].Type = code.THandle(action.Obj)
		}
	}
	sets := localsSet(f.Body)
	for {
		switch e := last.Values[0].(type) {
		case *code.Local:
			c, ok := sets[e.Name][0].(*code.Call)
			if ok && c.Callee == opDirectList {
				return
			}
			last.Values[0] = sets[e.Name][0]
		case *code.Call: // action.fromObj (actionResult)
			last.Values[0] = e.Args[0]
		}
	}
}

// letOf returns the name and the call that the statement st lets, if it lets one name to a call of callee.
func letOf(st code.Stmt, callee string) (string, *code.Call) {
	if l, ok := st.(*code.Let); ok && len(l.Names) == 1 {
		if c, ok := l.Value.(*code.Call); ok && c.Callee == callee {
			return l.Names[0], c
		}
	}
	return "", nil
}

// gathered replaces each list that f gathers on the stack of the children from plain captures alone with a
// directList, and reports whether there is one.
func gathered(f *code.Func, plain func(code.Expr) (string, bool)) bool {
	found := false
	code.EachList(f.Body, func(list []code.Stmt) []code.Stmt {
		var out []code.Stmt
		for i := 0; i < len(list); i++ {
			if st, k := gather(list[i:], plain); k > 0 {
				out, found = append(out, st), true
				i += k - 1
				continue
			}
			out = append(out, list[i])
		}
		return out
	})
	return found
}

// gather returns the statement that makes the list whose statements list begins with, and their number, or 0 if list
// begins with no list of plain captures.
func gather(list []code.Stmt, plain func(code.Expr) (string, bool)) (code.Stmt, int) {
	// concat checks its arguments, which end the parse if they are no lists, before it pushes the elements of the first.
	lists := map[string]string{} // the locals of the readers, with the captures whose elements they read
	checked := func(i int) bool {
		if i+1 >= len(list) {
			return false
		}
		l, ok := list[i].(*code.Let)
		if !ok || len(l.Names) != 2 {
			return false
		}
		c, ok := l.Value.(*code.Call)
		if !ok || c.Callee != "items" || !raises(list[i+1], l.Names[1]) {
			return false
		}
		lists[l.Names[0]], ok = plain(c.Args[1])
		return ok
	}
	first := 0
	for checked(first) {
		first += 2
	}
	if first == len(list) {
		return nil, 0
	}
	mark, c := letOf(list[first], "action.kids")
	if c == nil {
		return nil, 0
	}
	constant := func(x code.Expr) (int64, bool) {
		c, ok := x.(*code.Const)
		if !ok {
			return 0, false
		}
		v, ok := c.Value.(int64)
		return v, ok
	}
	isLocal := func(x code.Expr, name string) bool {
		l, ok := x.(*code.Local)
		return ok && l.Name == name
	}
	var d directList
	for i := first + 1; i < len(list); i++ {
		if do, ok := list[i].(*code.Do); ok {
			switch c := do.Call; c.Callee {
			case "units.add":
				n, ok := constant(c.Args[0])
				if !ok {
					return nil, 0
				}
				d.steps = append(d.steps, directStep{units: n})
			case "units.items":
				name, ok := plain(c.Args[0])
				n, isConst := constant(c.Args[1])
				if !ok || !isConst {
					return nil, 0
				}
				d.steps = append(d.steps, directStep{units: n, name: name, items: true})
			case "act.pushAll":
				items, ok := c.Args[1].(*code.Local)
				if !ok || lists[items.Name] == "" {
					return nil, 0
				}
				d.steps = append(d.steps, directStep{name: lists[items.Name], items: true})
			default:
				return nil, 0
			}
			continue
		}
		if kids, c := letOf(list[i], action.OpActionElemsAbove); c != nil {
			if !isLocal(c.Args[0], mark) || i+1 == len(list) {
				return nil, 0
			}
			name, hull := letOf(list[i+1], "hull")
			if hull == nil || !isLocal(hull.Args[2], kids) {
				return nil, 0
			}
			if tuple, ok := hull.Args[1].(*code.Const); !ok || tuple.Value != false {
				return nil, 0
			}
			return &code.Let{Names: []string{name}, Value: code.CI(opDirectList, d)}, i + 2
		}
		if checked(i) {
			i++
			continue
		}
		failure, c := letOf(list[i], "push")
		if c == nil {
			return nil, 0
		}
		name, ok := plain(c.Args[2])
		if !ok || i+1 == len(list) || !raises(list[i+1], failure) {
			return nil, 0
		}
		d.steps = append(d.steps, directStep{name: name})
		i++
	}
	return nil, 0
}

// raises reports whether st only ends the parse if the local failure holds a failure.
func raises(st code.Stmt, failure string) bool {
	s, ok := st.(*code.If)
	if !ok || s.Init != nil || s.Else != nil && len(s.Else.Stmts) > 0 || len(s.Then.Stmts) != 1 {
		return false
	}
	cond, ok := s.Cond.(*code.Binary)
	if !ok || cond.Op != "!=" {
		return false
	}
	l, isLocal := cond.X.(*code.Local)
	null, isConst := cond.Y.(*code.Const)
	do, isDo := s.Then.Stmts[0].(*code.Do)
	return isLocal && isConst && isDo && l.Name == failure && null.Value == nil && do.Call.Callee == action.OpActionRaise
}

// built replaces the struct that f ends with, and the assignments of its fields, with one direct construction, and reports
// whether f has that form. The assignments give each name of the layout once, in order: the layout of a struct is made
// of the names of its literal as written, and the checker rejects a literal that names a field twice.
func built(f *code.Func) bool {
	list := f.Body.Stmts
	last := lastSet(f)
	l, ok := last.Values[0].(*code.Local)
	if !ok {
		return false
	}
	at := slices.IndexFunc(list, func(st code.Stmt) bool {
		name, c := letOf(st, action.OpActionStruct)
		return c != nil && name == l.Name
	})
	if at < 0 {
		return false
	}
	_, made := letOf(list[at], action.OpActionStruct)
	t := made.Imm.(action.New)
	fields := list[at+1 : len(list)-1]
	if len(fields) == 0 {
		return false
	}
	var values []code.Expr
	for _, st := range fields {
		do, ok := st.(*code.Do)
		if !ok || do.Call.Callee != action.OpActionSetField {
			return false
		}
		if n, ok := do.Call.Args[0].(*code.Local); !ok || n.Name != l.Name {
			return false
		}
		values = append(values, do.Call.Args[1])
	}
	let := &code.Let{Names: []string{l.Name}, Value: code.CI(opDirectStruct, t, values...)}
	f.Body.Stmts = append(list[:at:at], let, last)
	return true
}

// directStmts returns the statements of the action d and the local that holds its result, as actionStmts does.
func (np *fastNodePrinter) directStmts(d *directAction) (string, string) {
	g := np.g
	t := g.actionTarget(check.NewScope(), nil)
	op, stmt := t.Op, t.Stmt
	t.Op = func(c *code.Call, a []string) string {
		if c.Callee == opDirectStruct {
			return fmt.Sprintf("p.FastStruct(%s, %s, %s, %s)", g.structKind(c.Imm.(action.New)), d.from, fastEnd, strings.Join(a, ", "))
		}
		return op(c, a)
	}
	t.Stmt = func(c *code.Call, a []string, dst []string, define bool) (string, bool) {
		if c.Callee == opDirectList {
			return c.Imm.(directList).text(dst[0], d.from, np.g.Logical), true
		}
		return stmt(c, a, dst, define)
	}
	res := action.SiteOf(d.f).Result
	return g.actionText(d.m, d.f, res, t), res
}

// text returns the statements that let dst to the list with a range from the offset from: the elements of the captures
// that it takes elements of, the events of units, if the parser counts units (logical), the slice of its elements and
// the list.
func (d directList) text(dst, from string, logical bool) string {
	var elems, units, fill strings.Builder
	at, room := "", "" // the elements before the next one, and all
	add := func(n string) {
		if at != "" {
			at += " + "
		}
		at += n
	}
	names := map[string]string{} // the slices of the elements of the captures
	slice := func(name string) string {
		if names[name] == "" {
			names[name] = fmt.Sprintf("%s_e%d", dst, len(names))
			fmt.Fprintf(&elems, "%s := FastElems(%s)\n", names[name], name)
		}
		return names[name]
	}
	count := func(n string) string {
		if !logical || !fastNodeLowerings["actUnits"] {
			return ""
		}
		return "p.UnitsSized(" + n + ")\n"
	}
	kids := dst + "_kids"
	for _, s := range d.steps {
		index := at
		if index == "" {
			index = "0"
		}
		switch {
		case s.name == "":
			units.WriteString(count(fmt.Sprint(s.units)))
		case s.units != 0:
			// No event is made for nil, not even one of no unit, which would check the counter.
			if event := count(fmt.Sprintf("%d * len(%s)", s.units, slice(s.name))); event != "" {
				fmt.Fprintf(&units, "if %s != nil {\n%s}\n", s.name, event)
			}
		case s.items:
			to := kids
			if at != "" {
				to += "[" + at + ":]"
			}
			fmt.Fprintf(&fill, "copy(%s, %s)\n", to, slice(s.name))
			add("len(" + slice(s.name) + ")")
		default:
			fmt.Fprintf(&fill, "%s[%s] = %s\n", kids, index, s.name)
			add("1")
		}
	}
	if room = at; room == "" {
		room = "0"
	}
	// The units come before the work that they count, as in the general form.
	units.WriteString(count(room))
	return fmt.Sprintf("%s%s%s := p.Nodes(%s)\n%s%s := p.FastList(%s, %s, %s)", elems.String(), units.String(), kids, room, fill.String(), dst, from, fastEnd, kids)
}

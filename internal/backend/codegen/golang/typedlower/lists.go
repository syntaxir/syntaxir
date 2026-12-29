package typedlower

import (
	"slices"

	"syntaxir.dev/sxir/internal/ir/code"
	"syntaxir.dev/sxir/internal/ir/code/action"
	"syntaxir.dev/sxir/internal/ir/code/tval"
)

// fieldReads returns the names of the fields that the functions of the Action module m read by name. A struct
// keeps the ranges of the lists of such a field, which a list made of its elements does not have.
func fieldReads(m *code.Module) map[string]bool {
	reads := map[string]bool{}
	for _, f := range m.Funcs {
		code.Walk(f.Body, nil, func(e code.Expr) {
			c, ok := e.(*code.Call)
			if !ok {
				return
			}
			switch x := c.Imm.(type) {
			case action.Field:
				reads[x.Field] = true
			case string:
				if c.Callee != action.OpActionSetField {
					reads[x] = true
				}
			}
		})
	}
	return reads
}

// listVariant returns the function that g, a typed function whose value is a struct, becomes when its caller
// gathers the elements of the struct's lists on scratch stacks (action.Site.Lists), or nil if a field of
// g is a list that it makes otherwise than of the elements of captures, each read there only: a capture as an
// element (list), or the elements of a captured list (concat, or the list itself). reads are the fields whose
// lists keep their ranges (fieldReads).
func listVariant(m *code.Module, g *code.Func, reads map[string]bool) *code.Func {
	out := code.CloneFunc(g)
	out.Name = g.Name + "_lists"
	at := *action.SiteOf(g)
	at.Lists = true
	out.Attrs = &at
	stmts := out.Body.Stmts
	last, ok := stmts[len(stmts)-1].(*code.Set)
	if !ok {
		return nil
	}
	lit, ok := last.Values[0].(*code.Call)
	if ok && lit.Callee == tval.OpUp {
		lit, ok = lit.Args[0].(*code.Call)
	}
	if !ok || lit.Callee != tval.OpNew {
		return nil
	}
	imm := lit.Imm.(tval.New)
	t := m.Static(imm.Type)
	l := &listAction{m: m, f: out, stmts: stmts[:len(stmts)-1], drop: map[int]bool{}, replace: map[int]code.Stmt{}, names: map[string]string{}}
	for i, a := range lit.Args {
		list := m.Static(t.Fields[i].Type.Handle)
		if i >= 64 || t.Fields[i].Type.Kind != code.KStatic || list == nil || !list.IsList() {
			continue
		}
		if c, ok := a.(*code.Call); ok && c.Callee == action.OpActionConst && c.Imm.(action.Const).Value == nil {
			continue // the literal leaves the field out, so its list is nil
		}
		if reads[t.Fields[i].Name] {
			return nil
		}
		var parts []code.Expr
		if imm.Elems&(1<<i) != 0 {
			parts = l.gathered(a, list.Name)
		} else {
			parts = l.whole(a, list.Name)
		}
		if parts == nil {
			return nil
		}
		lit.Args[i] = code.CI(tval.OpTake, tval.Type(list.Name), parts...)
		imm.Elems &^= 1 << i
	}
	if len(l.parts) == 0 {
		return nil
	}
	lit.Imm = imm
	body := slices.Clone(l.parts)
	for k, s := range l.stmts {
		if r := l.replace[k]; r != nil {
			s = r
		}
		if !l.drop[k] {
			body = append(body, s)
		}
	}
	out.Body.Stmts = append(body, last)
	if !l.once() {
		return nil
	}
	return out
}

// rangeVariant returns the function that the function in place f of a site whose value is a list
// (action.Site.List) becomes when the rule leaves the elements on a scratch stack and returns their range,
// or nil if f makes the list otherwise than of the elements of captures, as listVariant says of a field.
func rangeVariant(m *code.Module, f *code.Func, s *action.Site) *code.Func {
	out := code.CloneFunc(f)
	out.Name = f.Name + "_lists"
	at := *s
	at.Typed, at.Lists, at.Static = true, true, s.List
	out.Attrs = &at
	stmts := out.Body.Stmts
	last, ok := stmts[len(stmts)-1].(*code.Set)
	if !ok || len(last.Values) != 1 {
		return nil
	}
	l := &listAction{m: m, f: out, stmts: stmts[:len(stmts)-1], drop: map[int]bool{}, replace: map[int]code.Stmt{}, names: map[string]string{}}
	var parts []code.Expr
	k, c := l.let(last.Values[0])
	if c == nil {
		c, _ = last.Values[0].(*code.Call)
	}
	switch {
	case c == nil:
		return nil
	case c.Callee == action.OpActionFromObj:
		// The list that concat makes of the elements it gathered.
		at, hull := l.let(c.Args[0])
		if hull == nil || hull.Callee != "hull" {
			return nil
		}
		if tuple, ok := hull.Args[1].(*code.Const); !ok || tuple.Value != false {
			return nil
		}
		parts = l.gathered(hull.Args[2], s.List)
		l.drop[at] = true
	case c.Callee == action.OpActionCopyList:
		if parts, l.size = l.mapped(c, s.List); k >= 0 {
			l.drop[k] = true
		}
	default:
		parts = l.whole(last.Values[0], s.List)
	}
	if len(parts) == 0 {
		return nil
	}
	body := slices.Clone(l.parts)
	for k, s := range l.stmts {
		if r := l.replace[k]; r != nil {
			s = r
		}
		if !l.drop[k] {
			body = append(body, s)
		}
	}
	if l.size != nil {
		body = append(body, &code.Do{Call: code.C(tval.OpMade, l.size)})
	}
	last.Values[0] = code.C(tval.OpJoin, parts...)
	out.Body.Stmts = append(body, last)
	for i, p := range out.Locals {
		if p.Name == s.Result {
			out.Locals[i].Type = code.TRange(s.List)
		}
	}
	if !l.once() {
		return nil
	}
	return out
}

// listAction is the rewriting of one typed function to take its lists from scratch stacks.
type listAction struct {
	m     *code.Module
	f     *code.Func
	stmts []code.Stmt
	// parts are the lets of the parts (tval.part), and names their locals by the capture.
	parts []code.Stmt
	names map[string]string
	// size is the number of the elements that the last call of gathered took.
	size code.Expr
	// drop and replace are the statements of stmts that the parts make superfluous, and those that they change.
	drop    map[int]bool
	replace map[int]code.Stmt
}

// part declares the local of the elements that the capture name gives the list type list, and returns a
// read of it.
func (l *listAction) part(name, list string, one bool) code.Expr {
	return l.add(tval.Part{Name: name, List: list, One: one})
}

func (l *listAction) add(p tval.Part) code.Expr {
	v := "tp_" + p.Name
	if l.names[p.Name] == "" {
		l.names[p.Name] = v
		l.parts = append(l.parts, &code.Let{Names: []string{v}, Value: code.CI(tval.OpPart, p)})
	}
	return code.L(v)
}

// let returns the index of the statement that declares the one local name, and its value, or -1.
func (l *listAction) let(e code.Expr) (int, *code.Call) {
	v, ok := e.(*code.Local)
	if !ok {
		return -1, nil
	}
	for k, s := range l.stmts {
		if d, ok := s.(*code.Let); ok && slices.Contains(d.Names, v.Name) {
			c, _ := d.Value.(*code.Call)
			return k, c
		}
	}
	return -1, nil
}

// raises reports whether the statement k raises the failure that the call before it declares as fail.
func (l *listAction) raises(k int, fail string) bool {
	if k >= len(l.stmts) {
		return false
	}
	s, ok := l.stmts[k].(*code.If)
	if !ok || s.Init != nil || s.Else != nil || len(s.Then.Stmts) != 1 {
		return false
	}
	c, ok := s.Cond.(*code.Binary)
	if !ok || c.Op != "!=" {
		return false
	}
	v, ok := c.X.(*code.Local)
	d := doneCall(s.Then.Stmts[0])
	return ok && v.Name == fail && d != nil && d.Callee == action.OpActionRaise
}

// mapped returns the part whose elements the list c (action.copyList) holds that map makes of a captured
// list, where the elements stand for the results of its function, and the units that making the list
// counts, or nil.
func (l *listAction) mapped(c *code.Call, list string) ([]code.Expr, code.Expr) {
	i, items := l.let(c.Args[0])
	if items == nil || items.Callee != "items" || !l.raises(i+1, l.stmts[i].(*code.Let).Names[1]) {
		return nil, nil
	}
	read, _ := items.Args[1].(*code.Call)
	if read == nil {
		return nil, nil
	}
	name, ok := captureRead(read)
	if !ok {
		return nil, nil
	}
	l.drop[i], l.drop[i+1] = true, true
	p := l.part(name, list, false)
	return []code.Expr{p}, &code.Binary{Op: "*", X: code.Int(2), Y: code.C(tval.OpLen, p)}
}

// whole returns the parts of the argument a that is a captured list itself, or its value ($x.Value), or
// the list that map makes of one (mapped), or nil.
func (l *listAction) whole(a code.Expr, list string) []code.Expr {
	c, _ := a.(*code.Call)
	if k, d := l.let(a); d != nil {
		if d.Callee == action.OpActionCopyList {
			parts, size := l.mapped(d, list)
			if parts != nil {
				l.replace[k] = &code.Do{Call: code.C(tval.OpMade, size)}
			}
			return parts
		}
		names := l.stmts[k].(*code.Let).Names
		if d.Callee != "member" || len(names) != 2 || len(d.Args) != 5 || !l.raises(k+1, names[1]) {
			return nil
		}
		if kind, ok := d.Args[1].(*code.Const); !ok || kind.Value != int64(action.MemberValue) {
			return nil
		}
		c, _ = d.Args[2].(*code.Call)
		l.drop[k], l.drop[k+1] = true, true
	}
	if c == nil {
		return nil
	}
	name, ok := captureRead(c)
	if !ok {
		return nil
	}
	return []code.Expr{l.add(tval.Part{Name: name, List: list, Whole: true})}
}

// gathered returns the parts of the elements a (action.elemsAbove) that the function gathers of captures on the
// kid stack, or nil if it gathers any other. The statements that gather them go, and those that count units of
// them count the same units of the parts.
func (l *listAction) gathered(a code.Expr, list string) []code.Expr {
	top, c := l.let(a)
	if c == nil || c.Callee != action.OpActionElemsAbove {
		return nil
	}
	first, kids := l.let(c.Args[0])
	if kids == nil || kids.Callee != action.OpActionKids {
		return nil
	}
	mark := c.Args[0].(*code.Local).Name
	var parts []code.Expr
	var size code.Expr = code.Int(0)
	add := func(n code.Expr) {
		if k, ok := size.(*code.Const); ok && k.Value == int64(0) {
			size = n
			return
		}
		size = &code.Binary{Op: "+", X: size, Y: n}
	}
	// lists are the captured lists among the parts so far, and one reports that the last part is an element.
	var lists []string
	var one bool
	check := func() code.Stmt {
		return &code.Do{Call: code.CI(tval.OpCheck, tval.Check{Lists: slices.Clone(lists)}, size)}
	}
	l.drop[first], l.drop[top] = true, true
	for k := first + 1; k < top; k++ {
		switch s := l.stmts[k].(type) {
		case *code.Let:
			c, _ := s.Value.(*code.Call)
			if c == nil || len(s.Names) != 1 || !l.raises(k+1, s.Names[0]) {
				return nil
			}
			one = c.Callee == "push"
			switch {
			case one && len(c.Args) == 3:
			case c.Callee == "pushItems" && len(c.Args) == 4:
				// The push checks the length of the list above the mark, and tval.check does in its place.
				if v, ok := c.Args[1].(*code.Local); !ok || v.Name != mark {
					return nil
				}
			default:
				return nil
			}
			read, _ := c.Args[len(c.Args)-1].(*code.Call)
			if read == nil {
				return nil
			}
			name, ok := captureRead(read)
			if !ok {
				return nil
			}
			p := l.part(name, list, one)
			parts = append(parts, p)
			if one {
				add(code.Int(1))
			} else {
				add(code.C(tval.OpLen, p))
			}
			l.drop[k], l.drop[k+1] = true, true
			if !one {
				lists = append(lists, name)
				if len(parts) > 1 {
					l.replace[k], l.drop[k] = check(), false
				}
			}
			k++
		case *code.Do:
			switch s.Call.Callee {
			case "units.add":
			case "units.items":
				read, _ := s.Call.Args[0].(*code.Call)
				if read == nil {
					return nil
				}
				name, ok := captureRead(read)
				if !ok {
					return nil
				}
				l.replace[k] = &code.Do{Call: code.C("units.add", &code.Binary{Op: "*", X: s.Call.Args[1], Y: code.C(tval.OpLen, l.part(name, list, false))})}
			case "units.since":
				if v, ok := s.Call.Args[0].(*code.Local); !ok || v.Name != mark {
					return nil
				}
				l.replace[k] = &code.Do{Call: code.C("units.add", size)}
			default:
				return nil
			}
		default:
			return nil
		}
	}
	if one && len(lists) > 0 {
		// The elements after the last list, which are pushed one at a time, are checked when the list is made.
		l.replace[top], l.drop[top] = check(), false
	}
	l.size = size
	return parts
}

// once reports whether the rewritten function reads no capture of a part as a value, takes each part once, and
// opens no context of the action: it does nothing but count units and make the struct.
func (l *listAction) once() bool {
	taken := map[string]int{}
	ok := !tval.ReadsContext(l.f)
	code.Walk(l.f.Body, nil, func(e code.Expr) {
		c, is := e.(*code.Call)
		if !is {
			return
		}
		switch c.Callee {
		case action.OpActionRead, action.OpActionReadText:
			ok = ok && l.names[c.Imm.(action.Read).Name] == ""
		case tval.OpCapture:
			ok = ok && l.names[c.Imm.(tval.Capture).Name] == ""
		case tval.OpTake, tval.OpJoin:
			for _, a := range c.Args {
				taken[a.(*code.Local).Name]++
			}
		}
	})
	for _, v := range l.names {
		ok = ok && taken[v] == 1
	}
	return ok
}

package print

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"syntaxir.dev/sxir/internal/ir/code"
)

// The frame form of a function that may suspend (resumable rule frames): a frame class, whose fields
// hold the parameters and the locals live after a suspension, and two methods of the parser's class,
// the factory that makes a frame and the step method that runs it from its state to its next
// suspension or its end (StepFrame in the library).

// stepMaxSlots is the most slots a frame class has: the state and the fields. It is the number of
// fields V8 keeps in an object, so that the size model of a frame, a header and a slot for each, holds.
const stepMaxSlots = 252

// stepFrameTarget is how the frame form of a function prints the suspending calls.
type stepFrameTarget struct {
	// suspends reports whether a call suspends.
	suspends func(c *code.Call) bool
	// frame is the target that prints a suspending call as the expression of the callee's frame.
	frame *Target
	// result returns the expression of the result of the suspending call c when its frame resumes the
	// caller, given ret, the expression of the result of the callee's frame.
	result func(c *code.Call, ret string) string
}

// stepPrint is the state of the printer of a step method.
type stepPrint struct {
	sf  *stepFunc
	ft  *stepFrameTarget
	tsD string // the label of the dispatch loop
	// assigned holds the parameters the function assigns, which a suspension stores.
	assigned map[string]bool
}

// stepField returns the frame's field of the local name: the local's name, unless the frame's
// own members take it.
func stepField(name string) string {
	switch name {
	case "s", "step", "fail", "constructor":
		return name + "_"
	}
	return name
}

// StepMethods returns the frame form of the function f of the verified module m, printed by t: the
// TypeScript declaration of its frame class, named class, and the text of the methods of the parser's
// class, the factory method name (the function's printed name with the suffix Frame) and the step
// method (with the suffix Step).
func StepMethods(m *code.Module, f *code.Func, t *Target, ft *stepFrameTarget, name, class string) (decl, methods string, err error) {
	p := &printer{m: m, t: t, f: f, labels: map[string]int{}, depth: 1, types: map[string]code.Type{}, partner: map[string]string{}}
	for _, x := range append(slices.Clone(f.Params), f.Locals...) {
		p.types[x.Name] = x.Type
	}
	if err := p.pairs(); err != nil {
		return "", "", fmt.Errorf("tsgen: function %s: %v", f.Name, err)
	}
	pair := func(n string) string {
		if h, ok := p.partner[n]; ok {
			return h
		}
		return n
	}
	sf, err := stepLower(f, &stepTarget{suspends: ft.suspends, pair: pair})
	if err != nil {
		return "", "", fmt.Errorf("tsgen: %v", err)
	}
	// The printer prints the states as the statements of one function, whose locals are those of f and
	// those the states declare.
	var all []code.Stmt
	for _, st := range sf.states {
		all = append(all, st.stmts...)
	}
	g := *f
	g.Body = &code.Block{Stmts: all}
	p.f = &g
	var declared []string
	for _, let := range sf.lets {
		if c, ok := let.Value.(*code.Call); ok && len(let.Names) > 1 {
			rs := p.results(c)
			for i, n := range let.Names {
				p.types[n] = rs[i]
			}
		} else {
			p.types[let.Names[0]] = p.typeOf(let.Value)
		}
		if !sf.hoisted[let] {
			continue
		}
		for _, n := range let.Names {
			if n != "" && !slices.Contains(declared, n) {
				declared = append(declared, n)
			}
		}
	}
	sp := &stepPrint{sf: sf, ft: ft, assigned: map[string]bool{}}
	for _, x := range f.Params {
		if assigns(all, x.Name) {
			sp.assigned[x.Name] = true
		}
	}
	p.step = sp

	// The frame class.
	slots := 1
	var fields []string // the fields, each with its type
	for _, n := range sf.fields {
		for _, part := range p.fieldParts(n) {
			fields = append(fields, part[0]+": "+part[1])
			slots++
		}
	}
	if slots > stepMaxSlots {
		return "", "", fmt.Errorf("tsgen: the frame of function %s has %d slots, more than %d", f.Name, slots, stepMaxSlots)
	}
	var b strings.Builder
	fmt.Fprintf(&b, "// %s is the frame of %s (%sStep).\n", class, name, name)
	fmt.Fprintf(&b, "class %s extends StepFrame {\n", class)
	for _, x := range fields {
		fmt.Fprintf(&b, "  %s;\n", x)
	}
	params := p.paramList()
	fmt.Fprintf(&b, "  constructor(%s) {\n    super();\n", strings.Join(params, ", "))
	isParam := map[string]bool{}
	for _, x := range f.Params {
		isParam[x.Name] = true
	}
	for _, n := range sf.fields {
		for _, part := range p.fieldParts(n) {
			v := part[2]
			if isParam[n] {
				v = part[3]
			}
			fmt.Fprintf(&b, "    this.%s = %s;\n", part[0], v)
		}
	}
	b.WriteString("  }\n")
	fmt.Fprintf(&b, "  step(p: Parser): number {\n    return (p as unknown as { %sStep(f: %s): number }).%[1]sStep(this);\n  }\n", name, class)
	var protectedResume []string
	for _, x := range sf.susps {
		if sf.states[x.resume].protected {
			protectedResume = append(protectedResume, fmt.Sprintf("this.s === %d", x.resume))
		}
	}
	if len(protectedResume) > 0 {
		// A frame suspended in the protected body runs the cleanup when an exception unwinds it.
		fmt.Fprintf(&b, "  override fail(p: Parser, e: unknown): number {\n    if (%s) {\n      (p as unknown as { %sCleanup(f: %s): void }).%[2]sCleanup(this);\n    }\n    throw e;\n  }\n",
			strings.Join(protectedResume, " || "), name, class)
	}
	b.WriteString("}\n")
	decl = b.String()

	// The factory.
	p.doc(name)
	p.line("%sFrame(%s): StepFrame {", name, strings.Join(params, ", "))
	var args []string
	for _, x := range f.Params {
		for _, part := range p.fieldParts(x.Name) {
			args = append(args, part[3])
		}
	}
	p.line("  return new %s(%s);", class, strings.Join(args, ", "))
	p.line("}")
	p.b.WriteString("\n")

	// The step method.
	p.line("// %sStep runs a frame of %s from its state (%sFrame).", name, name, name)
	p.line("%sStep($f: %s): number {", name, class)
	p.depth++
	for _, x := range f.Params {
		for _, part := range p.fieldParts(x.Name) {
			p.line("let %s: %s = $f.%s;", part[3], part[1], part[0])
		}
	}
	head := p.b.Len()
	p.line("let $s = $f.s;")
	sp.tsD = p.label("dispatch")
	p.line("%s: for (;;) {", sp.tsD)
	p.depth++
	p.cases(false)
	if sf.finally != nil {
		p.line("try {")
		p.depth++
		p.cases(true)
		p.depth--
		p.line("} catch (e) {")
		p.depth++
		p.block(&code.Block{Stmts: sf.finally.Stmts})
		p.line("throw e;")
		p.depth--
		p.line("}")
	}
	p.depth--
	p.line("}")
	if out := p.b.String(); true {
		decls := p.declareLocals(f.Locals, declared, out[head:])
		p.b.Reset()
		p.b.WriteString(out[:head] + decls + out[head:])
	}
	p.depth--
	p.line("}")
	if len(protectedResume) > 0 {
		// The cleanup of a frame that an exception unwinds, on the fields it reads.
		p.b.WriteString("\n")
		p.line("// %sCleanup runs the cleanup of a frame of %s that an exception unwinds.", name, name)
		p.line("%sCleanup($f: %s): void {", name, class)
		p.depth++
		reads := map[string]bool{}
		(&stepLowerer{t: &stepTarget{pair: pair}}).stepReads(reads, sf.finally.Stmts...)
		for _, n := range slices.Sorted(maps.Keys(reads)) {
			for _, part := range p.fieldParts(n) {
				p.line("const %s: %s = $f.%s;", part[3], part[1], part[0])
			}
		}
		p.block(&code.Block{Stmts: sf.finally.Stmts})
		p.depth--
		p.line("}")
	}
	if p.err != nil {
		return "", "", fmt.Errorf("tsgen: function %s: %v", f.Name, p.err)
	}
	return decl, p.b.String(), nil
}

// fieldParts returns, for the local name, the frame's field of each of its parts: the field, its
// TypeScript type, the value it starts with and the step method's local that it holds.
func (p *printer) fieldParts(name string) [][4]string {
	t := p.types[name]
	if parts := p.parts(t); parts != nil {
		var out [][4]string
		for _, q := range parts {
			out = append(out, [4]string{stepField(name + q.Suffix), q.Type, stepZero(q.Type), name + q.Suffix})
		}
		return out
	}
	if t.Kind == 0 {
		if p.err == nil {
			p.err = fmt.Errorf("the local %s of a frame has no type", name)
		}
		return [][4]string{{stepField(name), "never", "null!", name}}
	}
	typ := p.typ(t)
	if p.failFirst(name) {
		typ += " | " + p.t.FailClass
	}
	return [][4]string{{stepField(name), typ, stepZero(typ), name}}
}

// stepZero returns the value a field of the TypeScript type typ starts with.
func stepZero(typ string) string {
	switch typ {
	case "number":
		return "0"
	case "boolean":
		return "false"
	case "bigint":
		return "0n"
	}
	return "null!"
}

// paramList returns the printed parameters of the function.
func (p *printer) paramList() []string {
	params := make([]string, 0, len(p.f.Params))
	for _, x := range p.f.Params {
		if parts := p.parts(x.Type); parts != nil {
			for _, q := range parts {
				params = append(params, x.Name+q.Suffix+": "+q.Type)
			}
			continue
		}
		params = append(params, x.Name+": "+p.typ(x.Type))
	}
	return params
}

// doc prints the comment of the function under the printed name name.
func (p *printer) doc(name string) {
	f := p.f
	doc := strings.TrimSpace(f.Doc)
	if rest, ok := strings.CutPrefix(doc, f.Name+" "); ok {
		doc = name + " " + rest
	}
	doc += "\nThis is its frame form: " + name + "Frame makes the frame of a call, which " + name + "Step runs."
	for _, l := range strings.Split(doc, "\n") {
		if l != "" {
			p.line("// %s", l)
		}
	}
	source := "printed from Exec IR function " + f.Name
	if p.t.Source != "" {
		source += " of " + p.t.Source
	}
	if len(f.Features) > 0 {
		source += ", specialized for " + strings.Join(f.Features, ", ")
	}
	if f.Doc != "" {
		p.line("//")
	}
	p.line("// %s.", strings.ToUpper(source[:1])+source[1:])
}

// declareLocals returns the declarations of the locals of a step method whose body is the printed
// text body: the locals of the function, which start with their zero values, and those that its states
// declare, which a state assigns before it reads them. A local that the body does not name is marked used.
func (p *printer) declareLocals(locals []code.Param, declared []string, body string) string {
	var b strings.Builder
	ind := strings.Repeat("  ", p.depth)
	seen := map[string]bool{}
	decl := func(n string, zero bool) {
		if seen[n] {
			return
		}
		seen[n] = true
		if _, ok := p.partner[n]; ok {
			return
		}
		parts := p.fieldParts(n)
		for _, part := range parts {
			if zero && len(parts) == 1 {
				fmt.Fprintf(&b, "%slet %s: %s = %s;\n", ind, part[3], part[1], p.zero(p.types[n]))
			} else {
				fmt.Fprintf(&b, "%slet %s!: %s;\n", ind, part[3], part[1])
			}
			if !mentions(body, part[3]) {
				fmt.Fprintf(&b, "%svoid %s;\n", ind, part[3])
			}
		}
	}
	for _, l := range locals {
		decl(l.Name, true)
	}
	for _, n := range declared {
		decl(n, false)
	}
	return b.String()
}

// cases prints the cases of the states of the step method in the protected body, or out of it.
func (p *printer) cases(protected bool) {
	sp := p.step
	p.line("switch ($s) {")
	for i, st := range sp.sf.states {
		if st.protected != protected || i > 0 && len(st.stmts) == 0 && st.resume == nil {
			continue
		}
		p.line("case %d: {", i)
		p.depth++
		if r := st.resume; r != nil {
			for _, n := range r.live {
				if p.isParamUnassigned(n) {
					continue
				}
				for _, part := range p.fieldParts(n) {
					p.line("%s = $f.%s;", part[3], part[0])
				}
			}
			p.resumeResult(r)
		}
		p.stmts(&code.Block{Stmts: st.stmts})
		p.depth--
		p.line("}")
	}
	p.line("}")
}

// isParamUnassigned reports whether name is a parameter that the function does not assign, which the
// step method loads on entry.
func (p *printer) isParamUnassigned(name string) bool {
	for _, x := range p.f.Params {
		if x.Name == name {
			return !p.step.assigned[name]
		}
	}
	return false
}

// resumeResult prints the assignment of the result of the suspension r to its places.
func (p *printer) resumeResult(r *stepSusp) {
	ret := p.step.ft.result(r.call, "this.ret")
	var names []string
	for _, d := range r.dst {
		if d.Reg {
			if p.err == nil {
				p.err = fmt.Errorf("a suspending call assigned to a register")
			}
			return
		}
		names = append(names, d.Name)
	}
	switch {
	case len(names) == 0:
	case len(names) == 1 || p.packed(p.results(r.call)):
		if names[0] != "" {
			p.line("%s = %s as typeof %[1]s;", names[0], ret)
		}
	default:
		var ts []string
		for i, n := range names {
			if n == "" {
				names[i] = "_"
				ts = append(ts, "unknown")
				continue
			}
			ts = append(ts, "typeof "+n)
		}
		p.line("[%s] = %s as [%s];", strings.Join(names, ", "), ret, strings.Join(ts, ", "))
	}
}

// stepStmt prints the statements that end the states of a step method, and reports whether s is one.
func (p *printer) stepStmt(s *code.Do) bool {
	sp := p.step
	switch s.Call.Callee {
	case stepGoto:
		p.line("$s = %d;", s.Call.Imm.(int))
		p.line("continue %s;", sp.tsD)
		return true
	case stepSuspend:
		r := s.Call.Imm.(*stepSusp)
		for _, n := range r.live {
			if p.isParamUnassigned(n) {
				continue
			}
			for _, part := range p.fieldParts(n) {
				p.line("$f.%s = %s;", part[0], part[3])
			}
		}
		t := p.t
		p.t = sp.ft.frame
		callee := p.expr(r.call, 0)
		p.t = t
		if r.tail && sp.ft.result(r.call, "ret") == "ret" {
			// The callee's frame replaces this one: its result is this function's.
			p.line("this.frames[this.frames.length - 1] = %s;", callee)
			p.line("return 0;")
			return true
		}
		p.line("$f.s = %d;", r.resume)
		p.line("this.frames.push(%s);", callee)
		p.line("return 0;")
		return true
	}
	return false
}

// stepReturn prints a return of the step method: the result in the parser's result register and the
// answer that the frame is done.
func (p *printer) stepReturn(s *code.Return) {
	switch {
	case len(s.Values) == 0:
	case p.packed(p.f.Results) && len(s.Values) == 2:
		p.line("this.ret = %s;", p.packedValue(s.Values[0], s.Values[1]))
	case len(s.Values) == 1:
		p.line("this.ret = %s;", p.expr(s.Values[0], 0))
	default:
		vals := make([]string, len(s.Values))
		for i, x := range s.Values {
			vals[i] = p.expr(x, 0)
		}
		p.line("this.ret = [%s];", strings.Join(vals, ", "))
	}
	p.line("return -1;")
}

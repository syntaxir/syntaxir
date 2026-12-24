package print

import (
	"fmt"
	"strings"

	"syntaxir.dev/sxir/internal/backend/codegen/typescript/tsprim"
	"syntaxir.dev/sxir/internal/ir/code"
	"syntaxir.dev/sxir/internal/ir/code/exec/prim"
	"syntaxir.dev/sxir/internal/ir/code/exec/stores"
	"syntaxir.dev/sxir/internal/middleend/execlower/execdata"
)

// Rules printed from the Exec stage of Code IR.
//
// The functions of grammar code are written at the Flow stage and converted to the Exec stage with
// the TypeScript passes when their table is lowered (Generator.lowerTable), and printed by print.Body,
// which prints their structure and decides which assignments stay (stores.Dead). The primitives are printed in place by tsPrimPrinter.
// Before printing, the TypeScript Exec passes (typescript/pass) make the end of an expectation record
// followed by the merge of its expectations one unisolateMerge, and the
// test of the call an If's Init the If's condition, so that the locals they no longer read are not
// declared. Each pass has a flag; the printer prints the operations they replace as well.

// printTSFunc prints the function l of the table, lowered to the Exec stage with the TypeScript
// passes (lowerTable), and returns its body, its variable declarations and the declarations it needs.
func (g *Generator) printTSFunc(l *execdata.Lowered) (string, []string, []tsDecl) {
	a := prim.AttrsOf(l.Func)
	g.ExecFuncs++
	vars := map[string]bool{}
	for _, v := range append(append([]string(nil), a.Vars...), a.Start, a.Result, a.Ctx) {
		if v != "" {
			vars[v] = true
		}
	}
	st := stores.Dead(l.Func, l.Vars, tsPure)
	reads := map[string]bool{}
	for name := range vars {
		if st.Read[name] {
			reads[name] = true
		}
	}
	// A flat function of a typed table returns its result, which is read so.
	typedFlat := g.typed() && !a.Frame && a.Result != ""
	if typedFlat {
		reads[a.Result] = true
	}
	// The parts of the marks that are read: the reads of a pass do not depend on them, but which
	// parts a mark saves does.
	parts := map[string]*[tsMarkLen]string{}
	partReads := map[string]bool{}
	newPrinter := func(dry bool) *tsPrimPrinter {
		r := map[string]bool{}
		for v := range reads {
			r[v] = true
		}
		for v := range partReads {
			r[v] = true
		}
		return &tsPrimPrinter{g: g, parts: parts, dry: dry, reads: r, next: map[string]bool{}, labels: map[string]string{}, gen: g.stream && a.Resumable}
	}
	partsRead := func(p *tsPrimPrinter) map[string]bool {
		out := map[string]bool{}
		for _, ps := range parts {
			for _, part := range ps {
				if p.next[part] {
					out[part] = true
				}
			}
		}
		return out
	}
	for i := 0; ; i++ {
		p := newPrinter(true)
		Body(l.Module, l.Func, p.bodyTarget(), st)
		next := partsRead(p)
		same := len(next) == len(partReads)
		for v := range next {
			same = same && partReads[v]
		}
		if same || i > 8 {
			break
		}
		partReads = next
	}
	p := newPrinter(false)
	res := Body(l.Module, l.Func, p.bodyTarget(), st)
	// read reports whether the function reads the local v.
	read := func(v string) bool { return v != "" && (st.Read[v] || p.next[v]) }
	if !typedFlat {
		for _, v := range []string{a.Start, a.Ctx} {
			if read(v) {
				admitted("a read of the start or the context of the rule")
			}
		}
	}
	body := res.Text
	if !a.Frame {
		inner := ""
		switch {
		case typedFlat && res.End:
			// The flat function of a typed rule makes the rule's value (prim.Attrs.Result).
			inner = "return " + a.Result + ";\n"
		case res.End:
			inner = "return null;\n"
		}
		if res.Exited {
			body = fmt.Sprintf("%s: {\n%s%s}\nreturn undefined;\n", p.label(prim.AttrsOf(l.Func).Fail), indent(body), indent(inner))
		} else {
			body += inner
		}
	}
	var decl []string
	declared := map[string]bool{}
	if typedFlat {
		// The start of the rule is the position at which its flat function begins; its context and its
		// result are locals of their own (prim.Attrs), which VarsOf does not list.
		if read(a.Start) {
			decl = append(decl, fmt.Sprintf("  const %s = p.pos;\n", a.Start))
		}
		if a.Ctx != "" && read(a.Ctx) {
			decl = append(decl, fmt.Sprintf("  let %s!: TActx;\n", a.Ctx))
		}
		decl = append(decl, fmt.Sprintf("  let %s: TV = null;\n", a.Result))
		declared[a.Start], declared[a.Ctx], declared[a.Result] = true, true, true
	}
	for _, v := range prim.VarsOf(l.Func) {
		if declared[v.Name] {
			continue
		}
		t := prim.TypeOf(v.Type)
		if t == prim.TypeMark {
			// A mark of the whole parser state is four variables, declared as far as they are read.
			if ps := parts[v.Name]; ps != nil {
				for i, part := range ps {
					if p.next[part] {
						decl = append(decl, fmt.Sprintf("  let %s%s = %s;\n", v.Name, tsMarkParts[i], tsMarkZero[i]))
					}
				}
			}
			continue
		}
		if st.Read[v.Name] || reads[v.Name] && v.Name == a.Result {
			switch typ := g.tsPrimType(t); {
			case typ == "number" || typ == "boolean":
				// The initial value gives the type.
				decl = append(decl, fmt.Sprintf("  let %s = %s;\n", v.Name, tsPrimZero(t)))
			case t == prim.TypeCtx:
				// The context of an action is set before it is read (prim.OpUseCtx).
				decl = append(decl, fmt.Sprintf("  let %s!: %s;\n", v.Name, typ))
			default:
				decl = append(decl, fmt.Sprintf("  let %s: %s = %s;\n", v.Name, typ, tsPrimZero(t)))
			}
		}
	}
	return body, decl, p.decls
}

// bodyTarget returns the printing of the primitives of a lowered function by the printer p.
func (p *tsPrimPrinter) bodyTarget() *BodyTarget {
	// at runs print at the point that dead tells and returns what it writes.
	at := func(dead bool, print func()) string {
		prev, prevDead := p.b, p.dead
		p.b, p.dead = strings.Builder{}, dead
		print()
		text := p.b.String()
		p.b, p.dead = prev, prevDead
		return text
	}
	// primitive returns the call of a primitive that s assigns, if it assigns one.
	primitive := func(s *code.Set) (*code.Call, bool) {
		if len(s.Values) != 1 {
			return nil, false
		}
		c, ok := s.Values[0].(*code.Call)
		return c, ok && prim.IsOp(c.Callee)
	}
	return &BodyTarget{
		Control: p.g.control,
		Reg:     p.reg,
		Label:   p.label,
		Op: func(c *code.Call, args func() []string, dead bool) string {
			var s string
			at(dead, func() { s = p.expr(c, args) })
			return s
		},
		Do: func(c *code.Call, args func() []string, dead bool) string {
			switch c.Callee {
			case tsprim.MergeOp:
				return at(dead, func() {
					p.read(c.Args...)
					p.write(fmt.Sprintf("p.unisolateMerge(%s);\n", args()[0]))
				})
			}
			switch c.Callee {
			case prim.OpSetEnv, prim.OpSetFrame:
				// The assignment of a register that holds a handle.
				if dead {
					return ""
				}
				reg := "p.env"
				if c.Callee == prim.OpSetFrame {
					reg = "p.frame"
				}
				return reg + " = " + args()[0] + ";\n"
			}
			return at(dead, func() { p.stmtOp(c, args) })
		},
		Set: func(s *code.Set, expr func(code.Expr) string, init, dead bool) (string, bool) {
			c, ok := primitive(s)
			if !ok {
				return "", false
			}
			switch c.Callee {
			case prim.OpPeek:
				return at(dead, func() { p.peek(s) }), true
			case prim.OpAppend:
				return at(dead, func() {
					p.stmtOp(c, func() []string { return []string{expr(c.Args[0]), expr(c.Args[1])} })
				}), true
			}
			if init {
				var text string
				at(dead, func() { text = p.setText(s, expr, true) })
				return text, true
			}
			return at(dead, func() { p.set(s, expr) }), true
		},
		Test: func(s *code.If, expr func(code.Expr) string, dead bool) (string, bool) {
			c, ok := primitive(s.Init)
			if !ok {
				return "", false
			}
			cond, ok := s.Cond.(*code.Call)
			if !ok || cond.Callee != tsprim.FailedOp {
				return "", false
			}
			v := ""
			if d := s.Init.Dst[0]; !d.Reg {
				v = d.Name
			}
			var text string
			at(dead, func() { text = p.testedCond(c, v, expr) })
			return text, true
		},
		Pure: tsPrimPure,
	}
}

package core

import (
	"fmt"
	"strconv"
	"strings"
)

// Print returns a text form of the module: one line per rule and per node, children indented.
// With attrs, each node line ends with its attributes in brackets.
func Print(m *Module, attrs bool) string {
	p := &printer{m: m, attrs: attrs}
	for _, r := range m.Rules {
		if r != nil {
			p.rule(r)
		}
	}
	return p.b.String()
}

// PrintNode returns the text form of a node, as Print writes it.
func PrintNode(m *Module, n Node, attrs bool) string {
	p := &printer{m: m, attrs: attrs}
	p.node(n, 0)
	return p.b.String()
}

// PrintNodeGen returns the text form of a node with its attributes, without the engine's own
// numbers: the run site and resume number of a repetition, the site of a #missing and whether an
// @error labels inserted tokens. The generators do not read them, so nodes with the same text
// there generate the same code.
func PrintNodeGen(m *Module, n Node) string {
	p := &printer{m: m, attrs: true, gen: true}
	p.node(n, 0)
	return p.b.String()
}

type printer struct {
	m     *Module
	attrs bool
	// gen leaves out the engine's numbers (PrintNodeGen).
	gen bool
	b   strings.Builder
}

func (p *printer) rule(r *Rule) {
	fmt.Fprintf(&p.b, "rule %d %s", r.ID, r.Name)
	if r.Want {
		p.b.WriteString(" want")
	}
	pol := r.Policy
	for _, f := range []struct {
		on   bool
		name string
	}{{pol.Memo, "memo"}, {pol.Transient, "transient"}, {pol.Plain, "plain"}, {pol.Step, "step"}, {pol.Leader, "leader"}, {pol.Splice, "splice"}, {pol.NoValue, "novalue"}} {
		if f.on {
			p.b.WriteString(" " + f.name)
		}
	}
	if pol.Seen >= 0 {
		fmt.Fprintf(&p.b, " seen=%d", pol.Seen)
	}
	if len(pol.Vars) > 0 {
		fmt.Fprintf(&p.b, " vars=%v", pol.Vars)
	}
	if r.Scope != nil {
		fmt.Fprintf(&p.b, " scope=%v", SlotNames(r.Scope))
	}
	if r.FreshFrame {
		p.b.WriteString(" fresh-frame")
	}
	if r.Twin != nil {
		fmt.Fprintf(&p.b, " twin=%d", r.Twin.ID)
	}
	switch r.Finish.Kind {
	case FinishAction:
		p.b.WriteString(" => " + actionExprText(r.Finish.Action, true))
	case FinishSplice:
		p.b.WriteString(" splice")
	case FinishScope:
		fmt.Fprintf(&p.b, " scope-value%s", shapeString(r.Finish.Shape))
	}
	if r.Finish.NodeType != "" {
		p.b.WriteString(" as " + r.Finish.NodeType)
	}
	p.b.WriteString("\n")
	p.node(r.Body, 1)
}

func (p *printer) callee(id int) string {
	if p.m != nil && id >= 0 && id < len(p.m.Rules) && p.m.Rules[id] != nil {
		return fmt.Sprintf("%d:%s", id, p.m.Rules[id].Name)
	}
	return strconv.Itoa(id)
}

func (p *printer) line(depth int, format string, args ...any) {
	p.b.WriteString(strings.Repeat("  ", depth))
	fmt.Fprintf(&p.b, format, args...)
}

func (p *printer) end(n Node) {
	if p.attrs {
		p.b.WriteString(" " + attrString(p.m, n.Attrs()))
	}
	p.b.WriteString("\n")
}

func (p *printer) node(n Node, d int) {
	if n == nil {
		p.line(d, "<nil>\n")
		return
	}
	switch n := n.(type) {
	case *Lit:
		if n.Fold {
			p.line(d, "lit %qi", n.Text)
		} else {
			p.line(d, "lit %q", n.Text)
		}
	case *ClassNode:
		p.line(d, "class %s", ClassString(n.Class))
	case *Any:
		p.line(d, "any")
	case *Anchor:
		p.line(d, "anchor %s", [...]string{"begin-input", "end-input", "begin-line", "end-line"}[n.Kind])
	case *Seq:
		p.line(d, "seq")
	case *Choice:
		p.line(d, "choice")
		p.end(n)
		for _, a := range n.Alts {
			p.line(d+1, "alt")
			if a.Guard != nil {
				p.b.WriteString(" guard=" + FirstString(p.m, a.Guard))
				if a.GuardedClass {
					p.b.WriteString(" class")
				}
			}
			if a.Trivia != nil {
				p.b.WriteString(" trivia(" + TriviaGuardString(p.m, a.Trivia) + ")")
			}
			p.b.WriteString("\n")
			p.node(a.Body, d+2)
		}
		return
	case *Opt:
		p.line(d, "opt")
	case *Repeat:
		p.line(d, "repeat %d %d", n.Min, n.Max)
		if n.Scope != nil {
			fmt.Fprintf(&p.b, " scope=%v", SlotNames(n.Scope))
		}
		if n.FreshFrame {
			p.b.WriteString(" fresh-frame")
		}
		if n.Project != "" {
			p.b.WriteString(" project=" + n.Project)
		}
		if n.Site != 0 {
			fmt.Fprintf(&p.b, " site=%d", n.Site)
		}
		if n.ScanSite != 0 {
			fmt.Fprintf(&p.b, " scan-site=%d", n.ScanSite)
		}
		if n.Run != 0 {
			fmt.Fprintf(&p.b, " run=%d", n.Run)
			if n.RunEnvFree {
				p.b.WriteString(" env-free")
			}
		}
		if n.Resume != 0 && !p.gen {
			fmt.Fprintf(&p.b, " resume=%d", n.Resume)
			if n.Shiftable {
				p.b.WriteString(" shiftable")
			}
		}
	case *Look:
		if n.Neg {
			p.line(d, "not")
		} else {
			p.line(d, "and")
		}
	case *Cut:
		p.line(d, "cut")
	case *Succeed:
		p.line(d, "succeed")
	case *FailNode:
		p.line(d, "fail")
	case *Call:
		p.line(d, "call %s", p.callee(n.Rule))
		if n.Level != 0 {
			fmt.Fprintf(&p.b, " level=%d", n.Level)
		}
		if n.Left {
			p.b.WriteString(" left")
		}
	case *Nest:
		p.line(d, "nest %s", p.callee(n.Rule))
	case *OperatorsRule:
		p.line(d, "operators")
		p.end(n)
		if n.Skip != nil {
			p.opLine(d+1, "skip", n.Skip)
		}
		for _, l := range n.Operands {
			p.opLine(d+1, "operand", l)
		}
		for _, o := range n.Ops {
			p.opLine(d+1, fmt.Sprintf("op %d %s %s level=%d", o.ID, o.Kind, o.Assoc, o.Level), o.Line)
		}
		return
	case *Text:
		p.line(d, "text")
	case *Drop:
		p.line(d, "drop")
	case *Capture:
		p.line(d, "capture %d %s", n.Slot, n.Name)
		if n.Project != "" {
			p.b.WriteString(" project=" + n.Project)
		}
		if n.Text {
			fmt.Fprintf(&p.b, " text=%d", n.Of)
		}
	case *Pred:
		p.line(d, "pred %s", ActionExprString(n.Action))
	case *BindNode:
		p.line(d, "bind %s = %s", n.Var, ActionExprString(n.Action))
	case *Label:
		if n.Diagnostic {
			p.line(d, "diagnostic %q", p.exp(n.Exp))
		} else {
			p.line(d, "error %q", p.exp(n.Exp))
			if n.MissingScope && !p.gen {
				p.b.WriteString(" missing-scope")
			}
		}
	case *Recover:
		p.line(d, "recover")
	case *Missing:
		p.line(d, "missing")
		if n.Site != 0 && !p.gen {
			fmt.Fprintf(&p.b, " site=%d", n.Site)
		}
	case *Stream:
		p.line(d, "stream")
	case *Scan:
		if n.Class == nil {
			p.line(d, "scan any %d %d", n.Min, n.Max)
		} else {
			p.line(d, "scan %s %d %d", ClassString(n.Class), n.Min, n.Max)
		}
		if n.Site != 0 {
			fmt.Fprintf(&p.b, " scan-site=%d", n.Site)
		}
	case *ClassRun:
		cs := make([]string, len(n.Classes))
		for i, c := range n.Classes {
			cs[i] = ClassString(c)
		}
		p.line(d, "classrun %s", strings.Join(cs, " "))
	case *Terminal:
		p.line(d, "terminal")
	default:
		p.line(d, "%T", n)
	}
	p.end(n)
	for _, c := range Children(n) {
		p.node(c, d+1)
	}
}

func (p *printer) opLine(d int, head string, l *OpLine) {
	p.line(d, "%s scope=%v%s", head, SlotNames(l.Scope), shapeString(l.Shape))
	if l.FreshFrame {
		p.b.WriteString(" fresh-frame")
	}
	if l.Span {
		p.b.WriteString(" span")
	}
	if l.OpUnused {
		p.b.WriteString(" op-unused")
	}
	if l.Guard != nil {
		p.b.WriteString(" guard=" + FirstString(p.m, l.Guard))
	}
	if l.Action != nil {
		p.b.WriteString(" => " + ActionExprString(l.Action))
	}
	p.b.WriteString("\n")
	p.node(l.Body, d+1)
}

func attrString(m *Module, a *Attrs) string {
	var xs []string
	if a.Want {
		xs = append(xs, "want"+shapeString(a.Shape))
	}
	if a.Nullable {
		xs = append(xs, "nullable")
	} else if a.NullableIns {
		xs = append(xs, "nullable-ins")
	}
	if a.First != nil {
		xs = append(xs, "first="+FirstString(m, a.First))
	}
	if e := effectString(a.Eff); e != "" {
		xs = append(xs, e)
	}
	return "[" + strings.Join(xs, " ") + "]"
}

func shapeString(s Shape) string {
	if s == (Shape{}) {
		return ""
	}
	var xs []string
	if s.Elems {
		xs = append(xs, "elems")
	}
	xs = append(xs, fmt.Sprintf("k=%d", s.K), fmt.Sprintf("mode=%d", s.Mode))
	if s.Tuple {
		xs = append(xs, "tuple")
	}
	if s.Shared {
		xs = append(xs, "shared")
	}
	return "(" + strings.Join(xs, ",") + ")"
}

// exp returns the expectation id of the module, or its number if the module has none.
func (p *printer) exp(id ExpID) string { return expString(p.m, id) }

func expString(m *Module, id ExpID) string {
	if m != nil && id >= 0 && int(id) < len(m.Exps) {
		return m.Exps[id]
	}
	return fmt.Sprintf("exp%d", id)
}

// FirstString returns the first set f as the printer writes it: a class, or a quoted rune with an
// i suffix when it folds case, followed by +depth when the depth is not zero.
func FirstString(m *Module, f *First) string {
	s := ClassString(f.Class)
	if f.Lit {
		s = strconv.QuoteRune(f.Rune)
		if f.Fold {
			s += "i"
		}
	}
	if f.Depth > 0 {
		s += fmt.Sprintf("+%d", f.Depth)
	}
	return s
}

// FailString returns the failure f as the printer writes it: its steps in order, an expectation as
// the module writes it, a frame take as frame(slots) with fresh for a fresh frame of no slots, and a
// call as the rule's name followed by the steps of its body in parentheses, written once per rule and
// as the name alone after that; then calls=, depth= and the flags that hold.
func FailString(m *Module, f *Fail) string {
	var b strings.Builder
	seen := map[int]bool{}
	var steps func(f *Fail)
	steps = func(f *Fail) {
		for i, st := range f.Steps {
			if i > 0 {
				b.WriteByte(' ')
			}
			switch {
			case st.Frame != nil:
				fmt.Fprintf(&b, "frame(%d", st.Frame.Slots)
				if st.Frame.Fresh {
					b.WriteString(" fresh")
				}
				b.WriteByte(')')
			case st.Rule >= 0:
				b.WriteString(ruleName(m, st.Rule))
				if !seen[st.Rule] {
					seen[st.Rule] = true
					b.WriteByte('(')
					steps(st.Body)
					b.WriteByte(')')
				}
			default:
				b.WriteString(expString(m, st.Exp))
			}
		}
	}
	steps(f)
	fmt.Fprintf(&b, " calls=%d depth=%d", f.Calls, f.Depth)
	for _, x := range []struct {
		name string
		on   bool
	}{{"memo", f.Memo}, {"docmemo", f.DocMemo}, {"decodes", f.Decodes}, {"frames", f.Frames}} {
		if x.on {
			b.WriteString(" " + x.name)
		}
	}
	if len(f.Lits) > 0 {
		b.WriteString(" lits=" + strconv.Quote(string(f.Lits)))
	}
	return b.String()
}

var effectNames = [...]string{"consume", "fail", "expect", "capture", "bind", "recover", "cut", "raise", "call", "commit"}

func effectString(e Effects) string {
	var xs []string
	for i, name := range effectNames {
		if e.Set&(1<<i) != 0 {
			if Effect(1<<i) == EffCapture {
				name = fmt.Sprintf("capture%v", e.Slots)
			}
			xs = append(xs, name)
		}
	}
	return strings.Join(xs, ",")
}

// ClassString returns the class c as the printer writes it, which is also its expectation.
func ClassString(c *Class) string {
	if c == nil {
		return "<nil>"
	}
	var b strings.Builder
	b.WriteString("[")
	if c.Negated {
		b.WriteString("^")
	}
	for _, r := range c.Ranges {
		if r.Lo == r.Hi {
			b.WriteString(runeString(r.Lo))
		} else {
			b.WriteString(runeString(r.Lo) + "-" + runeString(r.Hi))
		}
	}
	b.WriteString("]")
	return b.String()
}

func runeString(r rune) string {
	if r > ' ' && r < 0x7f && r != '-' && r != ']' && r != '\\' && r != '^' {
		return string(r)
	}
	return fmt.Sprintf("\\u%04x", r)
}

// ActionExprString returns a text form of an action expression.
func ActionExprString(t ActionExpr) string { return actionExprText(t, false) }

// actionExprText returns the text form of t, with the element-wise marks of its built-in calls (map#1,
// filter#2+pos) when marks is set.
func actionExprText(t ActionExpr, marks bool) string {
	switch t := t.(type) {
	case nil:
		return "<nil>"
	case *Const:
		if s, ok := t.Value.(string); ok {
			return strconv.Quote(s)
		}
		return fmt.Sprint(t.Value)
	case *SlotRef:
		return fmt.Sprintf("$%d:%s", t.Slot, t.Name)
	case *Local:
		return [...]string{"param:", "$lhs", "$rhs", "$op", "$value"}[t.Kind] + localName(t)
	case *VarRef:
		return "var:" + t.Name
	case *Member:
		return actionExprText(t.X, marks) + "." + t.Name
	case *New:
		fs := make([]string, len(t.Fields))
		for i, f := range t.Fields {
			fs[i] = f.Name + ": " + actionExprText(f.Value, marks)
		}
		s := t.Type + "{" + strings.Join(fs, ", ") + "}"
		if t.Final {
			s += "!"
		}
		return s
	case *Convert:
		return t.NodeType + "(" + actionExprText(t.X, marks) + ")"
	case *Tuple:
		return "(" + actionList(t.Elems, marks) + ")"
	case *Builtin:
		f := t.Func
		if marks && t.ElementWise != (ElementWise{}) {
			f += elementWiseString(t.ElementWise)
		}
		return f + "(" + actionList(t.Args, marks) + ")"
	case *Lambda:
		return "fn(" + strings.Join(t.Params, ", ") + ") " + actionExprText(t.Body, marks)
	case *Binary:
		return "(" + actionExprText(t.L, marks) + " " + t.Op + " " + actionExprText(t.R, marks) + ")"
	case *Unary:
		return t.Op + actionExprText(t.X, marks)
	case *Cast:
		if t.Check == nil {
			return actionExprText(t.X, marks) + ".(_)"
		}
		return actionExprText(t.X, marks) + ".(" + fmt.Sprint(t.Check) + ")"
	}
	return fmt.Sprintf("%T", t)
}

func localName(t *Local) string {
	if t.Kind == LocalParam {
		return t.Name
	}
	return ""
}

func actionList(ts []ActionExpr, marks bool) string {
	xs := make([]string, len(ts))
	for i, t := range ts {
		xs[i] = actionExprText(t, marks)
	}
	return strings.Join(xs, ", ")
}

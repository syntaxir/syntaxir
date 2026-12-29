package core

import (
	"fmt"
	"slices"
	"strings"
)

// Verify checks the invariants of an analyzed module and returns the first violation found:
//
//   - every rule has its index as ID and a body; start rules, calls and Nests name rules; a
//     twin is value-free;
//   - a rule on a cycle of calls has Policy.Rec;
//   - the call graph (Calls, SCC, Cyclic) is that of the rules' bodies, and a Nest of rule r
//     occurs only in rules outside r's component of the call graph and only inside Nests of
//     rules outside it;
//   - an OperatorsRule is the whole body of its rule; a Stream is at the top of a rule body:
//     the body, an item of its body sequence or the body of a capture that is one of these, or
//     the body of labels at one of these places;
//   - every Capture and SlotRef names a slot of its enclosing scope, by index and name; a text
//     capture calls a rule whose twin it names, wants no value, and sets a text slot (Slot.Text), which every
//     capture that sets it is; text slots are slots of the scope of a rule that is not a leader and
//     has no Operators Rule or Recover, and an action expression reads one only as the argument of
//     text;
//   - the bodies of negative lookaheads, Text, Drop and the skip expressions of Recover write no
//     capture of the enclosing scope and want no value; the body of a positive lookahead wants a
//     value only where it captures;
//   - expectations are those of the module, and classes are the module's (each one once);
//   - a choice guard is the First of its alternative, and an alternative whose guard is marked
//     GuardedClass begins with the guard's class; Terminal bodies have no guards;
//   - repetition and Scan bounds are ordered;
//   - a Terminal holds only literals, classes, sequences, choices, options, negative lookaheads,
//     Text and Drop, and wants no value; Scan and ClassRun want no value;
//   - in a typed module, every action expression but a lambda, every slot and the
//     value of every rule that is not value-free have a checked type;
//   - the element-wise marks of the built-in calls of every rule are those that ElementWiseMarks
//     derives.
func Verify(m *Module) error {
	v := &verifier{m: m, classes: map[*Class]bool{}}
	for _, c := range m.Classes {
		if v.classes[c] {
			return fmt.Errorf("class %s interned twice", ClassString(c))
		}
		v.classes[c] = true
		if err := v.exp(c.Exp); err != nil {
			return fmt.Errorf("class %s: %w", ClassString(c), err)
		}
	}
	for i, r := range m.Rules {
		m.Control.Poll()
		if r == nil {
			continue
		}
		if r.ID != i {
			return fmt.Errorf("rule %s: ID %d at index %d", r.Name, r.ID, i)
		}
		if r.Body == nil {
			return fmt.Errorf("rule %s: no body", r.Name)
		}
		if r.Twin != nil && (!r.Twin.Policy.NoValue || r.Twin.Want) {
			return fmt.Errorf("rule %s: twin %s is not value-free", r.Name, r.Twin.Name)
		}
		if r.Finish.Kind == FinishAction && r.Finish.Action == nil {
			return fmt.Errorf("rule %s: action finish without action", r.Name)
		}
		if m.Typed && r.Type == nil && !r.Policy.NoValue {
			return fmt.Errorf("rule %s: no value type", r.Name)
		}
	}
	for _, s := range m.Starts {
		if err := v.ruleRef(s); err != nil {
			return fmt.Errorf("start: %w", err)
		}
	}
	if err := v.callGraph(); err != nil {
		return err
	}
	for _, r := range m.Rules {
		m.Control.Poll()
		if r == nil {
			continue
		}
		v.rule = r
		v.top = topNodes(r.Body)
		if err := v.scope(r.Scope, r.FreshFrame); err != nil {
			return fmt.Errorf("rule %s: %w", r.Name, err)
		}
		if err := textSlots(r); err != nil {
			return fmt.Errorf("rule %s: %w", r.Name, err)
		}
		if err := v.actionExpr(r.Finish.Action, r.Scope); err != nil {
			return fmt.Errorf("rule %s: %w", r.Name, err)
		}
		if err := v.node(r.Body, r.Scope); err != nil {
			return fmt.Errorf("rule %s: %w", r.Name, err)
		}
		if r.Finish.Kind == FinishSplice && r.Finish.NodeType != "" {
			// The value is the caller's to take apart, and no node of the body is the rule's to convert.
			return fmt.Errorf("rule %s: a splice is converted to %s", r.Name, r.Finish.NodeType)
		}
		if r.Finish.Kind == FinishScope {
			if err := v.scopeTuple(r.Body, r.Finish.Shape); err != nil {
				return fmt.Errorf("rule %s: %w", r.Name, err)
			}
		}
		if err := verifyElementWise(r); err != nil {
			return fmt.Errorf("rule %s: %w", r.Name, err)
		}
		if err := verifyDirectLists(m, r); err != nil {
			return fmt.Errorf("rule %s: %w", r.Name, err)
		}
	}
	return nil
}

type verifier struct {
	m       *Module
	classes map[*Class]bool
	rule    *Rule
	// top holds the nodes of the rule's body where a Stream may occur.
	top map[Node]bool
	// nests holds the components of the rules of the Nests around the node being checked.
	nests []int
}

func (v *verifier) ruleRef(id int) error {
	if id < 0 || id >= len(v.m.Rules) || v.m.Rules[id] == nil {
		return fmt.Errorf("no rule %d", id)
	}
	return nil
}

func (v *verifier) exp(id ExpID) error {
	if id < 0 || int(id) >= len(v.m.Exps) {
		return fmt.Errorf("no expectation %d", id)
	}
	return nil
}

func (v *verifier) class(c *Class) error {
	if !v.classes[c] {
		return fmt.Errorf("class %s is not the module's", ClassString(c))
	}
	return nil
}

// callGraph checks Calls, SCC and Cyclic against the rules' bodies.
func (v *verifier) callGraph() error {
	m := v.m
	if len(m.Calls) != len(m.Rules) || len(m.SCC) != len(m.Rules) {
		return fmt.Errorf("call graph of %d and %d rules for %d rules", len(m.Calls), len(m.SCC), len(m.Rules))
	}
	for i, r := range m.Rules {
		m.Control.Poll()
		if r == nil {
			continue
		}
		if want := calls(r.Body); !slices.Equal(m.Calls[i], want) {
			return fmt.Errorf("rule %s: calls %v, body calls %v", r.Name, m.Calls[i], want)
		}
	}
	scc, cyclic := components(m.Calls)
	if !slices.Equal(m.SCC, scc) || !slices.Equal(m.Cyclic, cyclic) {
		return fmt.Errorf("components %v cyclic %v, want %v cyclic %v", m.SCC, m.Cyclic, scc, cyclic)
	}
	// A rule on a cycle of calls counts against the nesting limit. A pass may remove a call and so
	// a cycle, but never add one: Rec may exceed the cycles, and never falls short of them.
	for i, r := range m.Rules {
		m.Control.Poll()
		if r != nil && m.Cyclic[m.SCC[i]] && !r.Policy.Rec {
			return fmt.Errorf("rule %s is on a cycle of calls but does not count against the nesting limit", r.Name)
		}
	}
	return nil
}

// topNodes returns the nodes of a rule body where a Stream may occur: the body, the items of its
// sequence, also those of a sequence that a label or a nested sequence wraps, and the body of a
// capture or a label that is one of these, where the grammar allows #stream.
func topNodes(body Node) map[Node]bool {
	top := map[Node]bool{}
	mark := func(n Node) {
		for {
			top[n] = true
			switch x := n.(type) {
			case *Label:
				n = x.Body
			case *Capture:
				n = x.Body
			default:
				return
			}
		}
	}
	var items func(n Node)
	items = func(n Node) {
		for {
			l, ok := n.(*Label)
			if !ok {
				break
			}
			n = l.Body
		}
		if s, ok := n.(*Seq); ok {
			for _, it := range s.Items {
				mark(it)
				items(it)
			}
		}
	}
	mark(body)
	items(body)
	return top
}

func slotErr(scope []Slot, slot int, name string) error {
	if slot < 0 || slot >= len(scope) || scope[slot].Name != name {
		return fmt.Errorf("slot %d %s not in scope %v", slot, name, SlotNames(scope))
	}
	return nil
}

// scope checks the slots of a scope, whose frames are fresh if fresh: only a scope without slots
// marks its frames fresh (Rule.FreshFrame), since a frame with slots is always its own.
func (v *verifier) scope(scope []Slot, fresh bool) error {
	if fresh && len(scope) > 0 {
		return fmt.Errorf("scope %v with slots marks its frames fresh", SlotNames(scope))
	}
	if !v.m.Typed {
		return nil
	}
	for _, s := range scope {
		if s.Type == nil {
			return fmt.Errorf("slot %s has no type", s.Name)
		}
	}
	return nil
}

// innerScope checks a scope of a part of a rule, as scope does; it has no text slot.
func (v *verifier) innerScope(scope []Slot, fresh bool) error {
	for _, s := range scope {
		if s.Text {
			return fmt.Errorf("slot %s of an inner scope is a text slot", s.Name)
		}
	}
	return v.scope(scope, fresh)
}

// scopeTuple checks that the value of a scope with the body n of the shape s, which nothing but the
// scope holds, is a tuple if n captures in the scope: the captures become its fields, which no node
// that something else holds may gain.
func (v *verifier) scopeTuple(n Node, s Shape) error {
	if v.m.Typed && n.Attrs().Want && n.Attrs().Eff.Set&EffCapture != 0 && !s.Tuple {
		return fmt.Errorf("the value of a scope with captures is not a tuple")
	}
	return nil
}

// textSlots checks that a rule with a text slot can hold its captures in variables of its function:
// it is not a leader and has no Operators Rule or Recover.
func textSlots(r *Rule) error {
	text := false
	for _, s := range r.Scope {
		text = text || s.Text
	}
	if !text {
		return nil
	}
	if r.Policy.Leader {
		return fmt.Errorf("a leader has a text slot")
	}
	var err error
	Walk(r.Body, func(n Node) {
		switch n.(type) {
		case *OperatorsRule, *Recover, *Nest:
			err = fmt.Errorf("a rule with a text slot has %T", n)
		}
	})
	return err
}

func (v *verifier) actionExpr(t ActionExpr, scope []Slot) error {
	var err error
	texts := map[*SlotRef]bool{}
	WalkActionExpr(t, func(x ActionExpr) {
		if err != nil {
			return
		}
		if b, ok := x.(*Builtin); ok && b.Func == "text" && len(b.Args) == 1 {
			if s, ok := b.Args[0].(*SlotRef); ok {
				texts[s] = true
			}
		}
		if s, ok := x.(*SlotRef); ok {
			err = slotErr(scope, s.Slot, s.Name)
			if err == nil && scope[s.Slot].Text && !texts[s] {
				err = fmt.Errorf("text slot %s read other than as the argument of text", s.Name)
			}
		}
		if _, lambda := x.(*Lambda); v.m.Typed && !lambda && TypeOf(x) == nil {
			err = fmt.Errorf("action expression %s has no type", ActionExprString(x))
		}
	})
	return err
}

func (v *verifier) node(n Node, scope []Slot) error {
	if n == nil {
		return fmt.Errorf("nil node")
	}
	if s := n.Attrs().Shape; s.Elems && (!s.Tuple || s.Mode == SinglePass) {
		return fmt.Errorf("a value of elements of the shape %s is taken as one element", shapeString(s))
	}
	switch n := n.(type) {
	case *Lit:
		if n.Text != "" {
			if err := v.exp(n.Exp); err != nil {
				return fmt.Errorf("literal %q: %w", n.Text, err)
			}
		}
	case *ClassNode:
		if err := v.class(n.Class); err != nil {
			return err
		}
	case *Choice:
		for i, a := range n.Alts {
			if err := v.guard(a); err != nil {
				return fmt.Errorf("alternative %d: %w", i, err)
			}
		}
	case *Repeat:
		if n.Min < 0 || n.Max >= 0 && n.Max < n.Min {
			return fmt.Errorf("repetition bounds %d, %d", n.Min, n.Max)
		}
		if n.ScanSite != 0 {
			switch n.Body.(type) {
			case *ClassNode, *Any:
			default:
				return fmt.Errorf("scan site %d repeats more than one character", n.ScanSite)
			}
			if n.ScanSite < 0 || n.Max >= 0 || n.Scope != nil || n.Project != "" || n.Site != 0 {
				return fmt.Errorf("scan site %d with maximum %d, a scope, a projection or a skip-run site", n.ScanSite, n.Max)
			}
		}
		if n.FreshFrame && n.Scope == nil {
			return fmt.Errorf("repetition without a scope of its own marks its frames fresh")
		}
		if n.Scope != nil {
			if err := v.innerScope(n.Scope, n.FreshFrame); err != nil {
				return err
			}
			if err := v.scopeTuple(n.Body, n.Body.Attrs().Shape); err != nil {
				return err
			}
			return v.node(n.Body, n.Scope)
		}
	case *Look:
		if n.Neg {
			if err := v.valueFree(n.Body, "negative lookahead"); err != nil {
				return err
			}
		} else if n.Body.Attrs().Want && n.Body.Attrs().Eff.Set&EffCapture == 0 {
			return fmt.Errorf("lookahead without captures wants a value")
		}
	case *Call:
		return v.ruleRef(n.Rule)
	case *Nest:
		if err := v.ruleRef(n.Rule); err != nil {
			return err
		}
		if v.m.SCC[n.Rule] == v.m.SCC[v.rule.ID] {
			return fmt.Errorf("nest of %s in a rule of its component of the call graph", v.m.Rules[n.Rule].Name)
		}
		if slices.Contains(v.nests, v.m.SCC[n.Rule]) {
			return fmt.Errorf("nest of %s inside a nest of its component of the call graph", v.m.Rules[n.Rule].Name)
		}
		v.nests = append(v.nests, v.m.SCC[n.Rule])
		err := v.node(n.Body, v.m.Rules[n.Rule].Scope)
		v.nests = v.nests[:len(v.nests)-1]
		return err
	case *OperatorsRule:
		if n != v.rule.Body {
			return fmt.Errorf("operators rule inside the body")
		}
		if n.Skip != nil && n.Skip.FreshFrame {
			return fmt.Errorf("the skip line, which opens no frame, marks its frames fresh")
		}
		if n.Skip != nil && n.Skip.Span {
			return fmt.Errorf("the skip line is span-valued")
		}
		for _, l := range n.Operands {
			if l.Span {
				return fmt.Errorf("an operand line is span-valued")
			}
		}
		for _, o := range n.Ops {
			if l := o.Line; l.Span && (l.Want || len(l.Scope) > 0) {
				return fmt.Errorf("operator %d is span-valued but builds its value or has captures", o.ID)
			}
		}
		if err := checkOpTables(n); err != nil {
			return err
		}
		for _, l := range n.Lines() {
			if l.OpUnused && (!l.Span || l.Action == nil) {
				return fmt.Errorf("a line that is not span-valued or has no action leaves its operator unused")
			}
			if err := v.innerScope(l.Scope, l.FreshFrame); err != nil {
				return err
			}
			if err := v.node(l.Body, l.Scope); err != nil {
				return err
			}
			if err := v.actionExpr(l.Action, l.Scope); err != nil {
				return err
			}
		}
		for _, l := range n.Operands {
			if l.Action == nil {
				if err := v.scopeTuple(l.Body, l.Shape); err != nil {
					return err
				}
			}
		}
		for _, o := range n.Ops {
			if o.Level < 1 {
				return fmt.Errorf("operator %d at level %d", o.ID, o.Level)
			}
		}
		return nil
	case *Text:
		if err := v.valueFree(n.Body, "text"); err != nil {
			return err
		}
	case *Drop:
		if err := v.valueFree(n.Body, "drop"); err != nil {
			return err
		}
	case *Capture:
		if err := slotErr(scope, n.Slot, n.Name); err != nil {
			return err
		}
		if err := v.textCapture(n); err != nil {
			return err
		}
		if n.Text && n.Attrs().Want {
			return fmt.Errorf("text capture %s wants a value", n.Name)
		}
		if n.Text != scope[n.Slot].Text {
			return fmt.Errorf("capture %s with text %t sets a slot with text %t", n.Name, n.Text, scope[n.Slot].Text)
		}
	case *Pred:
		if err := v.actionExpr(n.Action, scope); err != nil {
			return err
		}
	case *BindNode:
		if err := v.actionExpr(n.Action, scope); err != nil {
			return err
		}
	case *Label:
		if err := v.exp(n.Exp); err != nil {
			return fmt.Errorf("label: %w", err)
		}
	case *Recover:
		if err := v.valueFree(n.Skip, "recovery skip"); err != nil {
			return err
		}
	case *Missing:
		if n.Lit == nil || n.Lit.Text == "" || n.Body == nil {
			return fmt.Errorf("missing without literal")
		}
	case *Stream:
		if !v.top[n] {
			return fmt.Errorf("stream not at the top of a rule body")
		}
	case *Scan:
		if n.Min < 0 || n.Max >= 0 && n.Max < n.Min {
			return fmt.Errorf("scan bounds %d, %d", n.Min, n.Max)
		}
		if n.Site < 0 || n.Site != 0 && n.Max >= 0 {
			return fmt.Errorf("scan site %d with maximum %d", n.Site, n.Max)
		}
		if n.Class != nil {
			if err := v.class(n.Class); err != nil {
				return err
			}
		}
		if n.Attrs().Want {
			return fmt.Errorf("scan wants a value")
		}
	case *ClassRun:
		if len(n.Classes) == 0 || n.Attrs().Want {
			return fmt.Errorf("class run of %d classes, want %v", len(n.Classes), n.Attrs().Want)
		}
		for _, c := range n.Classes {
			if err := v.class(c); err != nil {
				return err
			}
		}
	case *Terminal:
		if n.Attrs().Want {
			return fmt.Errorf("terminal wants a value")
		}
		if err := terminalBody(n.Body); err != nil {
			return err
		}
	}
	for _, c := range Children(n) {
		if err := v.node(c, scope); err != nil {
			return err
		}
	}
	return nil
}

// valueFree reports an error if n wants a value or writes a capture of its enclosing scope.
func (v *verifier) valueFree(n Node, where string) error {
	if n.Attrs().Want {
		return fmt.Errorf("the body of %s wants a value", where)
	}
	return noCapture(n, where)
}

// guard checks the guard of an alternative against the First of its body.
func (v *verifier) guard(a *Alt) error {
	if a.Trivia != nil {
		if a.Guard != nil {
			return fmt.Errorf("an alternative with a guard has a guard through trivia")
		}
		if !a.Trivia.Equal(TriviaGuardOf(v.m, a.Body)) {
			return fmt.Errorf("guard through trivia %s is not that of the alternative", TriviaGuardString(v.m, a.Trivia))
		}
	}
	if a.Guard == nil {
		if a.GuardedClass {
			return fmt.Errorf("guarded class without guard")
		}
		return nil
	}
	if f := a.Body.Attrs().First; f == nil || *f != *a.Guard {
		return fmt.Errorf("guard %s is not the first terminal of the alternative", v.FirstString(a.Guard))
	}
	if !a.Guard.Lit {
		if err := v.class(a.Guard.Class); err != nil {
			return err
		}
	}
	if err := v.exp(a.Guard.Exp); err != nil {
		return err
	}
	if a.GuardedClass {
		c, ok := a.Body.(*ClassNode)
		if s, isSeq := a.Body.(*Seq); isSeq && len(s.Items) > 0 {
			c, ok = s.Items[0].(*ClassNode)
		}
		if !ok || a.Guard.Depth != 0 || a.Guard.Lit || c.Class != a.Guard.Class {
			return fmt.Errorf("guarded class: alternative does not begin with class %s", v.FirstString(a.Guard))
		}
	}
	return nil
}

func (v *verifier) FirstString(f *First) string { return FirstString(v.m, f) }

// textCapture checks a text capture (Capture.Text): its body calls, without a level restriction, the
// value-free twin of the rule Of, whose value it builds, and it gathers no projection.
func (v *verifier) textCapture(n *Capture) error {
	if !n.Text {
		if n.Of != 0 {
			return fmt.Errorf("capture %s names rule %d but is no text capture", n.Name, n.Of)
		}
		return nil
	}
	c, ok := n.Body.(*Call)
	if !ok || n.Project != "" || c.Level != 0 {
		return fmt.Errorf("text capture %s does not call a rule", n.Name)
	}
	if n.Of < 0 || n.Of >= len(v.m.Rules) || v.m.Rules[n.Of] == nil || v.m.Rules[n.Of].Twin == nil || v.m.Rules[n.Of].Twin.ID != c.Rule {
		return fmt.Errorf("text capture %s: rule %d is not the twin of rule %d", n.Name, c.Rule, n.Of)
	}
	if f := v.m.Rules[n.Of].Finish; f.Kind != FinishScope || f.Shape.Elems || f.Shape.Tuple {
		return fmt.Errorf("text capture %s: the value of rule %d is not the node that its body makes", n.Name, n.Of)
	}
	return nil
}

// noCapture reports an error if n writes a capture of its enclosing scope.
func noCapture(n Node, where string) error {
	var found *Capture
	var walk func(Node)
	walk = func(n Node) {
		if n == nil || found != nil {
			return
		}
		switch n := n.(type) {
		case *Capture:
			found = n
			return
		case *Repeat:
			if n.Scope != nil {
				return
			}
		case *Nest, *OperatorsRule:
			return
		}
		for _, c := range Children(n) {
			walk(c)
		}
	}
	walk(n)
	if found != nil {
		return fmt.Errorf("capture %s inside %s", found.Name, where)
	}
	return nil
}

// terminalBody reports an error if n is not a terminal region: its forms, without guards.
func terminalBody(n Node) error {
	switch n := n.(type) {
	case *Lit, *ClassNode:
		return nil
	case *Look:
		if !n.Neg {
			return fmt.Errorf("terminal: positive lookahead")
		}
	case *Choice:
		for _, a := range n.Alts {
			if a.Guard != nil {
				return fmt.Errorf("terminal: guarded alternative")
			}
		}
	case *Seq, *Opt, *Text, *Drop:
	default:
		return fmt.Errorf("terminal: %s", strings.TrimPrefix(fmt.Sprintf("%T", n), "*core."))
	}
	for _, c := range Children(n) {
		if err := terminalBody(c); err != nil {
			return err
		}
	}
	return nil
}

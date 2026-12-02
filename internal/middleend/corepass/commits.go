package corepass

import (
	"fmt"
	"unicode/utf16"
	"unicode/utf8"

	"syntaxir.dev/sxir/internal/cancel"
	"syntaxir.dev/sxir/internal/ir/core"
)

// Commit sites.
//
// A parse from a reader may drop the input below a commit point: the end of an iteration of a
// repetition R that is a commit site, once R has reached its minimum. ComputeCommits finds the
// commit sites of a module by the conditions of spec/proofs/reader-input.md:
//
//   - Committed frames. The start rules' top calls are committed frames, and so is a call made at
//     a committed place of a committed frame. The rule of a committed frame is on no left-recursion
//     cycle, with or without token insertion, and is not an Operators Rule.
//   - Path. The path from a frame's body to a committed place goes through sequences, captures,
//     groups, discards, @error and @diagnostic labels, optionals, repetitions and choices only; a
//     lookahead, #atomic, #recover, #missing or an inlined call ends it.
//   - Safe rests. Below an optional or a repetition on the committed path, which spans the frames
//     of committed calls, every item after the path is a repetition with minimum 0, an optional, or a
//     capture or group of them, with no predicate or binding, that cannot fail; and every repetition
//     has no cut that can commit it. A rule with a committed call site below an optional or a
//     repetition, or called at a committed place of such a rule, is guarded: its body is analysed
//     as if it were inside an optional. The guarded rules are a fixpoint that over-approximates
//     them, which can only leave out commit sites.
//   - Minimum. The commit point of a repetition on the path with a minimum of 2 or more is tested
//     against its count (CommitSite.Guards, CommitCall.Guards).
//   - Choices. Every later alternative of a choice on the path is first-terminal and not nullable,
//     and the first characters of the taken alternative are disjoint from those of the later
//     alternatives' first terminals. The choice keeps the offsets that those terminals read
//     (CommitChoice).
//   - Texts. No predicate or action that runs after the commit point takes the text of a capture
//     made before it, unless the capture holds a string node.

// CommitRule is what the commit-site analysis reads of a rule beyond the module.
type CommitRule struct {
	// Typed reports that the rule declares a type: its value is not a string node.
	Typed bool
}

// Commits is the result of ComputeCommits.
type Commits struct {
	// Sites holds the commit sites.
	Sites map[*core.Repeat]CommitSite
	// Calls holds the committed call sites: the calls at committed places of rules that can run
	// in a committed frame.
	Calls map[*core.Call]CommitCall
	// Choices holds the choices on the committed paths that have an alternative after the taken one.
	Choices map[*core.Choice]CommitChoice
	// Refused holds, for every other repetition of the module, why it is not a commit site.
	Refused map[*core.Repeat]string
	// Frames reports, by rule ID, the rules that can run in a committed frame, and Guarded the ones
	// among them that are analysed as if inside an optional.
	Frames, Guarded []bool
}

// CommitSite is a commit site.
type CommitSite struct {
	// Guards are the repetitions with a minimum of 2 or more on the path from the frame's body to
	// the site, the site included, outermost first: an iteration end of the site is a commit point
	// only while each has reached its minimum count.
	Guards []*core.Repeat
}

// CommitCall is a committed call site.
type CommitCall struct {
	// Guards are the repetitions with a minimum of 2 or more on the path from the frame's body to
	// the call, outermost first: the call commits its frame only while each has reached its minimum.
	Guards []*core.Repeat
}

// CommitChoice is a choice on a committed path.
type CommitChoice struct {
	// KeepUTF8 and KeepUTF16 are the offsets from the choice's start that its later alternatives
	// read before they fail, in bytes and in UTF-16 units: the longest first terminal, a class or
	// any character counting as the longest encoding of a character.
	KeepUTF8, KeepUTF16 int
}

// ComputeCommits finds the commit sites of m with the facts f of m; rules[i] is what the analysis
// reads of rule i beyond m. A non-nil control polls for cancellation.
func ComputeCommits(m *core.Module, f *Facts, rules []CommitRule, control *cancel.Control) *Commits {
	c := &commits{m: m, f: f, rules: rules, control: control,
		frames: make([]bool, len(m.Rules)), guarded: make([]bool, len(m.Rules)),
		choice: map[choiceAlt]choiceVerdict{}, strings: map[int]bool{}}
	for _, id := range m.Starts {
		if c.frameOK(id) == "" {
			c.frames[id] = true
		}
	}
	for {
		frames, guarded := len(trueOf(c.frames)), len(trueOf(c.guarded))
		c.pass()
		if len(trueOf(c.frames)) == frames && len(trueOf(c.guarded)) == guarded {
			break
		}
	}
	for _, r := range m.Rules {
		if r == nil || c.frames[r.ID] {
			continue
		}
		why := c.frameOK(r.ID)
		if why == "" {
			why = "rule " + r.Name + " never runs in a committed frame"
		}
		c.refuse(r.Body, why)
	}
	c.out.Frames, c.out.Guarded = c.frames, c.guarded
	return c.out
}

func trueOf(xs []bool) []int {
	var out []int
	for i, x := range xs {
		if x {
			out = append(out, i)
		}
	}
	return out
}

type commits struct {
	m       *core.Module
	f       *Facts
	rules   []CommitRule
	control *cancel.Control
	frames  []bool
	guarded []bool
	out     *Commits
	// choice caches the verdict of condition 3 on a choice with one alternative taken.
	choice map[choiceAlt]choiceVerdict
	// first holds the first characters of each rule's body, once computed.
	first []charset
	// strings caches the rules whose value is a string node.
	strings map[int]bool
}

type choiceAlt struct {
	c *core.Choice
	i int
}

type choiceVerdict struct {
	why       string
	utf8, u16 int
}

// pathStep is a node on the path from a frame's body, with the item of a sequence or the
// alternative of a choice that the path takes.
type pathStep struct {
	n core.Node
	i int
}

// commitPath is the path from a frame's body to the node being walked.
type commitPath struct {
	rule  *core.Rule
	steps []pathStep
	// underQ reports an optional or a repetition above the node, in this frame or, for a guarded
	// rule, in a frame above.
	underQ bool
	guards []*core.Repeat
}

func (p commitPath) push(n core.Node, i int) commitPath {
	p.steps = append(p.steps[:len(p.steps):len(p.steps)], pathStep{n, i})
	return p
}

// pass walks the body of every rule that can run in a committed frame, from scratch, adding the
// rules that its committed calls reach.
func (c *commits) pass() {
	c.out = &Commits{Sites: map[*core.Repeat]CommitSite{}, Calls: map[*core.Call]CommitCall{},
		Choices: map[*core.Choice]CommitChoice{}, Refused: map[*core.Repeat]string{}}
	for _, r := range c.m.Rules {
		if r == nil || !c.frames[r.ID] {
			continue
		}
		c.control.Poll()
		c.walk(r.Body, commitPath{rule: r, underQ: c.guarded[r.ID]})
	}
}

// frameOK returns why rule id cannot run in a committed frame, or "".
func (c *commits) frameOK(id int) string {
	r := c.m.Rules[id]
	switch {
	case c.f.Rules[id].Cycle != 0 || c.f.Rules[id].CycleIns != 0:
		return "rule " + r.Name + " is on a left-recursion cycle"
	}
	if _, ok := r.Body.(*core.OperatorsRule); ok {
		return "rule " + r.Name + " is an Operators Rule"
	}
	return ""
}

func (c *commits) walk(n core.Node, p commitPath) {
	switch n := n.(type) {
	case *core.Seq:
		safe := len(n.Items)
		for safe > 0 && c.safeRest(n.Items[safe-1]) {
			safe--
		}
		for i, it := range n.Items {
			if p.underQ && i+1 < safe {
				c.refuse(it, "condition 2: an item after it can fail, under an optional or a repetition")
				continue
			}
			c.walk(it, p.push(n, i))
		}
	case *core.Capture:
		c.walk(n.Body, p.push(n, 0))
	case *core.Drop:
		c.walk(n.Body, p.push(n, 0))
	case *core.Label:
		c.walk(n.Body, p.push(n, 0))
	case *core.Stream:
		c.walk(n.Repeat, p.push(n, 0))
	case *core.Opt:
		q := p.push(n, 0)
		q.underQ = true
		c.walk(n.Body, q)
	case *core.Repeat:
		if p.underQ && c.f.LooseCut(n.Body) {
			c.refuse(n, "condition 2: its element has a cut that can fail it, under an optional or a repetition")
			return
		}
		c.site(n, p)
		q := p.push(n, 0)
		q.underQ = true
		if n.Min >= 2 {
			q.guards = append(q.guards[:len(q.guards):len(q.guards)], n)
		}
		c.walk(n.Body, q)
	case *core.Choice:
		for i, a := range n.Alts {
			if v := c.choiceAt(n, i); v.why != "" {
				c.refuse(a.Body, v.why)
				continue
			}
			c.walk(a.Body, p.push(n, i))
		}
	case *core.Call:
		c.call(n, p)
	case *core.Look:
		c.refuse(n, "condition 2: inside a lookahead")
	case *core.Text:
		c.refuse(n, "condition 2: inside #atomic or a string node")
	case *core.Recover:
		c.refuse(n, "condition 2: inside #recover")
	default:
		c.refuse(n, "condition 2: not on a committed path")
	}
}

// refuse records why for every repetition in n that has no verdict yet.
func (c *commits) refuse(n core.Node, why string) {
	core.Walk(n, func(x core.Node) {
		if r, ok := x.(*core.Repeat); ok {
			if _, done := c.out.Sites[r]; !done && c.out.Refused[r] == "" {
				c.out.Refused[r] = why
			}
		}
	})
}

// site decides whether the repetition r at a committed place is a commit site.
func (c *commits) site(r *core.Repeat, p commitPath) {
	if why := c.reads(p, r); why != "" {
		c.out.Refused[r] = why
		return
	}
	guards := p.guards
	if r.Min >= 2 {
		guards = append(guards[:len(guards):len(guards)], r)
	}
	c.out.Sites[r] = CommitSite{Guards: guards}
	c.keep(p)
}

// call decides whether the call n at a committed place commits its frame.
func (c *commits) call(n *core.Call, p commitPath) {
	if n.Level != 0 || c.frameOK(n.Rule) != "" || c.reads(p, n) != "" {
		return
	}
	c.out.Calls[n] = CommitCall{Guards: p.guards}
	c.frames[n.Rule] = true
	if p.underQ {
		c.guarded[n.Rule] = true
	}
	c.keep(p)
}

// keep records the choices on p that have an alternative after the taken one.
func (c *commits) keep(p commitPath) {
	for _, s := range p.steps {
		ch, ok := s.n.(*core.Choice)
		if !ok || s.i+1 == len(ch.Alts) {
			continue
		}
		v := c.choiceAt(ch, s.i)
		k := c.out.Choices[ch]
		k.KeepUTF8, k.KeepUTF16 = max(k.KeepUTF8, v.utf8), max(k.KeepUTF16, v.u16)
		c.out.Choices[ch] = k
	}
}

// safeRest reports an item after the path that cannot fail under an optional or a repetition: a
// repetition with minimum 0, an optional, or a capture or group of them, with no predicate and no
// binding, that the facts prove always succeeds.
func (c *commits) safeRest(n core.Node) bool {
	var shape func(core.Node) bool
	shape = func(n core.Node) bool {
		switch n := n.(type) {
		case *core.Repeat:
			return n.Min == 0
		case *core.Opt:
			return true
		case *core.Capture:
			return shape(n.Body)
		case *core.Seq:
			for _, it := range n.Items {
				if !shape(it) {
					return false
				}
			}
			return true
		}
		return false
	}
	if !shape(n) || !c.f.Succeeds(n) {
		return false
	}
	acts := false
	core.Walk(n, func(x core.Node) {
		switch x.(type) {
		case *core.Pred, *core.BindNode:
			acts = true
		}
	})
	return !acts
}

// choiceAt decides condition 3 for the choice ch with alternative i taken.
func (c *commits) choiceAt(ch *core.Choice, i int) choiceVerdict {
	key := choiceAlt{ch, i}
	if v, ok := c.choice[key]; ok {
		return v
	}
	var v choiceVerdict
	var later charset
	for j := i + 1; j < len(ch.Alts); j++ {
		body := ch.Alts[j].Body
		set, n8, n16, ok := c.firstTerminal(body, map[int]bool{})
		switch {
		case !ok:
			v.why = fmt.Sprintf("condition 3: alternative %d of a choice above it is not first-terminal", j+1)
		case c.f.Nullable(body) || c.f.NullableIns(body):
			v.why = fmt.Sprintf("condition 3: alternative %d of a choice above it is nullable", j+1)
		}
		if v.why != "" {
			break
		}
		later = later.union(set)
		v.utf8, v.u16 = max(v.utf8, n8), max(v.u16, n16)
	}
	if v.why == "" && c.firstChars(ch.Alts[i].Body).intersects(later) {
		v.why = fmt.Sprintf("condition 3: alternative %d of a choice above it can begin with a character that a later alternative begins with", i+1)
	}
	if v.why != "" {
		v.utf8, v.u16 = 0, 0
	}
	c.choice[key] = v
	return v
}

// firstTerminal returns the characters that the first terminals of n match and the longest of
// them in bytes and UTF-16 units, if n is first-terminal: each way from its start to a terminal
// goes through calls, captures, discards, labels, first items of sequences and choices only.
func (c *commits) firstTerminal(n core.Node, seen map[int]bool) (charset, int, int, bool) {
	switch n := n.(type) {
	case *core.Lit:
		if n.Text == "" {
			return nil, 0, 0, false
		}
		return litChars(n.Text, n.Fold), len(n.Text), len(utf16.Encode([]rune(n.Text))), true
	case *core.ClassNode:
		return classChars(n.Class), utf8.UTFMax, 2, true
	case *core.Any:
		return allChars, utf8.UTFMax, 2, true
	case *core.Seq:
		if len(n.Items) == 0 {
			return nil, 0, 0, false
		}
		return c.firstTerminal(n.Items[0], seen)
	case *core.Choice:
		var set charset
		n8, n16 := 0, 0
		for _, a := range n.Alts {
			s, a8, a16, ok := c.firstTerminal(a.Body, seen)
			if !ok {
				return nil, 0, 0, false
			}
			set, n8, n16 = set.union(s), max(n8, a8), max(n16, a16)
		}
		return set, n8, n16, len(n.Alts) > 0
	case *core.Capture:
		return c.firstTerminal(n.Body, seen)
	case *core.Drop:
		return c.firstTerminal(n.Body, seen)
	case *core.Label:
		return c.firstTerminal(n.Body, seen)
	case *core.Call:
		r := c.m.Rules[n.Rule]
		if _, ok := r.Body.(*core.OperatorsRule); ok || seen[n.Rule] {
			return nil, 0, 0, false
		}
		seen[n.Rule] = true
		defer delete(seen, n.Rule)
		return c.firstTerminal(r.Body, seen)
	}
	return nil, 0, 0, false
}

// firstChars over-approximates the characters that n can consume at its start: predicates are
// ignored, a #missing literal counts as nullable, and a nullable item lets in the characters of
// the item after it.
func (c *commits) firstChars(n core.Node) charset {
	if c.first == nil {
		c.first = make([]charset, len(c.m.Rules))
		for changed := true; changed; {
			c.control.Poll()
			changed = false
			for _, r := range c.m.Rules {
				if r == nil {
					continue
				}
				s := c.firstOf(r.Body)
				if len(s) != len(c.first[r.ID]) || s.intersects(c.first[r.ID].complement()) {
					c.first[r.ID], changed = s, true
				}
			}
		}
	}
	return c.firstOf(n)
}

func (c *commits) firstOf(n core.Node) charset {
	switch n := n.(type) {
	case *core.Lit:
		return litChars(n.Text, n.Fold)
	case *core.ClassNode:
		return classChars(n.Class)
	case *core.Any:
		return allChars
	case *core.Seq:
		var s charset
		for _, it := range n.Items {
			s = s.union(c.firstOf(it))
			if !c.f.NullableIns(it) {
				break
			}
		}
		return s
	case *core.Choice:
		var s charset
		for _, a := range n.Alts {
			s = s.union(c.firstOf(a.Body))
		}
		return s
	case *core.Repeat:
		if n.Max == 0 {
			return nil
		}
		return c.firstOf(n.Body)
	case *core.Recover:
		return c.firstOf(n.Body).union(c.firstOf(n.Skip))
	case *core.Call:
		return c.first[n.Rule]
	case *core.Nest:
		return c.first[n.Rule].union(c.firstOf(n.Body))
	case *core.Stream:
		return c.firstOf(n.Repeat)
	case *core.Scan:
		if n.Class == nil {
			return allChars
		}
		return classChars(n.Class)
	case *core.ClassRun:
		return classChars(n.Classes[0])
	case *core.OperatorsRule:
		return allChars
	case *core.Look, *core.Anchor, *core.Pred, *core.BindNode, *core.Cut, *core.Succeed, *core.FailNode:
		return nil
	}
	var s charset
	for _, x := range core.Children(n) {
		s = s.union(c.firstOf(x))
	}
	return s
}

// scopeKey names a scope of captures: a rule's (nil) or the element scope of a repetition.
type scopeKey = *core.Repeat

type slotKey struct {
	scope scopeKey
	slot  int
}

type lateExpr struct {
	scope scopeKey
	expr  core.ActionExpr
}

// reads returns why a predicate or action that runs after the place at the end of p (a
// repetition or a call) takes the text of a capture made before it, or "".
func (c *commits) reads(p commitPath, place core.Node) string {
	early := map[slotKey]bool{}
	var late []lateExpr
	var scope scopeKey
	captures := func(n core.Node) {
		c.scopeNodes(n, func(x core.Node) {
			if cp, ok := x.(*core.Capture); ok {
				early[slotKey{scope, cp.Slot}] = true
			}
		})
	}
	actions := func(n core.Node) {
		c.scopeNodes(n, func(x core.Node) {
			switch x := x.(type) {
			case *core.Pred:
				late = append(late, lateExpr{scope, x.Action})
			case *core.BindNode:
				late = append(late, lateExpr{scope, x.Action})
			}
		})
	}
	for _, s := range p.steps {
		switch n := s.n.(type) {
		case *core.Seq:
			for _, it := range n.Items[:s.i] {
				captures(it)
			}
			for _, it := range n.Items[s.i+1:] {
				actions(it)
			}
		case *core.Choice:
			for _, a := range n.Alts[:s.i] {
				captures(a.Body)
			}
		case *core.Capture:
			early[slotKey{scope, n.Slot}] = true
		case *core.Repeat:
			if n.Scope != nil {
				scope = n
			} else {
				captures(n.Body)
				actions(n.Body)
			}
		}
	}
	if r, ok := place.(*core.Repeat); ok && r.Scope == nil {
		captures(r.Body)
		actions(r.Body)
	}
	if p.rule.Finish.Action != nil {
		late = append(late, lateExpr{nil, p.rule.Finish.Action})
	}
	for _, l := range late {
		if why := c.lateText(l, early, p.rule); why != "" {
			return why
		}
	}
	return ""
}

// scopeNodes calls f for each node of n in the scope n is in: it does not enter calls, nor the
// elements of repetitions with a scope of their own.
func (c *commits) scopeNodes(n core.Node, f func(core.Node)) {
	if n == nil {
		return
	}
	f(n)
	if r, ok := n.(*core.Repeat); ok && r.Scope != nil {
		return
	}
	for _, x := range core.Children(n) {
		c.scopeNodes(x, f)
	}
}

// lateText returns why the late expression l takes the text of an early capture that is not a
// string node, or "".
func (c *commits) lateText(l lateExpr, early map[slotKey]bool, r *core.Rule) string {
	why := ""
	core.WalkActionExpr(l.expr, func(x core.ActionExpr) {
		b, ok := x.(*core.Builtin)
		if !ok || b.Func != "text" || why != "" {
			return
		}
		refs, param := slotRefs(b)
		if param {
			refs, _ = slotRefs(l.expr)
		}
		for _, ref := range refs {
			if early[slotKey{l.scope, ref.Slot}] && !c.stringSlot(l.scope, ref.Slot, r) {
				why = fmt.Sprintf("condition 4: %s after it takes the text of capture %s, made before it", core.ActionExprString(b), ref.Name)
				return
			}
		}
	})
	return why
}

// slotRefs returns the slot reads in t, and whether t reads a lambda parameter.
func slotRefs(t core.ActionExpr) ([]*core.SlotRef, bool) {
	var refs []*core.SlotRef
	param := false
	core.WalkActionExpr(t, func(x core.ActionExpr) {
		switch x := x.(type) {
		case *core.SlotRef:
			refs = append(refs, x)
		case *core.Local:
			param = param || x.Kind == core.LocalParam
		}
	})
	return refs, param
}

// stringSlot reports that every capture of slot in scope holds a string node.
func (c *commits) stringSlot(scope scopeKey, slot int, r *core.Rule) bool {
	var region core.Node = r.Body
	if scope != nil {
		region = scope.Body
	}
	all, found := true, false
	c.scopeNodes(region, func(x core.Node) {
		if cp, ok := x.(*core.Capture); ok && cp.Slot == slot {
			found = true
			all = all && c.stringNode(cp.Body, map[int]bool{})
		}
	})
	return found && all
}

// stringNode reports that the value of n is always a string node: a literal, a class, any
// character, #atomic, a label of one, or a call of a rule without an action or a declared type
// whose body is one.
func (c *commits) stringNode(n core.Node, seen map[int]bool) bool {
	switch n := n.(type) {
	case *core.Lit, *core.ClassNode, *core.Any, *core.Text:
		return true
	case *core.Label:
		return c.stringNode(n.Body, seen)
	case *core.Call:
		r := c.m.Rules[n.Rule]
		if n.Level != 0 || seen[n.Rule] || r.Finish.Kind == core.FinishAction || n.Rule < len(c.rules) && c.rules[n.Rule].Typed {
			return false
		}
		if v, ok := c.strings[n.Rule]; ok {
			return v
		}
		seen[n.Rule] = true
		v := c.stringNode(r.Body, seen)
		c.strings[n.Rule] = v
		return v
	}
	return false
}

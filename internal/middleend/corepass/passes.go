package corepass

import "syntaxir.dev/sxir/internal/ir/core"

// Passes rewrite Core IR. Each states its precondition, reads the attributes of the nodes, which
// core.Analyze computes, and keeps them current, so that core.CheckAttributes and core.Verify hold
// after it if they held before.

// MinTerminalLeaves is the smallest number of literals and classes for which TerminalRegions finds a
// terminal region in an expression with a choice. Smaller ones stay as they are, which costs less
// to run than an interpreter's calls.
const MinTerminalLeaves = 16

// TerminalLeaves returns the number of literals and classes of n, and whether n is a terminal
// form (literals, classes, sequences, choices, options, negative lookaheads, Text and Drop)
// containing a choice. It returns ok false for any other expression.
func TerminalLeaves(n core.Node) (leaves int, choice, ok bool) {
	switch n := n.(type) {
	case *core.Lit:
		if n.Fold {
			// Terminal programs compare exact literals only, so a case-insensitive literal is
			// not a terminal leaf, as in the generator's own count.
			return 0, false, false
		}
		return 1, false, true
	case *core.ClassNode:
		return 1, false, true
	case *core.Seq:
		for _, it := range n.Items {
			k, c, ok := TerminalLeaves(it)
			if !ok {
				return 0, false, false
			}
			leaves, choice = leaves+k, choice || c
		}
		return leaves, choice, true
	case *core.Choice:
		for _, a := range n.Alts {
			k, _, ok := TerminalLeaves(a.Body)
			if !ok {
				return 0, false, false
			}
			leaves += k
		}
		return leaves, true, true
	case *core.Opt:
		return TerminalLeaves(n.Body)
	case *core.Look:
		if n.Neg {
			return TerminalLeaves(n.Body)
		}
	case *core.Drop:
		return TerminalLeaves(n.Body)
	case *core.Text:
		return TerminalLeaves(n.Body)
	}
	return 0, false, false
}

// TerminalRegions returns the roots of the terminal regions of the rule r: each outermost value-free
// expression of its body that is a terminal form with a choice and at least MinTerminalLeaves literals
// and classes, and that is in a value-free context: a lookahead or a discarded expression where the
// expression around it builds a value is not one, though its body may be. The analysis knows no
// target: the Flow pass terminals (internal/middleend/flowpass) decides where a target runs a region
// as one program (skipTerminal), which consumes the same input and records the same expectations as
// the expression, and charges the steps of the expression's entry only. Precondition: Want is set.
func TerminalRegions(r *core.Rule) map[core.Node]bool {
	out := map[core.Node]bool{}
	if r != nil {
		terminalRegions(r.Body, r.Want, out)
	}
	return out
}

// terminalRegions adds the regions of n, whose context builds a value if build, to out.
func terminalRegions(n core.Node, build bool, out map[core.Node]bool) {
	if n == nil {
		return
	}
	if !build && !n.Attrs().Want {
		if k, choice, ok := TerminalLeaves(n); ok && choice && k >= MinTerminalLeaves {
			out[n] = true
			return
		}
	}
	// The context of a child: the value of a lookahead's or a discarded expression's body is
	// never used, and a captured body always builds; otherwise a body builds where it is wanted.
	want := func(x core.Node) bool { return x.Attrs().Want }
	switch x := n.(type) {
	case *core.Seq:
		for _, it := range x.Items {
			terminalRegions(it, x.Attrs().Want, out)
		}
	case *core.Choice:
		for _, a := range x.Alts {
			terminalRegions(a.Body, x.Attrs().Want, out)
		}
	case *core.Opt:
		terminalRegions(x.Body, x.Attrs().Want, out)
	case *core.Repeat:
		terminalRegions(x.Body, want(x.Body), out)
	case *core.Stream:
		// The element of a #stream repetition is the repetition's body, as in any repetition.
		terminalRegions(x.Repeat.Body, want(x.Repeat.Body), out)
	case *core.Look:
		terminalRegions(x.Body, want(x.Body), out)
	case *core.Nest:
		terminalRegions(x.Body, want(x.Body), out)
	case *core.Text:
		terminalRegions(x.Body, false, out)
	case *core.Drop:
		terminalRegions(x.Body, false, out)
	case *core.Capture:
		terminalRegions(x.Body, true, out)
	case *core.Label:
		terminalRegions(x.Body, x.Attrs().Want, out)
	case *core.Recover:
		terminalRegions(x.Body, want(x.Body), out)
		terminalRegions(x.Skip, false, out)
	case *core.OperatorsRule:
		for _, l := range x.Lines() {
			terminalRegions(l.Body, want(l.Body), out)
		}
	}
}

// setGuards sets the guard of every alternative of a choice that has a first terminal (Attrs.First)
// to it: the alternative is skipped when the next character cannot start it. An alternative with a
// guard that is a class, or a sequence whose first item is one, is marked GuardedClass: the guard's
// test of the class is the class's own, so a target may let the class only consume the character the
// guard read (the Flow pass guarded-classes). Precondition: the attributes are current. setGuards adds
// and replaces no node, so they stay current. It returns the number of alternatives that got a guard.
func setGuards(m *core.Module) int {
	n := 0
	for _, r := range m.Rules {
		m.Control.Poll()
		if r != nil {
			n += guards(r.Body)
		}
	}
	return n
}

func guards(n core.Node) int {
	guarded := 0
	switch x := n.(type) {
	case *core.OperatorsRule:
		for _, l := range x.Lines() {
			guarded += guards(l.Body)
		}
		return guarded
	case *core.Choice:
		for _, a := range x.Alts {
			// The guards of one terminal reached through calls (First.Chain); the pass first-sets
			// guards the other alternatives whose outcome is a failure.
			a.Guard = nil
			if f := a.Body.Attrs().First; f != nil && f.Chain {
				a.Guard = f
			}
			a.GuardedClass = a.Guard != nil && leadingClassNode(a.Body) != nil
			if a.Guard != nil {
				guarded++
			}
		}
	}
	for _, c := range core.Children(n) {
		guarded += guards(c)
	}
	return guarded
}

// setTriviaGuards sets the guard through trivia (core.Alt.Trivia) of every alternative of a choice
// that has no guard and whose way to its first terminal ends in the call of a scan rule
// (core.TriviaGuardOf). Precondition: the attributes are current; it adds and replaces no node, so
// they stay current. It returns the number of alternatives that got one.
func setTriviaGuards(m *core.Module) int {
	n := 0
	for _, r := range m.Rules {
		m.Control.Poll()
		if r == nil {
			continue
		}
		var walk func(core.Node)
		walk = func(x core.Node) {
			switch c := x.(type) {
			case *core.OperatorsRule:
				for _, l := range c.Lines() {
					walk(l.Body)
				}
				return
			case *core.Choice:
				for _, a := range c.Alts {
					if a.Guard == nil {
						a.Trivia = core.TriviaGuardOf(m, a.Body)
						if a.Trivia != nil {
							n++
						}
					}
				}
			}
			for _, k := range core.Children(x) {
				walk(k)
			}
		}
		walk(r.Body)
	}
	return n
}

// setFirstSets gives its guard, the First of its body, to every alternative of a choice whose outcome
// is a failure with a first set (core.First) and that has neither a guard nor a guard through trivia,
// in the order of the rules and, in a rule, of the alternatives as a walk of its body meets them,
// the alternatives inside the bodies of the lines of an Operators Rule included. allow decides each
// alternative: one it refuses keeps no guard. Precondition: the attributes are current; it adds and
// replaces no node, so they stay current. It returns the number of alternatives that got a guard.
func setFirstSets(m *core.Module, allow func(*core.Alt) bool) int {
	n := 0
	for _, r := range m.Rules {
		m.Control.Poll()
		if r == nil {
			continue
		}
		var walk func(core.Node)
		walk = func(x core.Node) {
			switch c := x.(type) {
			case *core.OperatorsRule:
				for _, l := range c.Lines() {
					walk(l.Body)
				}
				return
			case *core.Choice:
				for _, a := range c.Alts {
					if f := a.Body.Attrs().First; f != nil && a.Guard == nil && a.Trivia == nil && allow(a) {
						a.Guard = f
						a.GuardedClass = f.Chain && leadingClassNode(a.Body) != nil
						n++
					}
				}
			}
			for _, k := range core.Children(x) {
				walk(k)
			}
		}
		walk(r.Body)
	}
	return n
}

// setLineGuards gives its guard, the First of its body, to every operand line and operator line of an
// Operators Rule whose body's outcome is a failure with a first set (core.First), in the order of the
// rules and, in an Operators Rule, of its lines: the operand lines, then the operator lines by
// declaration. The skip line, whose body is the trivia of the rule, has none. allow decides each
// line: one it refuses keeps no guard. Precondition: the attributes are current; it adds and replaces
// no node, so they stay current. It returns the number of lines that got a guard.
func setLineGuards(m *core.Module, allow func(*core.OpLine) bool) int {
	n := 0
	for _, r := range m.Rules {
		m.Control.Poll()
		if r == nil {
			continue
		}
		var walk func(core.Node)
		walk = func(x core.Node) {
			if o, ok := x.(*core.OperatorsRule); ok {
				for _, l := range o.Lines() {
					if l != o.Skip {
						if f := l.Body.Attrs().First; f != nil && allow(l) {
							l.Guard = f
							n++
						}
					}
					walk(l.Body)
				}
				return
			}
			for _, k := range core.Children(x) {
				walk(k)
			}
		}
		walk(r.Body)
	}
	return n
}

// leadingClassNode returns the class that n is, or that begins the sequence n.
func leadingClassNode(n core.Node) *core.ClassNode {
	if s, ok := n.(*core.Seq); ok && len(s.Items) > 0 {
		n = s.Items[0]
	}
	c, _ := n.(*core.ClassNode)
	return c
}

// introduceScans replaces every value-free repetition of a class or of any character by a Scan,
// except a skip-run site, which records its walks as any repetition does. A Stream that delivers no
// elements (no EffCommit: its rule is not a start rule) is only its repetition, so it is replaced
// as that repetition is; a Stream that may deliver elements keeps its repetition. A Scan of a scan
// site keeps its number. Precondition: the attributes are current. A Scan takes the attributes of
// the repetition it replaces, which are those that core.Analyze computes for the Scan, so they stay
// current.
func introduceScans(m *core.Module) {
	for _, r := range m.Rules {
		m.Control.Poll()
		if r == nil {
			continue
		}
		r.Body = core.Rewrite(r.Body, func(n core.Node) core.Node {
			switch x := n.(type) {
			case *core.Repeat:
				if s := scanOf(x); s != nil {
					return s
				}
			case *core.Stream:
				if x.Attrs().Eff.Set&core.EffCommit == 0 {
					if s := scanOf(x.Repeat); s != nil {
						return s
					}
				}
			}
			return n
		})
	}
}

// scanOf returns the Scan that replaces rep, or nil if rep is not a value-free repetition of a class
// or of any character, or is a skip-run site.
func scanOf(rep *core.Repeat) *core.Scan {
	if rep.Attrs().Want || rep.Project != "" || rep.Scope != nil || rep.Site != 0 {
		return nil
	}
	switch body := rep.Body.(type) {
	case *core.ClassNode:
		return scanWith(rep, &core.Scan{Class: body.Class, Min: rep.Min, Max: rep.Max, Site: rep.ScanSite})
	case *core.Any:
		return scanWith(rep, &core.Scan{Min: rep.Min, Max: rep.Max, Site: rep.ScanSite})
	}
	return nil
}

// scanWith gives s the attributes of the repetition rep that it replaces and returns it.
func scanWith(rep *core.Repeat, s *core.Scan) *core.Scan {
	*s.Attrs() = *rep.Attrs()
	return s
}

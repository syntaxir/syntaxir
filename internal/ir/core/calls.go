package core

// callSites are the calls of a rule in the bodies of the rules of a module: their number, and, where it
// is one, the rule whose body makes it and the call, or nil for an inlined one (Nest).
type callSites struct {
	n      int
	caller int
	call   *Call
}

// callSites returns the call sites of each rule of m, by its ID. A call of the value-free twin of a
// rule is a call of the twin, a rule of its own.
func (m *Module) callSites() []callSites {
	sites := make([]callSites, len(m.Rules))
	add := func(rule, caller int, c *Call) {
		if rule < len(sites) {
			sites[rule] = callSites{n: sites[rule].n + 1, caller: caller, call: c}
		}
	}
	for _, r := range m.Rules {
		if r == nil {
			continue
		}
		Walk(r.Body, func(n Node) {
			switch c := n.(type) {
			case *Call:
				add(c.Rule, r.ID, c)
			case *Nest:
				add(c.Rule, r.ID, nil)
			}
		})
	}
	return sites
}

// InPlaceShapes returns the rules of m that a function can evaluate in place of their call, each with
// the rule whose body makes the call. Such a rule R
//
//   - is called from one place, a call without a binding level, so that its body is evaluated in place in
//     one function besides its own;
//   - is no start rule, whose own function a parse enters;
//   - is not memoized in an ordinary parse, is no leader and reads no variables, so that a call of R only
//     counts its unit, takes its nesting level and evaluates its body;
//   - binds no variable and can append no recovered error, so that a failure of R restores nothing but
//     the position and the captures, which are R's own;
//   - is no Operators Rule, and its body has no #recover, inlined call or #stream repetition.
//
// The attributes of m must be current (Analyze): the shape reads the effects of the bodies.
func (m *Module) InPlaceShapes() map[int]int {
	start := map[int]bool{}
	for _, id := range m.Starts {
		start[id] = true
	}
	shapes := map[int]int{}
	for id, s := range m.callSites() {
		r := m.Rules[id]
		if r == nil || s.n != 1 || s.call == nil || s.call.Level != 0 || start[id] {
			continue
		}
		p := r.Policy
		if p.Leader || p.Memo && !p.Transient || len(p.Vars) > 0 || r.Body.Attrs().Eff.Set&(EffBind|EffRecover) != 0 {
			continue
		}
		ok := true
		Walk(r.Body, func(n Node) {
			switch n.(type) {
			case *OperatorsRule, *Recover, *Nest, *Stream:
				ok = false
			}
		})
		if ok {
			shapes[id] = s.caller
		}
	}
	return shapes
}

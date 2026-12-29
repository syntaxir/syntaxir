package core

import (
	"fmt"
	"slices"
	"strings"
)

// DirectLists are the lists of the actions of a rule that a target may build without a copy of their
// elements (design record 101, Direct List Building). They are facts of the rule: a pass records
// them, and the lowering of an artifact decides whether it uses them. An artifact that serves
// Documents uses none. The zero value records none.
type DirectLists struct {
	// Held holds the stack-held slots of the rule's scope, in increasing order (HeldSlots).
	Held []int
	// Same holds the calls concat(x) of the rule's actions whose value is x itself when x has elements,
	// in the order of SameLists.
	Same []*Builtin
	// Shared holds the calls concat(x) of the rule's actions whose list can have the elements of x without a
	// copy of them, in the order of SharedLists.
	Shared []*Builtin
}

// IsZero reports whether d records nothing.
func (d DirectLists) IsZero() bool {
	return len(d.Held) == 0 && len(d.Same) == 0 && len(d.Shared) == 0
}

// HeldSlots returns the stack-held slots of the scope of the rule r, in increasing order. The loop of
// the repetition that a stack-held slot captures may leave its elements on the working stack, where
// they stay until the rule ends, and the slot may hold their place instead of their list. A slot is
// stack-held when
//
//  1. the rule ends with an action and is no Operators Rule;
//  2. the action reads the slot once, outside every lambda, as the list of a map, which only reads the
//     elements in order (heldReads);
//  3. no predicate and no binding of the body reads the slot;
//  4. the body of every capture of the slot is a repetition that delivers no stream elements, and
//     nothing wants the value of the capture;
//  5. no path through the body makes two captures of the slot: the slot has one place, and undoing the
//     second capture would have to bring back the first;
//  6. no capture of the slot is in another capture, a repetition or a lookahead: a captured sequence
//     attaches the captures made inside it to its value.
func HeldSlots(r *Rule) []int {
	if r.Finish.Kind != FinishAction || r.Finish.Action == nil {
		return nil
	}
	if _, ok := r.Body.(*OperatorsRule); ok {
		return nil
	}
	candidates := heldReads(r.Finish.Action)
	if len(candidates) == 0 {
		return nil
	}
	reads := map[int]int{}
	count := func(t ActionExpr) {
		WalkActionExpr(t, func(x ActionExpr) {
			if s, ok := x.(*SlotRef); ok {
				reads[s.Slot]++
			}
		})
	}
	scopeExprs(r.Body, count)
	count(r.Finish.Action)
	var held []int
	for slot := range candidates {
		if n, ok := heldCaptures(r.Body, slot); reads[slot] == 1 && ok && n == 1 {
			held = append(held, slot)
		}
	}
	slices.Sort(held)
	return held
}

// HeldRepeats returns the repetitions of the body of the rule r whose loop leaves its elements on the
// working stack in a lowering that uses the direct lists of r: the bodies of the captures of its
// recorded stack-held slots (DirectLists.Held) whose value is the list of the repetition. A scan site
// is none of them: its walk ends with a list that the records of the site share.
func HeldRepeats(r *Rule) map[*Repeat]bool {
	if len(r.Direct.Held) == 0 {
		return nil
	}
	held := map[*Repeat]bool{}
	var visit func(n Node)
	visit = func(n Node) {
		switch x := n.(type) {
		case nil, *Nest:
			return
		case *Repeat:
			if x.Scope != nil {
				return
			}
		case *Capture:
			if rep, ok := x.Body.(*Repeat); ok && slices.Contains(r.Direct.Held, x.Slot) && rep.ScanSite == 0 {
				if sh := rep.Attrs().Shape; sh.Mode == SinglePass && !sh.Elems {
					held[rep] = true
				}
				return
			}
		}
		eachChild(n, visit)
	}
	visit(r.Body)
	return held
}

// HoldsList reports whether n contains one of the repetitions held (HeldRepeats): a backtracking point
// around n then drops the list that n held before it failed.
func HoldsList(n Node, held map[*Repeat]bool) bool {
	if len(held) == 0 {
		return false
	}
	found := false
	Walk(n, func(n Node) {
		if r, ok := n.(*Repeat); ok && held[r] {
			found = true
		}
	})
	return found
}

// heldReads returns the slots that the action t reads, outside every lambda, where a stack-held slot
// may be read: as the list of a map.
func heldReads(t ActionExpr) map[int]bool {
	slots := map[int]bool{}
	walkOutsideLambdas(t, func(x ActionExpr) {
		if b, ok := x.(*Builtin); ok && b.Func == "map" {
			if s, ok := b.Args[0].(*SlotRef); ok {
				slots[s.Slot] = true
			}
		}
	})
	return slots
}

// walkOutsideLambdas calls f for t and its subexpressions in preorder, except those in the body of a
// lambda.
func walkOutsideLambdas(t ActionExpr, f func(ActionExpr)) {
	if _, ok := t.(*Lambda); ok || t == nil {
		return
	}
	f(t)
	for _, c := range ActionExprChildren(t) {
		walkOutsideLambdas(c, f)
	}
}

// scopeExprs calls f for the action expression of each predicate and binding of n that reads the slots of
// the scope that n is in, and not for those of a scope inside n, which read slots of their own.
func scopeExprs(n Node, f func(ActionExpr)) {
	switch x := n.(type) {
	case nil, *Nest:
		return
	case *Repeat:
		if x.Scope != nil {
			return
		}
	case *Pred:
		f(x.Action)
	case *BindNode:
		f(x.Action)
	}
	eachChild(n, func(c Node) { scopeExprs(c, f) })
}

// heldCaptures returns the greatest number of captures of slot, a slot of the scope that n is in, on a
// path through n, and whether each of them is one that a stack-held slot may have.
func heldCaptures(n Node, slot int) (int, bool) {
	switch n := n.(type) {
	case *Seq:
		sum := 0
		for _, x := range n.Items {
			k, ok := heldCaptures(x, slot)
			if !ok {
				return 0, false
			}
			sum += k
		}
		return sum, true
	case *Choice:
		most := 0
		for _, a := range n.Alts {
			k, ok := heldCaptures(a.Body, slot)
			if !ok {
				return 0, false
			}
			most = max(most, k)
		}
		return most, true
	case *Opt:
		return heldCaptures(n.Body, slot)
	case *Label:
		return heldCaptures(n.Body, slot)
	case *Recover:
		k, ok := heldCaptures(n.Body, slot)
		return k, ok && !writesSlot(n.Skip, slot)
	case *Capture:
		if n.Slot != slot {
			break
		}
		_, ok := n.Body.(*Repeat)
		return 1, ok && !n.Attrs().Want && !writesSlot(n.Body, slot)
	}
	return 0, !writesSlot(n, slot)
}

// writesSlot reports whether n has a capture of slot, a slot of the scope that n is in.
func writesSlot(n Node, slot int) bool {
	switch x := n.(type) {
	case nil, *Nest:
		return false
	case *Repeat:
		if x.Scope != nil {
			return false
		}
	case *Capture:
		if x.Slot == slot {
			return true
		}
	}
	found := false
	eachChild(n, func(c Node) { found = found || writesSlot(c, slot) })
	return found
}

// SameLists returns the calls concat(x) in the action of the rule r, or in the actions of the lines if r
// is an Operators Rule, whose value is x itself when x has elements, in the order of the lines and of
// WalkActionExpr: x is a slot of the scope that the action reads, and each capture of the slot holds
// nil or the value of a call of a rule of m whose value is a list that its action makes (madeList). A
// list whose elements are all nodes takes from them the range that the copy would take, so x and the
// copy are equal. An empty x is not its own copy: the range of an empty list is where the action that
// makes it begins; and nil is no list. The action that evaluates the call tells both apart from the
// others.
func SameLists(m *Module, r *Rule) []*Builtin {
	return oneListConcats(r, func(body Node, b *Builtin) bool { return sameList(m, body, b) })
}

// SharedLists returns the other calls concat(x) in the actions of the rule r, in the order of SameLists:
// the list of such a call may differ from x, in its range or because x is a tuple, so it is a list of
// its own, but its elements are those of x in their order. Nothing changes the elements of a list or a
// tuple once it is made, so both can hold them in one place. A call with more arguments gathers
// their elements, and so does one that a target fuses with the call that makes x (FusableConcat).
func SharedLists(m *Module, r *Rule) []*Builtin {
	return oneListConcats(r, func(body Node, b *Builtin) bool { return !sameList(m, body, b) })
}

// sameList reports whether the call b = concat(x) of the action of the scope body is one of SameLists.
func sameList(m *Module, body Node, b *Builtin) bool {
	s, ok := b.Args[0].(*SlotRef)
	return ok && capturesMadeLists(m, body, s.Slot)
}

// oneListConcats returns the calls concat(x) of one argument for which keep holds, in the action of the
// rule r, or in the actions of the lines if r is an Operators Rule, in the order of the lines and of
// WalkActionExpr. keep takes the body of the scope of the action and the call.
func oneListConcats(r *Rule, keep func(body Node, b *Builtin) bool) []*Builtin {
	var calls []*Builtin
	find := func(body Node, t ActionExpr) {
		WalkActionExpr(t, func(x ActionExpr) {
			if b, ok := x.(*Builtin); ok && b.Func == "concat" && len(b.Args) == 1 && keep(body, b) {
				calls = append(calls, b)
			}
		})
	}
	if o, ok := r.Body.(*OperatorsRule); ok {
		for _, l := range o.Lines() {
			find(l.Body, l.Action)
		}
	} else if r.Finish.Kind == FinishAction {
		find(r.Body, r.Finish.Action)
	}
	return calls
}

// capturesMadeLists reports whether each capture of slot in n, the body of a scope that slot is in,
// holds nil or a list of madeList.
func capturesMadeLists(m *Module, n Node, slot int) bool {
	switch x := n.(type) {
	case nil, *Nest:
		return true
	case *Repeat:
		if x.Scope != nil {
			return true
		}
	case *Capture:
		if x.Slot == slot {
			return !x.Text && nilOrMadeList(m, x.Body)
		}
	}
	all := true
	eachChild(n, func(c Node) { all = all && capturesMadeLists(m, c, slot) })
	return all
}

// nilOrMadeList reports whether the value of n is nil or a list of madeList: n is a call of a rule that
// makes one, or an option or a choice of such calls.
func nilOrMadeList(m *Module, n Node) bool {
	switch n := n.(type) {
	case *Call:
		return madeList(m.Rules[n.Rule])
	case *Opt:
		return nilOrMadeList(m, n.Body)
	case *Label:
		return nilOrMadeList(m, n.Body)
	case *Choice:
		for _, a := range n.Alts {
			if !nilOrMadeList(m, a.Body) {
				return false
			}
		}
		return true
	}
	return false
}

// madeList reports whether the value of the rule r is a list that a list-building function of its
// action makes and that r leaves as it is, with no element that may be an int, a string, a bool or
// nil, which adds no range to a list.
func madeList(r *Rule) bool {
	if _, ok := r.Body.(*OperatorsRule); ok || r.Finish.Kind != FinishAction || r.Finish.NodeType != "" {
		return false
	}
	b, ok := r.Finish.Action.(*Builtin)
	if !ok || !b.ElemsNoScalar {
		return false
	}
	switch b.Func {
	case "list", "concat", "map", "filter":
		return true
	}
	return false
}

// verifyDirectLists reports an error if the rule r of m records a slot that is not stack-held or a call
// that is not one of SameLists or of SharedLists. A rule may record fewer.
func verifyDirectLists(m *Module, r *Rule) error {
	if len(r.Direct.Held) > 0 {
		held := HeldSlots(r)
		for i, s := range r.Direct.Held {
			if !slices.Contains(held, s) || i > 0 && r.Direct.Held[i-1] >= s {
				return fmt.Errorf("slot %d is recorded as stack-held, the stack-held slots are %v", s, held)
			}
		}
	}
	if len(r.Direct.Same) > 0 {
		same := SameLists(m, r)
		for _, b := range r.Direct.Same {
			if !slices.Contains(same, b) {
				return fmt.Errorf("%s is recorded as its argument, which it need not equal", ActionExprString(b))
			}
		}
	}
	if len(r.Direct.Shared) > 0 {
		shared := SharedLists(m, r)
		for _, b := range r.Direct.Shared {
			if !slices.Contains(shared, b) {
				return fmt.Errorf("%s is recorded as a list of the elements of its argument, which it is not", ActionExprString(b))
			}
		}
	}
	return nil
}

// directListsString returns d as a module prints it, with the slots by their names in scope, or by their
// numbers where a module that does not verify has a slot out of range.
func directListsString(d DirectLists, scope []Slot) string {
	var out []string
	for _, s := range d.Held {
		if s < 0 || s >= len(scope) {
			out = append(out, fmt.Sprintf("held slot %d", s))
			continue
		}
		out = append(out, "held "+scope[s].Name)
	}
	for _, b := range d.Same {
		out = append(out, "same "+ActionExprString(b))
	}
	for _, b := range d.Shared {
		out = append(out, "shared "+ActionExprString(b))
	}
	return strings.Join(out, ", ")
}

package print

import (
	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/frontend/types"
)

// representable reports whether the typed library can build values of type x and read them back
// from a field (back): every type of a value, but not a function.
func (t *TypedGen) representable(x types.Ty) bool {
	rules := map[string]bool{}
	if !partsRepresentable(x, rules) {
		return false
	}
	t.decideRules(rules)
	for r := range rules {
		if !t.ruleValues[r] {
			return false
		}
	}
	return true
}

// decideRules decides for each of the rules, and for every rule that their values reach, whether the typed library
// can build its value (ruleValues). It cannot where a part of the value is not representable or is the value of
// such a rule, so the property spreads from those parts to the rules that use them, and every rule that it does not
// reach is representable, also on a cycle of rules. Each rule is looked into once for the whole parser, however many
// paths lead to it.
func (t *TypedGen) decideRules(rules map[string]bool) {
	users := map[string][]string{} // the rules whose values hold the value of a rule
	reached := map[string]bool{}
	var queue, refused []string
	reach := func(r string) {
		if _, decided := t.ruleValues[r]; !decided && !reached[r] {
			reached[r] = true
			queue = append(queue, r)
		}
	}
	for r := range rules {
		reach(r)
	}
	for len(queue) > 0 {
		r := queue[len(queue)-1]
		queue = queue[:len(queue)-1]
		t.ruleLooks++
		parts := map[string]bool{}
		ok := partsRepresentable(t.Vres[r], parts)
		for p := range parts {
			users[p] = append(users[p], r)
			reach(p)
			if built, decided := t.ruleValues[p]; decided && !built {
				ok = false
			}
		}
		if !ok {
			refused = append(refused, r)
		}
	}
	if t.ruleValues == nil {
		t.ruleValues = map[string]bool{}
	}
	for r := range reached {
		t.ruleValues[r] = true
	}
	for len(refused) > 0 {
		r := refused[len(refused)-1]
		refused = refused[:len(refused)-1]
		if t.ruleValues[r] {
			t.ruleValues[r] = false
			refused = append(refused, users[r]...)
		}
	}
}

// partsRepresentable reports whether the typed library can build every part of x that x itself writes out, and adds
// the rules whose values are parts of x to rules, of which it decides nothing. It may leave out rules if it returns
// false.
func partsRepresentable(x types.Ty, rules map[string]bool) bool {
	switch x := x.(type) {
	case types.BasicTy:
		switch x {
		case types.TyInt, types.TyString, types.TyBool, types.TyNode, types.TyAny, types.TyErr, types.TyTop:
			return true
		}
		return false
	case types.NamedTy, types.RecordTy:
		// libOK looks into the struct types and the named node types, and a record is read as a node.
		return true
	case common.Vrule:
		rules[x.Name] = true
		return true
	case types.TupleTy:
		for _, e := range x.Elems {
			if !partsRepresentable(e, rules) {
				return false
			}
		}
		return true
	case types.NodeTy:
		// The value of a node is its text, a tuple or a list. A named node type within the value of another has
		// the value _ (check.TypeResolver), and libOK looks into each named one.
		switch v := x.Value.(type) {
		case types.BasicTy:
			return v == types.TyString || v == types.TyTop || v == types.TyAny
		case types.TupleTy, types.ListTy:
			return partsRepresentable(v, rules)
		}
		return false
	case types.ListTy:
		return partsRepresentable(x.Elem, rules)
	case types.OptTy:
		return partsRepresentable(x.Elem, rules)
	case types.JoinTy:
		for _, a := range x.Alts {
			if !partsRepresentable(a, rules) {
				return false
			}
		}
		return true
	}
	return false
}

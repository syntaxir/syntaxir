package complexity

import (
	"maps"
	"slices"
	"strings"

	"syntaxir.dev/sxir/internal/ir/core"
)

// Trivia rules are rules whose shape lets the analysis compare their calls by position:
//
//   - the body is a greedy repetition X* or an atomic X* where X cannot match empty (triviaParts;
//     the normal view writes the unrolled form X* (Y X*)* as (X / Y)*), so a call always
//     succeeds, and a second call where the first ended matches nothing, as X fails there again;
//   - neither the rule nor a rule that it calls runs an action or contains an attributed
//     expression, a recovery, a stream, an Operators Rule or a call of a left-recursion cycle,
//     the body binds no variable that the rule reads, and the body has no #cut of its own
//     (triviaWhy). Then the result depends only on the position and on the variables that the
//     rule reads, and two calls with the same variables end alike (law P2).
//
// triviaOn, on by default, makes the exclusion analysis rely on it: two calls of one trivia rule at one position
// are passed without counting toward the bound, and a call that follows a call of the same
// trivia rule across symbols that consume nothing is dropped. In strict mode both need a cost
// bound: the second call at one position is cheap only where the memo answers it, which
// triviaMemo provides by treating the trivia rules as memoized per position, and a dropped call,
// which starts where the first ended and repeats its final, failing attempt of X, only when that
// attempt contains no scanning source (triviaSettles), so that it costs an amortized constant.
//
// triviaOnly, when not nil, limits the trivia rules to the names that it lists. All are test
// hooks.
var (
	triviaOn   = true
	triviaOnly map[string]bool
	triviaMemo bool
)

// triviaParts returns the expressions whose attempts a trivia rule with body e makes after its
// last iteration, or nil when e does not have the shape of a trivia rule: X for a greedy
// repetition X* or an atomic X*, where X cannot match without consuming input. The unrolled form
// X* (Y X*)* is the repetition (X / Y)* in the normal view (N11). After the repetition, X fails
// where the last iteration stopped, so a second evaluation matches nothing as well.
func (k *classifier) triviaParts(n core.Node) []core.Node {
	r, ok := triviaUnwrap(n).(*core.Repeat)
	if !ok || r.Min != 0 || r.Max >= 0 || k.nullableOf(r.Body) {
		return nil
	}
	return []core.Node{r.Body}
}

// triviaUnwrap returns n without the atomic groups around it.
func triviaUnwrap(n core.Node) core.Node {
	for {
		t, ok := n.(*core.Text)
		if !ok {
			return n
		}
		n = t.Body
	}
}

// triviaWhy returns "" when the rule name is a trivia rule, and otherwise why it is not.
//
// Reads of variables, captures and predicates are allowed. A body that binds a variable that the
// rule reads is not: then the first call can stop where its own binding makes X fail, and the
// second call, which starts with the variables of the caller, can go on. The comparison treats
// calls of a rule that reads variables as equal only where both sides have the same variables,
// as for any other call.
func (k *classifier) triviaWhy(name string) string {
	def := k.byName[name]
	if def == nil {
		return "not a rule"
	}
	// The first rule, in name order, with each kind of reason; the reasons in a fixed order.
	order := []string{"binds a variable that it reads", "action", "left recursion", "#cut",
		"attributed, recovery, stream or Operators Rule", "operator level call"}
	at := map[string]string{}
	note := func(why, n string) {
		if _, ok := at[why]; !ok {
			at[why] = n
		}
	}
	reads := map[string]bool{}
	for _, v := range k.vars[name] {
		reads[v] = true
	}
	walkNodes(k.ruleBody(name), func(n core.Node) {
		switch n := n.(type) {
		case *core.Cut:
			// A cut of the body itself can commit the repetition, which then fails.
			note("#cut", name)
		case *core.BindNode:
			if reads[n.Var] {
				note("binds a variable that it reads", name)
			}
		}
	})
	for _, n := range slices.Sorted(maps.Keys(k.reachable(name))) {
		if k.ruleAction(n) != nil {
			note("action", n)
		}
		if k.an.Cyclic[n] {
			note("left recursion", n)
		}
		walkNodes(k.ruleBody(n), func(x core.Node) {
			// The lowering of inline actions has made them rules with actions (ruleAction).
			switch x := x.(type) {
			case *core.Label, *core.Recover, *core.Missing, *core.Stream, *core.OperatorsRule:
				note("attributed, recovery, stream or Operators Rule", n)
			case *core.Call:
				if x.Level != 0 {
					note("operator level call", n)
				}
			case *core.Nest:
				note("operator level call", n)
			}
		})
	}
	var whys []string
	if k.triviaParts(k.ruleBody(name)) == nil {
		whys = append(whys, "body is not X*")
	}
	for _, why := range order {
		if n, ok := at[why]; ok {
			whys = append(whys, why+" ("+n+")")
		}
	}
	return strings.Join(whys, "; ")
}

// isTrivia reports whether name is a trivia rule that the hooks enable.
func (k *classifier) isTrivia(name string) bool {
	if !triviaOn && !triviaMemo || triviaOnly != nil && !triviaOnly[name] {
		return false
	}
	if k.trivia == nil {
		k.trivia = map[string]bool{}
	}
	v, ok := k.trivia[name]
	if !ok {
		v = k.triviaWhy(name) == ""
		k.trivia[name] = v
	}
	return v
}

// triviaCall reports whether s is a call of a trivia rule that the analysis relies on: a call
// that names no level of it.
func (x excl) triviaCall(s sym) bool {
	if !triviaOn || s.kind != symMatch {
		return false
	}
	c, ok := s.n.(*core.Call)
	return ok && c.Level == 0 && x.k.isTrivia(x.k.rules[c.Rule].Name)
}

// triviaSettles reports whether a call of the trivia rule of s, where a call of it ended, costs an
// amortized constant: it makes only the final attempts of the parts of the body, which fail, and those
// contain no scanning source. Lemma 1 of spec/proofs/linear-cost.md bounds their steps in the body;
// the rules that they call, which a recursive rule such as t = "(" t ")" / "x" can nest as deep as
// the input, add body evaluations that Lemma 3 (Body Evaluations) of spec/proofs/linear-cost.md
// bounds in total for memoized rules, and Lemmas 2 and 10 bound the rest; the memo need not answer
// every repeated call, since a first evaluation may leave no result (spec/proofs/grammar-laws.md,
// after law P4, which does not cover parts that call rules). A part that scans, such as a comment, can scan an unterminated
// comment again before it fails.
func (x excl) triviaSettles(s sym) bool {
	for _, part := range x.k.triviaParts(x.k.ruleBody(x.k.rules[s.n.(*core.Call).Rule].Name)) {
		if x.k.containsSource(part) {
			return false
		}
	}
	return true
}

// collapseTrivia drops from p the calls of the trivia rule of p[i] that follow it across symbols
// that consume nothing: each is evaluated where p[i] ended and matches nothing, with the
// variables of p[i] unless a binding lies between them, which stops the dropping for a rule that
// reads variables.
func (x excl) collapseTrivia(p []sym, i int) []sym {
	call := p[i].n.(*core.Call)
	reads := len(x.k.vars[x.k.rules[call.Rule].Name]) > 0
	for m := i + 1; m < len(p); m++ {
		switch p[m].kind {
		case symBind:
			if reads {
				return p
			}
			continue
		case symSkip, symEnv, symNot, symAnd, symUp:
			continue
		case symMatch:
			if c, ok := p[m].n.(*core.Call); ok && c.Rule == call.Rule && c.Level == 0 {
				p = append(p[:m:m], p[m+1:]...)
				m--
				continue
			}
		}
		break
	}
	return p
}

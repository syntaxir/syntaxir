package codegentest

import "strings"

// presentIdentitySrc is an Operators Rule whose lookaheads call the leader at a binding level while
// it grows, so that growth steps at one end compare their results with those recorded there
// (spec/runtime/parsing.md, Evaluations of Rules): a result that the comparison finds equal keeps the
// identity of the recorded one, and the results that the context holds under it answer the calls of
// x again. A parse that found them different would evaluate x again and count more units.
const presentIdentitySrc = `@start
rule main = e $$
rule e = #operators {
  operand ""
  level lo { postfix q; postfix y }
  level b { postfix t; postfix "+" }
}
rule y = level(e, b) "?"
rule t = !x "!"
rule q = &x "#"
rule x = ` + "%s" + `
`

// CanonicalPairBoundarySrc is a grammar whose growth steps on "!!" followed by k letters a compare
// equal results by visiting 9+k pairs of composites: each operator line makes a struct, so every
// letter that t matches adds one string node to the list that both results hold. With k = 55 the
// comparison visits 64 pairs, the cap, and finds the results equal; with k = 56 it would visit a
// 65th and finds them different, so the parse evaluates again what it would have reused.
const CanonicalPairBoundarySrc = `type P = { L _; O _ }
type Plus = { L _ }
@start
rule main = e $$
rule e = #operators {
  operand ""
  level lo { postfix q; postfix y }
  level b { postfix o:t => P{L: $lhs, O: $o}; postfix "+" => Plus{L: $lhs} }
}
rule y = level(e, b) "?"
rule t = !x "!" [a]*
rule q = &x "#"
rule x = level(e, b) "?"
`

// CanonicalPairBoundaryInput returns the input of CanonicalPairBoundarySrc whose growth steps compare
// pairs pairs of composites: "!!" and pairs-9 letters a.
func CanonicalPairBoundaryInput(pairs int) string { return "!!" + strings.Repeat("a", pairs-9) }

// CanonicalPairCases are grammars whose growth steps compare their results (spec/runtime/parsing.md,
// Evaluations of Rules), for the tests that every backend and both parses of a generated parser,
// node and typed, find the same results equal and so count the same compute units: an Operators
// Rule whose lookaheads call the leader while it grows, in two forms, on every input of up to four
// operator characters, and the comparisons at the cap of 64 pairs and one pair beyond it.
func CanonicalPairCases() []Case {
	var short []string
	var grow func(string)
	grow = func(s string) {
		short = append(short, s)
		if len(s) == 4 {
			return
		}
		for _, c := range "!+?#" {
			grow(s + string(c))
		}
	}
	grow("")
	return []Case{
		{Name: "lookaheads into a growing leader", Src: strings.Replace(presentIdentitySrc, "%s", `level(e, b) "?"`, 1), Inputs: short},
		{Name: "lookaheads into a growing leader, with a choice", Src: strings.Replace(presentIdentitySrc, "%s", `e "~" / level(e, b) "?"`, 1), Inputs: short},
		{Name: "comparisons at the pair cap", Src: CanonicalPairBoundarySrc, Inputs: []string{
			"!!", CanonicalPairBoundaryInput(63), CanonicalPairBoundaryInput(64), CanonicalPairBoundaryInput(65), CanonicalPairBoundaryInput(66),
		}},
	}
}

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

// sharedListsSrc is a grammar whose results hold list values that both results of a comparison
// share: the empty lists that las makes before each "!", which both the field Xs and the tuple of
// the field T may hold. A generated Go struct holds the tuple by value and the lists as slices,
// which keep no identity, so the comparisons count the pairs of list and tuple values by their
// parts on every backend. Each "!" adds 4 pairs to the first comparison and each "+" one, so that
// 15 and 3 of them make 64 pairs, and 15 and 4 make 65.
const sharedListsSrc = `type N = node[string]
type P = { L _; Xs []N; F *N; T (*N, []N) }
type Plus = { L _ }
@start
rule main = e $$
rule e = #operators {
  operand ""
  level lo { postfix q; postfix y }
  level b { postfix !x "!" xs:las f:la? t:(la? las) => P{L: $lhs, Xs: $xs, F: $f, T: $t.Value}; postfix f:"+" => Plus{L: $lhs} }
}
rule y = level(e, b) "?"
rule la N = [ab]
rule q = &x "#"
rule x = level(e, b) "?"
rule las = xs:la* => concat(list(), $xs)
`

// CanonicalPairBoundaryInput returns the input of CanonicalPairBoundarySrc whose growth steps compare
// pairs pairs of composites: "!!" and pairs-9 letters a.
func CanonicalPairBoundaryInput(pairs int) string { return "!!" + strings.Repeat("a", pairs-9) }

// CanonicalPairCases are grammars whose growth steps compare their results (spec/runtime/parsing.md,
// Evaluations of Rules), for the tests that every backend and both parses of a generated parser,
// node and typed, find the same results equal and so count the same compute units: an Operators
// Rule whose lookaheads call the leader while it grows, in two forms, on every input of up to four
// operator characters, the comparisons at the cap of 64 pairs and one pair beyond it, and results
// that share list values, whose pairs count toward the cap.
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
		{Name: "shared list values", Src: sharedListsSrc, Inputs: []string{
			"!", "!!", "!a!", "!!ab", "!ab!ba", "+!", strings.Repeat("!", 15) + "+++", strings.Repeat("!", 15) + "++++", strings.Repeat("!", 16),
		}},
	}
}

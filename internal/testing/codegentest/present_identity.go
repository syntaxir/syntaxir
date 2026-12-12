package codegentest

import "fmt"

// presentIdentityOps is the Operators Rule of the present-set cases: its loosest level lo has the
// postfix parts named by %s, and its level b the postfix parts t and "+". y and x call e at the
// level b, and t looks ahead with !x, so a call of x at a position where e grows at level 0 must not
// read the growth of e at b, nor reuse a result stored in that growth alone.
const presentIdentityOps = `rule main = e $$
rule e = #operators {
  operand ""
  level lo { %s }
  level b { postfix t; postfix "+" }
}
rule y = level(e, b) "?"
rule t = !x "!"
`

// presentIdentityLookaheads are the postfix parts of the loosest level that call x inside a
// lookahead and then fail on every input of PresentIdentityInputs: they store the result of x in
// the memo while e grows at levels 0 and b.
const presentIdentityLookaheads = `rule q = &x "#"
rule q2 = &x "%"
`

// PresentIdentityCases returns the grammars that pin the present set of a memo entry (Evaluations
// of Rules in spec/runtime/parsing.md): an entry answers a call in a context of growths only if it
// records the identity of every growth of that context, the binding level included. In each triple
// the first two grammars add, to the third, postfix parts that evaluate x inside a lookahead while e
// grows at levels 0 and b, and then fail on every input over {!, +, ?}; so the three parse every such
// input alike, with the same value or the same position of a syntax error. A memo that told the
// growths of a leader apart only by the leader would let a later call of x, in a context of other
// growths of e, reuse a result whose context it does not share: on "!?" the first grammar would
// then reject the input that the third parses as (("" (("" ("!")) "?"))). In the second triple x
// also calls e without a level, so that it reads the growths of e at both levels.
func PresentIdentityCases() []Case {
	inputs := PresentIdentityInputs()
	ops := func(parts string) string {
		return fmt.Sprintf(presentIdentityOps, parts)
	}
	leveled := `rule x = level(e, b) "?"
`
	both := `rule x = e "~" / level(e, b) "?"
`
	return []Case{
		{"two lookaheads store x in the growth of e at b", ops("postfix q; postfix q2; postfix y") + presentIdentityLookaheads + leveled, inputs},
		{"one lookahead stores x in the growth of e at b", ops("postfix q; postfix y") + `rule q = &x "#"
` + leveled, inputs},
		{"no lookahead stores x", ops("postfix y") + leveled, inputs},
		{"two lookaheads store x that reads both growths", ops("postfix q; postfix q2; postfix y") + presentIdentityLookaheads + both, inputs},
		{"one lookahead stores x that reads both growths", ops("postfix q; postfix y") + `rule q = &x "#"
` + both, inputs},
		{"no lookahead stores x that reads both growths", ops("postfix y") + both, inputs},
	}
}

// PresentIdentityInputs returns every string over {!, +, ?} of at most six characters, shortest
// first: 1093 inputs.
func PresentIdentityInputs() []string {
	out := []string{""}
	for prev := []string{""}; len(prev[0]) < 6; {
		var next []string
		for _, s := range prev {
			for _, c := range []string{"!", "+", "?"} {
				next = append(next, s+c)
			}
		}
		out = append(out, next...)
		prev = next
	}
	return out
}

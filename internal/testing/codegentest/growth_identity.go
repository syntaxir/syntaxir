package codegentest

// growthIdentityOps is an Operators Rule whose postfix part x calls the rule again after an operand
// that matched nothing, so that x and e form a left-recursion cycle led by e.
const growthIdentityOps = `rule main = e $$
rule e = #operators { operand !"$"; level a { postfix x }; level c { postfix "+" }; level b { postfix "!" } }
`

// GrowthIdentityCases returns the grammars that pin the identity of a growth of left recursion
// (Left Recursion in spec/language/parser-expressions.md): a left call of the leader at another
// binding level starts a growth of its own and does not read the current result of the growth that
// is running. On "+$" the growth of e at 0 applies "+" and reaches 1. In the first case x calls
// level(e, b), which grows apart from it, applies no operator, and x fails on "+", so the input is
// rejected with `1:2: syntax error: expected end of input, "!", "+"`. In the second, the control, x
// calls e without a level, reads the growth that ends after "+", matches "$", and the input parses.
func GrowthIdentityCases() []Case {
	inputs := []string{"+$", "+", "$", "", "!$", "++$", "+!"}
	return []Case{
		{"a postfix part calling its rule at another binding level", growthIdentityOps + `rule x = level(e, b) "$"`, inputs},
		{"a postfix part calling its rule at its own binding level", growthIdentityOps + `rule x = e "$"`, inputs},
	}
}

package codegentest

// OperatorLineStateCases are the grammars of the state that the lines of an Operators Rule can change
// besides the position: variables, recovered errors and captures, in this order. In each, a line changes
// the state in a match that is then not applied: the longest match prefers another operator, a level
// refuses the match, or its right operand fails.
func OperatorLineStateCases() []Case {
	return []Case{
		{Name: "variables bound by operators that are not applied", Src: `package v
type Expr = node[string]
var n int = 0
@start
rule main = expr rest $$
rule rest = [+*!0-9a-z]*
rule expr = #operators {
    operand [0-9]
    operand {n := n + 1} "a" {n < 3}
    level { infix left "+" / {n := n + 1} "+" "+" }
    level { infix left {n := n + 1} "*" {n < 3} }
    level { prefix {n := n + 1} "-" }
    level { postfix {n := n + 1} "!" {n < 4} }
}`, Inputs: []string{"1", "1+2", "1+2+3+4", "1*2", "1*2*3*4", "1+2*3+4*5", "a", "a+a+a", "1!", "1!!!!!", "1+2!+3!+4!+5!", "-1", "--1*2", "1++2*3", "1*", "1*+", "1+2*", "a*a*a", ""}},
		{Name: "errors recovered in operators that are not applied", Src: `rule main = e [@\[\]{}x0-9+?!]* $$
rule e = #operators {
    operand [0-9]
    level { infix right "@" }
    level { infix left ("{" e "}") #recover(skip="{" [^}]* "}") }
    level { infix left "+" }
    level { prefix "-" ("[" e "]") #recover(skip="[" [^\]]* "]") }
    level { postfix ("[" e "]") #recover(skip="[" [^\]]* "]") / ("[" e "]") #recover(skip="[" [^\]]* "]") "?" }
    level { postfix "[" [a-z]+ "]" "!" }
}`, Inputs: []string{"1", "1[2]", "1[x]", "1[x]?", "1[2]?", "1[x]!", "1[x]!+2[x]", "1{x}2", "1{x}", "1{2}", "1{x}2{x}3", "1{x}2{x}", "1+2{x}3", "1+2{x}", "1@2{x}", "1@2+3[x]", "1{x}2[x]+3{x}", "-[x]1", "-[x]", "-[1]2{x}", "1[2[x]]", "1[", "1{x", ""}},
		{Name: "captures of operators that are not applied", Src: `rule main = e [+*0-9a-z]* $$
rule e = #operators {
    operand x:[0-9] y:[a-z]? => (text($x), $y)
    operand (z:[a-z])* "(" w:e ")" => $w
    level { infix left o:"+" m:([a-z] k:[0-9])* => ($lhs, $o, $m, $rhs) }
    level { infix left o:"+" m:[a-z] "*" => ($lhs, $o, $m, $rhs) }
    level { infix right "*" => ($lhs, $rhs) }
}`, Inputs: []string{"1", "1a", "1a+2b", "1+a2", "1+a2b3", "1+a*2", "1+a*", "1*2+a*3*4", "1*2a*3", "ab(1)", "ab(1", "ab", "1+ab(2a)*3", "1+a2(", "1+", ""}},
		{Name: "cuts in operators that do not match", Src: `rule main = e [+*0-9]* $$
rule e = #operators {
    operand [0-9]
    level { infix left "+" #cut "+" }
    level { infix left "*" }
}`, Inputs: []string{"1", "1+2", "1++2", "1*2+3", "1*2++3", "1++2+3", "1++2*3", ""}},
	}
}

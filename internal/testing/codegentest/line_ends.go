package codegentest

// LineEnds is a grammar with an Operators Rule for each way in which a line of one makes its value: each form
// of an action's result in an operand line, a prefix, an infix and a postfix operator, the lines that have only
// the general application, and an operand that matches nothing, so that an application has no left operand.
const LineEnds = `type Bin = { Left _; Op *node[string]; Right _ }
type Un = { X _; N int; In *Un }
type Inner = { N int }
type Holder = { A Inner; B Inner }
type Named = node[string]

@start
rule main = (made / read / scalar / general / recording / failing / named / empty) $$

// The action makes the struct that is the value. A range starts at the left operand, and that of a postfix
// operator ends with it. The operator is read in some lines and not in others.
rule made = "m" e0
rule e0 = #operators {
    skip " "*
    operand [0-9]+
    operand x:[a-z] n:[0-9]? => Un{X: $x, N: len(text($n))}
    operand "(" x:e0 " "* ")" => $x
    level { infix left "+" / "-" => Bin{Left: $lhs, Op: $op, Right: $rhs} }
    level { infix right "^" => Bin{Left: $rhs, Right: $lhs} }
    level { infix none "=" => Bin{Left: $lhs, Op: $op} }
    level { prefix "-" / "~" => Un{X: $rhs, N: 1} }
    level { postfix "!" => Un{X: $lhs, N: 2} }
    level { postfix "[" x:e0 " "* "]" => Bin{Left: $lhs, Right: $x} }
}
// The action returns what it read, a list, a tuple or nothing.
rule read = "r" e1
rule e1 = #operators {
    operand x:[0-9] y:[a-z]? => $y
    operand x:[A-Z] => list($x, $x)
    level { infix left "+" => $rhs }
    level { infix left "," => list($lhs, $op, $rhs) }
    level { infix left ";" => ($lhs, $rhs) }
    level { prefix "-" => $op }
    level { postfix "!" x:"?"? => $x }
}
// The action makes a scalar.
rule scalar = "s" e2
rule e2 = #operators {
    operand x:[0-9]+ => text($x)
    operand x:[a-z]+ => len($x)
    operand "(" e2 ")" => true
    level { infix left "+" => text($op) }
    level { infix left "*" => 3 }
    level { prefix "-" => text($op) == "-" }
    level { postfix "!" => "etc." }
}
// The lines that the library applies: without an action, with captures and without; and with an action that
// reads the value of an operator that is a tuple. An operand line with captures has no action either.
rule general = "g" e3
rule e3 = #operators {
    operand x:[0-9] y:[a-z]?
    operand [A-Z] [a-z]?
    level { infix left "+" }
    level { infix left "*" o:[a-z] }
    level { infix left "-" [0-9]? => list($lhs, $op, $rhs) }
    level { prefix "-" }
    level { postfix "!" }
    level { postfix "[" e3 "]" => list($op) }
}
// The action records other structs than the value, or only the run time knows whether the value is one.
rule recording = "c" e4
rule e4 = #operators {
    operand x:[0-9] => Un{X: $x, In: Un{X: $x, N: 4}}
    operand x:[a-z] => list(Un{X: $x}, $x)[len(text($x)) - 1]
    operand "h" x:holder => $x.B
    level { infix left "+" => Un{X: $lhs, In: Un{X: $rhs}} }
    level { infix left "*" => len(list(Un{X: $lhs}, Un{X: $rhs})) }
    level { prefix "-" => list(Un{X: $rhs}, $rhs)[1] }
    level { prefix "~" x:holder => $x.B.N == 0 }
}
rule holder Holder = "H" => Holder{A: Inner{N: 1}}
// The action fails on an element that the list does not have.
rule failing = "f" e5
rule e5 = #operators {
    operand [0-9]
    operand xs:[a-z] "." => list($xs)[1]
    level { infix left "+" => list($lhs, $rhs)[2] }
    level { infix left "*" xs:([a-z])* ";" => list($xs)[1] }
    level { prefix "-" => list($rhs)[1] }
}
// The value of the application is converted to a named node type.
rule named = "n" e6
rule e6 Named = #operators {
    operand digit
    level { infix left "+" => $op }
    level { prefix "-" => $rhs }
}
rule digit Named = [0-9]
// An operand without input has no value where it matches nothing.
rule empty = "e" e7
rule e7 = #operators {
    operand x:[0-9]? => $x
    level { infix left "+" => Bin{Left: $lhs, Op: $op, Right: $rhs} }
    level { postfix "!" => Un{X: $lhs, N: 2} }
}
`

// LineEndsInputs are the inputs of LineEnds.
var LineEndsInputs = []string{"", "m1", "m1+2", "m 1 + 2 - 3", "ma+b7", "m(a+b)-c", "m1^2^3", "m1=2", "m1=2=3", "m-1", "m-~a+1", "m1!",
	"m 1 ! ! + 2", "m1[2]", "ma[b+1 ]!-3", "m(1", "m1+", "m日",
	"r1", "r1a", "rA", "rA+1a", "rA+1", "r1a,A,2", "r1a;A;2b", "r-1", "r-A,1", "r1!", "rA!?", "rA!?!",
	"s12", "sab", "s(1)", "s1+2", "s1+a*b", "s-1", "s-1+2", "s1!", "s(a!*2)",
	"g1", "g1a", "gA", "gAb", "g1+2a", "g1*x2", "g1-A", "g1-2A", "g-1", "g-1a+Ab", "g1!", "g1[2]", "g1[2+A]!",
	"c1", "ca", "chH", "c1+2", "c1+2+3", "c1*2", "ca*b+1", "c-1", "c-a", "c~H1", "c~H-1+2",
	"f1", "fa.", "f1+2", "f1*a;2", "f1*;2", "f-1", "f-a.", "f1+", "f1*a.;",
	"n1", "n1+2", "n-1", "n-1+2+3",
	"e", "e1", "e+", "e1+", "e+1", "e1+2", "e!", "e1!", "e1!!", "e+1!"}

// UnreadOperators is a grammar of an Operators Rule whose actions do not read the operator, where the
// library makes a value for it and the line's end does not: two without a value, for which the library makes
// an empty tuple ("+" and "-"), one whose value is the tuple of a rule with a hidden name, which the library
// copies, and one with two captures. The action of the line with "." makes a struct in a struct.
const UnreadOperators = `type In = { X _ }
type Out = { In In }
rule main = #operators {
    operand [0-9]
    level { infix left -"+" => $rhs }
    level { infix left -"*" x:[a-z] y:[a-z]? => $x }
    level { prefix -"-" => $rhs }
    level { postfix _mark => $lhs }
    level { postfix "." => Out{In: In{X: $lhs}} }
}
rule _mark = "#" "?"
`

// UnreadOperatorsInputs are inputs of UnreadOperators, some of which do not match.
var UnreadOperatorsInputs = []string{"1", "-1", "--1+2", "1*ab2", "1#?*a2.", "1#", "1*2", ""}

package codegentest

// OperatorRangeCases returns the cases of the ranges of the applications of the operators of an
// Operators Rule, as spec/language/operators-rule.md gives them: an application runs from where its
// left operand started, after the skip, or from its prefix operator, to the end of its right operand
// or of its postfix operator, whatever the range of the value of the left operand. An operand whose
// value is the value inside parentheses has a range narrower than the operand.
func OperatorRangeCases() []RangeCase {
	const rule = `@start
rule main = x:e $$ => $x
rule e = #operators {
    skip " "*
    operand [0-9]+ #atomic
    operand "(" x:e " "* ")" => $x
    level add { infix left "+" }
    level neg { prefix "-" }
    level bang { postfix "!" }
}
`
	return []RangeCase{
		{
			// The tuple node of each application covers its operands, the parentheses of the left one
			// included; the operand inside them keeps its own range.
			Case: Case{Name: "tuple nodes", Src: rule,
				Inputs: []string{"(1)+2", " (1) + 2", "(1)+(2)+3", "(1)!", "-(1)", "(-1)+2"}},
			Want: []string{
				`["1"@1-2 "+"@3-4 "2"@4-5]@0-5`,
				`["1"@2-3 "+"@5-6 "2"@7-8]@1-8`,
				`[["1"@1-2 "+"@3-4 "2"@5-6]@0-7 "+"@7-8 "3"@8-9]@0-9`,
				`["1"@1-2 "!"@3-4]@0-4`,
				`["-"@0-1 "1"@2-3]@0-4`,
				`[["-"@1-2 "1"@2-3]@1-3 "+"@4-5 "2"@5-6]@0-6`,
			},
		},
		{
			// A struct that an operator's action builds takes the range of the application.
			Case: Case{Name: "action values", Src: `type Bin = { L _; R _ }
type Neg = { X _ }
@start
rule main = x:e $$ => $x
rule e = #operators {
    operand [0-9]+ #atomic
    operand "(" x:e ")" => $x
    level add { infix left "+" => Bin{L: $lhs, R: $rhs} }
    level neg { prefix "-" => Neg{X: $rhs} }
}
`, Inputs: []string{"(1)+2", "(-(1))+2"}},
			Want: []string{
				`Bin@0-5{L:"1"@1-2 R:"2"@4-5}`,
				`Bin@0-8{L:Neg@1-5{X:"1"@3-4} R:"2"@7-8}`,
			},
		},
	}
}

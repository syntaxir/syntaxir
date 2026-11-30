package complexity_test

import (
	"testing"

	"syntaxir.dev/sxir/internal/analysis/complexity"
	"syntaxir.dev/sxir/internal/testing/enginetest"
	"syntaxir.dev/sxir/internal/testing/starttest"
)

// neverFailGrammars are the eight Operators Rule grammars of the random search that the classifier
// answered Unknown because it checked every unit of an Operators Rule. Each has an operand that
// always succeeds, so no right operand of a part fails, and no part fails after a cut.
var neverFailGrammars = []struct{ name, src string }{
	{"random search: right-associative infix of optional parts, then left infix", `@start
rule main = (E "!" / E "?" / ";")* $$
rule D = "-"?
rule X = "-"?
rule E = #operators {
    operand "-"?
    level {
        infix right ")"? ")"?
    }
    level {
        infix left [ab] "b"
    }
}
`},
	{"random search: left infix before a right infix with a cut and optional parts", `@start
rule main = (X E ";" / X)* $$
rule D = "a" "-"
rule X = ")"
rule E = #operators {
    operand "b" "-"?
    operand "a"*
    level {
        infix left "("
        infix right "+"? #cut
    }
}
`},
	{"random search: none infix with optional parts and a cut, two levels", `@start
rule main = E $$
rule D = "b"
rule X = "b"
rule E = #operators {
    operand ")"
    operand "a"*
    level {
        infix none ")"? "-"* #cut
    }
    level {
        infix none "(" "b"
    }
}
`},
	{"random search: none infix with a repeated operator after an optional operand", `@start
rule main = E $$
rule D = "a"?
rule X = "(" "b"
rule E = #operators {
    operand "("*
    level {
        infix none "-"* "("?
        infix left ("a" / ")")
    }
}
`},
	{"random search: right infix, then left infix with a cut and an optional operand", `@start
rule main = (E / ";")* $$
rule D = "+"? [ab]
rule X = ")"
rule E = #operators {
    operand "+"
    operand "-"?
    level {
        infix right "("
        infix left ")" "-"? #cut
    }
}
`},
	{"random search: right infix, then none infix and postfix after repeated operands", `@start
rule main = (E / ";")* $$
rule D = ("b" / "+")
rule X = ("a" / "a") "-"
rule E = #operators {
    operand "+"
    operand "+"
    operand "-"*
    level {
        infix right "("
    }
    level {
        infix none [ab]
        postfix [ab]
    }
}
`},
	{"random search: right infix, then postfix with a cut after an optional operand", `@start
rule main = (E / ";")* $$
rule D = (")" / "-") "("
rule X = ("a" / "-") "b"
rule E = #operators {
    operand [ab] [ab] "-"
    operand ")"*
    level {
        infix right "-"
        postfix [ab] #cut
    }
}
`},
	{"random search: right infix, then postfix with an optional part", `@start
rule main = (E / ";")* $$
rule D = "+"
rule X = "+"
rule E = #operators {
    operand "("*
    level {
        infix right "-"
        postfix ")"? "+"
    }
}
`},
}

func classOf(t *testing.T, src string) complexity.ComplexityClass {
	t.Helper()
	g, err := enginetest.ParseGrammar(src)
	if err != nil {
		t.Fatal(err)
	}
	c, err := complexity.ClassifyComplexityControlled(starttest.MarkAll(g), "main", nil)
	if err != nil {
		t.Fatal(err)
	}
	return c.Class
}

// neverFailControls are grammars that cost more than a linear time, which the classifier answers
// something else than Linear, and which a wrong proof that an Operators Rule cannot fail would
// answer Linear. A mutant that counts an operand that calls the rule as one that always succeeds
// (selfOperandOn off) and one that lets a part have items that can fail after its #cut (cutAfterOn
// off) each answer Linear for the control of their own.
var neverFailControls = []struct {
	name, src, unit string
	selfOperand     bool // the control that the selfOperandOn mutant answers Linear
}{
	{"an operand that calls the rule", `@start
rule main = E $$
rule D = "+" ")"
rule X = "+"
rule E = #operators {
    operand "(" E ")"
    level {
        infix right ("a" / [ab]) "("
        prefix ([ab] / "(")
    }
}
`, "(a", true},
	{"an item that can fail after a cut", `@start
rule main = E $$
rule D = ("+" / [ab]) [ab]?
rule X = "b"*
rule E = #operators {
    operand ")"? #cut
    operand "b"? ("a" / "a") "("
    level {
        prefix "a" [ab]*
        infix right #cut ")"? "a"
    }
    level {
        infix left "b" #cut ("(" / "(")
        postfix "a"? #cut "-"
    }
}
`, "a", false},
}

// TestOperatorsNeverFailMutants checks the two conditions of the proof that an Operators Rule
// cannot fail: each control is not classified Linear, and the mutant that proves a rule not to
// fail on a wrong ground classifies it Linear, which the condition prevents. That the controls
// grow faster than linearly is TestOperatorsNeverFailControlsGrow, of the long tier.
func TestOperatorsNeverFailMutants(t *testing.T) {
	for _, c := range neverFailControls {
		t.Run(c.name, func(t *testing.T) {
			if got := classOf(t, c.src); got == complexity.ClassLinear {
				t.Fatalf("classified linear, want another class")
			}
			restore := complexity.SetNeverFail(!c.selfOperand, c.selfOperand)
			got := classOf(t, c.src)
			restore()
			if got != complexity.ClassLinear {
				t.Errorf("the mutant classified %v, want linear: the control does not test the condition", got)
			}
		})
	}
}

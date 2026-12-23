package typedlower_test

import (
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/backend/codegen/golang/typedlower"
	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/internal/testing/enginetest"
)

// TestHeldJoinActions checks that the generation verifies after every step when an action gives a value of a held
// join: the typed function of the action gives the value, which a register of the join takes through tval.hold.
func TestHeldJoinActions(t *testing.T) {
	codegentest.PinOrdinary(t)
	for _, c := range []struct{ name, src string }{
		{"a rule whose action gives a join", `type F = node[string]
type A = { X F }
type L ~ A | F
type Out = { Ls []L }
@start
rule main Out = ls:(l:lw ";")* $$ => Out{Ls: map($ls, (e) => e.$l)}
rule lw L = "<" c:label ">" => $c
rule label L = a / word
rule a A = "(" x:word ")" => A{X: $x}
rule word F = ([a-z]+) #atomic`},
	} {
		t.Run(c.name, func(t *testing.T) {
			g, err := enginetest.Parse(c.src)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := codegentest.GenerateCode(t, g, common.GenOptions{Package: "p", Types: true, Recognize: true,
				Opt: map[string]int{typedlower.TypedLowering: 1}, Debug: common.Debug{VerifyEach: true}}); err != nil {
				t.Fatal(err)
			}
		})
	}
}

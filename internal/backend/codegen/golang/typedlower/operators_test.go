package typedlower_test

import (
	"fmt"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/backend/codegen/golang/typedlower"
	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/internal/testing/enginetest"
)

// operatorsTypes are the types of the grammars of operatorsGrammars.
const operatorsTypes = `type W = node[string]
type Leaf = { Name W }
type Bin = { L E; R E }
type E ~ Leaf | Bin
type Out = { A E }
@start
rule main Out = a:chain $$ => Out{A: $a}
rule word W = ([a-z]+) #atomic
`

// operatorsGrammars are grammars of the typed parsers, each with the number of its Operators Rules whose
// functions hold the rule's values in registers of its static type.
var operatorsGrammars = []struct {
	name, src string
	typed     int
}{
	{name: "operand lines and operator lines of the rule's type", src: operatorsTypes + `rule chain E = #operators {
    operand w:word => Leaf{Name: $w}
    operand "(" c:chain ")" => $c
    level { infix left ">" => Bin{L: $lhs, R: $rhs} }
}`, typed: 1},
	{name: "an operand line that passes on a string node of the join", src: `type W = node[string]
type Bin = { L E; R E }
type E ~ W | Bin
type Out = { A E }
@start
rule main Out = a:chain $$ => Out{A: $a}
rule word W = ([a-z]+) #atomic
rule chain E = #operators {
    operand word
    operand "(" c:chain ")" => $c
    level { infix left ">" => Bin{L: $lhs, R: $rhs} }
}`, typed: 1},
	{name: "an operator line with a capture", src: operatorsTypes + `rule chain E = #operators {
    operand w:word => Leaf{Name: $w}
    level { infix left &(t:">") ">" => Bin{L: $lhs, R: $rhs} }
}`},
	{name: "an operator line that cuts", src: operatorsTypes + `rule chain E = #operators {
    operand w:word => Leaf{Name: $w}
    level { infix left "+" _|_ => Bin{L: $lhs, R: $rhs} }
}`},
	{name: "an operand line with an error message", src: operatorsTypes + `rule chain E = #operators {
    operand w:word => Leaf{Name: $w}
    operand "(" c:chain ")" @error(message="close") => $c
    level { infix left ">" => Bin{L: $lhs, R: $rhs} }
}`, typed: 1},
	{name: "an operator action that passes its operand on", src: operatorsTypes + `rule chain E = #operators {
    operand w:word => Leaf{Name: $w}
    level { infix left ">" => $lhs }
}`, typed: 1},
	{name: "an operator read in the plain string node type", src: `type W = node[string]
type Leaf = { Name W }
type Bin = { L E; Op node[string]; R E }
type E ~ Leaf | Bin
type Out = { A E }
@start
rule main Out = a:chain $$ => Out{A: $a}
rule word W = ([a-z]+) #atomic
rule chain E = #operators {
    operand w:word => Leaf{Name: $w}
    level { infix left ">" => Bin{L: $lhs, Op: $op, R: $rhs} }
}`, typed: 1},
	{name: "an operator read as a value of the runtime", src: `type W = node[string]
type Leaf = { Name W }
type Mark = { K W }
type Bin = { L E; Op node[string] | Mark; R E }
type E ~ Leaf | Bin
type Out = { A E }
@start
rule main Out = a:chain $$ => Out{A: $a}
rule word W = ([a-z]+) #atomic
rule chain E = #operators {
    operand w:word => Leaf{Name: $w}
    level { infix left ">" => Bin{L: $lhs, Op: $op, R: $rhs} }
}`, typed: 1},
	{name: "a rule of strings", src: `@start
rule main string = a:chain $$ => $a
rule chain string = #operators {
    operand w:([a-z]+) => text($w)
    level { infix left ">" => $lhs + $rhs }
}`},
}

// TestOperatorsRules checks which Operators Rules the lowering gives registers of their static types: the
// statistics count them, and the parser of a grammar with none has no function that applies an operator. The
// generation verifies the tables after every step, so the typed functions and their calls agree in their types.
func TestOperatorsRules(t *testing.T) {
	codegentest.PinOrdinary(t)
	for _, c := range operatorsGrammars {
		t.Run(c.name, func(t *testing.T) {
			g, err := enginetest.Parse(c.src)
			if err != nil {
				t.Fatal(err)
			}
			var stats strings.Builder
			code, err := codegentest.GenerateCode(t, g, common.GenOptions{Package: "p", Types: true, Recognize: true,
				Opt: map[string]int{typedlower.TypedLowering: 1}, Debug: common.Debug{Stats: true, Output: &stats, VerifyEach: true}})
			if err != nil {
				t.Fatal(err)
			}
			if want := fmt.Sprintf(" operators-rules %d ", c.typed); !strings.Contains(stats.String(), want) {
				t.Errorf("the statistics lack %q:\n%s", want, stats.String())
			}
			if got := strings.Count(string(code), "\nfunc operatorsApplyTyped"); got != c.typed {
				t.Errorf("%d functions apply the operators of a rule, want %d", got, c.typed)
			}
		})
	}
}

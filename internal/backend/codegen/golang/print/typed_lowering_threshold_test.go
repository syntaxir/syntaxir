package print_test

import (
	"regexp"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/testing/codegentest"
)

// longWord is a word whose match makes the evaluation of a threshold rule long.
const longWord = "abcdefghijklmnopqrstuvwxyzabcdefghijklmnopqrstuvwxyz"

// thresholdHits is the case of lowered threshold rules that two alternatives call at one position, so the second
// call takes the entry of a long evaluation: a rule of a string node type, whose value is held as offsets, a rule
// of a struct type, a rule of a join held in the offsets form, an Operators Rule over a join of struct types, and
// a rule of a list, whose elements no entry could keep on a scratch stack. The string rule binds a variable, since
// records would cover it otherwise. The elements are captures of the rule itself, the only ones that a rule
// that calls none could leave there: a scratch stack takes no struct that the action makes, and an action
// inside the repetition would be a rule of its own.
var thresholdHits = codegentest.Case{Name: "threshold entries of lowered rules", Src: `type W = node[string]
type P = { Name node[string] }
type J ~ W | P
type Bin = { L E; R E }
type E ~ P | Bin
type Out = { S W; T P; V J; X E; Q []node[string] }
var n int = 0
@start
rule main Out = dot / semi
rule dot Out = "#" s:str "|" t:pair "|" v:val "|" x:chain "|" q:items "." $$ => Out{S: $s, T: $t, V: $v, X: $x, Q: concat($q)}
rule semi Out = "#" s:str "|" t:pair "|" v:val "|" x:chain "|" q:items ";" $$ => Out{S: $s, T: $t, V: $v, X: $x, Q: concat($q)}
rule str W = ({n := 0} [a-zé]+ ?{n == 0}) #atomic
rule pair P = w:(([a-z]+) #atomic) => P{Name: $w}
rule val J = angle / str
rule angle J = "<" w:(([a-z]+) #atomic) ">" => P{Name: $w}
rule chain E = #operators {
    operand w:(([a-z]+) #atomic) => P{Name: $w}
    level { infix left "+" => Bin{L: $lhs, R: $rhs} }
}
rule items = xs:(w:(([a-z]+) #atomic) ","?)+ => map($xs, (x) => x.$w)`, Inputs: []string{
	"#a|b|c|d|e.", "#a|b|<c>|d+e|f,g;",
	"#" + longWord + "|" + longWord + "|" + longWord + "|" + longWord + "|" + longWord + ".",
	"#" + longWord + "|" + longWord + "|" + longWord + "|" + longWord + "+" + longWord + "|" + longWord + ";",
	"#é" + longWord + "|" + longWord + "|<" + longWord + ">|a+b+c+d+e+f+g+h+i+j+k+l+m+n+o+p+q+r+s|a,b,c,d,e,f,g,h,i,j,k,l,m,n,o,p,q,r,s;",
	"#" + longWord + "|" + longWord + "|<" + longWord + "|" + longWord + "|" + longWord + ";",
	"#" + longWord + "|" + longWord + "|" + longWord + "|" + longWord + "+|" + longWord + ";",
	"#" + longWord + "|" + longWord + "|" + longWord + "|" + longWord + "|" + longWord, "#" + longWord, "#", ""}}

// TestTypedLoweringThreshold checks the calls of lowered threshold rules: each converts the value of an entry to
// the representation of the rule at a hit and back at a store, only a store makes the match cell of offsets, and
// no such rule returns a range of a scratch stack. TestTypedLowering compares the parser with the engine.
func TestTypedLoweringThreshold(t *testing.T) {
	t.Parallel()
	codegentest.PinOrdinary(t)
	g, err := parseTest(thresholdHits.Src)
	if err != nil {
		t.Fatal(err)
	}
	code, err := codegentest.GenerateCode(t, g, common.GenOptions{Package: "p", Start: "main", Types: true, Opt: typedLoweringOn})
	if err != nil {
		t.Fatal(err)
	}
	// The calls of the typed table that keep the threshold policy, by the type of their value.
	calls := map[string]string{}
	for _, m := range regexp.MustCompile(`(?ms)^func u\d+\(p \*\w+\.TParser(?:, min int)?\) \(([^,]+), bool\) \{.*?^}\n`).FindAllStringSubmatch(string(code), -1) {
		if strings.Contains(m[0], "p.ThresholdHit(") {
			calls[m[1]] += m[0]
		}
	}
	for _, c := range []struct{ typ, hit string }{
		{"tstr", "return tstr{c: v.(*rt.TMatch)}, true"},
		{"*P", "return v.(*P), true"},
		{"tjoin_J", "return tjoinHit_J(v), true"},
		{"E", "return v.(E), true"},
	} {
		body := calls[c.typ]
		if !strings.Contains(body, c.hit) || !strings.Contains(body, "p.ThresholdStore(") {
			t.Errorf("no call of a threshold rule returns a %s and takes it from its entry with %q; the calls by type: %v", c.typ, c.hit, calls)
		}
	}
	if body := calls["tstr"]; !regexp.MustCompile(`(?s)if p\.ThresholdLong\(\) \{\s*if v\.c == nil \{.*?p\.ThresholdStore\([^\n]*, v\.c, true\)`).MatchString(body) {
		t.Errorf("the store of a string node makes no match cell of its offsets:\n%s", body)
	}
	if body := calls["any"]; !strings.Contains(body, "p.ThresholdStore(") {
		t.Errorf("no call of a threshold rule returns its list as the runtime holds it; the calls by type: %v", calls)
	}
	for typ := range calls {
		if strings.HasSuffix(typ, "StackRange") {
			t.Errorf("the call of a threshold rule returns a range of a scratch stack")
		}
	}
}

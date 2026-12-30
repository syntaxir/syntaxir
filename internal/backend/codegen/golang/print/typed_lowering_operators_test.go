package print_test

import (
	"regexp"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/testing/codegentest"
)

// operatorsRegisters is the case of an Operators Rule that holds its values in registers of its static type, a
// join held in the offsets form: prefix and postfix operators, left, right and non-associative infix operators,
// an operator whose action does not read it, operands that are members of the join by a string node type and by a
// struct type that the line's action makes, two operand lines that pass on the value of the rule, one of them
// after a cut, and inputs on which a level takes the operator that an inner level matched and left (a carried
// match), a cut line fails, and an operand after trivia starts an application.
var operatorsRegisters = codegentest.Case{Name: "static Operators Rule over a held join", Src: `type Num = node[string]
type Name = { Id node[string] }
type Bin = { L E; Op node[string]; R E }
type Un = { Op node[string]; X E }
type Post = { X E }
type E ~ Num | Name | Bin | Un | Post
@start
rule main E = e:expr ws $$ => $e
rule expr E = #operators {
    skip ws
    operand number
    operand n:ident => Name{Id: $n}
    operand "(" #cut e:expr ws ")" => $e
    operand "[" e:expr ws "]" => $e
    level { infix none "==" => Bin{L: $lhs, Op: $op, R: $rhs} }
    level { infix left "+" / "-" => Bin{L: $lhs, Op: $op, R: $rhs} }
    level { prefix "-" => Un{Op: $op, X: $rhs} }
    level { infix right "^" => Bin{L: $lhs, Op: $op, R: $rhs} }
    level { postfix "!" => Post{X: $lhs} }
}
rule number Num = ([0-9]+) #atomic
rule ident = ([a-zé😁]+) #atomic
rule ws = [ \\t]*`, Inputs: []string{"1", "a", "(1)", " ( a ) + 1", "[1]+2", "-a^2!+b", "1==2", "1==2==3", "1 == 2 + 3 == 4", "1+2^3^4-5",
	"-1+2", "--é!!", "1 + [ 😁 ^ - 2 ] ! - 3", "((1)+(2))!", "[(a)]-[1]", "(1", "(1+", "1+(2", "()", "[]", "[1", "1+", "!", "1 2", "a ! ! ^ b", ""}}

// operatorsStructs is the case of an Operators Rule whose static type is a join of struct types, in the form of
// its values, which the other alternative of a choice calls again at a position, and whose operators' actions
// do not read them.
var operatorsStructs = codegentest.Case{Name: "static Operators Rule over a join of struct types", Src: `type W = node[string]
type Leaf = { Name W }
type Bin = { L E; R E }
type Neg = { X E }
type E ~ Leaf | Bin | Neg
type Out = { A E; B W }
@start
rule main Out = (a:chain "." b:word / a:chain ";" b:word) $$ => Out{A: $a, B: $b}
rule chain E = #operators {
    operand w:word => Leaf{Name: $w}
    operand "(" c:chain ")" => $c
    level { infix right ">" => Bin{L: $lhs, R: $rhs} }
    level { prefix "~" => Neg{X: $rhs} }
}
rule word W = ([a-z]+) #atomic`, Inputs: []string{"a.b", "a;b", "a>b>c;d", "(a>b)>c.d", "~a>~(b);c", "((a));b", "a>", "(a;b", "a", ""}}

// operatorsPasses is the case of an Operators Rule over a held join whose operators' actions give one of their
// operands, which starts where it was made and not where the application does.
var operatorsPasses = codegentest.Case{Name: "static Operators Rule whose operators pass operands on", Src: `type W = node[string]
type Bin = { L E; R E }
type E ~ W | Bin
type Out = { A E }
@start
rule main Out = a:chain $$ => Out{A: $a}
rule chain E = #operators {
    operand word
    operand "(" c:chain ")" => $c
    level { infix left ">" => Bin{L: $lhs, R: $rhs} }
    level { infix left "+" => $rhs }
    level { prefix "~" => $rhs }
    level { postfix "!" => $lhs }
}
rule word W = ([a-zé]+) #atomic`, Inputs: []string{"a", "a+b>c", "~a>c", "a!>c", "~a!+b>c!", "~a", "a!", "a>b+c>d", "é+(a>b)>c",
	"~(a>b)!>c", "a+", "~", "(a+b", ""}}

// operatorsHits is the case of an Operators Rule over a held join whose operand lines take the value of an Operators
// Rule from a memo entry: of three lines that call a rule at one position, the first call runs it, the second stores
// the entry and the third takes the match cell of a string node from it. The parenthesized lines call the rule itself,
// and their actions take the node of the cell, which has a range of its own: a line that consumes input before it
// calls the rule is a sequence, whose value only an action passes on. The lines of term call another rule, and the
// last of them is the call alone, which passes the register on with the cell, so the start of the value is read from
// the cell. The value starts an application, also after an operator that passes it on, where the text before it has
// characters of several bytes, and where it is taken from an entry twice.
var operatorsHits = codegentest.Case{Name: "static Operators Rule over memo hits of Operators Rules", Src: `type W = node[string]
type Bin = { L E; R E }
type E ~ W | Bin
type Out = { A E }
@start
rule main Out = "λ"? a:chain $$ => Out{A: $a}
rule chain E = #operators {
    operand t:term "!" => $t
    operand t:term "?" => $t
    operand term
    operand "(" c:chain ")" => $c
    operand "(" c:chain "]" => $c
    operand "(" c:chain "}" => $c
    level { infix left ">" => Bin{L: $lhs, R: $rhs} }
    level { prefix "~" => $rhs }
}
rule term E = #operators {
    operand word
    level { postfix "%" => $lhs }
}
rule word W = ([a-zé]+) #atomic`, Inputs: []string{"(a}>b", "(a]>b", "(a)>b", "((a}}>b", "λ(é}>b", "λ((é}}>é>b", "~(a}>b", "λ~(a}>(b}", "(a>b}>c",
	"a>(b}", "(a}", "(a}>", "(a", "(a}b", "", "λa>b", "λé>b>é", "(a>b]>c", "(a>b}", "λ~a>b", "λa!>b",
	"λa?>b", "λa%>b", "λa"}}

// operatorsStringHits is the case of an Operators Rule over a held join whose operand line passes on the value of a
// memoized rule of a string node type, which two alternatives that fail before it have called at the position.
var operatorsStringHits = codegentest.Case{Name: "static Operators Rule over memo hits of a string rule", Src: `type W = node[string]
type Bin = { L E; R E }
type E ~ W | Bin
type Out = { A E }
@start
rule main Out = dot / semi / sum
rule dot Out = "#" x:quoted "." $$ => Out{A: $x}
rule semi Out = "#" x:quoted ";" $$ => Out{A: $x}
rule sum Out = "#" a:chain $$ => Out{A: $a}
rule chain E = #operators {
    operand quoted
    level { infix left "+" => Bin{L: $lhs, R: $rhs} }
}
rule quoted W = "<" w:word ">" => $w
rule word W = ([a-zé]+) #atomic`, Inputs: []string{"#<a>+<b>", "#<é>+<b>+<é>", "#<a>.", "#<a>;", "#<a>", "#<a>+", "#<a", "#", ""}}

// operatorsCases are the grammars whose Operators Rules hold their operands in registers of static types.
var operatorsCases = []codegentest.Case{operatorsRegisters, operatorsStructs, operatorsPasses, operatorsHits, operatorsStringHits, operatorsCells}

// operatorsCells is the case of an Operators Rule whose operators' actions read the operator as a value of the
// runtime, for a field that has no static type.
var operatorsCells = codegentest.Case{Name: "static Operators Rule whose operators are values of the runtime", Src: `type Leaf = { Name node[string] }
type Mark = { K node[string] }
type Bin = { L E; Op node[string] | Mark; R E }
type E ~ Leaf | Bin
@start
rule main E = e:chain $$ => $e
rule chain E = #operators {
    operand w:(([a-z]+) #atomic) => Leaf{Name: $w}
    level { infix left "+" / "-" => Bin{L: $lhs, Op: $op, R: $rhs} }
}`, Inputs: []string{"a", "a+b", "a+b-c", "a+", "+", ""}}

// TestTypedLoweringOperators checks the code of the typed Operators Rules of typed-lowering and, in the long tier,
// that the comparison of the typed values with the engine catches a parser whose application starts at the line
// of a passed-on operand, starts at its operator, ends at its start, takes an operand that its operator passes on
// to start where the application does, takes the start of an operand that a memo entry handed out from its offsets,
// or applies the operator of another line.
func TestTypedLoweringOperators(t *testing.T) {
	t.Parallel()
	codegentest.PinOrdinary(t)
	cases := operatorsCases
	for _, c := range cases {
		g, err := parseTest(c.Src)
		if err != nil {
			t.Fatal(err)
		}
		code, err := codegentest.GenerateCode(t, g, common.GenOptions{Package: "p", Start: "main", Types: true, Opt: typedLoweringOn})
		if err != nil {
			t.Fatal(err)
		}
		on := string(code)
		for _, want := range []string{"func operatorsApplyTyped", "func operatorsStartTyped"} {
			if !strings.Contains(on, want) {
				t.Errorf("%s: the parser has no %s", c.Name, want)
			}
		}
		// The functions of the rule in the typed table: the Node table has its own, with the library's application.
		typed := strings.Join(regexp.MustCompile(`(?ms)^func (operators|longest)\w*Typed\w*\(.*?^}\n`).FindAllString(on, -1), "")
		if typed == "" {
			t.Errorf("%s: the parser has no functions of the rule in the typed table", c.Name)
		}
		for _, not := range []string{"OperatorsRuleBuild(", "LineResult(", "OperatorsRuleParse("} {
			if strings.Contains(typed, not) {
				t.Errorf("%s: the typed Operators Rule calls %s", c.Name, not)
			}
		}
		if c.Name == operatorsRegisters.Name {
			// The operator of the postfix line is not read: the other four lines make its node of the offsets of
			// the match, without a match cell.
			if got := strings.Count(on, "op := tstr0(p, tstr{start: a.Start, end: a.End})"); got != 4 {
				t.Errorf("%s: %d applications make the node of their operator, want 4", c.Name, got)
			}
			if strings.Contains(typed, "p.NewMatch(a.Start, a.End") {
				t.Errorf("%s: an application makes a match cell of its operator", c.Name)
			}
			if got := len(regexp.MustCompile(`(?m)^func \w+\(p \*\w+\.TParser\) \(tjoin_E, bool\)`).FindAllString(on, -1)); got < 4 {
				t.Errorf("%s: %d functions return a register of the join, want the 4 operand lines at least", c.Name, got)
			}
		}
		if got := strings.Count(on, "return tjoinHit_E(v), true"); c.Name == operatorsHits.Name && got != 2 {
			t.Errorf("%s: %d rules take their value from their memo entry, want the 2 Operators Rules", c.Name, got)
		}
		if c.Name == operatorsStringHits.Name && !strings.Contains(on, "return tstr{c: v.(*rt.TMatch)}, true") {
			t.Errorf("%s: no call takes the match cell of the string rule from its memo entry", c.Name)
		}
		if c.Name == operatorsCells.Name {
			if got := strings.Count(typed, "op := any(p.NewMatch(a.Start, a.End, p.Text(a.Start, a.End), false))"); got != 1 {
				t.Errorf("%s: %d applications make the match cell of their operator, want 1", c.Name, got)
			}
		}
	}
	if !codegentest.Long() {
		return
	}
	goBin := "go"
	on := common.GenOptions{Opt: typedLoweringOn}
	for _, c := range []struct{ name, old, new string }{
		{"an application that starts at the line of a passed-on operand", `return v, operatorsStartTyped\d+\(p, v\), true`, "return v, int(p.At(start)), true"},
		{"an application that starts at its operator", `(= any\(tnew_\w+\(p, )int32\(lstart\), `, "${1}p.At(a.Start), "},
		{"an application that ends at its start", `(= any\(tnew_\w+\(p, int32\(lstart\), .*, )p\.At\([\w.]+\)\)`, "${1}int32(lstart))"},
		{"an operand that an operator passes on and that starts where the application does", `return res, operatorsStartTyped\d+\(p, res\)`, "return res, lstart"},
		{"an operand of a memo entry that starts at its offsets, which are not set", `(?m)^\t+if v\.c != nil \{\n\t+start, _ := v\.c\.TSpan\(\)\n\t+return start\n\t+\}\n`, ""},
		{"an application of the operator of another line", `switch a\.Op\.Id \{`, "switch a.Op.Id * 0 {"},
	} {
		changed, re := 0, regexp.MustCompile(c.old)
		mutate := func(b []byte) []byte {
			out := re.ReplaceAllString(string(b), c.new)
			if out != string(b) {
				changed++
			}
			return []byte(out)
		}
		if got := codegentest.GeneratedTypesMismatchesTyped(t, goBin, cases, on, codegentest.ConvertRoute(), mutate, len(cases)); len(got) == 0 || changed == 0 {
			t.Errorf("%s (%d parsers changed) agrees with the engine", c.name, changed)
		} else if strings.Contains(c.old, "TSpan") {
			// Both forms of a memo hit must reach the read: of the entry of an Operators Rule and of a string rule's.
			for _, hits := range []string{operatorsHits.Name, operatorsStringHits.Name} {
				if !strings.Contains(strings.Join(got, "\n"), hits+": ") {
					t.Errorf("%s agrees with the engine on the case %q", c.name, hits)
				}
			}
		}
	}
}

package print_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	gobackend "syntaxir.dev/sxir/internal/backend/codegen/golang"
	"syntaxir.dev/sxir/internal/backend/codegen/golang/typedlower"
	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/internal/testing/compiletest"
)

// returnedOperators generates the parser with the levels of its Operators Rules returning the outcomes
// that end them, where the rule allows it: the setting returned-operators on.
var returnedOperators = common.GenOptions{Opt: map[string]int{gobackend.ReturnedOperators: 1}}

// returnedForm is what a parser prints for an Operators Rule whose levels return their outcomes: the
// match that an iteration settles goes to the level around it.
const returnedForm = "p.Settled = longestLedOf"

// returnedEdgeCases are the grammars of the edges of the returned outcomes that staticCases lack: an
// inner level that ends before an operator which each of the levels around refuses, applies or fails to
// apply; a prefix application as the start of the loop at each level; operators with captures, calls of
// the rule and variables in the operator that an outer level applies; a cut in that operator; a failed
// right operand below several levels that admit its operator; and an operator whose application alone
// reaches the threshold of a threshold rule.
func returnedEdgeCases() []codegentest.Case {
	as := func(n int) string { return strings.Repeat("a", n) }
	return []codegentest.Case{
		{Name: "outcomes passed through levels", Src: `rule main = e $$
rule ws = [ ]*
rule e = #operators {
    skip ws
    operand [0-9]+
    operand "(" e ws ")"
    level { infix right "=" }
    level { infix none "<" / ">" }
    level { infix left "+" / "-" / "+-" }
    level { infix left "*" }
    level { prefix "-" / "!" }
    level { infix right "^" / "**" }
    level { postfix "!" / "[" e ws "]" }
}`, Inputs: []string{"1", "1+2*3^4!+5", "1*2+3<4", "1<2<3", "1<2=3<4", "-1^2*3", "--1+2", "-1<-2", "1^2^3*4", "1*-2^3+4", "2**3*4", "1+-2", "1[2+3]*4",
			"-1[2]^3!", "1+2*3^", "1+2*", "1^-", "1*2^(", "1<2+3*4^5!>6", " 1 + 2 * 3 ", "(1+2)*(3-4)^-5!", "1!!^2!!", "1=2=3", "-", "1+(2*3", "1**", ""}},
		{Name: "cuts of a returned operator", Src: `rule main = e $$ / [0-9+\-*^!?]* $$
rule e = #operators {
    operand [0-9]+
    operand "(" #cut e ")"
    level { infix left "+" #cut "+" / "-" }
    level { infix left "*" #cut }
    level { prefix "-" }
    level { infix right "^" }
    level { postfix "!" #cut "?" / "!!" }
}`, Inputs: []string{"1", "1++2", "1+2", "1-2++3", "1*2-3", "1*", "1-2*", "1^2*", "-1^2*", "1*2^", "1-2^", "1^2-", "1!?", "1!", "1!!", "1^2!", "-1!+2", "(1++2)-3", "(1+2)", "(1*", "1-(2", "1!!?", ""}},
		// An operator that a level in between refused because it does not associate, which the bound after the
		// right operand keeps the outer level from applying; and a cut in a prefix operator that fails a right
		// operand, whose failure ends no level but its own.
		{Name: "outcomes of a failed or refused right operand", Src: `rule main = e [+*=\-0-9]* $$
rule e = #operators {
    operand [0-9]
    level { infix left "+" }
    level { infix left "*" }
    level { infix none "=" }
    level { prefix "-" #cut "-" }
}`, Inputs: []string{"1", "1+2=3=4", "1*2=3=4", "1+2*3=4=5+6", "1+2*-3", "--1+2*-", "1+--2", "1*2+-3", "-", "1+", ""}},
		{Name: "captures of a returned operator", Src: `package v
type Num = node[string]
type Bin = { L Expr; Op node[string]; N node[string]; R Expr }
type Sub = { X Expr; I Expr }
type Expr ~ Num | Bin | Sub
var depth int = 0
@start
rule main Expr = e:expr $$ => $e
rule expr Expr = #operators {
    operand num
    operand "(" e:expr ")" => $e
    level {
        infix left o:"+" n:name => Bin{L: $lhs, Op: $o, N: $n, R: $rhs}
        infix left o:"+" => Bin{L: $lhs, Op: $o, N: $o, R: $rhs}
    }
    level { infix left {depth := depth + 1} o:"*" n:name {depth < 4} => Bin{L: $lhs, Op: $o, N: $n, R: $rhs} }
    level { infix right o:"^" n:name #cut => Bin{L: $lhs, Op: $o, N: $n, R: $rhs} }
    level { postfix "[" i:expr "]" => Sub{X: $lhs, I: $i} }
}
rule num Num = [0-9]
rule name = ([a-z]+) #atomic
`, Inputs: []string{"1", "1+2", "1+a2", "1*a2", "1*a2+b3", "1+a2*b3^c4", "1^a2^b3*c4", "1^a2*b3*c4*d5*e6", "1*a2[3+4]*b5", "1^a", "1^a+2", "1*a2^b", "1*a", "1+a2*b", "(1*a2)^b3[4]", "1^2", ""}},
		// A threshold rule (Threshold Entries in spec/runtime/parsing.md) whose operand ends one unit before the
		// threshold and whose operator ends at it with no operand after: only the application of the operator,
		// which the outcome of the inner level brings back, makes the evaluation long.
		{Name: "threshold reached by a returned operator", Src: `rule main = (w "x" / w "y" / w "+z" / w "*z" / w "z") $$
rule w = #operators {
    operand [ab]+
    level { infix left "+" }
    level { infix left "*" }
}`, Inputs: []string{as(14) + "+z", as(15) + "+z", as(15) + "*z", as(15) + "z", as(16) + "z", as(13) + "*a+z", as(7) + "+" + as(7) + "+z",
			as(7) + "*" + as(7) + "+z", as(15) + "+az", as(15) + "+?"}},
	}
}

// returnedCases are staticCases and returnedEdgeCases.
func returnedCases() []codegentest.Case { return append(staticCases(), returnedEdgeCases()...) }

// TestReturnedOperatorsUnits compares the parsers whose levels return their outcomes, Node, recognizer
// and typed, with the engine on returnedCases: results, expectations, errors and compute units, also
// with the values of the typed table in registers of their Go types.
func TestReturnedOperatorsUnits(t *testing.T) {
	t.Parallel()
	codegentest.NeedsBudgetControls(t)
	lowered := common.GenOptions{Opt: map[string]int{gobackend.ReturnedOperators: 1, typedlower.TypedLowering: 1}}
	for _, v := range []struct {
		name string
		opts common.GenOptions
	}{{"returned", returnedOperators}, {"returned, typed registers", lowered}} {
		t.Run(v.name, func(t *testing.T) {
			t.Parallel()
			for _, m := range codegentest.GeneratedParsersUnitsMismatches(t, "go", returnedCases(), v.opts, nil) {
				t.Error(m)
			}
		})
	}
	t.Run("typed values", func(t *testing.T) {
		t.Parallel()
		codegentest.GeneratedTypesCorpus(t, "go", returnedCases(), returnedOperators)
	})
}

// TestReturnedOperatorsInsertion compares the parsers whose levels return their outcomes with the
// engine in the missing-token mode: Node, typed and recognize-only.
func TestReturnedOperatorsInsertion(t *testing.T) {
	t.Parallel()
	cases := staticInsertionCases(t)
	codegentest.EachMode(t, func(t *testing.T) {
		for _, m := range codegentest.GeneratedParsersInsertionMismatches(t, "go", cases, returnedOperators, 8, nil) {
			t.Error(m)
		}
		for _, m := range codegentest.GeneratedTypesInsertionMismatches(t, "go", cases, returnedOperators, 8) {
			t.Error(m)
		}
		for _, m := range codegentest.GeneratedRecognizersMismatches(t, "go", cases, returnedOperators, 8, nil) {
			t.Error(m)
		}
	})
}

// TestReturnedOperatorsAgree compares the parsers whose levels return their outcomes with those whose
// levels share a carry on what the comparisons with the engine leave out (operatorFormsAgree): the
// smallest limits, reader parses, traces, the missing-token mode and Documents.
func TestReturnedOperatorsAgree(t *testing.T) {
	t.Parallel()
	returned := 0
	operatorFormsAgree(t, returnedOperators, common.GenOptions{}, func(name, first, second string) {
		if strings.Contains(second, "p.Settled") {
			t.Fatalf("%s: a parser without the setting returns outcomes", name)
		}
		if strings.Contains(first, returnedForm) {
			returned++
		}
	})
	if returned < 5 {
		t.Errorf("the levels of the Operators Rules of %d cases return their outcomes", returned)
	}
}

// TestReturnedOperatorsRules checks which Operators Rules take the form: those with an infix or postfix
// operator in which no operand and no infix operator can match without consuming input. The carry of
// every other rule can be taken by an iteration that does not follow a right operand.
func TestReturnedOperatorsRules(t *testing.T) {
	codegentest.PinOrdinary(t)
	rule := func(lines string) string { return "rule main = e $$\nrule e = #operators {\n" + lines + "\n}\n" }
	for _, c := range []struct {
		name, src string
		want      int
	}{
		{"consuming lines", rule(`operand "a"` + "\n" + `level { infix left "+" }`), 1},
		{"a postfix operator alone", rule(`operand "a"` + "\n" + `level { postfix "!" }`), 1},
		{"a cut and a capture", rule(`operand x:"a" #cut "b"` + "\n" + `level { infix left o:"+" #cut "+" }`), 1},
		{"an empty postfix operator", rule(`operand "a"` + "\n" + `level { postfix "!"? }`), 1},
		{"prefix operators alone", rule(`operand "a"` + "\n" + `level { prefix "-" }`), 0},
		{"operands alone", rule(`operand "a"`), 0},
		{"a nullable operand", rule(`operand "a"?` + "\n" + `level { infix left "+" }`), 0},
		{"a nullable second operand", rule(`operand "a"` + "\n" + `operand "b"*` + "\n" + `level { infix left "+" }`), 0},
		{"an empty infix operator", rule(`operand "a"` + "\n" + `level { infix left "" }`), 0},
		{"a nullable infix operator", rule(`operand "a"` + "\n" + `level { infix left "+"? }`), 0},
		{"an operand that can be inserted", rule(`operand "a" #missing` + "\n" + `level { infix left "+" }`), 0},
		{"an infix operator that can be inserted", rule(`operand "a"` + "\n" + `level { infix left "+" #missing }`), 0},
		{"a nullable operand of a called rule", rule(`operand f`+"\n"+`level { infix left "+" }`) + `rule f = "a"*` + "\n", 0},
	} {
		g, err := compiletest.Parse(c.src)
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		opts := returnedOperators
		opts.Package, opts.Start = "p", "main"
		code, err := codegentest.GenerateCode(t, g, opts)
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		if got := strings.Count(string(code), returnedForm); got != c.want {
			t.Errorf("%s: %d Operators Rules return their outcomes, want %d", c.name, got, c.want)
		}
	}
}

// TestReturnedOperatorsGrammars compares the parsers of the grammars of operatorGrammarsAgree generated
// with levels that return their outcomes with the engine.
func TestReturnedOperatorsGrammars(t *testing.T) {
	t.Parallel()
	want := map[string]int{"cel": 2, "cue": 1, "golang": 4, "python": 3, "duckdb": 7, "typescript": 6}
	operatorGrammarsAgree(t, returnedOperators, func(t *testing.T, grammar, code string) {
		if got := strings.Count(code, returnedForm); got != want[grammar] {
			t.Errorf("%d Operators Rules return their outcomes, want %d", got, want[grammar])
		}
	})
}

// operatorGrammarsAgree compares the parsers of the grammars of testdata/grammars that have Operators
// Rules, generated with opts, with the engine on their inputs: results, errors and compute units. The
// default tier takes the two smallest. check checks the code of the parser of a grammar.
func operatorGrammarsAgree(t *testing.T, opts common.GenOptions, check func(t *testing.T, grammar, code string)) {
	codegentest.NeedsBudgetControls(t)
	root := codegentest.ModuleRoot()
	for _, name := range []string{"cel", "cue", "golang", "python", "duckdb", "typescript"} {
		t.Run(name, func(t *testing.T) {
			if !codegentest.Long() && name != "cel" && name != "cue" {
				t.Skip("long tier only: a larger grammar")
			}
			t.Parallel()
			dir := filepath.Join(root, "testdata", "grammars", name)
			src, err := os.ReadFile(filepath.Join(dir, name+".sxir"))
			if err != nil {
				t.Fatal(err)
			}
			c := codegentest.Case{Name: name, Src: string(src)}
			files, err := filepath.Glob(filepath.Join(dir, "*.txt"))
			if err != nil || len(files) == 0 {
				t.Fatalf("%d inputs, %v", len(files), err)
			}
			for _, f := range files {
				in, err := os.ReadFile(f)
				if err != nil {
					t.Fatal(err)
				}
				// The input, and the input cut in the middle of an expression.
				c.Inputs = append(c.Inputs, string(in), string(in[:len(in)*2/3]))
			}
			ast, err := compiletest.Parse(c.Src)
			if err != nil {
				t.Fatal(err)
			}
			o := opts
			o.Package, o.Start = "p", "main"
			code, err := codegentest.GenerateCode(t, ast, o)
			if err != nil {
				t.Fatal(err)
			}
			check(t, name, string(code))
			for _, m := range codegentest.GeneratedParsersUnitsMismatches(t, "go", []codegentest.Case{c}, opts, nil) {
				t.Error(codegentest.Clip(m, 3000))
			}
		})
	}
}

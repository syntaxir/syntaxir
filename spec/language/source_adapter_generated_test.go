package language_test

import (
	"context"
	"math/rand"
	"regexp"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/driver"
	"syntaxir.dev/sxir/internal/driver/entry"
	"syntaxir.dev/sxir/internal/frontend"
	"syntaxir.dev/sxir/internal/frontend/check"
	"syntaxir.dev/sxir/internal/runtime/engine"
	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/internal/testing/compiletest"
	"syntaxir.dev/sxir/pkg/grammar/ast"
	sxirinput "syntaxir.dev/sxir/pkg/runtime/input"
	"syntaxir.dev/sxir/pkg/runtime/value"
)

// TestGeneratedSourceParserMatchesEngine runs the canonical grammar as a generated Go parser on the
// sources of the differential tests (the grammars of the repository, the documentation examples and
// mutated windows of them) and requires the trees, with their positions, and the errors of the engine.
// The comparisons with the hand-written parser read the typed values of the checked-in parser; this
// test holds the generated parser to the engine, which the tests of mutated grammars run.
func TestGeneratedSourceParserMatchesEngine(t *testing.T) {
	t.Parallel()
	if testing.Short() {
		t.Skip("builds generated code")
	}
	goBin := "go"
	// The generator and the comparison compile with the engine, as the tests of the generator do.
	codegentest.Compile = driver.Compiler(func(_ context.Context, g *ast.Grammar, opts check.Options) (*frontend.Result, func(driver.Role) (*frontend.Result, error), error) {
		prog, err := entry.Compile(g, entry.Options{Compile: opts})
		if err != nil {
			return nil, nil, err
		}
		return entry.Checked(prog), func(role driver.Role) (*frontend.Result, error) { return entry.Derive(prog, role) }, nil
	})
	codegentest.Reference = func(t *testing.T, src string, opts check.Options) codegentest.ReferenceParse {
		g, err := compiletest.Parse(src)
		if err != nil {
			t.Fatal(err)
		}
		prog, err := entry.Compile(g, entry.Options{Compile: opts})
		if err != nil {
			t.Fatal(err)
		}
		return func(input string, bytes, recognize bool, missing int, units *uint64) (value.Node, error) {
			unit := sxirinput.CodePoints
			if bytes {
				unit = sxirinput.Bytes
			}
			return prog.ParseWith("main", input, engine.ParseOptions{Unit: unit, Recognize: recognize, Expectations: true, MissingTokens: missing, ComputeReport: units})
		}
	}
	_, self := sourceGrammar(t)
	corpus := mutationCorpus(t)
	inputs := append([]string(nil), corpus...)
	inputs = append(inputs, frontendRejections...)
	inputs = append(inputs, frontendAgreements...)
	rng := rand.New(rand.NewSource(31))
	for i := 0; i < generatedMutations; i++ {
		inputs = append(inputs, mutatedSource(rng, corpus))
	}
	cases := []codegentest.Case{{Name: "sxir.sxir", Src: self, Inputs: inputs}}
	// Control: the generated parser builds the name of a rule from the expression of its body. The
	// comparison must notice.
	t.Run("control", func(t *testing.T) {
		t.Parallel()
		hits := 0
		got := codegentest.GeneratedParsersMismatches(t, goBin, cases, common.GenOptions{}, func(code []byte) []byte {
			changed, n := ruleNameFromExpr(string(code))
			hits += n
			return []byte(changed)
		})
		if hits == 0 {
			t.Fatal("the generated parser has no construction of a rule to change")
		}
		if len(got) == 0 {
			t.Errorf("the comparison does not notice a changed rule name (%d changes)", hits)
		}
	})
	t.Run("values", func(t *testing.T) {
		t.Parallel()
		codegentest.GeneratedParsersCorpus(t, goBin, cases, common.GenOptions{})
	})
	t.Run("source info", func(t *testing.T) {
		t.Parallel()
		codegentest.GeneratedParsersCorpus(t, goBin, cases, common.GenOptions{SourceInfo: true})
	})
}

// ruleNameFromExpr changes the action of the generated parser that makes a RuleDef so that it reads
// the Name of the rule's body from its Expr member, and reports how many reads it changed. The action
// makes the RuleDef with ActionStruct of a struct kind that names the type RuleDef. It is a function of
// the rule, or a part of the function that ends the rule (rule-ends), which reads the captures from
// variables that count from 1.
func ruleNameFromExpr(code string) (string, int) {
	from := regexp.MustCompile(`(c\.Cap\(1\)|rt\.UnboxNode\(x2\)), "Name", "Name"\)`)
	kind := regexp.MustCompile(`(?m)^var (structKind\d+) = rt\.StructKind\("RuleDef"[,)]`).FindStringSubmatch(code)
	if kind == nil {
		return code, 0
	}
	made := strings.Index(code, "c.ActionStruct("+kind[1]+", ")
	if made < 0 {
		return code, 0
	}
	starts := regexp.MustCompile(`(?m)^func |\.Action = func\(`).FindAllStringIndex(code[:made], -1)
	if starts == nil {
		return code, 0
	}
	action := starts[len(starts)-1][0]
	body := code[action:made]
	n := len(from.FindAllStringIndex(body, -1))
	return code[:action] + from.ReplaceAllString(body, `${1}, "Expr", "Expr")`) + code[made:], n
}

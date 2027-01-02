package print_test

import (
	"maps"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/backend/codegen/golang/print"
	"syntaxir.dev/sxir/internal/testing/codegentest"
)

func TestGeneratedGoActionContextAndExpressions(t *testing.T) {
	t.Parallel()
	codegentest.EachMode(t, testGeneratedGoActionContextAndExpressions)
}

func testGeneratedGoActionContextAndExpressions(t *testing.T) {
	generate := func(action string, opt map[string]int) string {
		grammar, err := parseTest(`type Result = { Text string; N int }
rule main Result = (x:leaf / [a-z]) => ` + action + `
rule leaf = "a"
`)
		if err != nil {
			t.Fatal(err)
		}
		code, err := codegentest.GenerateCode(t, grammar, common.GenOptions{Package: "hygiene", Start: "main", Types: true, Opt: opt})
		if err != nil {
			t.Fatal(err)
		}
		return string(code)
	}
	const cannotFail, canFail = `Result{Text: "ok"}`, `Result{N: 1 / len($x)}`
	for _, c := range []struct {
		name, action string
		opt          map[string]int
		names        int // the actions that name their rule
	}{
		{"an action that cannot fail, on registers", cannotFail, typedLoweringOn, 0}, // it opens no context, and nothing reads the name
		{"an action that can fail, on registers", canFail, typedLoweringOn, 1},
		{"an action that cannot fail, on dynamic values", cannotFail, typedLoweringOff, 1},
		{"an action that can fail, on dynamic values", canFail, typedLoweringOff, 1},
	} {
		// The fast tier writes the actions a second time, so they are counted in a parser without it.
		exact := maps.Clone(c.opt)
		exact[print.FastTier] = 0
		source := generate(c.action, exact)
		// Actions never nest and only an action's errors reach the parse-level handler that reads
		// p.Where, so a direct action names its rule and leaves it set.
		if n := strings.Count(source, `p.Where = "main"`); n != c.names || strings.Contains(source, "p.Where = w") {
			t.Fatalf("%s: a direct typed action names its rule %d times, want %d:\n%s", c.name, n, c.names, source)
		}
		for _, source := range []string{source, generate(c.action, c.opt)} {
			if strings.Contains(source, "p.Depth+0") {
				t.Fatalf("%s: generated Go contains a zero-depth addition", c.name)
			}
			if strings.Contains(source, "!!(") {
				t.Fatalf("%s: generated Go contains a double-negated first-character condition", c.name)
			}
		}
	}
}

func TestGeneratedLibWritesStringPartsWithoutConcatenation(t *testing.T) {
	t.Parallel()
	for _, fragment := range []string{
		strings.Join([]string{`b.WriteString("`, "`", `" + v + "`, "`", `")`}, ""),
		`b.WriteString("(" + n.Type())`,
		`b.WriteString(f.Name + "=")`,
	} {
		if strings.Contains(libSource, fragment) {
			t.Errorf("generated library still concatenates in WriteString: %s", fragment)
		}
	}
}

func TestGeneratedDirectActionErrorContextAndParserReuse(t *testing.T) {
	t.Parallel()
	codegentest.EachMode(t, testGeneratedDirectActionErrorContextAndParserReuse)
}

func testGeneratedDirectActionErrorContextAndParserReuse(t *testing.T) {
	cases := []codegentest.Case{{
		Name: "typed/direct_action_error_context_and_reuse",
		Src: `type Result = { N int }
rule main Result = child
rule child Result = x:"a"? => Result{N: 1 / len($x)}
`,
		Inputs: []string{"", "a", "x"},
	}, {
		// The failing action runs after another rule's action succeeded.
		Name: "typed/direct_action_error_context_after_action",
		Src: `type Result = { N int }
rule main Result = f:first second => $f
rule first Result = x:"a" => Result{N: 1}
rule second Result = y:"b"? => Result{N: 1 / len($y)}
`,
		Inputs: []string{"a", "ab", "b"},
	}}
	codegentest.GeneratedTypesCorpus(t, "go", cases, codegentest.ConvertRoute(), 1)
	codegentest.GeneratedTypesCorpusTyped(t, "go", cases, common.GenOptions{Opt: typedLoweringOff}, codegentest.ConvertRoute(), 1)
}

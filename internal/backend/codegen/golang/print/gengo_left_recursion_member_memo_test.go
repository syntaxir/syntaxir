package print_test

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/runtime/engine"
	"syntaxir.dev/sxir/internal/testing/childexec"
	"syntaxir.dev/sxir/internal/testing/codegentest"
)

const memberMemoSource = `@start
rule main = a $$
rule a = c "+" / "n"
rule c = "(" c ")" "y" / "(" c ")" "z" / a`

// typedMemberMemoSource is memberMemoSource with typed values, so that ParseValue runs the typed
// library.
const typedMemberMemoSource = `type D = { N int }
@start
rule main D = e:a $$ => $e
rule a D = sum / zero
rule sum D = x:c "+" => D{N: $x.N}
rule zero D = "n" => D{N: 0}
rule c D = up / uz / a
rule up D = "(" x:c ")" "y" => D{N: $x.N + 1}
rule uz D = "(" x:c ")" "z" => D{N: $x.N + 1}
`

// TestGeneratedLeftRecursionMemberMemoLinear checks that generated Go parsers memoize the
// members of a left-recursion cycle that are not its leader: the Parse, Recognize and typed
// ParseValue of a member reached from two call sites at one position take a number of steps in
// proportion to the input, and give the engine's results.
func TestGeneratedLeftRecursionMemberMemoLinear(t *testing.T) {
	t.Parallel()
	codegentest.EachMode(t, testGeneratedLeftRecursionMemberMemoLinear)
}

func testGeneratedLeftRecursionMemberMemoLinear(t *testing.T) {
	if testing.Short() {
		t.Skip("builds generated code")
	}
	goBin := filepath.Join(runtime.GOROOT(), "bin", "go")
	if _, err := os.Stat(goBin); err != nil {
		t.Skip("go command not found")
	}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte(codegentest.GoMod("codegentest")), 0o644); err != nil {
		t.Fatal(err)
	}
	opts := common.GenOptions{Start: "main", Recognize: true}
	codegentest.GeneratePackage(t, dir, "g", mustParse(memberMemoSource), opts)
	opts.Types = true
	if code := codegentest.GeneratePackage(t, dir, "tg", mustParse(typedMemberMemoSource), opts); !strings.Contains(code, "TParse(trules") {
		t.Fatal("typed library is not exercised")
	}
	prog := compileBare(t, memberMemoSource)
	typed := compileBare(t, typedMemberMemoSource)
	input := func(n int) string { return strings.Repeat("(", n) + "n" + strings.Repeat(")z", n) + "+" }
	// 2^n steps without the memo, far beyond the budget below at n = 300.
	sizes := []int{12, 300}
	var want strings.Builder
	for _, n := range sizes {
		in := input(n)
		node, err := prog.ParseWith("main", in, engine.ParseOptions{})
		v, typedErr := typed.ParseWith("main", in, engine.ParseOptions{})
		fmt.Fprintf(&want, "%s %v | %s\n", codegentest.ResultJSON(node, err), typedErr, typedN(v))
	}
	var limit, typedLimit string
	if codegentest.FixtureBudgetControls(t) {
		limit = "g.WithLimits(g.Limits{Compute: 1 << 20})"
		typedLimit = "tg.WithLimits(tg.Limits{Compute: 1 << 20})"
	}
	main := `package main

import (
	"encoding/json"
	"fmt"
	"strings"

	"codegentest/g"
	"codegentest/tg"
)

func main() {
	for _, n := range []int{` + fmt.Sprint(sizes[0], ", ", sizes[1]) + `} {
		in := strings.Repeat("(", n) + "n" + strings.Repeat(")z", n) + "+"
		node, err := g.Parse(in` + comma(limit) + `)
		out := map[string]any{"node": node}
		if err != nil {
			out["err"] = err.Error()
		}
		b, _ := json.Marshal(out)
		if err := g.Recognize(in` + comma(limit) + `); err != nil {
			panic(err)
		}
		v, typedErr := tg.ParseValue(in` + comma(typedLimit) + `)
		fmt.Printf("%s %v | ", b, typedErr)
		if v == nil {
			fmt.Println("<nil>")
		} else {
			fmt.Println(v.N)
		}
	}
}
`
	if err := os.WriteFile(filepath.Join(dir, "main.go"), []byte(main), 0o644); err != nil {
		t.Fatal(err)
	}
	// Without the memo the ordinary form runs for ages at n = 300; fail instead of waiting.
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	cmd := childexec.CommandContext(ctx, goBin, "run", ".")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), codegentest.GoFlagsEnv, "GOTOOLCHAIN=local")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("go run: %v\n%s", err, out)
	}
	if string(out) != want.String() {
		t.Fatalf("generated\n%s\nengine\n%s", out, want.String())
	}
}

// comma returns ", " and the option, or nothing without an option.
func comma(option string) string {
	if option == "" {
		return ""
	}
	return ", " + option
}

// TestGeneratedLeftRecursionMemberMemoStale checks that generated Go parsers (untyped and typed)
// give the engine's results on grammars where a memoized member result could go stale while a
// leader grows. TestLeftRecursionMemberMemoStale in the engine checks that the engine gives the
// results of the grammars compiled without a memo.
func TestGeneratedLeftRecursionMemberMemoStale(t *testing.T) {
	t.Parallel()
	codegentest.EachMode(t, testGeneratedLeftRecursionMemberMemoStale)
}

func testGeneratedLeftRecursionMemberMemoStale(t *testing.T) {
	if testing.Short() {
		t.Skip("builds generated code")
	}
	goBin := filepath.Join(runtime.GOROOT(), "bin", "go")
	if _, err := os.Stat(goBin); err != nil {
		t.Skip("go command not found")
	}
	cases := append(codegentest.LeftRecursionMemberCases(), codegentest.LeftRecursionMemberSeedCases()...)
	t.Run("untyped", func(t *testing.T) {
		t.Parallel()
		codegentest.GeneratedParsersCorpus(t, goBin, cases, common.GenOptions{})
	})
	t.Run("typed", func(t *testing.T) {
		t.Parallel()
		codegentest.GeneratedTypesCorpus(t, goBin, cases, common.GenOptions{}, len(cases))
	})
}

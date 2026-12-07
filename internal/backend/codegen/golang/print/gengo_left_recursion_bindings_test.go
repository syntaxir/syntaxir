package print_test

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/frontend/check"
	"syntaxir.dev/sxir/internal/runtime/engine"
	"syntaxir.dev/sxir/internal/testing/childexec"
	"syntaxir.dev/sxir/internal/testing/codegentest"
	sxirruntime "syntaxir.dev/sxir/pkg/runtime"
	"syntaxir.dev/sxir/pkg/runtime/input"
	"syntaxir.dev/sxir/pkg/runtime/value"
)

// typedLRBindingSource is lrBindingSource with typed values, so that ParseValue runs the typed
// library: step binds k before its left call of R, which reads k in seed.
const typedLRBindingSource = `type Doc = { N int }
var k int
@start
rule main Doc = e:R $$ => $e
rule R Doc = step / seed
rule step Doc = {k := k + 1} p:R "x" => Doc{N: $p.N + 1}
rule seed Doc = {k < 1000} "x" => Doc{N: 1}
`

// TestGeneratedLeftRecursionGuardIgnoresVariables is TestLeftRecursionGuardIgnoresVariables
// for generated Go parsers: Parse, Recognize and the typed ParseValue of a left-recursive rule
// re-entered with other variable values match the engine instead of nesting until the limit.
func TestGeneratedLeftRecursionGuardIgnoresVariables(t *testing.T) {
	t.Parallel()
	codegentest.EachMode(t, testGeneratedLeftRecursionGuardIgnoresVariables)
}

func testGeneratedLeftRecursionGuardIgnoresVariables(t *testing.T) {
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
	opts := common.GenOptions{Start: "main", Recognize: true, MaxDepth: 400, LeftRecursionBindings: true}
	codegentest.GeneratePackage(t, dir, "g", mustParse(codegentest.LRBindingSource), opts)
	opts.Types = true
	if code := codegentest.GeneratePackage(t, dir, "tg", mustParse(typedLRBindingSource), opts); !strings.Contains(code, "TParse(trules") {
		t.Fatal("typed library is not exercised")
	}
	prog := compileBare(t, codegentest.LRBindingSource, check.Options{LeftRecursionBindings: true})
	typed := compileBare(t, typedLRBindingSource, check.Options{LeftRecursionBindings: true})
	controls := codegentest.FixtureBudgetControls(t)
	var limited, typedLimited string
	if controls {
		limited, typedLimited = "g.WithLimits(g.Limits{Compute: 1 << 40})", "tg.WithLimits(tg.Limits{Compute: 1 << 40})"
	}
	var want strings.Builder
	var quoted []string
	for _, in := range codegentest.LRBindingInputs {
		quoted = append(quoted, strconv.Quote(in))
		for _, unit := range []input.PositionUnit{input.CodePoints, input.Bytes} {
			o := engine.ParseOptions{Expectations: true, Unit: unit, Limits: sxirruntime.Limits{Depth: 400}}
			n, err := prog.ParseWith("main", in, o)
			_, recErr := prog.ParseWith("main", in, engine.ParseOptions{Expectations: true, Unit: unit, Limits: sxirruntime.Limits{Depth: 400}, Recognize: true})
			v, typedErr := typed.ParseWith("main", in, o)
			line := fmt.Sprintf("%s %v %v | %v\n", codegentest.ResultJSON(n, err), recErr, typedErr, typedN(v))
			want.WriteString(line)
			if controls {
				// The same under a step limit, which takes the controlled memo lookups.
				want.WriteString(line)
			}
		}
	}
	limitedRun := ""
	if controls {
		limitedRun = "\n\t\t\trun(in, []g.ParseOption{g.WithUnit(u), " + limited + "}, []tg.ParseOption{tg.WithUnit(tu), " + typedLimited + "})"
	}
	main := `package main

import (
	"encoding/json"
	"fmt"

	"codegentest/g"
	"codegentest/tg"
)

func run(in string, o []g.ParseOption, to []tg.ParseOption) {
	n, err := g.Parse(in, o...)
	out := map[string]any{"node": n}
	if err != nil {
		out["err"] = err.Error()
	}
	b, _ := json.Marshal(out)
	recErr := g.Recognize(in, o...)
	v, typedErr := tg.ParseValue(in, to...)
	fmt.Printf("%s %v %v | ", b, recErr, typedErr)
	if v == nil {
		fmt.Println("<nil>")
	} else {
		fmt.Println(v.N)
	}
}

func main() {
	for _, in := range []string{` + strings.Join(quoted, ", ") + `} {
		for _, bytes := range []bool{false, true} {
			u, tu := g.CodePoints, tg.CodePoints
			if bytes {
				u, tu = g.Bytes, tg.Bytes
			}
			run(in, []g.ParseOption{g.WithUnit(u)}, []tg.ParseOption{tg.WithUnit(tu)})` + limitedRun + `
		}
	}
}
`
	if err := os.WriteFile(filepath.Join(dir, "main.go"), []byte(main), 0o644); err != nil {
		t.Fatal(err)
	}
	cmd := childexec.Command(goBin, "run", ".")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), codegentest.GoFlagsEnv, "GOTOOLCHAIN=local")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("go run: %v\n%s", err, out)
	}
	if string(out) != want.String() {
		t.Fatalf("generated\n%s\nengine\n%s", out, want.String())
	}
	if !strings.Contains(want.String(), "| 10\n") {
		t.Fatalf("the engine does not grow the typed seed:\n%s", want.String())
	}
}

// typedN returns the field N of an engine value of typedLRBindingSource.
func typedN(n value.Node) string {
	if !n.IsValid() {
		return "<nil>"
	}
	return fmt.Sprint(n.Field("N"))
}

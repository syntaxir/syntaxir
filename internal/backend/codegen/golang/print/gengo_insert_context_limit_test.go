package print_test

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/runtime/engine"
	"syntaxir.dev/sxir/internal/testing/childexec"
	"syntaxir.dev/sxir/internal/testing/codegentest"
	sxirruntime "syntaxir.dev/sxir/pkg/runtime"
)

// TestGeneratedInsertInContextLimitDecision checks that a generated Go parser decides the compute limit
// as the engine does on codegentest.InsertInContextCase, whose calls of a rule that inserts in a context
// count nothing for the errors they recover: at the engine's units the parse succeeds, and one unit
// below it ends with the compute limit.
func TestGeneratedInsertInContextLimitDecision(t *testing.T) {
	t.Parallel()
	goBin := skipRunsGoBin(t)
	codegentest.NeedsBudgetControls(t)
	c := codegentest.InsertInContextCase
	const missing = 8
	prog := mustCompile(t, c.Src)
	var limits []uint64
	var want []string
	for _, in := range c.Inputs {
		var n uint64
		// A parse that recovers returns its tree with its syntax errors.
		if _, err := prog.ParseWith("", in, engine.ParseOptions{MissingTokens: missing, ComputeReport: &n}); limitOutcome(err) == "compute-limit" {
			t.Fatal(err)
		}
		for _, l := range []uint64{n, n - 1} {
			limits = append(limits, l)
			o := engine.ParseOptions{MissingTokens: missing}
			o.Limits.Compute = l
			_, err := prog.ParseWith("", in, o)
			if (l < n) != (limitOutcome(err) == "compute-limit") {
				t.Fatalf("engine, %q at a compute limit of %d of its %d units: %v", in, l, n, err)
			}
			want = append(want, fmt.Sprintf("%q %d: %s", in, l, limitOutcome(err)))
		}
	}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte(codegentest.GoMod("codegentest")), 0o644); err != nil {
		t.Fatal(err)
	}
	codegentest.GeneratePackage(t, dir, "g", mustParse(c.Src), common.GenOptions{Start: "main"})
	var cases strings.Builder
	k := 0
	for _, in := range c.Inputs {
		for range 2 {
			fmt.Fprintf(&cases, "{%q, %d}, ", in, limits[k])
			k++
		}
	}
	main := fmt.Sprintf(`package main

import (
	"errors"
	"fmt"

	"codegentest/g"
	sxirruntime "syntaxir.dev/sxir/pkg/runtime"
)

func main() {
	for _, c := range []struct {
		in    string
		limit uint64
	}{%s} {
		_, err := g.Parse(c.in, sxirruntime.WithMissingTokens(%d), sxirruntime.WithLimits(sxirruntime.Limits{Compute: c.limit}))
		outcome := "error"
		var le *sxirruntime.LimitError
		if err == nil {
			outcome = "ok"
		} else if errors.As(err, &le) && le.Kind == sxirruntime.LimitCompute {
			outcome = "compute-limit"
		}
		fmt.Printf("%%q %%d: %%s\n", c.in, c.limit, outcome)
	}
}
`, cases.String(), missing)
	if err := os.WriteFile(filepath.Join(dir, "main.go"), []byte(main), 0o644); err != nil {
		t.Fatal(err)
	}
	cmd := childexec.Command(goBin, "run", ".")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GOFLAGS=-mod=mod -trimpath", "GOTOOLCHAIN=local")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if got, w := strings.TrimSuffix(string(out), "\n"), strings.Join(want, "\n"); got != w {
		t.Errorf("generated:\n%s\nengine:\n%s", got, w)
	}
}

// limitOutcome names the outcome of a parse for the comparisons of limit decisions: "ok", "compute-limit"
// or "error".
func limitOutcome(err error) string {
	var le *sxirruntime.LimitError
	switch {
	case err == nil:
		return "ok"
	case errors.As(err, &le) && le.Kind == sxirruntime.LimitCompute:
		return "compute-limit"
	}
	return "error"
}

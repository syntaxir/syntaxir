package print_test

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/runtime/engine"
	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/internal/testing/tooltest"
	sxirruntime "syntaxir.dev/sxir/pkg/runtime"
)

// insertContextLimitScript parses each input of CASES at its compute limit with LIMIT missing tokens
// and reports the outcome: ok, compute-limit or error.
const insertContextLimitScript = `
{
  const out: string[] = [];
  for (const [input, limit] of CASES as [string, number][]) {
    const r = parseWithOptions(input, { missingTokens: MISSING, limits: { compute: limit } });
    const e = r.error as { kind?: string } | null;
    out.push(JSON.stringify(input) + " " + limit + ": " + (e === null ? "ok" : e.kind === "compute-limit" ? "compute-limit" : "error"));
  }
  console.log(out.join("\n"));
}
`

// TestTSInsertInContextLimitDecision checks that a generated TypeScript parser decides the compute limit
// as the engine does on codegentest.InsertInContextCase, whose calls of a rule that inserts in a context
// count nothing for the errors they recover: at the engine's units the parse ends as the engine's does,
// and one unit below it ends with the compute limit.
func TestTSInsertInContextLimitDecision(t *testing.T) {
	node := tooltest.RequireNode(t)
	c := codegentest.InsertInContextCase
	const missing = "8"
	prog := mustCompile(t, c.Src)
	var cases [][]any
	var want []string
	for _, in := range c.Inputs {
		var n uint64
		// A parse that recovers returns its tree with its syntax errors.
		if _, err := prog.ParseWith("", in, engine.ParseOptions{MissingTokens: 8, ComputeReport: &n}); err != nil && !isSyntax(err) {
			t.Fatal(err)
		}
		for _, l := range []uint64{n, n - 1} {
			o := engine.ParseOptions{MissingTokens: 8}
			o.Limits.Compute = l
			_, err := prog.ParseWith("", in, o)
			outcome := "error"
			var le *sxirruntime.LimitError
			if err == nil {
				outcome = "ok"
			} else if errors.As(err, &le) && le.Kind == sxirruntime.LimitCompute {
				outcome = "compute-limit"
			}
			if (l < n) != (outcome == "compute-limit") {
				t.Fatalf("engine, %q at a compute limit of %d of its %d units: %v", in, l, n, err)
			}
			q, _ := json.Marshal(in)
			want = append(want, string(q)+" "+jsonNumber(l)+": "+outcome)
			cases = append(cases, []any{in, l})
		}
	}
	g, err := parseTest(c.Src)
	if err != nil {
		t.Fatal(err)
	}
	code, err := codegentest.GenerateTSBundle(g, common.GenOptions{Start: "main"})
	if err != nil {
		t.Fatal(err)
	}
	quoted, err := json.Marshal(cases)
	if err != nil {
		t.Fatal(err)
	}
	script := strings.NewReplacer("CASES", string(quoted), "MISSING", missing).Replace(insertContextLimitScript)
	dir := t.TempDir()
	for name, content := range map[string]string{"package.json": `{"type": "module"}`, "parser.ts": string(code) + script, "main.ts": `import "./parser.ts";` + "\n"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	out, _ := tooltest.NodeCombinedOutput(t, node, dir, "main.ts")
	if got, w := strings.TrimSpace(string(out)), strings.Join(want, "\n"); got != w {
		t.Errorf("generated:\n%s\nengine:\n%s", codegentest.Clip(got, 0), w)
	}
}

func jsonNumber(n uint64) string {
	b, _ := json.Marshal(n)
	return string(b)
}

// isSyntax reports a syntax error, which a parse with missing tokens may return with its tree.
func isSyntax(err error) bool {
	var le *sxirruntime.LimitError
	return !errors.As(err, &le)
}

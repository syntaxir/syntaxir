package print_test

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/internal/testing/tooltest"
)

// TestGeneratedTSMemoLookaheadState checks that generated TypeScript parsers bound the evaluations
// of calls that alternate between lookahead states, as the engine does: a parse and a recognition,
// without and with limit controls, evaluate the rule a of codegentest.MemoLookaheadCases as often as
// the engine does, whether or not its result has recovered errors. An input that a #recover recovers
// fails the strict pass, and the recovery pass evaluates a again, so a twice as often in all, as in
// the engine's TestMemoLookaheadStateEvaluations.
func TestGeneratedTSMemoLookaheadState(t *testing.T) {
	t.Parallel()
	if testing.Short() {
		t.Skip("runs generated TypeScript")
	}
	node := tooltest.RequireNode(t)
	dir := t.TempDir()
	write := func(name string, content []byte) {
		if err := os.WriteFile(filepath.Join(dir, name), content, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("package.json", []byte(`{"type":"module"}`))
	var main strings.Builder
	main.WriteString("const evals = (m, run) => {\n" +
		"  const profile = new m.Profile();\n" +
		"  run({ profile });\n" +
		"  const r = profile.snapshot().rules.find((r) => r.rule === \"a\");\n" +
		"  return r === undefined ? -1 : r.evals;\n" +
		"};\n")
	cases := codegentest.MemoLookaheadCases()
	for i, c := range cases {
		in := strconv.Quote(c.Input)
		// g has no limit controls; l has them, under the default limits.
		var line []string
		for _, pkg := range []string{fmt.Sprintf("g%d", i), fmt.Sprintf("l%d", i)} {
			code, err := codegentest.GenerateTSBundle(mustParse(c.Src), common.GenOptions{Start: "s", Recognize: true, Observability: true, NoLimitControls: pkg[0] != 'l'})
			if err != nil {
				t.Fatalf("%s: %v", c.Name, err)
			}
			write(pkg+".ts", code)
			fmt.Fprintf(&main, "import * as %s from \"./%[1]s.ts\";\n", pkg)
			line = append(line, fmt.Sprintf("evals(%s, (o) => %[1]s.parseWithOptions(%[2]s, o))", pkg, in),
				fmt.Sprintf("evals(%s, (o) => %[1]s.recognizeWithOptions(%[2]s, o))", pkg, in))
		}
		fmt.Fprintf(&main, "console.log(%s);\n", strings.Join(line, ", "))
	}
	write("main.mjs", []byte(main.String()))
	out, err := tooltest.NodeCombinedOutput(t, node, dir, "main.mjs")
	if err != nil {
		t.Fatalf("node: %v\n%s", err, out)
	}
	lines := strings.Split(strings.TrimSuffix(string(out), "\n"), "\n")
	if len(lines) != len(cases) {
		t.Fatalf("got %d lines, want %d\n%s", len(lines), len(cases), out)
	}
	for i, c := range cases {
		got := strings.Fields(lines[i])
		evals, recognized := c.Evals, c.Recognized
		if strings.Contains(c.Src, "#recover") {
			evals, recognized = 2*evals, 2*recognized
		}
		want := strings.Fields(strings.Repeat(fmt.Sprintf("%d %d ", evals, recognized), 2))
		if strings.Join(got, " ") != strings.Join(want, " ") {
			t.Errorf("%s: a evaluated %v times (parse, recognition; then with limit controls), want %v", c.Name, got, want)
		}
	}
}

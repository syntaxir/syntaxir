package print_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/internal/testing/tooltest"
)

// documentReachScript parses a Document 40 times, each time after an edit of the text that a binding
// reads, and reports whether each parse from the third on retains as many entries as the second.
const documentReachScript = `
{
  const { document } = createDocument("a xxxx");
  const d = document!;
  const memo = (d as unknown as { memo: { strict: { entries: number } } }).memo.strict;
  let live = 0;
  let out = "steady";
  for (let i = 0; i < 40; i++) {
    const { error } = d.parse();
    if (error !== null) throw error;
    if (i === 1) live = memo.entries;
    if (i > 1 && memo.entries !== live) {
      out = "parse " + i + " retains " + memo.entries + " entries, the second " + live;
      break;
    }
    const e = d.edit(0, 1, i % 2 === 0 ? "b" : "c");
    if (e !== null) throw e;
  }
  console.log(live > 0 ? out : "no entries");
}
`

// TestTSDocumentDropsEntriesOutOfReach checks that the entries that a Document of a generated TypeScript
// parser retains under the assignments of earlier parses do not add up: a walk of their chain removes them,
// though they do not lag. As a negative control, a parser whose Document parses do not say which assignments
// are of earlier parses must fail.
func TestTSDocumentDropsEntriesOutOfReach(t *testing.T) {
	g, err := parseTest(`var v string
rule main = n:name {v := text($n)} " " late late late late $$
rule late = "x" {v != "z"}
rule name = [a-y] #atomic`)
	if err != nil {
		t.Fatal(err)
	}
	code, err := codegentest.GenerateTSBundle(g, common.GenOptions{Start: "main", Document: true})
	if err != nil {
		t.Fatal(err)
	}
	node := tooltest.RequireNode(t)
	run := func(src string) string {
		dir := t.TempDir()
		for name, content := range map[string]string{"package.json": `{"type": "module"}`, "parser.ts": src + documentReachScript, "main.ts": `import "./parser.ts";` + "\n"} {
			if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		out, err := tooltest.NodeCombinedOutput(t, node, dir, "main.ts")
		if err != nil {
			t.Fatalf("node: %v\n%s", err, out)
		}
		return strings.TrimSpace(string(out))
	}
	if got := run(string(code)); got != "steady" {
		t.Error(got)
	}
	const reach = "this.reach = this.assignments;"
	if n := strings.Count(string(code), reach); n != 1 {
		t.Fatalf("the parser has %q %d times, want once", reach, n)
	}
	if got := run(strings.Replace(string(code), reach, "", 1)); !strings.Contains(got, "retains") {
		t.Errorf("without the reach of the assignments: %s, want more entries", got)
	}
}

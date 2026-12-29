package print_test

import (
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/pkg/grammar/ast"
)

// documentHistoryDropScript makes edits on both sides of each boundary of the rule for the edits that drop the
// history of a Document (spec/runtime/documents.md, Edits), and compares every parse with a parse of the text from
// scratch. Each edit is [start, end, inserted units, whether it drops the history]. It prints "ok" or the first edit
// that is wrong.
const documentHistoryDropScript = `import * as p from "./parser.ts";
declare const process: { exit(code: number): never };
function fail(why: string): never { console.log(why); return process.exit(0); }
type Edit = [number, number, number, boolean];
const text = (n: number): string => n === 0 ? "" : "abcdefg;".repeat(Math.ceil(n / 8)).slice(0, n - 1) + ";";
const history = (d: p.Document): { edits: unknown[]; clear(): void } =>
  (d as unknown as { memo: { edits: unknown[]; clear(): void } }).memo;
const doc = (n: number): p.Document => {
  const { document, error } = p.createDocument(text(n));
  if (document === null) return fail("createDocument: " + error);
  document.parse();
  return document;
};
const cases: [string, number, Edit[]][] = [
  ["a quarter of 4096 units", 4096, [[1024, 4096, 0, false]]],
  ["less than a quarter of 4096 units", 4096, [[1023, 4096, 0, true]]],
  ["less than a quarter, and an insertion", 4096, [[1023, 4096, 500, true]]],
  ["less than a quarter that is no integer", 4097, [[1024, 4097, 0, true]]],
  ["nothing of 4095 units", 4095, [[0, 4095, 0, false]]],
  ["nothing of 4096 units", 4096, [[0, 4096, 0, true], [0, 0, 9, false]]],
  ["another text of the same length", 5000, [[0, 5000, 5000, true], [9, 10, 1, false]]],
  ["a paste of less than three quarters", 1100, [[8, 8, 3300, false]]],
  ["a paste of more than three quarters", 1100, [[8, 8, 3301, true], [8, 8, 4401, false]]],
  ["many deletions", 6000, [[0, 1500, 0, false], [0, 1500, 0, false], [0, 1500, 0, false], [0, 1, 0, true], [0, 1400, 0, false], [0, 99, 0, false]]],
  ["the longest text after a drop", 40000, [[5000, 40000, 0, true], [0, 3750, 0, false], [0, 1, 0, true]]],
  ["the new text before the old one goes", 5000, [[0, 0, 5000, false], [5000, 10000, 0, false]]],
  ["small edits", 20000, [[0, 1, 0, false], [16000, 16000, 3, false], [7, 9, 1, false]]],
];
for (const [name, n, edits] of cases) {
  const d = doc(n);
  edits.forEach(([start, end, insert, drops], i) => {
    const err = d.edit(start, end, text(insert));
    if (err !== null) fail(name + ": " + err);
    const dropped = history(d).edits.length === 0;
    if (dropped !== drops) fail(name + ", edit " + i + ": dropped the history: " + dropped);
    const r = d.parse();
    const f = p.parse(d.text());
    if (p.marshal(r.node) !== p.marshal(f.node) || String(r.error) !== String(f.error)) fail(name + ", edit " + i + ": the parse differs from a parse from scratch");
    if (drops && d.stats().reused !== 0) fail(name + ", edit " + i + ": the parse after the drop reused " + d.stats().reused);
  });
}
// Every drop starts the longest text again at the current one: the last edit keeps a third of the current text, and less
// than a quarter of the longest one.
const drops: [string, (d: p.Document) => void, boolean][] = [
  ["no drop", () => {}, true],
  ["cleared", d => history(d).clear(), false],
  ["stopped parse", d => { if (d.parse({ limits: { compute: 1 } }).error === null) fail("the parse was not stopped"); }, false],
];
for (const [name, drop, want] of drops) {
  const d = doc(24000);
  d.edit(0, 16000, "");
  drop(d);
  d.edit(0, 5336, "");
  const dropped = history(d).edits.length === 0;
  if (dropped !== want) fail(name + ": the edit dropped the history: " + dropped);
}
console.log("ok");
`

// historyDropMutants change the rule in one way each, in the printed decision or in the lengths that the memo gives it.
var historyDropMutants = []struct{ name, old, new string }{
	{"a text of 4096 units keeps its history", "longest >= 4096", "longest > 4096"},
	{"a text of 4095 units drops its history", "longest >= 4096", "longest >= 4095"},
	{"a quarter is too little", "Math.trunc((longest - 1) / 4)", "Math.trunc(longest / 4)"},
	{"less than a quarter is enough", "kept <= Math.trunc((longest", "kept < Math.trunc((longest"},
	{"the text after the edit is not a longest one", "    if (size > this.longest) this.longest = size;\n", ""},
	{"the inserted units count as kept", "this.historyDrops(kept, this.longest)", "this.historyDrops(size, this.longest)"},
	{"a drop keeps the longest length", "    this.text?.release();\n    this.longest = this.text === null ? 0 : this.text.size;\n", "    this.text?.release();\n"},
}

// TestTSDocumentHistoryDropsWithTheText checks which edits drop the history of a Document of the generated TypeScript
// parser. As a negative control, the library with each mutant must fail.
func TestTSDocumentHistoryDropsWithTheText(t *testing.T) {
	g, err := parseTest("rule main = item* $$\nrule item = [a-g]* #atomic \";\"\n")
	if err != nil {
		t.Fatal(err)
	}
	run := func(mutate func(string) string) string {
		return strings.TrimSpace(codegentest.RunTSGrammarScriptBundle(t, g, documentHistoryDropScript, common.GenOptions{Start: "main", Document: true}, func(g *ast.Grammar, opts common.GenOptions) ([]byte, error) {
			code, err := codegentest.GenerateTSBundle(g, opts)
			if err != nil || mutate == nil {
				return code, err
			}
			return []byte(mutate(string(code))), nil
		}))
	}
	if got := run(nil); got != "ok" {
		t.Fatal(got)
	}
	for _, m := range historyDropMutants {
		got := run(func(src string) string {
			if n := strings.Count(src, m.old); n != 1 {
				t.Fatalf("mutant %q: the library has %d copies of %q, want 1", m.name, n, m.old)
			}
			return strings.Replace(src, m.old, m.new, 1)
		})
		if got == "ok" {
			t.Errorf("mutant %q passes", m.name)
		}
	}
}

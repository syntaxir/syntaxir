package print_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen"
	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/testing/childexec"
	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/internal/testing/complexitytest"
	"syntaxir.dev/sxir/internal/testing/mutanttest"
	"syntaxir.dev/sxir/internal/testing/tooltest"
)

// keyedEditSource is the keyed run (complexitytest.KeyedRunSource) with the assignment of k in a rule of its own,
// pre. A reparse reuses pre, so k keeps the assignment that bound it, and the Document memo entries of s and c,
// whose keys hold that assignment, stay usable (spec/runtime/documents.md, Results that are stored). In the
// keyed run itself main assigns k anew in every parse, so no entry of s or c is ever found again, and its s*
// run is not recorded since its element calls rules that read variables: a reparse of it evaluates every
// element, on every backend, and tests no reuse.
const keyedEditSource = "var v string\nvar w string\nvar k string\n" +
	"rule main = pre s* $$\n" +
	"rule pre = h:head { k := text($h) } \";\"\n" +
	"rule head = [a-z]* #atomic\n" +
	"rule s = { w := \"1\" } c \"!\" / { w := \"2\" } c \"?\" / [xy][xy]\n" +
	"rule c = { w != \"\" } { v := k } ({ v != \"\" } [xy] { v := \"\" } / { v == \"\" } [xy][xy])*\n"

// tsEditProbeMain parses each keyed run as a Document, inserts text before the run, and reparses it. It
// reports the copies that the library makes in the reparse (the counter of the copy patch) and the
// results that the reparse reuses.
const tsEditProbeMain = `import { readFileSync } from "node:fs";

const m = await import("./g0.ts");
const inputs = JSON.parse(readFileSync(process.argv[2], "utf8"));

for (const { text, at } of inputs) {
  const made = m.createDocument(text);
  if (made.document === null) {
    console.log(JSON.stringify({ err: "no document", copies: 0, reused: 0 }));
    continue;
  }
  const d = made.document;
  d.parse();
  globalThis.copyCalls = 0;
  const e = d.edit(at, at, "xy");
  if (e !== null) {
    console.log(JSON.stringify({ err: String(e.message), copies: 0, reused: 0 }));
    continue;
  }
  const r = d.parse();
  const err = r.error === null ? "" : String(r.error.message);
  // Copies are made when the children of a list are read, so the result is materialized here, as a reader does.
  if (r.node !== null) m.resultCopyCounts(r.node);
  const st = d.stats();
  console.log(JSON.stringify({ err, copies: globalThis.copyCalls, reused: st.reused, evaluated: st.evaluated }));
}
`

// tsEditReport is one line of tsEditProbeMain.
type tsEditReport struct {
	Err       string `json:"err"`
	Copies    int    `json:"copies"`
	Reused    int    `json:"reused"`
	Evaluated int    `json:"evaluated"`
}

// countCopiesTS counts each copy that copyNode makes in lib.ts (memo.copies++).
var countCopiesTS = mutanttest.Edit{
	File: "internal/backend/codegen/typescript/lib/lib.ts",
	Old:  "    memo.copies++;",
	New:  "    memo.copies++;\n    (globalThis as any).copyCalls = ((globalThis as any).copyCalls ?? 0) + 1;",
}

// runTSEditProbes generates keyedEditSource as a TypeScript Document parser, with the copy counter applied
// (and the library patch of TSLibPatchEnv if the caller set it), and returns the report of each edit.
func runTSEditProbes(t *testing.T, node string) []tsEditReport {
	t.Helper()
	g, err := parseTest(keyedEditSource)
	if err != nil {
		t.Fatal(err)
	}
	o := common.GenOptions{Start: "main", Document: true, NoOpt: []string{codegen.UsedFeatures}}
	code, err := codegentest.GenerateTSBundle(g, o)
	if err != nil {
		t.Fatal(err)
	}
	code = codegentest.PatchTSLib(t, code)
	dir := t.TempDir()
	write := func(name string, content []byte) {
		if err := os.WriteFile(filepath.Join(dir, name), content, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("package.json", []byte(`{"type": "module"}`+"\n"))
	write("g0.ts", code)
	write("main.mjs", []byte(tsEditProbeMain))
	type edit struct {
		Text string `json:"text"`
		At   int    `json:"at"`
	}
	var inputs []edit
	for _, n := range complexitytest.KeyedRunSizes {
		text := complexitytest.KeyedRunInput(n)
		// Insert "xy" at the start of the run, at 65, after the ";". Every call of s examines the input up to its
		// end (c's walk runs to the end before "!" fails), so an insertion inside the run makes every element
		// before it evaluate again, which correctness requires. At 65 no call before the insertion examines it:
		// pre is reused, the inserted element is evaluated, and the entries of every later element are reused,
		// shifted by two characters.
		inputs = append(inputs, edit{Text: text, At: 65})
	}
	data, err := json.Marshal(inputs)
	if err != nil {
		t.Fatal(err)
	}
	write("inputs.json", data)
	cmd := childexec.Command(node, "--stack-size=65500", "main.mjs", "inputs.json")
	cmd.Dir = dir
	cmd.Stderr = os.Stderr
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("node: %v", err)
	}
	var reports []tsEditReport
	for _, l := range strings.Split(strings.TrimSuffix(string(out), "\n"), "\n") {
		var r tsEditReport
		if err := json.Unmarshal([]byte(l), &r); err != nil {
			t.Fatalf("node: malformed report %q: %v", l, err)
		}
		reports = append(reports, r)
	}
	return reports
}

// TestTSKeyedEditReusesWithBoundedWork checks the contract of a reparse after an insertion before the elements of
// a keyed run that no earlier call examined: the reparse reuses every element after it, and its work does not
// grow with the run. The work is the rule evaluations of the reparse (stats().evaluated), which must be equal at
// every size. The copies that the library makes while the result is read are reported, not required: how
// shifted elements are placed (copies or views) is the library's choice, and it is pinned by its own tests.
func TestTSKeyedEditReusesWithBoundedWork(t *testing.T) {
	node := tooltest.RequireNode(t)
	data, err := json.Marshal(countCopiesTS)
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv(codegentest.TSLibPatchEnv, string(data))
	reports := runTSEditProbes(t, node)
	for i, r := range reports {
		n := complexitytest.KeyedRunSizes[i]
		if r.Err != "" {
			t.Fatalf("n=%d: %s", n, r.Err)
		}
		if r.Reused < n {
			t.Fatalf("n=%d: the reparse reused %d results, fewer than the %d elements after the insertion", n, r.Reused, n)
		}
		if r.Evaluated != reports[0].Evaluated {
			t.Fatalf("n=%d: the reparse evaluated %d rules, n=%d evaluated %d: its work grows with the run",
				n, r.Evaluated, complexitytest.KeyedRunSizes[0], reports[0].Evaluated)
		}
		t.Logf("n=%d reused=%d evaluated=%d copies=%d", n, r.Reused, r.Evaluated, r.Copies)
	}
}

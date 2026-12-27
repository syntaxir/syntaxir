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

// runTSEditProbes generates the keyed run as a TypeScript Document parser, with the copy counter applied
// (and the library patch of TSLibPatchEnv if the caller set it), and returns the report of each edit.
func runTSEditProbes(t *testing.T, node string) []tsEditReport {
	t.Helper()
	g, err := parseTest(complexitytest.KeyedRunSource())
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
		// Insert "xy" in the middle of the run, after its first n characters (the run starts at 65, after the
		// ";"). The run stays valid, the head (whose text is the key of the run's records, k) is unchanged, so
		// the records of the run after the insertion are reused and shift by two characters, while the
		// elements before it keep their positions.
		inputs = append(inputs, edit{Text: text, At: 65 + n})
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

// TestTSKeyedEditReusesWithBoundedWork checks the contract of a reparse after an insertion in the middle of a
// keyed run (#397, H1 of the review): the reparse reuses the records of the run, and its work does not grow
// with the run. The work is the rule evaluations of the reparse (stats().evaluated), which must be equal at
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
		if r.Reused == 0 {
			t.Fatalf("n=%d: the reparse reused no record", n)
		}
		if r.Evaluated != reports[0].Evaluated {
			t.Fatalf("n=%d: the reparse evaluated %d rules, n=%d evaluated %d: its work grows with the run",
				n, r.Evaluated, complexitytest.KeyedRunSizes[0], reports[0].Evaluated)
		}
		t.Logf("n=%d reused=%d evaluated=%d copies=%d", n, r.Reused, r.Evaluated, r.Copies)
	}
}

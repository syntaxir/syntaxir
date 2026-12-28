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
// reports the results that the reparse reuses and the rules that it evaluates.
const tsEditProbeMain = `import { readFileSync } from "node:fs";

const m = await import("./g0.ts");
const inputs = JSON.parse(readFileSync(process.argv[2], "utf8"));

for (const { text, at } of inputs) {
  const made = m.createDocument(text);
  if (made.document === null) {
    console.log(JSON.stringify({ err: "no document", reused: 0 }));
    continue;
  }
  const d = made.document;
  d.parse();
  const e = d.edit(at, at, "xy");
  if (e !== null) {
    console.log(JSON.stringify({ err: String(e.message), reused: 0 }));
    continue;
  }
  const r = d.parse();
  const err = r.error === null ? "" : String(r.error.message);
  const st = d.stats();
  console.log(JSON.stringify({ err, reused: st.reused, evaluated: st.evaluated }));
}
`

// tsEditReport is one line of tsEditProbeMain.
type tsEditReport struct {
	Err       string `json:"err"`
	Reused    int    `json:"reused"`
	Evaluated int    `json:"evaluated"`
}

// runTSEditProbes generates keyedEditSource as a TypeScript Document parser and returns the report of each edit.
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
// every size.
func TestTSKeyedEditReusesWithBoundedWork(t *testing.T) {
	node := tooltest.RequireNode(t)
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
		t.Logf("n=%d reused=%d evaluated=%d", n, r.Reused, r.Evaluated)
	}
}

// movedListGrammar keeps, for each a of the input, the list of the letters from it on, which the walks of tail
// build. An insertion of x at the front moves every item, whose value holds such a list, so the reparse moves
// lists that no reader materialized.
const movedListGrammar = "rule main = \"x\"* item* $$\nrule item = &(t:tail) e => $t\nrule tail = e*\nrule e = c:\"a\"\n"

// movedListMutants read the children of the nodes that a reparse moves, in each function that visits them.
var movedListMutants = map[string]mutanttest.Edit{
	"movable": {File: tsLibFile, Old: "      itemsEach(nodeItems(x), c => todo.push(c));\n",
		New: "      for (const c of x.children) todo.push(c);\n"},
	"moveNode": {File: tsLibFile, Old: "        itemsEach(nodeItems(k), x => kids.push(x === null ? null : copy(x)));\n",
		New: "        for (const x of k.children) kids.push(x === null ? null : copy(x));\n"},
}

// movedListSizes are the lengths of the runs whose lists the reparse moves: past the length at which the run site
// of tail turns hot, and small, since a moved value is copied whole.
var movedListSizes = []int{100, 200}

// TestTSMovedListsMaterializeNothing checks that a reparse moves the lists that reused values hold without
// materializing a child of them, so that no list of a parse becomes an array before the caller reads it.
func TestTSMovedListsMaterializeNothing(t *testing.T) {
	node := tooltest.RequireNode(t)
	for i, r := range runTSMaterializeIn(t, node, movedListGrammar, aInputs(movedListSizes), "edit") {
		n := movedListSizes[i]
		if r.Err != "" {
			t.Fatalf("n=%d: %s", n, r.Err)
		}
		if r.Reused < n {
			t.Errorf("n=%d: the reparse reused %d results, fewer than its %d items: it moves no list", n, r.Reused, n)
		}
		if r.Materialized != 0 {
			t.Errorf("n=%d: the reparse materialized %d children, want 0", n, r.Materialized)
		}
	}
}

// TestTSMovedListsMutantsRejected is the control of TestTSMovedListsMaterializeNothing: a library that reads the
// children of the nodes it moves must materialize some.
func TestTSMovedListsMutantsRejected(t *testing.T) {
	node := tooltest.RequireNode(t)
	for name, m := range movedListMutants {
		t.Run(name, func(t *testing.T) {
			data, err := json.Marshal(m)
			if err != nil {
				t.Fatal(err)
			}
			t.Setenv(codegentest.TSLibPatchEnv, string(data))
			for i, r := range runTSMaterializeIn(t, node, movedListGrammar, aInputs(movedListSizes), "edit") {
				if r.Err != "" {
					t.Fatalf("n=%d: %s", movedListSizes[i], r.Err)
				}
				if r.Materialized == 0 {
					t.Errorf("n=%d: the mutant materialized no child", movedListSizes[i])
				}
			}
		})
	}
}

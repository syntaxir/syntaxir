package print_test

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen"
	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/testing/childexec"
	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/internal/testing/mutanttest"
	"syntaxir.dev/sxir/internal/testing/tooltest"
)

// The TypeScript counterpart of the suffix walk checks. The probe counts the children that a
// parse materializes: it wraps the children getter of Node, and counts the elements of each first
// materialization of a node. The wrapper reads the node's chunk-internal field kids to tell a first
// materialization from a later read; that is the named exception, since the library's own reads of kids
// (chunk internals of the split and join) never materialize a list. The count is taken before the
// result is read, so it counts the parse's work only.

// tsMaterializeMain parses each input of inputs.json as a fresh Document (or, with the argument plain, with
// parse) and reports, per input, its error, the children that the parse materialized, and the reuses of the
// parse (DocumentStats.reused, 0 for plain): a keyed run's records are reused by the walks before them,
// which the suffix check requires. With the argument edit, the report is of the parse after an insertion of
// "x" at the front of a parsed Document.
const tsMaterializeMain = `import { readFileSync } from "node:fs";

const m = await import("./g0.ts");
const inputs = JSON.parse(readFileSync(process.argv[2], "utf8"));

const desc = Object.getOwnPropertyDescriptor(m.Node.prototype, "children");
let materialized = 0;
Object.defineProperty(m.Node.prototype, "children", {
  configurable: true,
  get() {
    const first = this.kids === null;
    const r = desc.get.call(this);
    if (first) materialized += r.length;
    return r;
  },
});

const plain = process.argv[3] === "plain";
const edited = process.argv[3] === "edit";
for (const x of inputs) {
  if (plain) {
    materialized = 0;
    const r = m.parse(x);
    const mat = materialized;
    console.log(JSON.stringify({ err: r.error !== null ? String(r.error.message) : "", materialized: mat, reused: 0 }));
    continue;
  }
  const made = m.createDocument(x);
  if (made.document === null) {
    console.log(JSON.stringify({ err: made.error === null ? "no document" : String(made.error.message), materialized: 0, reused: 0 }));
    continue;
  }
  const d = made.document;
  if (edited) {
    d.parse();
    const e = d.edit(0, 0, "x");
    if (e !== null) {
      console.log(JSON.stringify({ err: String(e.message), materialized: 0, reused: 0 }));
      continue;
    }
  }
  materialized = 0;
  const r = d.parse();
  const mat = materialized;
  const err = r.error !== null ? String(r.error.message) : "";
  console.log(JSON.stringify({ err, materialized: mat, reused: d.stats().reused }));
}
`

// tsMaterialize is one report line of tsMaterializeMain.
type tsMaterialize struct {
	Err          string `json:"err"`
	Materialized int    `json:"materialized"`
	Reused       int    `json:"reused"`
}

// suffixWalkTSGrammar is SuffixWalkGrammar without types: the untyped lists of the keyed run's walks.
const suffixWalkTSGrammar = `rule main = x*
rule x = s+ "!" / s
rule s = "s"`

// failedBranchTSGrammar is FailedBranchGrammar without types.
const failedBranchTSGrammar = `rule main = s+ "!" / s* "x"
rule s = "s"`

// materializeAtWalkEndTS is the TypeScript broken copy: the list node of a walk materializes its children
// at the end of the walk. It is applied through TSLibPatchEnv to the skipList of lib.ts.
var materializeAtWalkEndTS = mutanttest.Edit{
	File: "internal/backend/codegen/typescript/lib/lib.ts",
	Old:  "    n.chunk = list;\n    return n;",
	New:  "    n.chunk = list;\n    void n.children;\n    return n;",
}

// runTSMaterialize generates grammar as a TypeScript parser with the library patch of TSLibPatchEnv (if
// the caller set it), parses the inputs and returns the report of each.
func runTSMaterialize(t *testing.T, node, grammar string, inputs []string) []tsMaterialize {
	t.Helper()
	return runTSMaterializeIn(t, node, grammar, inputs, "document")
}

// runTSMaterializeIn is runTSMaterialize in the mode of tsMaterializeMain: "document", "plain" or "edit".
func runTSMaterializeIn(t *testing.T, node, grammar string, inputs []string, mode string) []tsMaterialize {
	t.Helper()
	g, err := parseTest(grammar)
	if err != nil {
		t.Fatal(err)
	}
	// The probe names the Node class of the library, which the pruned library leaves out: the features are kept.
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
	write("main.mjs", []byte(tsMaterializeMain))
	data, err := json.Marshal(inputs)
	if err != nil {
		t.Fatal(err)
	}
	write("inputs.json", data)
	cmd := childexec.Command(node, "--stack-size=65500", "main.mjs", "inputs.json", mode)
	cmd.Dir = dir
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("node: %v", err)
	}
	lines := strings.Split(strings.TrimSuffix(string(out), "\n"), "\n")
	if len(lines) != len(inputs) {
		t.Fatalf("%d reports for %d inputs", len(lines), len(inputs))
	}
	var reports []tsMaterialize
	for _, l := range lines {
		var r tsMaterialize
		if err := json.Unmarshal([]byte(l), &r); err != nil {
			t.Fatalf("node: malformed report %q: %v", l, err)
		}
		reports = append(reports, r)
	}
	return reports
}

// suffixInputs are the inputs of the suffix walk, s^n for each n of the sizes.
func suffixInputs(sizes []int) []string {
	var in []string
	for _, n := range sizes {
		in = append(in, strings.Repeat("s", n))
	}
	return in
}

// aInputs are a^n for each n of the sizes: the input of lenTSGrammar, whose items are letters a.
func aInputs(sizes []int) []string {
	var in []string
	for _, n := range sizes {
		in = append(in, strings.Repeat("a", n))
	}
	return in
}

// failedInputs are the inputs of the failed branch, s^n "x" for each n of the sizes.
func failedInputs(sizes []int) []string {
	var in []string
	for _, n := range sizes {
		in = append(in, strings.Repeat("s", n)+"x")
	}
	return in
}

// suffixRejection names what the suffix walk's reports violate: an error, no reuse of a keyed record (the
// precondition: a parse that reuses nothing would pass the linearity check trivially), or more children
// materialized than twice the input length (not linear in n), or "" when none is violated.
func suffixRejection(reports []tsMaterialize, sizes []int) string {
	for i, r := range reports {
		switch {
		case r.Err != "":
			return fmt.Sprintf("n=%d: %s", sizes[i], r.Err)
		case r.Reused == 0:
			return fmt.Sprintf("n=%d: the parse reused no record, so the walks share nothing", sizes[i])
		case r.Materialized > 2*sizes[i]:
			return fmt.Sprintf("n=%d: %d children materialized, not linear in n (not linear)", sizes[i], r.Materialized)
		}
	}
	return ""
}

// failedRejection names what the reports of a parse that must materialize nothing violate: an error, or any
// child materialized (must be 0), or "" when none is violated.
func failedRejection(reports []tsMaterialize, sizes []int) string {
	for i, r := range reports {
		switch {
		case r.Err != "":
			return fmt.Sprintf("n=%d: %s", sizes[i], r.Err)
		case r.Materialized != 0:
			return fmt.Sprintf("n=%d: %d children materialized (must be 0)", sizes[i], r.Materialized)
		}
	}
	return ""
}

// TestTSSuffixWalkMaterializesLinearly checks that the TypeScript suffix walk materializes children
// linearly in n on the library.
func TestTSSuffixWalkMaterializesLinearly(t *testing.T) {
	node := tooltest.RequireNode(t)
	reports := runTSMaterialize(t, node, suffixWalkTSGrammar, suffixInputs(codegentest.SuffixWalkSizes))
	if reject := suffixRejection(reports, codegentest.SuffixWalkSizes); reject != "" {
		t.Fatalf("the suffix walk is not linear on the library: %s", reject)
	}
}

// TestTSSuffixWalkBrokenCopyRejected checks that the suffix check is not vacuous: the broken copy must be
// rejected as not linear.
func TestTSSuffixWalkBrokenCopyRejected(t *testing.T) {
	node := tooltest.RequireNode(t)
	data, err := json.Marshal(materializeAtWalkEndTS)
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv(codegentest.TSLibPatchEnv, string(data))
	reports := runTSMaterialize(t, node, suffixWalkTSGrammar, suffixInputs(codegentest.SuffixWalkSizes))
	reject := suffixRejection(reports, codegentest.SuffixWalkSizes)
	if reject == "" {
		t.Fatalf("the broken copy passed the suffix check; the check proves nothing")
	}
	if !strings.Contains(reject, "not linear") {
		t.Fatalf("the broken copy failed for another reason than its cost: %s", reject)
	}
}

// TestTSFailedBranchMaterializesNothing checks that a walk that exists only in a failed branch
// materializes no child in the TypeScript parser.
func TestTSFailedBranchMaterializesNothing(t *testing.T) {
	node := tooltest.RequireNode(t)
	reports := runTSMaterialize(t, node, failedBranchTSGrammar, failedInputs(codegentest.FailedBranchSizes))
	if reject := failedRejection(reports, codegentest.FailedBranchSizes); reject != "" {
		t.Fatalf("the failed branch materializes children on the library: %s", reject)
	}
}

// TestTSFailedBranchBrokenCopyRejected checks that the failed-branch check is not vacuous: the broken
// copy materializes the failed walk's children and must be rejected.
func TestTSFailedBranchBrokenCopyRejected(t *testing.T) {
	node := tooltest.RequireNode(t)
	data, err := json.Marshal(materializeAtWalkEndTS)
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv(codegentest.TSLibPatchEnv, string(data))
	reports := runTSMaterialize(t, node, failedBranchTSGrammar, failedInputs(codegentest.FailedBranchSizes))
	reject := failedRejection(reports, codegentest.FailedBranchSizes)
	if reject == "" {
		t.Fatalf("the broken copy passed the failed-branch check; the check proves nothing")
	}
	if !strings.Contains(reject, "must be 0") {
		t.Fatalf("the broken copy failed for another reason than its materialization: %s", reject)
	}
}

// lenTSGrammar takes the length of each walk of the keyed run: len of a node is read from the chunk, so the
// parse materializes no child.
const lenTSGrammar = "rule main = item* $$\nrule item = &(t:tail) e => len($t)\nrule tail = e*\nrule e = c:\"a\""

// TestTSLenMaterializesNothing checks that len of each walk of the keyed run reads the length without
// materializing the children in the TypeScript parser, in a Document parse and in a plain one: a linear parse stays
// linear.
func TestTSLenMaterializesNothing(t *testing.T) {
	node := tooltest.RequireNode(t)
	sizes := codegentest.SuffixWalkSizes
	for _, mode := range []string{"document", "plain"} {
		t.Run(mode, func(t *testing.T) {
			reports := runTSMaterializeIn(t, node, lenTSGrammar, aInputs(sizes), mode)
			if reject := failedRejection(reports, sizes); reject != "" {
				t.Fatalf("len materializes children: %s", reject)
			}
		})
	}
}

// TestTSLenMaterializingReadRejected checks that TestTSLenMaterializesNothing is not vacuous: a length that is read
// from the children must be rejected with the count of children, in both modes.
func TestTSLenMaterializingReadRejected(t *testing.T) {
	node := tooltest.RequireNode(t)
	data, err := json.Marshal(mutanttest.Edit{File: "internal/backend/codegen/typescript/lib/lib.ts",
		Old: "    return [nodeItems(x), true];", New: "    return [x.children, true];"})
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv(codegentest.TSLibPatchEnv, string(data))
	sizes := codegentest.SuffixWalkSizes
	for _, mode := range []string{"document", "plain"} {
		t.Run(mode, func(t *testing.T) {
			reports := runTSMaterializeIn(t, node, lenTSGrammar, aInputs(sizes), mode)
			if reject := failedRejection(reports, sizes); !strings.Contains(reject, "must be 0") {
				t.Fatalf("the materializing length is not rejected for its materialization: %q", reject)
			}
		})
	}
}

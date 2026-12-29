package print_test

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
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

// The generated TypeScript parser shares the chunked lists of the walks of a run site: a walk that takes a record
// joins the suffix of the record's list to its own elements and copies no element. The probes run the parser on
// the inputs of a grammar and report, for each parse, the nodes that it made and the spans of its result that leave
// their parents (a shared element that a take moved or changed). The library's split and join report the chunk
// nodes they create against the bounds of the linear-cost proof: 4h+2 for a split of a list of height h, 2h+1 for
// its suffix alone, and 2d+3 for a join of lists whose heights differ by d.

// tsChunkProbeExports names the library functions that the probes call; they are kept with the used
// features off (codegen.UsedFeatures).
const tsChunkProbeExports = "\nexport { chunkNewList, chunkSplit, chunkJoin, chunkLen };\n"

// tsChunkProbeMain runs the probes on the inputs in inputs.json. Its first line reports the split and join
// bounds; each later line reports one input: its error, the nodes that its parse made (tsCountNodes) and the spans
// that leave their parents or the input.
const tsChunkProbeMain = `import { readFileSync } from "node:fs";

const m = await import("./g0.ts");
const inputs = JSON.parse(readFileSync(process.argv[2], "utf8"));

let seed = 12345;
const rnd = (k) => {
  seed = (seed * 1103515245 + 12345) & 0x7fffffff;
  return seed % k;
};
const slots = (k) => Array.from({ length: k }, () => null);
const bounds = { checks: 0, bad: 0, first: [] };
const boundFail = (what) => {
  bounds.bad++;
  if (bounds.first.length < 3) bounds.first.push(what);
};
for (let trial = 0; trial < 300; trial++) {
  let c = m.chunkNewList(null, slots(1 + rnd(3000)));
  for (let step = 0; step < 12; step++) {
    const n = m.chunkLen(c);
    const at = rnd(n + 1);
    const [l, r, s] = m.chunkSplit(c, at, true);
    const [none, suffix, cut] = m.chunkSplit(c, at, false);
    if (none !== null || m.chunkLen(suffix) !== n - at) boundFail("suffix at " + at + " of " + n);
    if (c !== null && cut.nodes > 2 * c.height + 1) boundFail("suffix of height " + c.height + " made " + cut.nodes);
    if (c !== null && at > 0 && at < n) {
      bounds.checks++;
      if (s.nodes > 4 * c.height + 2) boundFail("split of height " + c.height + " made " + s.nodes);
    }
    if (m.chunkLen(l) !== at || m.chunkLen(r) !== n - at) boundFail("split at " + at + " of " + n);
    const other = m.chunkNewList(null, slots(1 + rnd(3000)));
    const [j, jm] = m.chunkJoin(l, r);
    if (m.chunkLen(j) !== n) boundFail("join of the split of " + n);
    if (l !== null && r !== null) {
      bounds.checks++;
      const d = Math.abs(l.height - r.height);
      if (jm.nodes > 2 * d + 3) boundFail("join of heights " + l.height + " and " + r.height + " made " + jm.nodes);
    }
    const [k, km] = m.chunkJoin(j, other);
    if (j !== null && other !== null) {
      bounds.checks++;
      const d = Math.abs(j.height - other.height);
      if (km.nodes > 2 * d + 3) boundFail("join of heights " + j.height + " and " + other.height + " made " + km.nodes);
    }
    c = k;
  }
}
console.log(JSON.stringify({ bound: bounds }));

// spanBad counts the nodes under root whose spans leave their parent, or the input.
const spanBad = (root, len) => {
  let bad = 0;
  const seen = new Set();
  const todo = [root];
  while (todo.length !== 0) {
    const x = todo.pop();
    if (x === null || seen.has(x)) continue;
    seen.add(x);
    if (!(0 <= x.start && x.start <= x.end && x.end <= len)) bad++;
    for (const c of x.children) {
      if (c === null) continue;
      if (!(x.start <= c.start && c.end <= x.end)) bad++;
      todo.push(c);
    }
    for (const v of x.vals) if (v instanceof m.Node) todo.push(v);
  }
  return bad;
};
for (const x of inputs) {
  globalThis.sxirNodesMade = 0;
  const r = m.parse(x);
  const made = globalThis.sxirNodesMade;
  if (r.error !== null || r.node === null) {
    console.log(JSON.stringify({ err: r.error === null ? "no node" : String(r.error.message) }));
    continue;
  }
  console.log(JSON.stringify({ made, bad: spanBad(r.node, x.length) }));
}
`

// tsChunkProbe is one report line of tsChunkProbeMain: the bounds, or the result of one input.
type tsChunkProbe struct {
	Bound *struct {
		Checks int      `json:"checks"`
		Bad    int      `json:"bad"`
		First  []string `json:"first"`
	} `json:"bound"`
	Err  string `json:"err"`
	Made int    `json:"made"`
	Bad  int    `json:"bad"`
}

// tsCountNodes makes the constructor of Node count the nodes made, for tsChunkProbeMain.
var tsCountNodes = mutanttest.Edit{
	File: "internal/backend/codegen/typescript/lib/lib.ts",
	Old:  "    this.vals = noVals;\n    this.fresh = fresh ? era : null;\n",
	New:  "    this.vals = noVals;\n    this.fresh = fresh ? era : null;\n    (globalThis as any).sxirNodesMade++;\n",
}

// runTSChunkProbes generates grammar as a TypeScript parser with the library patch of TSLibPatchEnv (if the caller
// set it), runs the probes on the inputs and returns the reports of the inputs and of the bounds.
func runTSChunkProbes(t *testing.T, node, grammar string, inputs []string) ([]tsChunkProbe, tsChunkProbe) {
	t.Helper()
	g, err := parseTest(grammar)
	if err != nil {
		t.Fatal(err)
	}
	// The probes name library functions, which the pruned library leaves out: the features are kept.
	o := common.GenOptions{Start: "main", NoOpt: []string{codegen.UsedFeatures}}
	code, err := codegentest.GenerateTSBundle(g, o)
	if err != nil {
		t.Fatal(err)
	}
	counted, err := tsCountNodes.Apply(string(codegentest.PatchTSLib(t, code)))
	if err != nil {
		t.Fatal(err)
	}
	code = []byte(counted + tsChunkProbeExports)
	dir := t.TempDir()
	write := func(name string, content []byte) {
		if err := os.WriteFile(filepath.Join(dir, name), content, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("package.json", []byte(`{"type": "module"}`+"\n"))
	write("g0.ts", code)
	write("main.mjs", []byte(tsChunkProbeMain))
	data, err := json.Marshal(inputs)
	if err != nil {
		t.Fatal(err)
	}
	write("inputs.json", data)
	cmd := childexec.Command(node, "--stack-size=65500", "main.mjs", "inputs.json")
	cmd.Dir = dir
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("node: %v", err)
	}
	lines := strings.Split(strings.TrimSuffix(string(out), "\n"), "\n")
	var bound tsChunkProbe
	if err := json.Unmarshal([]byte(lines[0]), &bound); err != nil || bound.Bound == nil {
		t.Fatalf("node: malformed bounds line %q: %v", lines[0], err)
	}
	var reports []tsChunkProbe
	for _, l := range lines[1:] {
		var r tsChunkProbe
		if err := json.Unmarshal([]byte(l), &r); err != nil {
			t.Fatalf("node: malformed report %q: %v", l, err)
		}
		reports = append(reports, r)
	}
	return reports, bound
}

// keyedRunInputs are the inputs of the keyed run at KeyedRunSizes.
func keyedRunInputs() []string {
	var inputs []string
	for _, n := range complexitytest.KeyedRunSizes {
		inputs = append(inputs, complexitytest.KeyedRunInput(n))
	}
	return inputs
}

// keptWalksGrammar keeps the list of every walk in its result: item i is the list of the elements from i on, so the
// result holds the elements that the walks share, each in the lists of all the walks that took it.
const keptWalksGrammar = "rule main = item* $$\nrule item = &(t:tail) e => $t\nrule tail = e*\nrule e = c:\"a\""

// tsKeyedRunCases are the grammars whose walks take the records of others, with their sizes and inputs: the keyed
// run and the failed groups, which drop the lists they take, and keptWalksGrammar, whose result holds them.
var tsKeyedRunCases = []struct {
	name, grammar string
	sizes         []int
	inputs        []string
}{
	{"keyed run", complexitytest.KeyedRunSource(), complexitytest.KeyedRunSizes, keyedRunInputs()},
	{"kept walks", keptWalksGrammar, codegentest.SuffixWalkPlainSizes, aInputs(codegentest.SuffixWalkPlainSizes)},
	{"failed groups", codegentest.FailedGroupsGrammar, codegentest.SuffixWalkPlainSizes, aInputs(codegentest.SuffixWalkPlainSizes)},
}

// copyRejection names what a broken take violates in the reports, or "" when none is violated: an input that
// fails, a span that leaves its parent or the input, or nodes made that grow faster than linearly in the input
// (each size is twice the one before it, so three times the nodes are more than linear growth makes).
func copyRejection(reports []tsChunkProbe, sizes []int) string {
	for i, r := range reports {
		switch {
		case r.Err != "":
			return fmt.Sprintf("n=%d: %s", sizes[i], r.Err)
		case r.Made == 0:
			return fmt.Sprintf("n=%d: no node was counted", sizes[i])
		case r.Bad != 0:
			return fmt.Sprintf("n=%d: %d spans leave their parents", sizes[i], r.Bad)
		case i > 0 && r.Made > 3*reports[i-1].Made:
			return fmt.Sprintf("n=%d: %d nodes made, not linear in n (n=%d made %d)", sizes[i], r.Made, sizes[i-1], reports[i-1].Made)
		}
	}
	return ""
}

// TestTSKeyedRunCopiesBounded checks the takes of the generated TypeScript parser: over all takes of a parse, the
// nodes made stay linear in the input, so no take copies the elements it shares, and the spans of every result
// nest, so no take moves them.
func TestTSKeyedRunCopiesBounded(t *testing.T) {
	node := tooltest.RequireNode(t)
	for _, c := range tsKeyedRunCases {
		t.Run(c.name, func(t *testing.T) {
			reports, _ := runTSChunkProbes(t, node, c.grammar, c.inputs)
			if len(reports) != len(c.sizes) {
				t.Fatalf("%d reports for %d inputs", len(reports), len(c.sizes))
			}
			if reject := copyRejection(reports, c.sizes); reject != "" {
				t.Errorf("the takes violate the copy bound: %s", reject)
			}
			t.Logf("reports at %v: %+v", c.sizes, reports)
		})
	}
}

// tsTake is the statement of the library that takes the suffix of the list of a record.
const tsTake = "      const [, tail, cut] = chunkSplit(hit.chunk, hit.at, false);\n"

// TestTSKeyedRunBrokenCopiesRejected runs the probes on two broken libraries and requires each to be rejected for
// its own defect: a take that shifts the elements it shares, whose spans then leave their parents, and a take that
// copies them, whose nodes made are quadratic in the input.
func TestTSKeyedRunBrokenCopiesRejected(t *testing.T) {
	node := tooltest.RequireNode(t)
	broken := []struct {
		name, new, want string
		cases           []string // the cases of tsKeyedRunCases that must reject it
	}{
		{"reshift", tsTake + "      chunkEach(tail!.root, x => {\n        x!.start++;\n        x!.end++;\n      });\n",
			"leave their parents", []string{"kept walks"}},
		{"eager", "      const [, shared, cut] = chunkSplit(hit.chunk, hit.at, false);\n" +
			"      const tail = chunkNewList(null, chunkChildren(shared).map(x =>\n" +
			"        Object.assign(new Node(x!.type, x!.rule, x!.start, x!.end, x!.text, noNodes, noFields, x!.fresh, x!.terminal), x!)));\n",
			"not linear", []string{"keyed run", "kept walks", "failed groups"}},
	}
	for _, b := range broken {
		t.Run(b.name, func(t *testing.T) {
			data, err := json.Marshal(mutanttest.Edit{File: "internal/backend/codegen/typescript/lib/lib.ts", Old: tsTake, New: b.new})
			if err != nil {
				t.Fatal(err)
			}
			t.Setenv(codegentest.TSLibPatchEnv, string(data))
			for _, c := range tsKeyedRunCases {
				if !slices.Contains(b.cases, c.name) {
					continue
				}
				reports, _ := runTSChunkProbes(t, node, c.grammar, c.inputs)
				reject := copyRejection(reports, c.sizes)
				if reject == "" {
					t.Fatalf("%s: the broken take %s passes the copy and span checks: %+v", c.name, b.name, reports)
				}
				if !strings.Contains(reject, b.want) {
					t.Fatalf("%s: the broken take %s is rejected for another defect: %s", c.name, b.name, reject)
				}
				t.Logf("%s: rejected: %s", c.name, reject)
			}
		})
	}
}

// TestTSKeyedRunChunkBounds checks the chunked lists of the generated TypeScript parser: the library's split,
// suffix and join stay within their node bounds and keep the lengths of the lists.
func TestTSKeyedRunChunkBounds(t *testing.T) {
	node := tooltest.RequireNode(t)
	_, bound := runTSChunkProbes(t, node, complexitytest.KeyedRunSource(), []string{})
	if bound.Bound.Checks == 0 {
		t.Errorf("no split or join was checked")
	}
	if bound.Bound.Bad != 0 {
		t.Errorf("%d split or join bounds broken, first %v", bound.Bound.Bad, bound.Bound.First)
	}
}

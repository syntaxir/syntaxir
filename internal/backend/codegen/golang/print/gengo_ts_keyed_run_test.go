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
	"syntaxir.dev/sxir/internal/testing/complexitytest"
	"syntaxir.dev/sxir/internal/testing/mutanttest"
	"syntaxir.dev/sxir/internal/testing/tooltest"
)

// The generated TypeScript parser of the keyed run (#397) shares the chunked lists of its walks. A
// result's shifted nodes are copied once per node and distance (copyNode in lib.ts), so the copies that a
// parse makes over all its takes are at most the nodes of its result; a copy that re-shifts at each level,
// or one that the memo does not share, breaks that bound or the containment of the spans. The probes run
// the parser on the keyed run's inputs and report, for each result, its copies, its nodes and the spans
// that leave their parents; the library's split and join report the nodes they create against the bounds
// of the linear-cost proof (4h+2 for a split of height h, 2d+3 for a join of heights differing by d).

// tsCopyProbeExports names the library functions that the probes call; they are kept with the used
// features off (codegen.UsedFeatures).
const tsCopyProbeExports = "\nexport { chunkNewList, chunkSplit, chunkJoin, chunkLen };\n"

// tsCopyProbeMain runs the probes on the inputs in inputs.json. Its first line reports the split and join
// bounds; each later line reports one input: its error, the copies and nodes of the result, and the spans
// that leave their parents or the input.
const tsCopyProbeMain = `import { readFileSync } from "node:fs";

const m = await import("./g0.ts");
const inputs = JSON.parse(readFileSync(process.argv[2], "utf8"));

let seed = 12345;
const rnd = (k) => {
  seed = (seed * 1103515245 + 12345) & 0x7fffffff;
  return seed % k;
};
const slots = (k) => Array.from({ length: k }, () => ({ n: null, d: 0 }));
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
    const [l, r, s] = m.chunkSplit(c, at);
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
  const r = m.parse(x);
  if (r.error !== null || r.node === null) {
    console.log(JSON.stringify({ err: r.error === null ? "no node" : String(r.error.message) }));
    continue;
  }
  const c = m.resultCopyCounts(r.node);
  console.log(JSON.stringify({ copies: c.copies, nodes: c.nodes, bad: spanBad(r.node, x.length) }));
}
`

// tsCopyProbe is one report line of tsCopyProbeMain: the bounds, or the result of one input.
type tsCopyProbe struct {
	Bound *struct {
		Checks int      `json:"checks"`
		Bad    int      `json:"bad"`
		First  []string `json:"first"`
	} `json:"bound"`
	Err    string `json:"err"`
	Copies int    `json:"copies"`
	Nodes  int    `json:"nodes"`
	Bad    int    `json:"bad"`
}

// runTSCopyProbes generates the keyed run as a TypeScript parser with the library patch of TSLibPatchEnv
// (if the caller set it), runs the probes on the keyed run's inputs and returns the reports of the inputs
// and of the bounds.
func runTSCopyProbes(t *testing.T, node string) ([]tsCopyProbe, tsCopyProbe) {
	t.Helper()
	g, err := parseTest(complexitytest.KeyedRunSource())
	if err != nil {
		t.Fatal(err)
	}
	// The probes name library functions, which the pruned library leaves out: the features are kept.
	o := common.GenOptions{Start: "main", NoOpt: []string{codegen.UsedFeatures}}
	code, err := codegentest.GenerateTSBundle(g, o)
	if err != nil {
		t.Fatal(err)
	}
	code = append(codegentest.PatchTSLib(t, code), tsCopyProbeExports...)
	dir := t.TempDir()
	write := func(name string, content []byte) {
		if err := os.WriteFile(filepath.Join(dir, name), content, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("package.json", []byte(`{"type": "module"}`+"\n"))
	write("g0.ts", code)
	write("main.mjs", []byte(tsCopyProbeMain))
	var inputs []string
	for _, n := range complexitytest.KeyedRunSizes {
		inputs = append(inputs, complexitytest.KeyedRunInput(n))
	}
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
	var bound tsCopyProbe
	if err := json.Unmarshal([]byte(lines[0]), &bound); err != nil || bound.Bound == nil {
		t.Fatalf("node: malformed bounds line %q: %v", lines[0], err)
	}
	var reports []tsCopyProbe
	for _, l := range lines[1:] {
		var r tsCopyProbe
		if err := json.Unmarshal([]byte(l), &r); err != nil {
			t.Fatalf("node: malformed report %q: %v", l, err)
		}
		reports = append(reports, r)
	}
	return reports, bound
}

// copyRejection names what a broken copy violates in the reports, or "" when none is violated: an input
// that fails, a copy count above the result's nodes, or a span that leaves its parent or the input.
func copyRejection(reports []tsCopyProbe) string {
	for i, r := range reports {
		size := complexitytest.KeyedRunSizes[i]
		switch {
		case r.Err != "":
			return fmt.Sprintf("n=%d: %s", size, r.Err)
		case r.Copies > r.Nodes:
			return fmt.Sprintf("n=%d: %d copies for %d nodes", size, r.Copies, r.Nodes)
		case r.Bad != 0:
			return fmt.Sprintf("n=%d: %d spans leave their parents", size, r.Bad)
		}
	}
	return ""
}

// TestTSKeyedRunCopiesBounded checks the copies of the generated TypeScript parser of the keyed run: over
// all takes of a parse, the copies are at most the nodes of its result, the spans nest, and the library's
// split and join stay within their node bounds.
func TestTSKeyedRunCopiesBounded(t *testing.T) {
	node := tooltest.RequireNode(t)
	reports, bound := runTSCopyProbes(t, node)
	if len(reports) != len(complexitytest.KeyedRunSizes) {
		t.Fatalf("%d reports for %d inputs", len(reports), len(complexitytest.KeyedRunSizes))
	}
	if reject := copyRejection(reports); reject != "" {
		t.Errorf("the result violates the copy bound: %s", reject)
	}
	if bound.Bound.Checks == 0 {
		t.Errorf("no split or join was checked")
	}
	if bound.Bound.Bad != 0 {
		t.Errorf("%d split or join bounds broken, first %v", bound.Bound.Bad, bound.Bound.First)
	}
}

// TestTSKeyedRunBrokenCopiesRejected runs the probes on two broken libraries and requires each to be
// rejected: a copy that re-shifts a list at each level (the positions of nested elements move by the
// distance once more), and a copy that does not share the copies of a take with the others (every
// reach makes a new copy, so the copies of a result exceed its nodes).
func TestTSKeyedRunBrokenCopiesRejected(t *testing.T) {
	node := tooltest.RequireNode(t)
	broken := map[string]mutanttest.Edit{
		"reshift": {
			File: "internal/backend/codegen/typescript/lib/lib.ts",
			Old:  "      c.chunkShift = k.chunkShift + d;",
			New:  "      c.chunkShift = k.chunkShift + 2 * d;",
		},
		"eager": {
			File: "internal/backend/codegen/typescript/lib/lib.ts",
			Old:  "    const done = byDist.get(d);\n    if (done !== undefined) return done;",
			New:  "    const done: Node | undefined = undefined;\n    if (done !== undefined) return done;",
		},
	}
	for _, name := range []string{"reshift", "eager"} {
		t.Run(name, func(t *testing.T) {
			data, err := json.Marshal(broken[name])
			if err != nil {
				t.Fatal(err)
			}
			t.Setenv(codegentest.TSLibPatchEnv, string(data))
			reports, _ := runTSCopyProbes(t, node)
			if reject := copyRejection(reports); reject == "" {
				t.Fatalf("the broken copy %s passes the copy and span checks", name)
			} else {
				t.Logf("rejected: %s", reject)
			}
		})
	}
}

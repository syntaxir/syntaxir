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
	"syntaxir.dev/sxir/internal/testing/tooltest"
)

// The generated TypeScript parser of the keyed run (#397) shares the chunked lists of its walks. The probes
// run the parser on the keyed run's inputs and report, for each result, the spans that leave their parents
// (a shared element placed at the wrong position); the library's split and join report the nodes they
// create against the bounds of the linear-cost proof (4h+2 for a split of height h, 2d+3 for a join of
// heights differing by d).

// tsChunkProbeExports names the library functions that the probes call; they are kept with the used
// features off (codegen.UsedFeatures).
const tsChunkProbeExports = "\nexport { chunkNewList, chunkSplit, chunkJoin, chunkLen };\n"

// tsChunkProbeMain runs the probes on the inputs in inputs.json. Its first line reports the split and join
// bounds; each later line reports one input: its error and the spans that leave their parents or the input.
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
  console.log(JSON.stringify({ bad: spanBad(r.node, x.length) }));
}
`

// tsChunkProbe is one report line of tsChunkProbeMain: the bounds, or the result of one input.
type tsChunkProbe struct {
	Bound *struct {
		Checks int      `json:"checks"`
		Bad    int      `json:"bad"`
		First  []string `json:"first"`
	} `json:"bound"`
	Err string `json:"err"`
	Bad int    `json:"bad"`
}

// runTSChunkProbes generates the keyed run as a TypeScript parser, runs the probes on the keyed run's inputs
// and returns the reports of the inputs and of the bounds.
func runTSChunkProbes(t *testing.T, node string) ([]tsChunkProbe, tsChunkProbe) {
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
	code = append(code, tsChunkProbeExports...)
	dir := t.TempDir()
	write := func(name string, content []byte) {
		if err := os.WriteFile(filepath.Join(dir, name), content, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("package.json", []byte(`{"type": "module"}`+"\n"))
	write("g0.ts", code)
	write("main.mjs", []byte(tsChunkProbeMain))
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

// TestTSKeyedRunChunkBounds checks the chunked lists of the generated TypeScript parser of the keyed run: the
// spans of every result nest, and the library's split and join stay within their node bounds.
func TestTSKeyedRunChunkBounds(t *testing.T) {
	node := tooltest.RequireNode(t)
	reports, bound := runTSChunkProbes(t, node)
	if len(reports) != len(complexitytest.KeyedRunSizes) {
		t.Fatalf("%d reports for %d inputs", len(reports), len(complexitytest.KeyedRunSizes))
	}
	for i, r := range reports {
		size := complexitytest.KeyedRunSizes[i]
		if r.Err != "" {
			t.Errorf("n=%d: %s", size, r.Err)
		} else if r.Bad != 0 {
			t.Errorf("n=%d: %d spans leave their parents", size, r.Bad)
		}
	}
	if bound.Bound.Checks == 0 {
		t.Errorf("no split or join was checked")
	}
	if bound.Bound.Bad != 0 {
		t.Errorf("%d split or join bounds broken, first %v", bound.Bound.Bad, bound.Bound.First)
	}
}

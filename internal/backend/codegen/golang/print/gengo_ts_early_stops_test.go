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
	"syntaxir.dev/sxir/internal/testing/mutanttest"
	"syntaxir.dev/sxir/internal/testing/tooltest"
)

// tsEarlyStopsMain parses the input of each early stop (codegentest.EarlyStops) at each size and reports the nodes that
// the parse pushes on an array or gets in a new one from slice or concat.
const tsEarlyStopsMain = `import { readFileSync } from "node:fs";

const m = await import("./g0.ts");
const { names, sizes } = JSON.parse(readFileSync("stops.json", "utf8"));

let on = false;
let copied = 0;
const count = (a) => {
  if (on && a.length !== 0 && (a[0] === null || a[0] instanceof m.Node)) copied += a.length;
  return a;
};
const { slice, concat, push } = Array.prototype;
Array.prototype.slice = function (from, to) { return count(slice.call(this, from, to)); };
Array.prototype.concat = function (...xs) { return count(concat.apply(this, xs)); };
Array.prototype.push = function (...xs) {
  count(xs);
  return push.apply(this, xs);
};
for (const [k, name] of names.entries()) {
  for (const n of sizes) {
    const input = k + ":" + "a".repeat(n);
    copied = 0;
    on = true;
    const r = m.parse(input);
    on = false;
    console.log(JSON.stringify({ name, n, copied, err: r.error === null ? "" : String(r.error.message) }));
  }
}
`

// tsEarlyStop is one report line of tsEarlyStopsMain.
type tsEarlyStop struct {
	Name   string `json:"name"`
	N      int    `json:"n"`
	Copied int    `json:"copied"`
	Err    string `json:"err"`
}

// tsEarlyStopSlack is the most nodes that a parse may move between arrays for each item of the run: the walks gather
// their own elements, and one that takes a record cuts and joins leaves of at most 32.
const tsEarlyStopSlack = 128

// runTSEarlyStops returns the names of the early stops that copy their lists in the TypeScript parser, whose library
// has the patch of TSLibPatchEnv, and the reports.
func runTSEarlyStops(t *testing.T) (failed map[string]bool, reports []tsEarlyStop) {
	t.Helper()
	node := tooltest.RequireNode(t)
	g, err := parseTest(codegentest.EarlyStopGrammar())
	if err != nil {
		t.Fatal(err)
	}
	// The probe names the Node class, which the pruned library may leave out: the features are kept.
	src, err := codegentest.GenerateTSBundle(g, common.GenOptions{NoOpt: []string{codegen.UsedFeatures}})
	if err != nil {
		t.Fatal(err)
	}
	stops := struct {
		Names []string `json:"names"`
		Sizes []int    `json:"sizes"`
	}{Sizes: codegentest.EarlyStopSizes}
	for _, p := range codegentest.EarlyStops {
		stops.Names = append(stops.Names, p.Name)
	}
	list, err := json.Marshal(stops)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	for name, content := range map[string][]byte{
		"package.json": []byte(`{"type": "module"}` + "\n"),
		"g0.ts":        codegentest.PatchTSLib(t, src),
		"main.mjs":     []byte(tsEarlyStopsMain),
		"stops.json":   list,
	} {
		if err := os.WriteFile(filepath.Join(dir, name), content, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	cmd := childexec.Command(node, "--stack-size=65500", "main.mjs")
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("node: %v\n%s", err, out)
	}
	failed = map[string]bool{}
	for _, l := range strings.Split(strings.TrimSuffix(string(out), "\n"), "\n") {
		var r tsEarlyStop
		if err := json.Unmarshal([]byte(l), &r); err != nil {
			t.Fatalf("node: malformed report %q: %v", l, err)
		}
		if r.Err != "" {
			t.Fatalf("%s n=%d: %s", r.Name, r.N, r.Err)
		}
		if r.Copied > tsEarlyStopSlack*r.N {
			failed[r.Name] = true
		}
		reports = append(reports, r)
	}
	if want := len(codegentest.EarlyStops) * len(codegentest.EarlyStopSizes); len(reports) != want {
		t.Fatalf("%d reports, want %d", len(reports), want)
	}
	return failed, reports
}

// TestTSEarlyStopsCopyNothing checks that a loop or a cast in a predicate that ends at the first element does not copy
// the shared list that it reads in a generated TypeScript parser, and that the check fails, for every early stop, for a
// library that gathers the elements first: the loops and the check of the types all take them from seqItems.
func TestTSEarlyStopsCopyNothing(t *testing.T) {
	failed, reports := runTSEarlyStops(t)
	if len(failed) != 0 {
		t.Errorf("reads that end early copy their lists: %v: %+v", failed, reports)
	}
	t.Logf("%+v", reports)
	t.Run("gathered first", func(t *testing.T) {
		data, err := json.Marshal(mutanttest.Edit{
			File: "internal/backend/codegen/typescript/lib/lib.ts",
			Old:  "    return [nodeItems(x), true];\n",
			New:  "    return [itemsArray(nodeItems(x)), true];\n",
		})
		if err != nil {
			t.Fatal(err)
		}
		t.Setenv(codegentest.TSLibPatchEnv, string(data))
		failed, reports := runTSEarlyStops(t)
		for _, p := range codegentest.EarlyStops {
			if !failed[p.Name] {
				t.Errorf("%s does not fail: %+v", p.Name, reports)
			}
		}
	})
}

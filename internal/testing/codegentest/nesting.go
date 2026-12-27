package codegentest

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/testing/childexec"
	"syntaxir.dev/sxir/internal/testing/compiletest"
)

// GeneratedNestingRuns builds the Go parser of the grammar src once for each set of options of
// variants, all in one program, and returns for each the result, the expectations and the units of
// its parse and its recognition of every input of inputs(limit), under each depth limit of limits,
// one line each, in that order. A variant's Package, Start, Recognize and Lib are set here.
func GeneratedNestingRuns(t *testing.T, goBin, src string, variants []common.GenOptions, limits []int, inputs func(limit int) []string) []string {
	t.Helper()
	g, err := compiletest.Parse(src)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	write := func(name, content string) {
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("go.mod", GoModAt("codegentest", LibCopy()))
	var imports, parsers strings.Builder
	for k, o := range variants {
		o.Package, o.Start, o.Recognize = fmt.Sprintf("v%d", k), "main", true
		code, err := GenerateCode(t, g, o)
		if err != nil {
			t.Fatalf("variant %d: %v", k, err)
		}
		write(o.Package+"/parser.go", string(code))
		fmt.Fprintf(&imports, "\t%s \"codegentest/%[1]s\"\n", o.Package)
		fmt.Fprintf(&parsers, "\tfunc(s string, l uint64, recognize bool) (any, error, uint64) { var n sxirruntime.ComputeReport; opts := []sxirruntime.ParseOption{sxirruntime.WithLimits(sxirruntime.Limits{Depth: l}), sxirruntime.WithComputeReport(&n)}; if recognize { return nil, %[1]s.Recognize(s, opts...), n.Units }; v, err := %[1]s.Parse(s, opts...); return v, err, n.Units },\n", o.Package)
	}
	type run struct {
		Limit  int
		Inputs []string
	}
	var runs []run
	for _, l := range limits {
		runs = append(runs, run{l, inputs(l)})
	}
	write("main.go", `package main

import (
	"encoding/json"
	"fmt"
	"os"

	sxirruntime "syntaxir.dev/sxir/pkg/runtime"
`+imports.String()+`)

var parsers = []func(string, uint64, bool) (any, error, uint64){
`+parsers.String()+`}

func main() {
	var runs []struct {
		Limit  int
		Inputs []string
	}
	data, _ := os.ReadFile(os.Args[1])
	json.Unmarshal(data, &runs)
	for k, parse := range parsers {
		for _, r := range runs {
			for _, s := range r.Inputs {
				for _, recognize := range []bool{false, true} {
					n, err, units := parse(s, uint64(r.Limit), recognize)
					out := map[string]any{"node": n}
					if err != nil {
						out["err"] = err.Error()
					}
					b, _ := json.Marshal(out)
					fmt.Printf("%d\t%d %q recognize=%t: %s units=%d\n", k, r.Limit, s, recognize, b, units)
				}
			}
		}
	}
}
`)
	data, err := json.Marshal(runs)
	if err != nil {
		t.Fatal(err)
	}
	write("runs.json", string(data))
	cmd := childexec.Command(goBin, "run", ".", "runs.json")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), GoFlagsEnv, "GOTOOLCHAIN=local")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("go run: %v\n%s", err, out)
	}
	return splitVariantLines(t, string(out), len(variants))
}

// TSNestingRuns is GeneratedNestingRuns for the TypeScript parsers of src, which the Node executable
// node runs. A thrown error (a limit's) stands where the result's error does.
func TSNestingRuns(t *testing.T, node, src string, variants []common.GenOptions, limits []int, inputs func(limit int) []string) []string {
	t.Helper()
	g, err := compiletest.Parse(src)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	write := func(name, content string) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("package.json", `{"type": "module"}`+"\n")
	for k, o := range variants {
		o.Start, o.Recognize = "main", true
		b, err := GenerateTSBundle(g, o)
		if err != nil {
			t.Fatalf("variant %d: %v", k, err)
		}
		write(fmt.Sprintf("v%d.ts", k), string(b))
	}
	type run struct {
		Limit  int      `json:"limit"`
		Inputs []string `json:"inputs"`
	}
	var runs []run
	for _, l := range limits {
		runs = append(runs, run{l, inputs(l)})
	}
	data, err := json.Marshal(runs)
	if err != nil {
		t.Fatal(err)
	}
	write("runs.json", string(data))
	write("nesting.mjs", fmt.Sprintf(`import { readFileSync } from "node:fs";
const runs = JSON.parse(readFileSync(process.argv[2], "utf8"));
const lines = [];
for (let k = 0; k < %d; k++) {
  const m = await import("./v" + k + ".ts");
  for (const r of runs) {
    for (const s of r.inputs) {
      for (const recognize of [false, true]) {
        const used = { units: 0, strictUnits: 0, recoveryUnits: 0 };
        const opts = { unit: m.CodePoints, computeReport: used, limits: { depth: r.limit } };
        let node = null, err = null;
        try {
          if (recognize) {
            const e = m.recognizeWithOptions(s, opts);
            err = e === null ? null : e.message;
          } else {
            const res = m.parseWithOptions(s, opts);
            node = m.marshal(res.node);
            err = res.error === null ? null : res.error.message;
          }
        } catch (e) {
          err = "thrown: " + e.message;
        }
        lines.push(k + "\t" + r.limit + " " + JSON.stringify(s) + " recognize=" + recognize + ": " + JSON.stringify({ node, err }) + " units=" + used.units);
      }
    }
  }
}
console.log(lines.join("\n"));
`, len(variants)))
	ctx, cancel := ChildContext(t, 0)
	defer cancel()
	cmd := childexec.CommandContext(ctx, node, "nesting.mjs", "runs.json")
	cmd.Dir = dir
	cmd.WaitDelay = ChildWaitDelay
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("node: %v\n%s", err, out)
	}
	return splitVariantLines(t, string(out), len(variants))
}

// splitVariantLines returns the lines of out, each the index of a variant, a tab and the text,
// gathered by variant.
func splitVariantLines(t *testing.T, out string, variants int) []string {
	t.Helper()
	got := make([]string, variants)
	for _, line := range strings.Split(strings.TrimSuffix(out, "\n"), "\n") {
		i := strings.IndexByte(line, '\t')
		var k int
		if i < 0 {
			t.Fatalf("unexpected output line %q", line)
		}
		if _, err := fmt.Sscan(line[:i], &k); err != nil || k < 0 || k >= variants {
			t.Fatalf("unexpected output line %q", line)
		}
		got[k] += line[i+1:] + "\n"
	}
	return got
}

package common_test

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/driver/entry"
	"syntaxir.dev/sxir/internal/runtime/engine"
	"syntaxir.dev/sxir/internal/testing/childexec"
	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/internal/testing/tooltest"
	sxirruntime "syntaxir.dev/sxir/pkg/runtime"
)

// actionUnitsScript prints the units of the node parse and of the typed parse of each run of RUNS,
// as "node/typed" separated by spaces, where a parse that its compute limit stops at the limit is
// "stopped".
const actionUnitsScript = `
{
  const units = (limit: number, f: (o: { computeReport: { units: number; strictUnits: number; recoveryUnits: number }; limits: { compute: number } }) => unknown): string => {
    const r = { units: 0, strictUnits: 0, recoveryUnits: 0 };
    f({ computeReport: r, limits: { compute: limit } });
    return limit > 0 && r.units >= limit && r.units < limit + 100 ? "stopped" : String(r.units);
  };
  const out: string[] = [];
  for (const { Input, Limit } of RUNS) {
    out.push(units(Limit, o => parseWithOptions(Input, o)) + "/" + units(Limit, o => parseValueWithOptions(Input, o)));
  }
  console.log(out.join(" "));
}
`

// actionUnitsRun is a parse of actionUnitsAgree: its input and its compute limit, 0 for the default.
type actionUnitsRun struct {
	Input string
	Limit uint64
}

// actionUnitsAgree checks that both backends of the engine and the node and typed parses of generated
// Go and TypeScript parsers count the same compute units for each of inputs under the grammar src,
// and that a compute limit of 500 units less than the parse counts stops each parse of more than
// 1,000 units at the limit. module names the module of the generated Go parser.
func actionUnitsAgree(t *testing.T, module, src string, inputs []string) {
	t.Helper()
	g, err := parseTest(src)
	if err != nil {
		t.Fatal(err)
	}
	prog, err := entry.Compile(g, entry.Options{})
	if err != nil {
		t.Fatal(err)
	}
	parse := func(b engine.Backend, r actionUnitsRun) string {
		var used sxirruntime.ComputeReport
		_, _ = prog.ParseWith("main", r.Input, engine.ParseOptions{Backend: b, ComputeReport: &used, Limits: sxirruntime.Limits{Compute: r.Limit}})
		if r.Limit > 0 && used.Units >= r.Limit && used.Units < r.Limit+100 {
			return "stopped"
		}
		return fmt.Sprint(used.Units)
	}
	var runs []actionUnitsRun
	var want []string
	add := func(r actionUnitsRun) string {
		units := parse(engine.Closure, r)
		if got := parse(engine.Bytecode, r); got != units {
			t.Errorf("%.40q, limit %d: the bytecode backend counts %s units, the closure backend %s", r.Input, r.Limit, got, units)
		}
		runs = append(runs, r)
		want = append(want, units+"/"+units)
		return units
	}
	for _, in := range inputs {
		used, err := strconv.ParseUint(add(actionUnitsRun{Input: in}), 10, 64)
		if err != nil {
			t.Fatal(err)
		}
		if used > 1000 {
			if got := add(actionUnitsRun{Input: in, Limit: used - 500}); got != "stopped" {
				t.Errorf("%.40q: the engine counts %s units under a limit of %d", in, got, used-500)
			}
		}
	}
	wantLine := strings.Join(want, " ")

	dir := t.TempDir()
	write := func(name, content string) {
		path := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("go.mod", codegentest.GoMod(module))
	files, err := codegentest.Generate(t, g, common.GenOptions{Module: module + "/g", Package: "g", Start: "main", Types: true})
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range files {
		write("g/"+f.Path, string(f.Content))
	}
	var goRuns strings.Builder
	for _, r := range runs {
		fmt.Fprintf(&goRuns, "{%q, %d}, ", r.Input, r.Limit)
	}
	write("main.go", fmt.Sprintf(`package main

import (
	"fmt"
	"strings"

	%q
	sxirruntime "syntaxir.dev/sxir/pkg/runtime"
)

func main() {
	var out []string
	units := func(limit, used uint64) string {
		if limit > 0 && used >= limit && used < limit+100 {
			return "stopped"
		}
		return fmt.Sprint(used)
	}
	for _, r := range []struct {
		Input string
		Limit uint64
	}{%s} {
		var n, v sxirruntime.ComputeReport
		limits := sxirruntime.WithLimits(sxirruntime.Limits{Compute: r.Limit})
		_, _ = g.Parse(r.Input, sxirruntime.WithComputeReport(&n), limits)
		_, _ = g.ParseValue(r.Input, sxirruntime.WithComputeReport(&v), limits)
		out = append(out, units(r.Limit, n.Units)+"/"+units(r.Limit, v.Units))
	}
	fmt.Println(strings.Join(out, " "))
}
`, module+"/g", goRuns.String()))
	cmd := childexec.Command("go", "run", ".")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GOFLAGS=-mod=mod -trimpath", "GOTOOLCHAIN=local")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("go run: %v\n%s", err, codegentest.Clip(string(out), 0))
	}
	if got := strings.TrimSpace(string(out)); got != wantLine {
		t.Errorf("units of each input in generated Go, node/typed:\n %s\nwant the engine's\n %s", got, wantLine)
	}

	node := tooltest.RequireNode(t)
	code, err := codegentest.GenerateTSBundle(g, common.GenOptions{Start: "main", Types: true})
	if err != nil {
		t.Fatal(err)
	}
	js, _ := json.Marshal(runs)
	tsDir := t.TempDir()
	for name, content := range map[string]string{"package.json": `{"type": "module"}`, "parser.ts": string(code) + strings.ReplaceAll(actionUnitsScript, "RUNS", string(js)), "main.ts": `import "./parser.ts";` + "\n"} {
		if err := os.WriteFile(filepath.Join(tsDir, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	cmd = childexec.Command(node, "main.ts")
	cmd.Dir = tsDir
	out, err = cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("node: %v\n%s", err, codegentest.Clip(string(out), 0))
	}
	if got := strings.TrimSpace(string(out)); got != wantLine {
		t.Errorf("units of each input in generated TypeScript, node/typed:\n %s\nwant the engine's\n %s", got, wantLine)
	}
}

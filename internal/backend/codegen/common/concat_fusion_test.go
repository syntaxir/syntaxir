package common_test

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/driver/entry"
	"syntaxir.dev/sxir/internal/middleend/actionlower"
	"syntaxir.dev/sxir/internal/pass"
	"syntaxir.dev/sxir/internal/runtime/engine"
	"syntaxir.dev/sxir/internal/testing/childexec"
	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/internal/testing/tooltest"
)

// concatStopsGo and concatStopsTS run each input of RUNS under every Compute limit up to one more than the
// units Want of the parse, through the node and the typed parse of the parsers on and off, generated with
// concat-fusion on and off. They print a line for each parse of on that has another error or other units
// than that of off, and for each parse of off that ends with the limit error although Want fits the limit, or
// that succeeds although Want does not, and at last the number of parses compared. They do not ask for the
// limit error of a parse whose action fails: a generated parser reports the failure of the action without
// comparing the units counted since its last check with the limit.
const concatStopsGo = `package main

import (
	"errors"
	"fmt"

	"concatstops/off"
	"concatstops/on"
	sxirruntime "syntaxir.dev/sxir/pkg/runtime"
)

type parse func(string, ...sxirruntime.ParseOption) error

func main() {
	entries := []struct {
		name    string
		on, off parse
	}{
		{"node", func(in string, o ...sxirruntime.ParseOption) error { _, err := on.Parse(in, o...); return err },
			func(in string, o ...sxirruntime.ParseOption) error { _, err := off.Parse(in, o...); return err }},
		{"typed", func(in string, o ...sxirruntime.ParseOption) error { _, err := on.ParseValue(in, o...); return err },
			func(in string, o ...sxirruntime.ParseOption) error { _, err := off.ParseValue(in, o...); return err }},
	}
	compared := 0
	for _, r := range []struct {
		Input string
		Want  uint64
	}{RUNS} {
		for limit := uint64(1); limit <= r.Want+1; limit++ {
			for _, e := range entries {
				run := func(f parse) (string, bool, bool) {
					var units uint64
					err := f(r.Input, sxirruntime.WithComputeReport(&units), sxirruntime.WithLimits(sxirruntime.Limits{Compute: limit}))
					var stop *sxirruntime.LimitError
					return fmt.Sprintf("%d units, %v", units, err), err == nil, errors.As(err, &stop) && stop.Kind == sxirruntime.LimitCompute
				}
				got, _, _ := run(e.on)
				want, ok, stopped := run(e.off)
				if got != want {
					fmt.Printf("%q %s under %d units: fused %s; unfused %s\n", r.Input, e.name, limit, got, want)
				}
				if over := r.Want > limit; stopped && !over || ok && over {
					fmt.Printf("%q %s under %d units: %s, but the parse counts %d\n", r.Input, e.name, limit, want, r.Want)
				}
				compared++
			}
		}
	}
	fmt.Println(compared, "compared")
}
`

const concatStopsTS = `import * as on from "./on.ts";
import * as off from "./off.ts";

let compared = 0;
for (const { Input, Want } of RUNS) {
  for (let limit = 1; limit <= Want + 1; limit++) {
    for (const entry of ["parseWithOptions", "parseValueWithOptions"]) {
      const run = (m) => {
        const report = { units: 0 };
        const { error } = m[entry](Input, { computeReport: report, limits: { compute: limit } });
        return [report.units + " units, " + (error === null ? "null" : error.name + ": " + error.message), error === null, error !== null && error.message.startsWith("compute-limit")];
      };
      const [got] = run(on), [want, ok, stopped] = run(off);
      const at = JSON.stringify(Input) + " " + entry + " under " + limit + " units: ";
      if (got !== want) console.log(at + "fused " + got + "; unfused " + want);
      if ((stopped && Want <= limit) || (ok && Want > limit)) console.log(at + want + ", but the parse counts " + Want);
      compared++;
    }
  }
}
console.log(compared, "compared");
`

// TestGeneratedConcatFusionStopsWhereConcatStops is opttest.TestConcatFusionStopsWhereConcatStops for the node and
// the typed parses of generated Go and TypeScript parsers, which are held to the units that the engine
// counts without concat-fusion.
func TestGeneratedConcatFusionStopsWhereConcatStops(t *testing.T) {
	t.Parallel()
	if testing.Short() {
		t.Skip("builds generated Go and TypeScript parsers")
	}
	g, err := parseTest(codegentest.ConcatFailures)
	if err != nil {
		t.Fatal(err)
	}
	unfused, err := pass.Settings{}.Without(actionlower.ConcatFusion)
	if err != nil {
		t.Fatal(err)
	}
	prog, err := entry.Compile(g, entry.Options{Settings: unfused})
	if err != nil {
		t.Fatal(err)
	}
	type run struct {
		Input string
		Want  uint64
	}
	var runs []run
	var goRuns strings.Builder
	compared := uint64(0)
	for _, in := range codegentest.ConcatFailureInputs() {
		r := run{Input: in}
		_, _ = prog.ParseWith("", in, engine.ParseOptions{ComputeReport: &r.Want})
		runs = append(runs, r)
		fmt.Fprintf(&goRuns, "{%q, %d}, ", r.Input, r.Want)
		compared += 2 * (r.Want + 1)
	}
	check := func(t *testing.T, dir, name string, args ...string) {
		t.Helper()
		cmd := childexec.Command(name, args...)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), "GOFLAGS=-mod=mod -trimpath", "GOTOOLCHAIN=local")
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("%s: %v\n%s", name, err, codegentest.Clip(string(out), 0))
		}
		if got, want := strings.TrimSpace(string(out)), fmt.Sprintf("%d compared", compared); got != want {
			t.Errorf("got %s\nwant only %s", codegentest.Clip(got, 0), want)
		}
	}
	write := func(t *testing.T, path, content string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	settings := map[string][]string{"on": nil, "off": {actionlower.ConcatFusion}}
	t.Run("go", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		write(t, filepath.Join(dir, "go.mod"), codegentest.GoMod("concatstops"))
		write(t, filepath.Join(dir, "main.go"), strings.Replace(concatStopsGo, "RUNS", goRuns.String(), 1))
		for name, noOpt := range settings {
			files, err := codegentest.Generate(t, g, common.GenOptions{Module: "concatstops/" + name, Package: name, Start: "main", Types: true, NoOpt: noOpt})
			if err != nil {
				t.Fatal(err)
			}
			for _, f := range files {
				write(t, filepath.Join(dir, name, filepath.FromSlash(f.Path)), string(f.Content))
			}
		}
		check(t, dir, "go", "run", ".")
	})
	t.Run("typescript", func(t *testing.T) {
		t.Parallel()
		node := tooltest.RequireNode(t)
		dir := t.TempDir()
		js, err := json.Marshal(runs)
		if err != nil {
			t.Fatal(err)
		}
		write(t, filepath.Join(dir, "package.json"), `{"type": "module"}`)
		write(t, filepath.Join(dir, "main.mjs"), strings.Replace(concatStopsTS, "RUNS", string(js), 1))
		for name, noOpt := range settings {
			code, err := codegentest.GenerateTSBundle(g, common.GenOptions{Start: "main", Types: true, NoOpt: noOpt})
			if err != nil {
				t.Fatal(err)
			}
			write(t, filepath.Join(dir, name+".ts"), string(code))
		}
		check(t, dir, node, "main.mjs")
	})
}

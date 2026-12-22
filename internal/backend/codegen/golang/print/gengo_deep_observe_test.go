package print_test

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/runtime/engine"
	"syntaxir.dev/sxir/internal/testing/childexec"
	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/pkg/runtime/input"
	"syntaxir.dev/sxir/pkg/runtime/instrument"
)

// deepObserveNesting is the nesting of the inputs that cross the threshold past which generated parsers
// run their calls in the resumable forms (128 in the default build).
const deepObserveNesting = 200

// deepObserveCases are grammars whose calls nest as deep as their inputs: a plain call (InvokePlain), a
// call with captures (Call) and the levels of an Operators Rule, with inputs that stay below the
// threshold and inputs that cross it, matching and failing.
func deepObserveCases() []codegentest.Case {
	nest := func(open, base, close string, n int) string {
		return strings.Repeat(open, n) + base + strings.Repeat(close, n)
	}
	inputs := func(open, base, close string) []string {
		return []string{nest(open, base, close, 3), nest(open, base, close, deepObserveNesting), nest(open, base, close, deepObserveNesting)[1:]}
	}
	return []codegentest.Case{
		{Name: "plain paren", Src: "rule main = R $$\nrule R = \"(\" R \")\" / \"x\"\n", Inputs: inputs("(", "x", ")")},
		{Name: "captured paren", Src: "rule main = R $$\nrule R = \"(\" r:R \")\" / \"x\"\n", Inputs: inputs("(", "x", ")")},
		{Name: "prefix operator", Src: "rule main = E $$\nrule E = #operators {\n    operand \"x\"\n    level { prefix \"-\" }\n}\n", Inputs: []string{"---x", strings.Repeat("-", deepObserveNesting) + "x", strings.Repeat("-", deepObserveNesting)}},
	}
}

// deepestEvent returns the largest depth of the events.
func deepestEvent(evs []instrument.TraceEvent) int {
	d := 0
	for _, e := range evs {
		d = max(d, e.Depth)
	}
	return d
}

// TestObservationsAgreeAcrossTheDeepThreshold checks the events and profiles of generated Go parsers on
// inputs that nest past the threshold of the resumable forms against those of every engine backend, on
// every route of the agreement (Parse, Recognize, Document and its parse after an edit), for Node and
// typed parsers: a call past the threshold is reported once, as below it, whichever form runs it.
func TestObservationsAgreeAcrossTheDeepThreshold(t *testing.T) {
	t.Parallel()
	if testing.Short() {
		t.Skip("builds generated consumers")
	}
	codegentest.NeedsBudgetControls(t)
	cases := deepObserveCases()
	t.Run("node", func(t *testing.T) {
		t.Parallel()
		reports := runAgreeProbes(t, cases)
		diffs, _ := agreementMismatches(t, cases, reports)
		deep := 0
		for _, r := range reports {
			if deepestEvent(r.Events) > deepObserveNesting {
				deep++
			}
		}
		if deep == 0 {
			t.Errorf("no observed parse nested past %d", deepObserveNesting)
		}
		for entry, ds := range diffs {
			for i, msg := range ds {
				if i == 10 {
					t.Errorf("%d more differences of %s", len(ds)-i, entry)
					break
				}
				t.Error(msg)
			}
		}
	})
	t.Run("typed", func(t *testing.T) {
		t.Parallel()
		testTypedObservationsAcrossTheDeepThreshold(t, cases)
	})
}

// deepTypedObserveMain prints, for each package and input, in both units, the events and the profile of
// an observed ParseValue and its error.
const deepTypedObserveMain = `package main

import (
	"encoding/json"
	"fmt"
	"os"

	sxirruntime "syntaxir.dev/sxir/pkg/runtime"
	sxirinput "syntaxir.dev/sxir/pkg/runtime/input"
	sxirinstrument "syntaxir.dev/sxir/pkg/runtime/instrument"
IMPORTS)

var entries = []func(string, ...sxirruntime.ParseOption) error{
ENTRIES}

func main() {
	var inputs [][]string
	data, _ := os.ReadFile(os.Args[1])
	if err := json.Unmarshal(data, &inputs); err != nil {
		panic(err)
	}
	for i, parse := range entries {
		for j, in := range inputs[i] {
			for _, unit := range []sxirinput.PositionUnit{sxirinput.CodePoints, sxirinput.Bytes} {
				var events []sxirinstrument.TraceEvent
				var prof sxirinstrument.Profile
				err := parse(in, sxirruntime.WithUnit(unit), sxirruntime.WithTrace(func(e sxirinstrument.TraceEvent) { events = append(events, e) }), sxirruntime.WithProfile(&prof))
				snap := prof.Snapshot()
				snap.Time = 0
				for k := range snap.Rules {
					snap.Rules[k].Time, snap.Rules[k].SelfTime = 0, 0
				}
				b, _ := json.Marshal(struct {
					Case, Input int
					Bytes       bool
					Events      []sxirinstrument.TraceEvent
					Profile     sxirinstrument.ProfileSnapshot
					Err         string
				}{i, j, unit == sxirinput.Bytes, events, snap, fmt.Sprint(err)})
				fmt.Println(string(b))
			}
		}
	}
}
`

func testTypedObservationsAcrossTheDeepThreshold(t *testing.T, cases []codegentest.Case) {
	dir := t.TempDir()
	write := func(name string, content []byte) {
		t.Helper()
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, content, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("go.mod", []byte(codegentest.GoModAt("deepobserve", codegentest.PatchedLib(t))))
	var imports, entries strings.Builder
	var inputs [][]string
	for i, c := range cases {
		g, err := parseTest(c.Src)
		if err != nil {
			t.Fatalf("%s: %v", c.Name, err)
		}
		pkg := fmt.Sprintf("t%d", i)
		codegentest.GeneratePackageIn(t, dir, "deepobserve", pkg, g, common.GenOptions{Package: pkg, Start: "main", Types: true, Observability: true})
		fmt.Fprintf(&imports, "\t%s \"deepobserve/%s\"\n", pkg, pkg)
		fmt.Fprintf(&entries, "\tfunc(in string, o ...sxirruntime.ParseOption) error { _, err := %s.ParseValue(in, o...); return err },\n", pkg)
		inputs = append(inputs, c.Inputs)
	}
	write("main/main.go", []byte(strings.NewReplacer("IMPORTS", imports.String(), "ENTRIES", entries.String()).Replace(deepTypedObserveMain)))
	data, _ := json.Marshal(inputs)
	write("inputs.json", data)
	cmd := childexec.Command(filepath.Join(runtime.GOROOT(), "bin", "go"), "run", "./main", "inputs.json")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), codegentest.GoFlagsEnv, "GOTOOLCHAIN=local")
	var stderr strings.Builder
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("go run: %v\n%s", err, stderr.String())
	}
	progs := map[int]*engine.Program{}
	deep := 0
	for _, l := range strings.Split(strings.TrimSuffix(string(out), "\n"), "\n") {
		var r agreeReport
		if err := json.Unmarshal([]byte(l), &r); err != nil {
			t.Fatalf("go run: malformed report %q: %v", l, err)
		}
		r.Entry = "parse"
		c := cases[r.Case]
		in := c.Inputs[r.Input]
		if progs[r.Case] == nil {
			progs[r.Case] = mustCompile(t, c.Src)
		}
		if deepestEvent(r.Events) > deepObserveNesting {
			deep++
		}
		unit := input.CodePoints
		if r.Bytes {
			unit = input.Bytes
		}
		for _, b := range []engine.Backend{engine.Closure, engine.Bytecode, engine.BytecodeIterative} {
			where := fmt.Sprintf("%s input %d bytes=%v %v", c.Name, r.Input, r.Bytes, b)
			events, snap, err := engineObservation(t, progs[r.Case], r, in, b, nil, 0)
			if (err == nil) != (r.Err == "<nil>") {
				t.Errorf("%s: engine error %v, generated %s", where, err, r.Err)
				continue
			}
			aside, msg := callsAgree(events, r.Events, in, unit)
			if msg == "" {
				msg = profilesAgree(snap, r.Profile, aside)
			}
			if msg != "" {
				t.Errorf("%s: %s", where, msg)
			}
		}
	}
	if deep == 0 {
		t.Errorf("no observed typed parse nested past %d", deepObserveNesting)
	}
}

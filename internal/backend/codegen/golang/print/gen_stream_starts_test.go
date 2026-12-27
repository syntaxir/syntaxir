package print_test

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/backend/codegen/golang/print"
	"syntaxir.dev/sxir/internal/frontend/check"
	"syntaxir.dev/sxir/internal/runtime/engine"
	"syntaxir.dev/sxir/internal/testing/childexec"
	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/pkg/runtime/input"
)

// streamStartsGrammar has a start rule with a #stream repetition, other, that is not the default
// start rule. A strict pass of other on "axb" matches "a" "x" and fails at "b": a recovery pass that
// resumes after it inserts the ";" of "b", and one that restarts from the beginning of the input
// replaces "a" "x" with "a" and an inserted ";", and fails at "x".
const streamStartsGrammar = `@start(default)
rule main = "M" item
@start
rule other = item* #stream $$
rule item = ("a" ";" #missing / "a" "x" / "b" ";" #missing / ("c" ";") #recover(skip=[^;]* ";")) #atomic
`

// streamStartsInputs are the inputs of the comparison, each parsed from every start rule.
var streamStartsInputs = []string{"axb", "axq", "axcz;", "cz;b", "Mb", "Ma"}

// streamStartResult is what a parse from a start rule returned: the Node of ParseRule and its error,
// and whether the typed ParseRuleValue returned a value (a nil pointer in the any is none), with its
// error.
type streamStartResult struct {
	Node      json.RawMessage
	Err       string
	TypedNone bool
	TypedErr  string
}

// TestGeneratedCheckpointsEveryStartRule checks that a batch parse of every start rule with a #stream
// repetition resumes its recovery pass from the last commit point of its strict pass, as the engine's
// does, and not only the default start rule: ParseRule of each start rule equals the engine's parse
// of the rule, and the typed ParseRuleValue returns a value exactly when ParseRule does, with its
// error. The mutant that gives the stream body to the default start rule alone must differ.
func TestGeneratedCheckpointsEveryStartRule(t *testing.T) {
	t.Parallel()
	codegentest.EachMode(t, testGeneratedCheckpointsEveryStartRule)
}

func testGeneratedCheckpointsEveryStartRule(t *testing.T) {
	if testing.Short() {
		t.Skip("builds generated code")
	}
	goBin := filepath.Join(runtime.GOROOT(), "bin", "go")
	if _, err := os.Stat(goBin); err != nil {
		t.Skip("go command not found")
	}
	want := engineStreamStartResults(t)
	for _, m := range streamStartMismatches(generatedStreamStartResults(t, goBin), want) {
		t.Error(m)
	}
	t.Run("default only", func(t *testing.T) {
		codegentest.SetGenHooks(t, &print.Hooks{StreamStartsDefaultOnly: true})
		if len(streamStartMismatches(generatedStreamStartResults(t, goBin), want)) == 0 {
			t.Error("the mutant that resumes only the default start rule matched the engine")
		}
	})
}

// streamStartKey names the result of the parse of in from the start rule rule.
func streamStartKey(rule, in string) string { return fmt.Sprintf("%s %q", rule, in) }

// streamStartMismatches describes each result of got that differs from the engine's, want, and each
// typed result that differs from the Node result of its parse.
func streamStartMismatches(got, want map[string]streamStartResult) []string {
	var out []string
	for _, rule := range []string{"main", "other"} {
		for _, in := range streamStartsInputs {
			k := streamStartKey(rule, in)
			g, w := got[k], want[k]
			if string(g.Node) != string(w.Node) || g.Err != w.Err {
				out = append(out, fmt.Sprintf("ParseRule %s: generated %s %q, engine %s %q", k, g.Node, g.Err, w.Node, w.Err))
			}
			if g.TypedNone != (string(g.Node) == "null") || g.TypedErr != g.Err {
				out = append(out, fmt.Sprintf("ParseRuleValue %s: no value %t, error %q; ParseRule %s %q", k, g.TypedNone, g.TypedErr, g.Node, g.Err))
			}
		}
	}
	return out
}

// engineStreamStartResults returns the engine's parse of each input from each start rule.
func engineStreamStartResults(t *testing.T) map[string]streamStartResult {
	t.Helper()
	prog := mustCompile(t, streamStartsGrammar, check.Options{})
	o := engine.ParseOptions{Expectations: true, Unit: input.CodePoints, MissingTokens: 8}
	out := map[string]streamStartResult{}
	for _, rule := range []string{"main", "other"} {
		for _, in := range streamStartsInputs {
			n, err := prog.ParseWith(rule, in, o)
			out[streamStartKey(rule, in)] = streamStartResult{Node: marshalNode(t, n), Err: checkpointErr(err)}
		}
	}
	return out
}

// generatedStreamStartResults generates the parser of streamStartsGrammar, with the hooks that t
// set, and returns its parse of each input from each start rule.
func generatedStreamStartResults(t *testing.T, goBin string) map[string]streamStartResult {
	t.Helper()
	dir := t.TempDir()
	write := func(name, content string) {
		path := filepath.Join(dir, name)
		os.MkdirAll(filepath.Dir(path), 0o755)
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("go.mod", codegentest.GoModAt("starts", codegentest.LibCopy()))
	g, err := parseTest(streamStartsGrammar)
	if err != nil {
		t.Fatal(err)
	}
	code, err := codegentest.GenerateCode(t, g, common.GenOptions{Package: "p", Start: "main", Types: true, SourceInfo: true})
	if err != nil {
		t.Fatal(err)
	}
	write("p/parser.go", string(code))
	write("main.go", `package main

import (
	"encoding/json"
	"fmt"
	"os"
	"reflect"

	sxirruntime "syntaxir.dev/sxir/pkg/runtime"

	"starts/p"
)

type result struct {
	Node      json.RawMessage
	Err       string
	TypedNone bool
	TypedErr  string
}

func errString(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

func main() {
	opts := []sxirruntime.ParseOption{sxirruntime.WithMissingTokens(8), sxirruntime.WithExpectations()}
	out := map[string]result{}
	for _, rule := range []string{"main", "other"} {
		for _, in := range os.Args[1:] {
			var r result
			n, err := p.ParseRule(rule, in, opts...)
			b, jerr := json.Marshal(n)
			if jerr != nil {
				panic(jerr)
			}
			r.Node, r.Err = b, errString(err)
			v, err := p.ParseRuleValue(rule, in, opts...)
			r.TypedNone = v == nil || reflect.ValueOf(v).Kind() == reflect.Pointer && reflect.ValueOf(v).IsNil()
			r.TypedErr = errString(err)
			out[fmt.Sprintf("%s %q", rule, in)] = r
		}
	}
	b, err := json.Marshal(out)
	if err != nil {
		panic(err)
	}
	fmt.Println(string(b))
}
`)
	cmd := childexec.Command(goBin, append([]string{"run", "."}, streamStartsInputs...)...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), codegentest.GoFlagsEnv, "GOTOOLCHAIN=local")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("go run: %v\n%s", err, out)
	}
	var res map[string]streamStartResult
	if err := json.Unmarshal(out, &res); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	return res
}

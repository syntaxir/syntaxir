package print_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/frontend/check"
	"syntaxir.dev/sxir/internal/runtime/engine"
	"syntaxir.dev/sxir/internal/testing/childexec"
	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/pkg/runtime/input"
	"syntaxir.dev/sxir/pkg/runtime/value"
)

// strictLimitGrammar has a #stream repetition whose elements recover. The strict pass fails at a bad
// element: before its word, where it also expects the end of the input, so that no recovered error equals
// its error, or after it, where the first recovered error does and is left out.
const strictLimitGrammar = `@start
rule main = xs:item* #stream $$
rule item = ([a-z] ";") #recover(skip=[^;]* ";")
`

// strictLimitInputs are the inputs of the comparison, with the number of diagnostics of each: bad
// elements that begin with no word and with one, good elements between them, one bad element, none, and
// an error after bad elements that nothing recovers, for which the parse returns the strict pass's error
// alone.
var strictLimitInputs = []struct {
	in          string
	diagnostics int
}{
	{"a;1;2;b;3;4;c;", 5}, {"a;b1;2;c;3;4;", 4}, {"a;1;b;", 2}, {"a1;", 1}, {"a;b;", 0}, {"a;1;2;3", 1},
}

// strictLimitMax is the largest diagnostic limit of the comparison, above the number of diagnostics of
// every input.
const strictLimitMax = 7

// strictLimitResult is the outcome of a stream parse under a diagnostic limit: its errors, whether they are
// a list (SyntaxErrors) and a truncated one with its counts, and the number of errors that the callback
// received.
type strictLimitResult struct {
	Errors         []string
	List           bool
	Truncated      bool
	Total, Dropped uint64
	Calls          int
}

// TestGeneratedStreamStrictErrorLimit checks that a generated ParseStream and ParseStreamValue with a
// diagnostic limit of n retain the syntax error of the strict pass, first in the list, with the latest
// n - 1 of the other diagnostics, count it in Total, and report every diagnostic to the callback
// (spec/runtime/streaming.md#recovered-errors), as the engine's ParseStream does. With a library that keeps
// the strict pass's error among the latest ones only, the parses must differ.
func TestGeneratedStreamStrictErrorLimit(t *testing.T) {
	t.Parallel()
	if testing.Short() {
		t.Skip("builds generated code")
	}
	goBin := filepath.Join(runtime.GOROOT(), "bin", "go")
	if _, err := os.Stat(goBin); err != nil {
		t.Skip("go command not found")
	}
	want := engineStrictLimitResults(t)
	for i, c := range strictLimitInputs {
		all := want[i][0]
		if len(all.Errors) != c.diagnostics || all.List != (c.diagnostics > 1 || c.in == "a1;") {
			t.Fatalf("%q: %d diagnostics without a limit, want %d: %+v", c.in, len(all.Errors), c.diagnostics, all)
		}
		for limit := 1; limit <= strictLimitMax; limit++ {
			w := all
			if n := len(all.Errors); n > limit {
				w.Errors = append([]string{all.Errors[0]}, all.Errors[n-limit+1:]...)
				w.Truncated, w.Total, w.Dropped = true, uint64(n), uint64(n-limit)
			}
			if !reflect.DeepEqual(want[i][limit], w) {
				t.Errorf("%q, limit %d: the engine returns %+v, want %+v", c.in, limit, want[i][limit], w)
			}
		}
	}
	mismatches := func(lib string) []string {
		var out []string
		got := generatedStrictLimitResults(t, goBin, lib)
		for i, c := range strictLimitInputs {
			for limit := range strictLimitMax + 1 {
				for form, name := range []string{"ParseStream", "ParseStreamValue"} {
					if g := got[form][i][limit]; !reflect.DeepEqual(g, want[i][limit]) {
						out = append(out, fmt.Sprintf("%s %q, limit %d: %+v, want %+v", name, c.in, limit, g, want[i][limit]))
					}
				}
			}
		}
		return out
	}
	for _, m := range mismatches(codegentest.LibCopy()) {
		t.Error(m)
	}
	latest := libWith(t, "the latest errors only", map[string][2]string{
		"stream.go": {"\tcase original == p.StrictError:\n", "\tcase false:\n"},
	})
	if len(mismatches(latest)) == 0 {
		t.Error("the mutant that retains the strict pass's error among the latest ones only is not caught")
	}
}

// engineStrictLimitResults returns the results of the engine's ParseStream by input and by limit.
func engineStrictLimitResults(t *testing.T) [][]strictLimitResult {
	t.Helper()
	prog := mustCompile(t, strictLimitGrammar, check.Options{})
	out := make([][]strictLimitResult, len(strictLimitInputs))
	for i, c := range strictLimitInputs {
		for limit := range strictLimitMax + 1 {
			var r strictLimitResult
			err := prog.ParseStreamWith("main", strings.NewReader(c.in), func(value.Node) error { return nil }, engine.ParseOptions{
				Expectations: true, Unit: input.CodePoints, DiagnosticLimit: limit, DiagnosticLimitSet: true,
				DiagnosticCallback: func(*value.SyntaxError) error { r.Calls++; return nil },
			})
			var list value.SyntaxErrors
			var truncated *value.TruncatedSyntaxErrors
			if errors.As(err, &list) {
				r.List = true
				for _, e := range list {
					r.Errors = append(r.Errors, e.Error())
				}
			} else if err != nil {
				r.Errors = []string{err.Error()}
			}
			if errors.As(err, &truncated) {
				r.Truncated, r.Total, r.Dropped = true, truncated.Total, truncated.Dropped
			}
			out[i] = append(out[i], r)
		}
	}
	return out
}

// generatedStrictLimitResults returns the results of ParseStream and of ParseStreamValue of the parser
// generated against the library copy lib, by form, by input and by limit.
func generatedStrictLimitResults(t *testing.T, goBin, lib string) [2][][]strictLimitResult {
	t.Helper()
	dir := t.TempDir()
	write := func(name, content string) {
		path := filepath.Join(dir, name)
		os.MkdirAll(filepath.Dir(path), 0o755)
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("go.mod", codegentest.GoModAt("strictlimit", lib))
	g, err := parseTest(strictLimitGrammar)
	if err != nil {
		t.Fatal(err)
	}
	code, err := codegentest.GenerateCode(t, g, common.GenOptions{Package: "g", Start: "main", Stream: true, Types: true, SourceInfo: true})
	if err != nil {
		t.Fatal(err)
	}
	write("g/parser.go", string(code))
	write("main.go", fmt.Sprintf(`package main

import (
	"encoding/json"
	"errors"
	"os"
	"strings"

	sxirruntime "syntaxir.dev/sxir/pkg/runtime"
	"syntaxir.dev/sxir/pkg/runtime/value"

	"strictlimit/g"
)

type result struct {
	Errors         []string
	List           bool
	Truncated      bool
	Total, Dropped uint64
	Calls          int
}

func run(limit int, parse func(opts ...sxirruntime.ParseOption) error) result {
	var r result
	err := parse(sxirruntime.WithExpectations(), sxirruntime.WithDiagnosticLimit(limit),
		sxirruntime.WithDiagnosticCallback(func(*value.SyntaxError) error { r.Calls++; return nil }))
	var list value.SyntaxErrors
	var truncated *value.TruncatedSyntaxErrors
	if errors.As(err, &list) {
		r.List = true
		for _, e := range list {
			r.Errors = append(r.Errors, e.Error())
		}
	} else if err != nil {
		r.Errors = []string{err.Error()}
	}
	if errors.As(err, &truncated) {
		r.Truncated, r.Total, r.Dropped = true, truncated.Total, truncated.Dropped
	}
	return r
}

func main() {
	var out [2][][]result
	for i, in := range os.Args[1:] {
		out[0], out[1] = append(out[0], nil), append(out[1], nil)
		for limit := range %d {
			out[0][i] = append(out[0][i], run(limit, func(opts ...sxirruntime.ParseOption) error {
				return g.ParseStream(strings.NewReader(in), func(value.Node) error { return nil }, opts...)
			}))
			out[1][i] = append(out[1][i], run(limit, func(opts ...sxirruntime.ParseOption) error {
				return g.ParseStreamValue(strings.NewReader(in), func(g.StreamValue) error { return nil }, opts...)
			}))
		}
	}
	json.NewEncoder(os.Stdout).Encode(out)
}
`, strictLimitMax+1))
	args := []string{"run", "."}
	for _, c := range strictLimitInputs {
		args = append(args, c.in)
	}
	cmd := childexec.Command(goBin, args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), codegentest.GoFlagsEnv, "GOTOOLCHAIN=local")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("go run: %v\n%s", err, out)
	}
	var got [2][][]strictLimitResult
	if err := json.Unmarshal(out, &got); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	return got
}

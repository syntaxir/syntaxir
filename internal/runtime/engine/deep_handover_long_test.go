//go:build sxir_long

package engine

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/runtime/state"
	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/pkg/runtime/value"
)

// deepParityThresholds are the thresholds (state.Tuning.DeepAt) that TestDeepHandoverParity compares
// with the default one, under which the samples of the corpus run on the host stack: every call of a
// cycle handed to the iterative VM, and every call past the first level.
var deepParityThresholds = []int{0, 1}

// deepParityRun returns what a parse of in prints in every mode of the backend b with the test-only
// settings tune: the tree or the error, with its expectations, and the compute units of a parse, of a
// recognition and of a parse inserting missing tokens; the events of a traced parse; the results of a
// Document before and after edits that cut and restore a part of the text; and the elements and the
// error of a stream parse.
func deepParityRun(t *testing.T, prog *Program, in string, b Backend, tune state.Tuning) string {
	t.Helper()
	var out strings.Builder
	start := prog.ResolveStart("")
	show := func(n value.Node, err error) string { return codegentest.ResultJSON(n, err) }
	_, msg, units := parseChargedOpts(t, prog, in, ParseOptions{Backend: b, Expectations: true, Tune: tune})
	n, err := prog.ParseWith(start, in, ParseOptions{Backend: b, Expectations: true, Tune: tune})
	fmt.Fprintf(&out, "parse %s units %d %s\n", show(n, err), units, msg)
	_, err = prog.ParseWith(start, in, ParseOptions{Backend: b, Expectations: true, Recognize: true, Tune: tune})
	fmt.Fprintf(&out, "recognize %v\n", err)
	if prog.HasMissing {
		n, err = prog.ParseWith(start, in, ParseOptions{Backend: b, Expectations: true, MissingTokens: 3, Tune: tune})
		fmt.Fprintf(&out, "missing %s\n", show(n, err))
	}
	var events []string
	n, err = prog.ParseWith(start, in, ParseOptions{Backend: b, Expectations: true, Tune: tune, Trace: func(e state.TraceEvent) {
		data, _ := json.Marshal(e)
		events = append(events, string(data))
	}})
	fmt.Fprintf(&out, "traced %s\n%s\n", show(n, err), strings.Join(events, "\n"))
	o := ParseOptions{Backend: b, Expectations: true, Tune: tune}
	doc, err := prog.NewDocumentWith(start, in, o)
	if err != nil {
		t.Fatal(err)
	}
	n, err = doc.ParseWith(o)
	fmt.Fprintf(&out, "document %s\n", show(n, err))
	if mid := len(in) / 2; mid > 0 {
		cut := in[mid : mid+1]
		if err := doc.Edit(mid, mid+1, ""); err == nil {
			n, err = doc.ParseWith(o)
			fmt.Fprintf(&out, "document cut %s\n", show(n, err))
			if err := doc.Edit(mid, mid, cut); err == nil {
				n, err = doc.ParseWith(o)
				fmt.Fprintf(&out, "document restored %s\n", show(n, err))
			}
		}
	}
	var elems []string
	err = prog.ParseStreamWith(start, strings.NewReader(in), func(n value.Node) error {
		elems = append(elems, n.String())
		return nil
	}, ParseOptions{Backend: b, Expectations: true, Tune: tune})
	fmt.Fprintf(&out, "stream %v\n%s\n", err, strings.Join(elems, "\n"))
	return out.String()
}

// TestDeepHandoverParity parses the samples of the testdata grammars, and prefixes of them, with the
// recursive VM in every mode, with every call of a cycle and every call past the first level handed to
// the iterative VM, and requires what the parses print to be what they print with the default
// threshold, under which they run on the host stack: a handover changes no event of a parse.
func TestDeepHandoverParity(t *testing.T) {
	t.Parallel()
	paths, err := filepath.Glob("../../../testdata/grammars/*/*.sxir")
	if err != nil || len(paths) == 0 {
		t.Fatalf("no grammars: %v", err)
	}
	for _, path := range paths {
		t.Run(filepath.Base(filepath.Dir(path)), func(t *testing.T) {
			t.Parallel()
			src, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			prog := mustCompile(t, string(src))
			for _, in := range grammarCorpus(t, path) {
				for _, b := range []Backend{Bytecode} {
					want := deepParityRun(t, prog, in, b, state.Tuning{})
					for _, at := range deepParityThresholds {
						got := deepParityRun(t, prog, in, b, state.Tuning{DeepAt: &at})
						if got != want {
							reportDeepParity(t, fmt.Sprintf("%v, threshold %d, input of %d bytes", b, at, len(in)), want, got)
						}
					}
				}
			}
		})
	}
}

// reportDeepParity reports the first line at which got differs from want.
func reportDeepParity(t *testing.T, where, want, got string) {
	t.Helper()
	a, b := strings.Split(want, "\n"), strings.Split(got, "\n")
	for i := range min(len(a), len(b)) {
		if a[i] != b[i] {
			t.Errorf("%s: line %d differs from the default threshold:\n%.400s\n%.400s", where, i+1, a[i], b[i])
			return
		}
	}
	t.Errorf("%s: %d lines, %d with the default threshold", where, len(b), len(a))
}

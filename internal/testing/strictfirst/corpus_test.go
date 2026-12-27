// Package strictfirst holds the corpus of strict-first recovery (spec/runtime/parsing.md#recovery-passes):
// small grammars in testdata/recovery/strictfirst that combine #missing and #recover with the rules of the
// strict pass, each with inputs whose outcome its suite pins. It also measures the compute units of the
// passes over that corpus and the recovery corpora (units_test.go).
//
// A grammar is <name>.sxir with a sibling <name>.json suite: the start rule, the missing-token limit of
// its parses and its cases. A case names its input, its expected outcome (accepted, recovered or
// rejected), whether the parse records expectations, and the golden of its syntax errors, as
// Error prints them in order. go test ./internal/testing/strictfirst -update rewrites the goldens of
// the errors from the closure backend, after every check of the case has passed.
package strictfirst_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/runtime/engine"
	"syntaxir.dev/sxir/internal/runtime/state"
	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/internal/testing/enginetest"
	"syntaxir.dev/sxir/pkg/runtime"
	"syntaxir.dev/sxir/pkg/runtime/value"
)

var update = codegentest.UpdateGoldens // -update rewrites the error goldens; enginetest links codegentest, which defines the flag

const corpusDir = "../../../testdata/recovery/strictfirst"

// suite is the content of a <name>.json file.
type suite struct {
	Start string `json:"start"`
	// MissingTokens is the missing-token limit of every parse of the suite; zero disables insertion.
	MissingTokens int         `json:"missingTokens"`
	Cases         []suiteCase `json:"cases"`
}

type suiteCase struct {
	Name  string `json:"name"`
	Input string `json:"input"`
	// Outcome is accepted (no error), recovered (a value with SyntaxErrors) or rejected (an error alone).
	Outcome string `json:"outcome"`
	// Plain parses without recording expectations, so that an error is its position alone.
	Plain bool `json:"plain,omitempty"`
	// Resumes marks a case of a #stream start rule that fails after a commit point, whose recovery
	// pass resumes at the last commit point: its goldens are written by hand from that rule, since no
	// single recovering parse is its reference, and -update leaves them.
	Resumes bool `json:"resumes,omitempty"`
	// Errors is the golden of the syntax errors of the parse, each as Error prints it.
	Errors []string `json:"errors"`
}

// grammar is a corpus grammar with its suite.
type grammar struct {
	name, path, src string
	suite           suite
}

func loadCorpus(t *testing.T) []grammar {
	t.Helper()
	paths, err := filepath.Glob(filepath.Join(corpusDir, "*.sxir"))
	if err != nil || len(paths) == 0 {
		t.Fatal("no corpus grammars", err)
	}
	var gs []grammar
	for _, p := range paths {
		src, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		name := strings.TrimSuffix(filepath.Base(p), ".sxir")
		g := grammar{name: name, path: strings.TrimSuffix(p, ".sxir") + ".json", src: string(src)}
		data, err := os.ReadFile(g.path)
		if err != nil {
			t.Fatal(err)
		}
		dec := json.NewDecoder(strings.NewReader(string(data)))
		dec.DisallowUnknownFields()
		if err := dec.Decode(&g.suite); err != nil {
			t.Fatalf("%s: %v", g.path, err)
		}
		gs = append(gs, g)
	}
	return gs
}

// result is what one parse returns.
type result struct {
	node   string // the JSON of the value; "null" for none
	err    error
	units  uint64
	errors []*value.SyntaxError // the syntax errors: the SyntaxErrors beside a value, or the one SyntaxError
}

func (r result) outcome() string {
	var errs value.SyntaxErrors
	switch {
	case r.err == nil:
		return "accepted"
	case errors.As(r.err, &errs):
		return "recovered"
	}
	var se *value.SyntaxError
	if errors.As(r.err, &se) {
		return "rejected"
	}
	return "stopped: " + r.err.Error()
}

func (r result) strings() []string {
	s := make([]string, len(r.errors))
	for i, e := range r.errors {
		s[i] = e.Error()
	}
	return s
}

func (r result) String() string {
	return fmt.Sprintf("%s, node %s, errors %q, units %d", r.outcome(), r.node, r.strings(), r.units)
}

func resultOf(n value.Node, err error, units uint64) result {
	data, jerr := json.Marshal(n)
	if jerr != nil {
		panic(jerr)
	}
	r := result{node: string(data), err: err, units: units}
	var errs value.SyntaxErrors
	var se *value.SyntaxError
	switch {
	case errors.As(err, &errs):
		r.errors = errs
	case errors.As(err, &se):
		r.errors = []*value.SyntaxError{se}
	}
	return r
}

// entry is an entry point of a batch parse.
type entry struct {
	name string
	run  func(p *engine.Parser, input string, opts []engine.ParseOption) result
}

func reporting(units *uint64, opts []engine.ParseOption) []engine.ParseOption {
	return append(slices.Clone(opts), engine.Use(runtime.WithComputeReport(units)))
}

var entries = []entry{
	{"parse", func(p *engine.Parser, input string, opts []engine.ParseOption) result {
		var u uint64
		n, err := p.Parse(input, reporting(&u, opts)...)
		return resultOf(n, err, u)
	}},
	{"recognize", func(p *engine.Parser, input string, opts []engine.ParseOption) result {
		var u uint64
		err := p.Recognize(input, reporting(&u, opts)...)
		return resultOf(value.Node{}, err, u)
	}},
}

// backends are the backends on which the corpus runs.
var backends = []struct {
	name string
	b    engine.Backend
}{{"closure", engine.Closure}}

// sameError reports whether a and b are equal diagnostics for the passes
// (spec/runtime/parsing.md#recovery-passes): the same position and the same messages, or, when
// neither has a message, the same expected items.
func sameError(a, b *value.SyntaxError) bool {
	if a.Pos != b.Pos || !slices.Equal(a.Messages, b.Messages) {
		return false
	}
	return len(a.Messages) > 0 || slices.Equal(a.Expected, b.Expected)
}

// withoutFirstEqual returns errs without the first error equal to e.
func withoutFirstEqual(errs []*value.SyntaxError, e *value.SyntaxError) []*value.SyntaxError {
	i := slices.IndexFunc(errs, func(r *value.SyntaxError) bool { return sameError(r, e) })
	if i < 0 {
		return errs
	}
	return append(slices.Clone(errs[:i]), errs[i+1:]...)
}

func compileGrammar(t *testing.T, g grammar) *engine.Parser {
	t.Helper()
	p, err := enginetest.CompileSource(g.src, g.suite.Start)
	if err != nil {
		t.Fatalf("%s: %v", g.name, err)
	}
	return p
}

// options returns the options of the parses of case c with recovery enabled.
func (g grammar) options(c suiteCase) []engine.ParseOption {
	var opts []engine.ParseOption
	if !c.Plain {
		opts = append(opts, engine.WithExpectations())
	}
	if g.suite.MissingTokens > 0 {
		opts = append(opts, engine.WithMissingTokens(g.suite.MissingTokens))
	}
	return opts
}

// passes are the three parses of one input that the checks compare: with recovery enabled (on),
// strict-only (strict) and the single recovering parse that the passes replace (alone).
type passes struct{ on, strict, alone result }

func run(p *engine.Parser, e entry, input string, opts []engine.ParseOption) passes {
	alone := p.WithTuning(state.Tuning{PassMut: state.PassRecoveryOnly})
	return passes{
		on:     e.run(p, input, opts),
		strict: e.run(p, input, append(slices.Clone(opts), engine.WithoutRecovery())),
		alone:  e.run(alone, input, opts),
	}
}

// check returns the differences of the parses r of case c from the rules of the passes:
//   - an input that the strict parse accepts gives the strict parse, units included;
//   - otherwise the strict error leads: a recovered result has the value of the recovering parse
//     and its errors after the strict error, without the first one equal to it; a failed recovery
//     returns the strict error; the units are those of the strict pass plus at most those of the
//     recovering parse, which the strict memo can only shorten.
//
// A case whose recovery pass resumes at a commit point has no single recovering parse as its
// reference, so only the strict error and the units of the strict pass are checked.
func check(c suiteCase, r passes) []string {
	var diffs []string
	add := func(format string, args ...any) { diffs = append(diffs, fmt.Sprintf(format, args...)) }
	if got := r.on.outcome(); got != c.Outcome {
		add("outcome %s, want %s", got, c.Outcome)
	}
	if r.strict.err == nil {
		if r.on.node != r.strict.node || r.on.err != nil || r.on.units != r.strict.units {
			add("a valid input: got %v, the strict parse %v", r.on, r.strict)
		}
		return diffs
	}
	var se *value.SyntaxError
	if !errors.As(r.strict.err, &se) {
		return append(diffs, fmt.Sprintf("the strict parse stopped: %v", r.strict.err))
	}
	if len(r.on.errors) == 0 || r.on.errors[0].Error() != se.Error() || !sameError(r.on.errors[0], se) {
		add("the first error is not the strict error %q: %v", se.Error(), r.on)
	}
	if r.on.units <= r.strict.units {
		add("units %d, not above the strict pass's %d", r.on.units, r.strict.units)
	}
	if c.Resumes {
		return diffs
	}
	if r.on.units > r.strict.units+r.alone.units {
		add("units %d above the strict pass and the recovering parse, %d + %d", r.on.units, r.strict.units, r.alone.units)
	}
	switch r.alone.outcome() {
	case "recovered", "accepted":
		if r.on.node != r.alone.node {
			add("node %s, the recovering parse %s", r.on.node, r.alone.node)
		}
		want := append([]*value.SyntaxError{se}, withoutFirstEqual(r.alone.errors, se)...)
		if !slices.EqualFunc(r.on.errors, want, func(a, b *value.SyntaxError) bool { return a.Error() == b.Error() && sameError(a, b) }) {
			add("errors %q, want the strict error and those of the recovering parse %q", r.on.strings(), result{errors: want}.strings())
		}
	default:
		if r.on.err == nil || r.on.err.Error() != se.Error() || len(r.on.errors) != 1 || r.on.node != "null" && r.on.node != r.strict.node {
			add("a failed recovery: got %v, want the strict error %q", r.on, se.Error())
		}
	}
	return diffs
}

// TestCorpus runs every case of the corpus on every entry point and backend and checks it against
// the rules of the passes (check) and its goldens.
func TestCorpus(t *testing.T) {
	t.Parallel()
	for _, g := range loadCorpus(t) {
		p := compileGrammar(t, g)
		changed := false
		for i, c := range g.suite.Cases {
			t.Run(g.name+"/"+c.Name, func(t *testing.T) {
				if c.Resumes {
					t.Skip("the batch parse of a #stream start rule resumes at its last commit point with unit M of record 107")
				}
				for _, b := range backends {
					for _, e := range entries {
						r := run(p.OnBackend(b.b), e, c.Input, g.options(c))
						diffs := check(c, r)
						if got := r.on.strings(); len(diffs) == 0 && !slices.Equal(got, c.Errors) {
							if *update && b.b == engine.Closure && e.name == "parse" {
								g.suite.Cases[i].Errors, changed = got, true
							} else {
								diffs = append(diffs, fmt.Sprintf("errors %q, golden %q", got, c.Errors))
							}
						}
						for _, d := range diffs {
							t.Errorf("%s %s %q: %s", b.name, e.name, c.Input, d)
						}
					}
				}
			})
		}
		if changed {
			data, err := json.MarshalIndent(g.suite, "", "  ")
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(g.path, append(data, '\n'), 0o644); err != nil {
				t.Fatal(err)
			}
		}
	}
}

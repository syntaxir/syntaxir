package print_test

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/testing/childexec"
	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/internal/testing/viewcheck"
)

// recoveryViewsGrammar parses lines whose mark recovers to the end of the line or its ";", and whose
// ";" is inserted where it is missing.
const recoveryViewsGrammar = `type Line = { Name node[string]; Mark Mark; Tail Tail }
type Mark ~ node[string] | error
type Tail ~ node[string] | missing
@start
rule main []Line = xs:line* $$ => $xs.Value
rule line Line = n:"x" m:mark t:tail "\n" => Line{Name: $n, Mark: $m, Tail: $t}
rule mark Mark = m:bad => $m
rule bad = "q" #recover(skip=[^;\n]+)
rule tail Tail = t:";" #missing => $t`

// TestGeneratedDocumentRecoveryViews checks what the views of a typed Document show of the result of a
// recovery pass (spec/runtime/documents.md#recovery): the errors of #recover and the tokens of #missing, with
// their spans and messages, are those of ParseValue from scratch, in the view and in its plain value,
// after every edit between the texts of the typed insertion cases and of recoveryViewsGrammar. A view
// keeps its value through the parses after it, a parse at the missing-token limit returns the zero view,
// and the parses after a memory limit dropped the recovery memo alone return the views of a parse from
// scratch.
func TestGeneratedDocumentRecoveryViews(t *testing.T) {
	t.Parallel()
	codegentest.NeedsBudgetControls(t)
	if testing.Short() {
		t.Skip("builds generated code")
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
	write("go.mod", codegentest.GoModAt("recoveryviews", codegentest.LibCopy()))
	write("viewcheck/viewcheck.go", viewcheck.Source("viewcheck"))
	good := strings.Repeat("xq;\n", 40)
	lines := []string{good, good + "xz\n" + good, good + "xz;\n" + good, "xq\n" + good + "xz;\n" + good,
		"xq\n" + good + "y\n" + good, "xq\n" + good + "xq\n" + good, good + good, "xz\nxq\n", ""}
	cases := append([]codegentest.Case{{Name: "lines", Src: recoveryViewsGrammar, Inputs: lines}}, codegentest.TypedInsertionCases()...)
	var imports, runs strings.Builder
	for i, c := range cases {
		g, err := parseTest(c.Src)
		if err != nil {
			t.Fatalf("%s: %v", c.Name, err)
		}
		pkg := fmt.Sprintf("g%d", i)
		code, err := codegentest.GenerateCode(t, g, common.GenOptions{Package: pkg, Start: "main", Document: true, Types: true, SourceInfo: true})
		if err != nil {
			t.Fatalf("%s: %v", c.Name, err)
		}
		write(pkg+"/parser.go", string(code))
		fmt.Fprintf(&imports, "\t\"recoveryviews/%s\"\n", pkg)
		fmt.Fprintf(&runs, "\tviews(%q, %#v, %[3]s.NewDocument, %[3]s.ParseValue, %[3]s.MaterializeValue)\n", c.Name, c.Inputs, pkg)
	}
	write("main.go", fmt.Sprintf(recoveryViewsProgram, imports.String(), runs.String()))
	cmd := childexec.Command("go", "run", codegentest.CorpusGCFlags, ".")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), codegentest.GoFlagsEnv, "GOTOOLCHAIN=local")
	cmd.Stderr = os.Stderr
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("go run: %v\n%s", err, out)
	}
	var findings []string
	if err := json.Unmarshal(out, &findings); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	for _, f := range findings {
		t.Error(f)
	}
}

const recoveryViewsProgram = `package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strings"

	sxirruntime "syntaxir.dev/sxir/pkg/runtime"
	sxirvalue "syntaxir.dev/sxir/pkg/runtime/value"
	"recoveryviews/viewcheck"
%s)

type option = sxirruntime.ParseOption

var findings = []string{}

func fail(format string, args ...any) { findings = append(findings, fmt.Sprintf(format, args...)) }

func check(err error) {
	if err != nil {
		panic(err)
	}
}

// edit returns the edit of old that gives text: what is between their common prefix and suffix.
func edit(old, text string) (start, end int, with string) {
	for start < len(old) && start < len(text) && old[start] == text[start] {
		start++
	}
	n := 0
	for n < len(old)-start && n < len(text)-start && old[len(old)-1-n] == text[len(text)-1-n] {
		n++
	}
	return start, len(old) - n, text[start : len(text)-n]
}

type document[V any] interface {
	Edit(start, end int, text string) error
	ParseValue(opts ...option) (V, error)
}

// views compares the views of a Document that takes the texts in order, and back, with ParseValue from
// scratch, and each view with its value once more after all parses.
func views[D document[V], V, P any](name string, texts []string, open func(string, ...option) (D, error), scratch func(string, ...option) (P, error), plain func(V) P) {
	for _, limit := range []int{0, 1, 64} {
		opts := []option{sxirruntime.WithMissingTokens(limit)}
		d, err := open(texts[0], opts...)
		check(err)
		type kept struct {
			what string
			view V
			want P
		}
		var all []kept
		old := texts[0]
		for i := range 2*len(texts) - 1 {
			text := texts[min(i, 2*len(texts)-2-i)]
			check(d.Edit(edit(old, text)))
			old = text
			what := fmt.Sprintf("%%s: limit %%d, parse %%d of %%.60q", name, limit, i, text)
			v, err := d.ParseValue()
			want, wantErr := scratch(text, opts...)
			if fmt.Sprint(err) != fmt.Sprint(wantErr) {
				fail("%%s: error %%v, want %%v", what, err, wantErr)
			}
			compare(what, v, want, plain)
			all = append(all, kept{what, v, want})
		}
		for _, k := range all {
			compare(k.what+", after all parses", k.view, k.want, plain)
		}
	}
}

func compare[V, P any](what string, v V, want P, plain func(V) P) {
	if got := plain(v); !reflect.DeepEqual(got, want) {
		fail("%%s: MaterializeValue %%#v, want %%#v", what, got, want)
	}
	if err := viewcheck.Check(v, want); err != nil {
		fail("%%s: %%v", what, err)
	}
}

const good = "xq;\n"

// shown checks the error and the inserted token of the line at in the view v, whose text is that of the
// line before the edits, "xz\n" at position pos, and that a recovered line has no node there.
func shown(what string, v g0.ListView[g0.LineView], err error, at, pos int) {
	var errs sxirvalue.SyntaxErrors
	if !errors.As(err, &errs) || !v.IsValid() || v.Len() <= at {
		fail("%%s: error %%v, valid %%v", what, err, v.IsValid())
		return
	}
	reported := func(message string) bool {
		for _, e := range errs {
			if message != "" && strings.Contains(e.Error(), message) {
				return true
			}
		}
		return false
	}
	line := v.At(at)
	e, ok := line.Mark().Error()
	if !ok || e.Start() != pos+1 || e.End() != pos+2 || !reported(e.Message()) {
		fail("%%s: the mark is an error %%v at [%%d, %%d) with %%q, want [%%d, %%d) and a message of %%v", what, ok, e.Start(), e.End(), e.Message(), pos+1, pos+2, err)
	}
	if n, ok := line.Mark().TNode(); ok {
		fail("%%s: the recovered mark is also the node %%q", what, n.Value())
	}
	m, ok := line.Tail().Missing()
	if !ok || m.Start() != pos+2 || m.End() != pos+2 || m.Expected() != ";" || !reported(m.Message()) {
		fail("%%s: the tail is missing %%v at [%%d, %%d), expects %%q with %%q, want an empty range at %%d, \";\" and a message of %%v", what, ok, m.Start(), m.End(), m.Expected(), m.Message(), pos+2, err)
	}
	if n, ok := line.Tail().TNode(); ok {
		fail("%%s: the inserted tail is also the node %%q", what, n.Value())
	}
}

// moved checks the views of a line that recovers across an edit before it and one that repairs it: the
// view of each parse has the spans of its own text.
func moved() {
	missing := sxirruntime.WithMissingTokens(8)
	d, err := g0.NewDocument(strings.Repeat(good, 40)+"xz\n"+strings.Repeat(good, 40), missing)
	check(err)
	first, firstErr := d.ParseValue()
	shown("first", first, firstErr, 40, 160)
	check(d.Edit(0, 0, good))
	second, secondErr := d.ParseValue()
	shown("moved", second, secondErr, 41, 164)
	check(d.Edit(165, 166, "q;"))
	third, err := d.ParseValue()
	if err != nil {
		fail("repaired: %%v", err)
	} else if n, ok := third.At(41).Tail().TNode(); !ok || n.Value() != ";" {
		fail("repaired: the tail is a node %%v, %%q", ok, n.Value())
	}
	shown("first, after the edits", first, firstErr, 40, 160)
	shown("moved, after the repair", second, secondErr, 41, 164)
}

// limited checks that a parse at the missing-token limit returns the zero view, and that a parse after
// an edit that needs fewer insertions returns its result.
func limited() {
	one := sxirruntime.WithMissingTokens(1)
	d, err := g0.NewDocument("xq\nxq\n", one)
	check(err)
	if v, err := d.ParseValue(); err == nil || v.IsValid() {
		fail("over the missing-token limit: valid %%v, error %%v", v.IsValid(), err)
	}
	check(d.Edit(2, 2, ";"))
	v, err := d.ParseValue()
	if err == nil || !v.IsValid() || v.Len() != 2 {
		fail("under the missing-token limit: valid %%v, error %%v", v.IsValid(), err)
		return
	}
	if m, ok := v.At(1).Tail().Missing(); !ok || m.Start() != 6 {
		fail("under the missing-token limit: missing %%v at %%d, want 6", ok, m.Start())
	}
}

// dropped checks the views before and after a memory limit that drops the recovery memo alone: some
// limit must do so in the parse of a valid text.
func dropped() {
	missing := sxirruntime.WithMissingTokens(8)
	lines := strings.Repeat(good, 300)
	broken := lines + "xz\n" + lines
	ready := func() (*g0.Document, g0.ListView[g0.LineView], error) {
		d, err := g0.NewDocument(broken, missing)
		check(err)
		v, verr := d.ParseValue()
		check(d.Edit(1201, 1202, "q;"))
		return d, v, verr
	}
	d, _, _ := ready()
	top := d.CacheStats().EstimatedBytes
	alone := 0
	for i := uint64(32); i < 192; i++ {
		d, first, firstErr := ready()
		limit := top * i / 64
		v, err := d.ParseValue(sxirruntime.WithLimits(sxirruntime.Limits{Memory: limit}))
		if err != nil {
			var le *sxirruntime.LimitError
			if !errors.As(err, &le) {
				fail("limit %%d: %%v", limit, err)
			}
			continue
		}
		if cs := d.CacheStats(); cs.Recovery.LiveMemoEntries != 0 || cs.Strict.LiveMemoEntries == 0 {
			continue
		}
		alone++
		what := fmt.Sprintf("the recovery memo dropped under the limit %%d", limit)
		want, err := g0.ParseValue(lines+good+lines, missing)
		check(err)
		compare(what, v, want, g0.MaterializeValue)
		shown(what+", the view before", first, firstErr, 300, 1200)
		check(d.Edit(1201, 1203, "z"))
		again, err := d.ParseValue()
		shown(what+", the error again", again, err, 300, 1200)
		want, wantErr := g0.ParseValue(broken, missing)
		if fmt.Sprint(err) != fmt.Sprint(wantErr) {
			fail("%%s, the error again: %%v, want %%v", what, err, wantErr)
		}
		compare(what+", the error again", again, want, g0.MaterializeValue)
		if alone == 3 {
			return
		}
	}
	if alone == 0 {
		fail("no memory limit dropped the recovery memo alone")
	}
}

func main() {
%s	moved()
	limited()
	dropped()
	b, err := json.Marshal(findings)
	check(err)
	fmt.Println(string(b))
}
`

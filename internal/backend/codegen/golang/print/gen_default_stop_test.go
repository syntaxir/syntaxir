package print_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/testing/childexec"
	"syntaxir.dev/sxir/internal/testing/codegentest"
)

// The strict pass of defaultStopGrammar spends some units on each z and fails at the "!", before any
// commit point, and the recovery pass then spends more than the default budget of a pass on the
// elements of the repetition. An element spends so little over the budget of one character that a
// reader, whose budget grows with the input that it demands, stops after it has demanded all of it.
// The input ends with a ".", where the lookaheads end, so that no pass demands the position after it.
var defaultStopGrammar = "@start\nrule main = p* first c* #stream $$\nrule p = " + defaultStopLook("z", 200) + ` "z"
rule first = "x" #recover(skip="!")
rule c = ` + defaultStopLook("a", 1120) + ` "a"`

// defaultStopLook is a lookahead that reads n characters ahead and never matches.
func defaultStopLook(char string, n int) string {
	return "!(" + strings.Repeat(`"`+char+`" `, n) + `"b")`
}

// TestGeneratedDefaultStopOfAPass checks what the error of a compute stop in the recovery pass
// reports, in every form of a parse: under the default limit the budget and the units of that pass
// alone, and under an explicit limit that limit and the sum of both passes. The default of an input in
// code points is settled late or, with lazy-input-count off, before the parse. A mutant that reports the
// sum under the default is caught in every form.
func TestGeneratedDefaultStopOfAPass(t *testing.T) {
	t.Parallel()
	codegentest.NeedsBudgetControls(t)
	if testing.Short() {
		t.Skip("builds generated code")
	}
	goBin := "go"
	for _, noOpt := range [][]string{nil, {"lazy-input-count"}} {
		for _, f := range defaultStopFindings(t, goBin, codegentest.LibCopy(), noOpt...) {
			t.Errorf("without %q: %s", noOpt, f)
		}
	}
	sum := libWith(t, "sum", map[string][2]string{"units.go": {
		"Limit: p.units.limit - p.units.passBase, Used: p.Units - p.units.passBase,", "Limit: p.units.limit, Used: p.Units,"}})
	found := defaultStopFindings(t, goBin, sum)
	for _, form := range []string{"Parse", "ParseReader", "ParseStream", "ParseValue", "Document.Parse", "Document.ParseValue"} {
		caught := false
		for _, f := range found {
			caught = caught || strings.HasPrefix(f, form+", default:")
		}
		if !caught {
			t.Errorf("%s: the mutant that reports the sum of the passes is not caught: %q", form, found)
		}
	}
}

// defaultStopFindings generates the parser of defaultStopGrammar against the library copy lib,
// without the settings noOpt, and returns what is wrong with the errors of its stops, one line for each
// form and limit.
func defaultStopFindings(t *testing.T, goBin, lib string, noOpt ...string) []string {
	t.Helper()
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
	g, err := parseTest(defaultStopGrammar)
	if err != nil {
		t.Fatal(err)
	}
	code, err := codegentest.GenerateCode(t, g, common.GenOptions{Package: "s", Start: "main", Types: true, Document: true, Stream: true, NoOpt: noOpt})
	if err != nil {
		t.Fatal(err)
	}
	write("go.mod", codegentest.GoModAt("stops", lib))
	write("s/parser.go", string(code))
	write("main.go", `package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	sxirruntime "syntaxir.dev/sxir/pkg/runtime"
	sxirinput "syntaxir.dev/sxir/pkg/runtime/input"

	"stops/s"
)

type option = sxirruntime.ParseOption

var forms = []struct {
	name  string
	parse func(input string, opts ...option) error
}{
	{"Parse", func(input string, opts ...option) error { _, err := s.Parse(input, opts...); return err }},
	{"ParseReader", func(input string, opts ...option) error {
		_, err := s.ParseReader(strings.NewReader(input), opts...)
		return err
	}},
	{"ParseStream", func(input string, opts ...option) error {
		return s.ParseStream(strings.NewReader(input), func(s.Node) error { return nil }, opts...)
	}},
	{"ParseValue", func(input string, opts ...option) error { _, err := s.ParseValue(input, opts...); return err }},
	{"Document.Parse", func(input string, opts ...option) error {
		d, err := s.NewDocument(input, opts...)
		if err != nil {
			return err
		}
		_, err = d.Parse()
		return err
	}},
	{"Document.ParseValue", func(input string, opts ...option) error {
		d, err := s.NewDocument(input, opts...)
		if err != nil {
			return err
		}
		_, err = d.ParseValue()
		return err
	}},
}

func compute(limit uint64) option { return sxirruntime.WithLimits(sxirruntime.Limits{Compute: limit}) }

func main() {
	findings := []string{}
	input := strings.Repeat("z", 1000) + "!" + strings.Repeat("a", 20000) + "."
	budget := uint64(len(input)) * 1024
	for _, f := range forms {
		var strict, total uint64
		f.parse(input, s.WithoutRecovery(), compute(sxirruntime.Unlimited), sxirruntime.WithComputeReport(&strict))
		if strict < 100_000 || strict > budget {
			findings = append(findings, fmt.Sprintf("%s: the strict pass spends %d units", f.name, strict))
		}
		check := func(name string, limit, base uint64, opts ...option) {
			err := f.parse(input, append(opts, sxirruntime.WithComputeReport(&total))...)
			var e *sxirruntime.LimitError
			if !errors.As(err, &e) || e.Kind != sxirruntime.LimitCompute {
				findings = append(findings, fmt.Sprintf("%s, %s: no compute stop: %.200v", f.name, name, err))
			} else if e.Limit != limit || e.Used != total-base || e.Used <= e.Limit || total <= strict {
				findings = append(findings, fmt.Sprintf("%s, %s: limit %d and used %d, want %d and %d of %d units", f.name, name, e.Limit, e.Used, limit, total-base, total))
			}
		}
		check("default", budget, strict)
		check("default in code points", budget, strict, sxirruntime.WithUnit(sxirinput.CodePoints))
		check("explicit", strict+50_000, 0, compute(strict+50_000))
	}
	out, err := json.Marshal(findings)
	if err != nil {
		panic(err)
	}
	fmt.Println(string(out))
}
`)
	cmd := childexec.Command(goBin, "run", ".")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), codegentest.GoFlagsEnv, "GOTOOLCHAIN=local")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("go run: %v\n%s", err, out)
	}
	var findings []string
	if err := json.Unmarshal([]byte(strings.TrimSpace(string(out))), &findings); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	return findings
}

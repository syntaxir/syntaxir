package codegentest

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/frontend/check"
	"syntaxir.dev/sxir/internal/testing/childexec"
	"syntaxir.dev/sxir/internal/testing/compiletest"
	sxirruntime "syntaxir.dev/sxir/pkg/runtime"
)

// GeneratedRecognizersMismatches generates the recognize-only parser (opts.RecognizeOnly) of each case
// and compares its Recognize with the engine's recognition of each input, in code points and in
// bytes, with the limit of missing tokens missing (WithMissingTokens; 0 for none): the error, and the
// compute units when the fixtures have limit controls (FixtureBudgetControls). The parser source of
// each case is changed with mutate when it is not nil, so that a negative control can require a
// difference. Each result is quoted, so a parse with several errors stays one line. A recognize-only parser has only the recognizer's tables, so its code is printed for
// them alone; a parser with Parse as well prints the recognizer beside the Node tables.
func GeneratedRecognizersMismatches(t *testing.T, goBin string, cases []Case, opts common.GenOptions, missing int, mutate func([]byte) []byte) []string {
	t.Helper()
	if opts.Document || opts.Types || opts.Stream {
		t.Fatal("recognize-only parsers have no Document, typed or stream entry points")
	}
	units := FixtureBudgetControls(t)
	dir := t.TempDir()
	write := func(name, content string) {
		path := filepath.Join(dir, name)
		os.MkdirAll(filepath.Dir(path), 0o755)
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("go.mod", GoModAt("codegentest", LibCopy()))
	missingOpt := ""
	if missing != 0 {
		missingOpt = fmt.Sprintf(", sxirruntime.WithMissingTokens(%d)", missing)
	}
	report := ""
	if units {
		report = ", sxirruntime.WithComputeReport(&n)"
	}
	var imports, recognizers strings.Builder
	var inputs [][]string
	var want []string
	for i, c := range cases {
		g, err := compiletest.Parse(c.Src)
		if err != nil {
			t.Fatalf("%s: %v", c.Name, err)
		}
		o := opts
		o.Package, o.Start, o.RecognizeOnly, o.Recognize = fmt.Sprintf("g%d", i), "main", true, false
		code, err := GenerateCode(t, g, o)
		if err != nil {
			t.Fatalf("%s: %v", c.Name, err)
		}
		if mutate != nil {
			code = mutate(code)
		}
		write(fmt.Sprintf("g%d/parser.go", i), string(code))
		fmt.Fprintf(&imports, "\tg%d \"codegentest/g%d\"\n", i, i)
		fmt.Fprintf(&recognizers, "\tfunc(s string, b bool) string { u := g%d.CodePoints; if b { u = g%d.Bytes }; var n sxirruntime.ComputeReport; err := g%d.Recognize(s, g%[3]d.WithUnit(u)%[4]s%[5]s); return fmt.Sprintf(\"%%q units %%d\", fmt.Sprint(err), n.Units) },\n", i, i, i, missingOpt, report)
		inputs = append(inputs, c.Inputs)
		prog := refProgram(t, c.Src, check.Options{SourceInfo: opts.SourceInfo})
		for _, in := range c.Inputs {
			for _, bytes := range []bool{false, true} {
				var n sxirruntime.ComputeReport
				var u *sxirruntime.ComputeReport
				if units {
					u = &n
				}
				_, err := prog(in, bytes, true, missing, u)
				want = append(want, fmt.Sprintf("%q units %d", fmt.Sprint(err), n.Units))
			}
		}
	}
	imports.WriteString("\tsxirruntime \"syntaxir.dev/sxir/pkg/runtime\"\n")
	write("main.go", `package main

import (
	"encoding/json"
	"fmt"
	"os"
`+imports.String()+`)

var _ sxirruntime.ParseOption

var recognizers = []func(string, bool) string{
`+recognizers.String()+`}

func main() {
	var inputs [][][]byte
	data, _ := os.ReadFile(os.Args[1])
	json.Unmarshal(data, &inputs)
	for i, in := range inputs {
		for _, b := range in {
			for _, bytes := range []bool{false, true} {
				fmt.Println(recognizers[i](string(b), bytes))
			}
		}
	}
}
`)
	data, _ := json.Marshal(inputBytes(inputs))
	write("inputs.json", string(data))
	cmd := childexec.Command(goBin, "run", CorpusGCFlags, ".", "inputs.json")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), GoFlagsEnv, "GOTOOLCHAIN=local")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("go run: %v\n%s", err, out)
	}
	got := strings.Split(strings.TrimSuffix(string(out), "\n"), "\n")
	if len(got) != len(want) {
		t.Fatalf("got %d results, want %d\n%s", len(got), len(want), out)
	}
	var mismatches []string
	k := 0
	for _, c := range cases {
		for _, in := range c.Inputs {
			for _, unit := range []string{"codepoints", "bytes"} {
				if got[k] != want[k] {
					mismatches = append(mismatches, fmt.Sprintf("%s (%v): input %q\n generated %s\n engine    %s", c.Name, unit, in, got[k], want[k]))
				}
				k++
			}
		}
	}
	return mismatches
}

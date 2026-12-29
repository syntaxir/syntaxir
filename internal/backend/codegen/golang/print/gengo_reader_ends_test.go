package print_test

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/frontend/check"
	"syntaxir.dev/sxir/internal/runtime/engine"
	"syntaxir.dev/sxir/internal/testing/childexec"
	"syntaxir.dev/sxir/internal/testing/codegentest"
	sxirruntime "syntaxir.dev/sxir/pkg/runtime"
	"syntaxir.dev/sxir/pkg/runtime/input"
	"syntaxir.dev/sxir/pkg/runtime/value"
)

// TestGeneratedReaderEndsAtLimit checks that a compute limit stops a parse whose input ends it: by an
// error or a panic of the reader, or by the Input limit. The parse checks its counter before the demand
// that ends it, so it ends with the compute limit if and only if it counted more units, and with the
// context or the memory limit that the check before that demand observes, in the engine
// and through every reader entry point of the generated parsers: ParseReader, ParseReaderAt,
// RecognizeReader, RecognizeReaderAt, ParseStream and the typed forms of the parses, with typed-lowering
// on and off. The entry points that build untyped nodes count what the engine counts.
func TestGeneratedReaderEndsAtLimit(t *testing.T) {
	t.Parallel()
	if testing.Short() {
		t.Skip("builds generated code")
	}
	codegentest.NeedsBudgetControls(t)
	for _, m := range readerEndsMismatches(t, codegentest.LibCopy()) {
		t.Error(m)
	}
}

// readerEndsMismatches returns the runs of the test of the engine and of the parsers generated against
// the copy lib of the library that break the decision of the compute limit, and the parses that count
// other units than the engine.
func readerEndsMismatches(t *testing.T, lib string) []string {
	var want, bad []string
	for i, g := range codegentest.ReaderEndCases() {
		prog := mustCompile(t, g.Src, check.Options{})
		for _, in := range g.Inputs {
			if _, err := prog.ParseWith("main", in, engine.ParseOptions{}); err != nil {
				t.Fatalf("%s: %q: %v", g.Name, in, err)
			}
		}
		for _, p := range engineEndParses(i, prog) {
			totals, broken := readerEnds(p, g.Inputs)
			for _, b := range broken {
				bad = append(bad, "engine: "+b)
			}
			want = append(want, totals...)
		}
	}
	for _, line := range generatedReaderEnds(t, lib) {
		if kind, rest, _ := strings.Cut(line, " "); kind == "broken" {
			bad = append(bad, "generated: "+rest)
		} else if !slices.Contains(want, rest) {
			bad = append(bad, "generated, not in the engine: "+rest)
		}
	}
	return bad
}

// engineEndParses returns the entry points of the engine for the program of the grammar i.
func engineEndParses(i int, prog *engine.Program) []endParse {
	opts := func(r *endReader, units *uint64) engine.ParseOptions {
		o := engine.ParseOptions{Unit: input.CodePoints, ComputeReport: units, Limits: sxirruntime.Limits{Input: r.limit, Compute: r.compute, Memory: r.memory}}
		if r.cancel {
			o.Context = r.ctx
		}
		if r.bytes {
			o.Unit = input.Bytes
		}
		return o
	}
	return []endParse{
		{fmt.Sprintf("grammar %d ParseReader", i), false, true, func(r *endReader, units *uint64) error {
			_, err := prog.ParseReaderWith("main", r, opts(r, units))
			return err
		}},
		{fmt.Sprintf("grammar %d ParseReaderAt", i), true, true, func(r *endReader, units *uint64) error {
			_, err := prog.ParseReaderAtWith("main", r, int64(len(r.in)), opts(r, units))
			return err
		}},
		{fmt.Sprintf("grammar %d ParseStream", i), false, true, func(r *endReader, units *uint64) error {
			return prog.ParseStreamWith("main", r, func(value.Node) error { return nil }, opts(r, units))
		}},
	}
}

// generatedReaderEnds runs readerEnds on the entry points of the generated parsers of
// codegentest.ReaderEndCases, which import the copy lib of the library. Each line that it returns is a broken
// run, after "broken ", or the units of a parse that builds untyped nodes, after "total ".
func generatedReaderEnds(t *testing.T, lib string) []string {
	dir := t.TempDir()
	write := func(name, content string) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("go.mod", codegentest.GoModAt("codegentest", lib))
	var imports, runs strings.Builder
	for i, g := range codegentest.ReaderEndCases() {
		ast, err := parseTest(g.Src)
		if err != nil {
			t.Fatal(err)
		}
		for lowered := range 2 {
			pkg := fmt.Sprintf("g%d", i)
			if lowered == 1 {
				pkg += "lowered"
			}
			codegentest.GeneratePackage(t, dir, pkg, ast, common.GenOptions{Start: "main", Stream: true, Types: true, Recognize: true, Opt: map[string]int{"typed-lowering": lowered}})
			fmt.Fprintf(&imports, "\t%s \"codegentest/%[1]s\"\n", pkg)
			typed := "typed"
			if lowered == 1 {
				typed = "lowered"
			} else {
				fmt.Fprintf(&runs, `	report(true, %#[2]v, endParse{"grammar %[3]d ParseReader", false, true, func(r *endReader, u *uint64) error { _, err := %[1]s.ParseReader(r, opts(r, u)...); return err }})
	report(true, %#[2]v, endParse{"grammar %[3]d ParseReaderAt", true, true, func(r *endReader, u *uint64) error { _, err := %[1]s.ParseReaderAt(r, int64(len(r.in)), opts(r, u)...); return err }})
	report(true, %#[2]v, endParse{"grammar %[3]d ParseStream", false, true, func(r *endReader, u *uint64) error { return %[1]s.ParseStream(r, func(%[1]s.Node) error { return nil }, opts(r, u)...) }})
	report(false, %#[2]v, endParse{"grammar %[3]d RecognizeReader", false, false, func(r *endReader, u *uint64) error { return %[1]s.RecognizeReader(r, opts(r, u)...) }})
	report(false, %#[2]v, endParse{"grammar %[3]d RecognizeReaderAt", true, false, func(r *endReader, u *uint64) error { return %[1]s.RecognizeReaderAt(r, int64(len(r.in)), opts(r, u)...) }})
`, pkg, g.Inputs, i)
			}
			fmt.Fprintf(&runs, `	report(false, %#[2]v, endParse{"grammar %[3]d %[4]s ParseValueReader", false, false, func(r *endReader, u *uint64) error { _, err := %[1]s.ParseValueReader(r, opts(r, u)...); return err }})
	report(false, %#[2]v, endParse{"grammar %[3]d %[4]s ParseValueReaderAt", true, false, func(r *endReader, u *uint64) error { _, err := %[1]s.ParseValueReaderAt(r, int64(len(r.in)), opts(r, u)...); return err }})
	report(false, %#[2]v, endParse{"grammar %[3]d %[4]s ParseStreamValue", false, false, func(r *endReader, u *uint64) error { return %[1]s.ParseStreamValue(r, func(%[1]s.StreamValue) error { return nil }, opts(r, u)...) }})
`, pkg, g.Inputs, i, typed)
		}
	}
	code := `package main

import (
	"fmt"

	sxirruntime "syntaxir.dev/sxir/pkg/runtime"
	"syntaxir.dev/sxir/pkg/runtime/input"
` + imports.String() + `)

func opts(r *endReader, units *uint64) []sxirruntime.ParseOption {
	unit := input.CodePoints
	if r.bytes {
		unit = input.Bytes
	}
	o := []sxirruntime.ParseOption{sxirruntime.WithUnit(unit), sxirruntime.WithComputeReport(units),
		sxirruntime.WithLimits(sxirruntime.Limits{Input: r.limit, Compute: r.compute, Memory: r.memory})}
	if r.cancel {
		o = append(o, sxirruntime.WithContext(r.ctx))
	}
	return o
}

// report prints the runs that break the decision and, with total, the units of the parses.
func report(total bool, inputs []string, p endParse) {
	totals, broken := readerEnds(p, inputs)
	for _, b := range broken {
		fmt.Println("broken", b)
	}
	if total {
		for _, l := range totals {
			fmt.Println("total", l)
		}
	}
}

func main() {
` + runs.String() + `}
`
	write("main.go", code)
	shared, err := os.ReadFile("gengo_reader_ends_run_test.go")
	if err != nil {
		t.Fatal(err)
	}
	write("ends.go", strings.Replace(string(shared), "package print_test", "package main", 1))
	cmd := childexec.Command("go", "run", codegentest.CorpusGCFlags, ".")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), codegentest.GoFlagsEnv, "GOTOOLCHAIN=local")
	var stderr strings.Builder
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("go run: %v\n%s", err, stderr.String())
	}
	return strings.Split(strings.TrimSpace(string(out)), "\n")
}

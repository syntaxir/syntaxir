package print_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/runtime/engine"
	"syntaxir.dev/sxir/internal/runtime/limits"
	"syntaxir.dev/sxir/internal/testing/childexec"
	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/internal/testing/compiletest"
	"syntaxir.dev/sxir/internal/testing/enginetest"
	sxirruntime "syntaxir.dev/sxir/pkg/runtime"
	"syntaxir.dev/sxir/pkg/runtime/input"
	"syntaxir.dev/sxir/pkg/runtime/value"
)

// The tests of the passes of a generated Go parse with recovery enabled
// (spec/runtime/parsing.md#strict-first-recovery), against the Closure, whose passes the engine's tests check
// against their definition: a valid input returns the strict parse (R1, R2), and an invalid one the
// recovery pass with the strict error first, or the strict error when both fail, with the units of both
// passes (R3). Every entry point of a generated parser runs with recovery enabled and with
// WithoutRecovery, the export of the generated package, before and after WithMissingTokens; a compute
// limit stops the pass that exceeds it; and a traced parse sees one call of the start rule per pass, which
// names that pass, also where the recovery pass resumes at a commit point.
// Each check must catch the mutants of the library's driver.

// passMode is a set of options of the parses of a comparison: src is the Go source of the options in
// the generated program, where PKG names the generated package, and opts are the same options for the
// engine.
type passMode struct {
	name, src string
	opts      []sxirruntime.ParseOption
}

var (
	recoveringMode = passMode{"recovering", "sxirruntime.WithMissingTokens(8), sxirruntime.WithExpectations()",
		[]sxirruntime.ParseOption{sxirruntime.WithMissingTokens(8), sxirruntime.WithExpectations()}}
	strictMode = passMode{"strict", "sxirruntime.WithMissingTokens(8), sxirruntime.WithExpectations(), PKG.WithoutRecovery()",
		[]sxirruntime.ParseOption{sxirruntime.WithMissingTokens(8), sxirruntime.WithExpectations(), sxirruntime.WithoutRecovery()}}
	strictFirstMode = passMode{"strict before the limit", "PKG.WithoutRecovery(), sxirruntime.WithMissingTokens(8), sxirruntime.WithExpectations()",
		[]sxirruntime.ParseOption{sxirruntime.WithoutRecovery(), sxirruntime.WithMissingTokens(8), sxirruntime.WithExpectations()}}
	passModes = []passMode{recoveringMode, strictMode, strictFirstMode}
)

// limitMode is recoveringMode under the compute limit n.
func limitMode(n uint64) passMode {
	m := recoveringMode
	m.name = fmt.Sprintf("compute limit %d", n)
	m.src += fmt.Sprintf(", sxirruntime.WithLimits(sxirruntime.Limits{Compute: %d})", n)
	m.opts = append(append([]sxirruntime.ParseOption(nil), m.opts...), sxirruntime.WithLimits(sxirruntime.Limits{Compute: n}))
	return m
}

// passCase is a grammar with its start rule, its inputs and the modes it runs them in.
type passCase struct {
	name, grammar, start string
	inputs               []string
	modes                []passMode
}

// resumedPassCase is a start rule with a #stream repetition whose recovery pass resumes at the last
// commit point, on inputs where it resumes and matches, resumes and fails, and starts at the beginning,
// and one that the strict pass matches.
func resumedPassCase() passCase {
	return passCase{name: "resumed", grammar: checkpointGrammar, start: "main",
		inputs: []string{"axb", "axcz;", "axq", "cz;", "axax"}, modes: []passMode{recoveringMode}}
}

// passEntryNames are the entry points that the comparisons run, in the order of their lines: the
// node parse with the number of passes that its trace sees, recognition, the reader parses and the
// typed parse with the number of passes that the trace of a second one sees.
var passEntryNames = []string{"parse", "recognize", "reader", "reader at", "value"}

// passLine renders the outcome of an entry point: its value, its error, its units and, for the node
// parse and the typed parse, the passes that a trace of it sees: a digit per call of the start rule, 1
// for the strict pass and 2 for the recovery pass.
func passLine(entry string, n value.Node, err error, units uint64, passes int) string {
	data, jerr := json.Marshal(n)
	if jerr != nil {
		data = []byte(jerr.Error())
	}
	e := ""
	if err != nil {
		e = err.Error()
	}
	var stop *sxirruntime.LimitError
	if errors.As(err, &stop) {
		e += ", pass " + stop.Pass.String()
	}
	return fmt.Sprintf("%s: node %s error %q units %d passes %d", entry, data, e, units, passes)
}

// enginePassLines returns the lines of the engine's parses of c, in the order of the generated
// program's: by input, mode and entry point. The typed parse is the engine's node parse without its
// value, as a typed parse counts the units of the node parse, fails with its error and runs its passes.
func enginePassLines(t *testing.T, c passCase) []string {
	t.Helper()
	prog := enginetest.CompileBare(t, c.grammar)
	var lines []string
	for _, input := range c.inputs {
		for _, m := range c.modes {
			run := func(recognize bool, passes *int, parse func(o engine.ParseOptions) (value.Node, error)) (value.Node, error, uint64) {
				var units sxirruntime.ComputeReport
				o := engine.ParseOptions{Recognize: recognize}
				engine.Apply(&o, append(append([]sxirruntime.ParseOption(nil), m.opts...), sxirruntime.WithComputeReport(&units)))
				if passes != nil {
					o.Trace = func(e engine.TraceEvent) {
						if e.Kind == engine.TraceEnter && e.Depth == 1 {
							*passes = *passes*10 + 1 + int(e.Pass)
						}
					}
				}
				n, err := parse(o)
				return n, err, units.Units
			}
			var passes int
			n, err, u := run(false, &passes, func(o engine.ParseOptions) (value.Node, error) { return prog.ParseWith(c.start, input, o) })
			lines = append(lines, passLine("parse", n, err, u, passes))
			_, err, u = run(true, nil, func(o engine.ParseOptions) (value.Node, error) { return prog.ParseWith(c.start, input, o) })
			lines = append(lines, passLine("recognize", value.Node{}, err, u, 0))
			n, err, u = run(false, nil, func(o engine.ParseOptions) (value.Node, error) {
				return prog.ParseReaderWith(c.start, &smallPassReads{s: input}, o)
			})
			lines = append(lines, passLine("reader", n, err, u, 0))
			n, err, u = run(false, nil, func(o engine.ParseOptions) (value.Node, error) {
				return prog.ParseReaderAtWith(c.start, strings.NewReader(input), int64(len(input)), o)
			})
			lines = append(lines, passLine("reader at", n, err, u, 0))
			_, err, u = run(false, nil, func(o engine.ParseOptions) (value.Node, error) { return prog.ParseWith(c.start, input, o) })
			lines = append(lines, passLine("value", value.Node{}, err, u, passes))
		}
	}
	return lines
}

// smallPassReads yields its string two bytes at a time, so that a reader parse grows its window.
type smallPassReads struct{ s string }

func (r *smallPassReads) Read(b []byte) (int, error) {
	if r.s == "" {
		return 0, io.EOF
	}
	n := copy(b[:min(len(b), 2)], r.s)
	r.s = r.s[n:]
	return n, nil
}

// generatedPassMismatches generates the typed Go parser of each case, against the library in lib,
// runs every entry point on its inputs in its modes and returns a description of each line that
// differs from the engine's (enginePassLines).
func generatedPassMismatches(t *testing.T, goBin, lib string, cases []passCase) []string {
	t.Helper()
	dir := t.TempDir()
	write := func(name, content string) {
		path := filepath.Join(dir, name)
		os.MkdirAll(filepath.Dir(path), 0o755)
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("go.mod", codegentest.GoModAt("passes", lib))
	var imports, runs strings.Builder
	var want []string
	var inputs [][]string
	for i, c := range cases {
		g, err := compiletest.Parse(c.grammar)
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		pkg := fmt.Sprintf("g%d", i)
		files, err := codegentest.Generate(t, g, common.GenOptions{Package: pkg, Module: "passes/" + pkg, Start: c.start, Recognize: true,
			Types: true, Observability: true, Lib: common.LibImport, KeepComments: true})
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		for _, f := range files {
			write(pkg+"/"+f.Path, string(f.Content))
		}
		fmt.Fprintf(&imports, "\t%s \"passes/%s\"\n", pkg, pkg)
		var modes strings.Builder
		for _, m := range c.modes {
			fmt.Fprintf(&modes, "\t\t{%s},\n", strings.ReplaceAll(m.src, "PKG", pkg))
		}
		fmt.Fprintf(&runs, `	func(input string) (lines []string) {
		for _, opts := range [][]sxirruntime.ParseOption{
%[2]s		} {
			with := func(units *sxirruntime.ComputeReport, more ...sxirruntime.ParseOption) []sxirruntime.ParseOption {
				return append(append(append([]sxirruntime.ParseOption(nil), opts...), sxirruntime.WithComputeReport(units)), more...)
			}
			var u sxirruntime.ComputeReport
			passes := 0
			trace := %[1]s.WithTrace(func(e %[1]s.TraceEvent) {
				if e.Kind == %[1]s.TraceEnter && e.Depth == 1 {
					passes = passes*10 + 1 + int(e.Pass)
				}
			})
			n, err := %[1]s.Parse(input, with(&u, trace)...)
			lines = append(lines, line("parse", n, err, u.Units, passes))
			err = %[1]s.Recognize(input, with(&u)...)
			lines = append(lines, line("recognize", sxirvalue.Node{}, err, u.Units, 0))
			n, err = %[1]s.ParseReader(&smallReads{s: input}, with(&u)...)
			lines = append(lines, line("reader", n, err, u.Units, 0))
			n, err = %[1]s.ParseReaderAt(strings.NewReader(input), int64(len(input)), with(&u)...)
			lines = append(lines, line("reader at", n, err, u.Units, 0))
			_, err = %[1]s.ParseValue(input, with(&u)...)
			passes = 0
			var traced sxirruntime.ComputeReport
			%[1]s.ParseValue(input, with(&traced, trace)...)
			lines = append(lines, line("value", sxirvalue.Node{}, err, u.Units, passes))
		}
		return lines
	},
`, pkg, modes.String())
		inputs = append(inputs, c.inputs)
		want = append(want, enginePassLines(t, c)...)
	}
	write("main.go", `package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	sxirruntime "syntaxir.dev/sxir/pkg/runtime"
	sxirinput "syntaxir.dev/sxir/pkg/runtime/input"
	sxirvalue "syntaxir.dev/sxir/pkg/runtime/value"
`+imports.String()+`)

var _ = sxirinput.Bytes // named by the options of some modes

type smallReads struct{ s string }

func (r *smallReads) Read(b []byte) (int, error) {
	if r.s == "" {
		return 0, io.EOF
	}
	n := copy(b[:min(len(b), 2)], r.s)
	r.s = r.s[n:]
	return n, nil
}

func line(entry string, n sxirvalue.Node, err error, units uint64, passes int) string {
	data, jerr := json.Marshal(n)
	if jerr != nil {
		data = []byte(jerr.Error())
	}
	e := ""
	if err != nil {
		e = err.Error()
	}
	var stop *sxirruntime.LimitError
	if errors.As(err, &stop) {
		e += ", pass " + stop.Pass.String()
	}
	return fmt.Sprintf("%s: node %s error %q units %d passes %d", entry, data, e, units, passes)
}

var runs = []func(string) []string{
`+runs.String()+`}

func main() {
	var inputs [][]string
	data, _ := os.ReadFile(os.Args[1])
	json.Unmarshal(data, &inputs)
	for i, in := range inputs {
		for _, s := range in {
			for _, l := range runs[i](s) {
				fmt.Println(strings.ReplaceAll(l, "\n", "\\n"))
			}
		}
	}
}
`)
	data, _ := json.Marshal(inputs)
	write("inputs.json", string(data))
	cmd := childexec.Command(goBin, "run", codegentest.CorpusGCFlags, ".", "inputs.json")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), codegentest.GoFlagsEnv, "GOTOOLCHAIN=local")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("go run: %v\n%s", err, out)
	}
	got := strings.Split(strings.TrimSuffix(string(out), "\n"), "\n")
	if len(got) != len(want) {
		t.Fatalf("got %d lines, want %d\n%s", len(got), len(want), out)
	}
	var mismatches []string
	k := 0
	for _, c := range cases {
		for _, input := range c.inputs {
			for _, m := range c.modes {
				for _, entry := range passEntryNames {
					if w := strings.ReplaceAll(want[k], "\n", "\\n"); passStopLine(got[k]) != passStopLine(w) {
						mismatches = append(mismatches, fmt.Sprintf("%s %s %s %q:\n generated %s\n engine    %s", c.name, m.name, entry, input, got[k], w))
					}
					k++
				}
			}
		}
	}
	return mismatches
}

// passComputeUsed matches the counter and the units of a line whose parse a compute limit stopped.
var passComputeUsed = regexp.MustCompile(`(parse compute limit exceeded: limit [0-9]+), used [0-9]+, requested 0" units [0-9]+`)

// passStopLine returns the line of an entry point without the counter and the units of a compute stop:
// the counter at the check that stops a parse may differ between backends within the overshoot of
// the check, and the decision may not (spec/runtime/parsing.md, LimitError).
func passStopLine(line string) string { return passComputeUsed.ReplaceAllString(line, `$1" units -`) }

// twoDuplicatesGrammar recovers two errors equal to the strict one on "ab!": the attempt of x fails
// at "!" expecting "c", where the strict pass fails, and so does y, which follows the skip of x.
const twoDuplicatesGrammar = "rule main = x y $$\nrule x = (\"a\" \"b\" \"c\") #recover(skip=[^!]*)\nrule y = \"c\" #recover(skip=\"!\")"

// passCases are the grammars of the comparisons with their inputs. The reproductions of R1 are the
// ways in which recovery changed the outcome of a valid input: leaders that insertion or the calls of
// a skip add, ordered choice taking an inserting alternative, a #recover that takes over from a later
// alternative and a #recover in a lookahead. The invalid inputs of R3 fail both passes with differing
// errors, recover by insertion alone, recover with #recover, recover only in a lookahead, which keeps
// no error, and reach the missing-token limit. The corpus adds the recovering JSON and CEL grammars
// with their valid and invalid inputs. Two recovered errors equal to the strict one keep the second,
// and a recovered error with the strict one's @error message is dropped though the expected items
// that the message hides differ.
func passCases(t *testing.T) []passCase {
	t.Helper()
	cases := []passCase{
		{"leaders", "rule a = s \"x\" / a \"w\" / \"a\"\n@start\nrule s = &\"(\" \"(\" #missing s / a", "s", []string{"axw", "ax", "a", "(ax"}, passModes},
		{"skip leaders", "rule a = s \"x\" / a \"w\" / \"a\"\n@start\nrule s = \"(\" #recover(skip=s \"z\") / a", "s", []string{"axw", "ax", "a"}, passModes},
		{"lookahead", `rule main = !("a" #recover(skip="b")) "b" $$`, "main", []string{"b"}, passModes},
		{"ordered choice", `rule main = ("x" ";" #missing / "x" "y") $$`, "main", []string{"xy", "x;"}, passModes},
		{"recover takes over", `rule main = (("a" ";") #recover(skip=[^;]* ";") / "b" "c" ";") $$`, "main", []string{"bc;", "a;"}, passModes},
		{"both fail", `rule main = ("a" ";") #recover(skip="b"+) "!" $$`, "main", []string{"bb?", "ac"}, passModes},
		{"inserts", `rule main = "x" ";" #missing "y" $$`, "main", []string{"xy", "x", "xz"}, passModes},
		{"recovers", `rule main = (("a" ";") #recover(skip=[^;]* ";"))* $$`, "main", []string{"a;b;a;", "x"}, passModes},
		{"lookahead recovers", `rule main = &("a" #recover(skip="b")) "b" $$`, "main", []string{"b"}, passModes},
		{"limit", `rule main = ("x" ";" #missing)* "y" $$`, "main", []string{"xxxxxxxxxxy"}, passModes},
		{"two duplicates", twoDuplicatesGrammar, "main", []string{"ab!", "abcc"}, passModes},
		{"labeled duplicate", "rule main = (x / \"c\") $$\nrule x = (\"a\" @error(\"m\")) #recover(skip=\"b\")", "main", []string{"b"}, passModes},
	}
	for _, name := range []string{"json", "cel"} {
		src, err := os.ReadFile(filepath.Join("../../../../../testdata/recovery", name+".sxir"))
		if err != nil {
			t.Fatal(err)
		}
		data, err := os.ReadFile(filepath.Join("../../../../../testdata/recovery", name+".txt"))
		if err != nil {
			t.Fatal(err)
		}
		c := passCase{name: name, grammar: string(src), start: "main", modes: []passMode{recoveringMode, strictMode}}
		for _, line := range strings.Split(strings.TrimSpace(string(data)), "\n") {
			var in struct{ Input, Base string }
			if err := json.Unmarshal([]byte(line), &in); err != nil {
				t.Fatal(err)
			}
			c.inputs = append(c.inputs, in.Base, in.Input)
		}
		cases = append(cases, c)
	}
	return cases
}

// stopsCase is a grammar whose invalid input runs both passes, with the compute limits at which a
// stop falls in each pass: just short of the strict pass's units, just past them, just short of
// both passes' units, and at both passes' units, which completes. A depth limit stops the strict
// pass of the second grammar, which ends the parse without a recovery pass.
func stopsCases(t *testing.T) []passCase {
	t.Helper()
	const grammar = `rule main = (("a" ";") #recover(skip=[^;]* ";"))* $$`
	const input = "a;b;a;a;"
	prog := enginetest.CompileBare(t, grammar)
	count := func(opts ...sxirruntime.ParseOption) uint64 {
		var units sxirruntime.ComputeReport
		o := engine.ParseOptions{}
		engine.Apply(&o, append(opts, sxirruntime.WithComputeReport(&units)))
		prog.ParseWith("main", input, o)
		return units.Units
	}
	strict, total := count(sxirruntime.WithoutRecovery()), count()
	if strict == 0 || total <= strict {
		t.Fatalf("units: strict %d, total %d", strict, total)
	}
	var modes []passMode
	for _, n := range []uint64{strict - 1, strict + 1, total - 1, total} {
		modes = append(modes, limitMode(n))
	}
	depth := recoveringMode
	depth.name = "depth limit 2"
	depth.src += ", sxirruntime.WithLimits(sxirruntime.Limits{Depth: 2})"
	depth.opts = append(append([]sxirruntime.ParseOption(nil), depth.opts...), sxirruntime.WithLimits(sxirruntime.Limits{Depth: 2}))
	return []passCase{
		{"stops", grammar, "main", []string{input, "a;a;"}, modes},
		{"strict depth stop", `rule main = n $$ / "x"
rule n = "(" n ")" / ("a" ";") #recover(skip="b")`, "main", []string{"((((b))))"}, []passMode{depth}},
	}
}

// defaultLimitCases are grammars whose passes run under the default compute limit, in both position
// units. Each pass of the first stays within the default of one pass, and both together exceed it, so
// the parse recovers. The strict pass of the second spends little, and its recovery pass exceeds its
// own default by less than what the strict pass left of its own, so the parse stops. The strict pass
// of the third fails early, and its recovery pass reads on to the end, so its default grows in a
// reader, and with the count of the input in code points.
func defaultLimitCases(t *testing.T) []passCase {
	t.Helper()
	points := recoveringMode
	points.name = "recovering in code points"
	points.src += ", sxirruntime.WithUnit(sxirinput.CodePoints)"
	points.opts = append(append([]sxirruntime.ParseOption(nil), points.opts...), sxirruntime.WithUnit(input.CodePoints))
	modes := []passMode{recoveringMode, points}
	look := func(n int) string { return "!(" + strings.Repeat(`"a" `, n) + `"b") [a-z]` }
	both := passCase{"default of each pass", "rule main = c* end\nrule c = " + look(900) + "\nrule end = \".\" #recover(skip=\"!\")", "main",
		[]string{strings.Repeat("a", 2000) + "!"}, modes}
	one := passCase{"past the default of a pass", "rule main = first c* $$\nrule first = \"x\" #recover(skip=\"!\")\nrule c = " + look(1120), "main",
		[]string{"!" + strings.Repeat("a", 10000)}, modes}
	grows := passCase{"grown default", "rule main = c* end c* $$\nrule c = " + look(1000) + "\nrule end = \".\" #recover(skip=\"!\")", "main",
		[]string{strings.Repeat("a", 3000) + "!" + strings.Repeat("a", 10000)}, modes}
	for _, c := range []passCase{both, one, grows} {
		prog := enginetest.CompileBare(t, c.grammar)
		var strict, total uint64
		count := func(units *uint64, opts ...sxirruntime.ParseOption) {
			o := engine.ParseOptions{}
			var report sxirruntime.ComputeReport
			engine.Apply(&o, append(opts, sxirruntime.WithLimits(sxirruntime.Limits{Compute: sxirruntime.Unlimited}), sxirruntime.WithComputeReport(&report)))
			prog.ParseWith(c.start, c.inputs[0], o)
			*units = report.Units
		}
		count(&strict, sxirruntime.WithoutRecovery())
		count(&total)
		budget := limits.DefaultBudget(uint64(len(c.inputs[0])))
		if stops := total-strict > budget; strict > budget || total <= budget || stops != (c.name == one.name) {
			t.Fatalf("%s: units: strict %d, total %d, the default of a pass %d", c.name, strict, total, budget)
		}
	}
	return []passCase{both, one, grows}
}

// passMutants are the mutants of the library's driver that the comparisons must catch, by file:
// the strict pass recovers, the strict pass runs the rules of the insertion program, a valid input
// runs the recovery pass alone, the recovery pass's units restart, a failed recovery pass counts a
// unit for its error, one default compute limit caps both passes, the recovery pass has what the strict
// pass left of its default besides its own, a grown default leaves out the strict pass's units, the
// recovery pass's error replaces the strict one, a recovered parse drops the
// strict error, a node or a typed
// recovery pass keeps the first recovered error equal to the strict one, every equal error is
// dropped, and equality compares the expected items that @error messages hide.
var passMutants = []struct{ name, file, old, new string }{
	{"strict pass recovers", "recovery_passes.go", "\tp.Strict = k == passStrict\n", "\tp.Strict = false\n"},
	{"strict pass inserts", "recovery_passes.go", "\tif k == passStrict {\n\t\tif r.strict != nil {\n\t\t\treturn r.strict\n\t\t}\n\t\treturn r\n\t}\n\treturn r.forMissing(o)\n}\n\n// forPass returns the typed rule",
		"\tif k == passStrict {\n\t\treturn r.forMissing(o)\n\t}\n\treturn r.forMissing(o)\n}\n\n// forPass returns the typed rule"},
	{"recovery pass alone", "recovery_passes.go", "\tcase recoveryEnabled(r, o):\n\t\treturn passStrict, true\n", "\tcase recoveryEnabled(r, o):\n\t\treturn passOnly, false\n"},
	{"units restart", "recovery_passes.go", "\tq.Units, q.units = c.units, c.state\n", "\tq.Units, q.units = 0, c.state\n"},
	{"one default for both passes", "recovery_passes.go", "\tq.units.addPass(c.units)\n", ""},
	{"cumulative default", "units.go", "\tu.passBase = spent\n\tu.limit = min(saturatingAdd(spent, one), math.MaxUint64-1)\n", "\tu.passBase = u.limit\n\tu.limit += one\n"},
	{"grown default without the strict pass", "units.go", "\treturn min(saturatingAdd(u.passBase, defaultBudget(n)), math.MaxUint64-1)\n", "\treturn defaultBudget(n)\n"},
	{"recovery error counted", "units.go", "\tif failed && !p.recovery {\n", "\tif failed {\n"},
	{"recovery error", "recovery_passes.go", "\treturn strictErr, false\n}", "\treturn err, false\n}"},
	{"no strict diagnostic", "recovery_passes.go", "\t\treturn append(sxirvalue.SyntaxErrors{strictErr}, e...), true\n", "\t\treturn e, true\n"},
	{"node duplicate kept", "lib.go", "\t\tp.StrictError = strictErr\n\t\tv, ok, atEnd = p.runParse(", "\t\tv, ok, atEnd = p.runParse("},
	{"typed duplicate kept", "typed.go", "\t\tp.StrictError = strictErr\n\t\tv, err = p.runSource(", "\t\tv, err = p.runSource("},
	{"every duplicate dropped", "recovered.go", "\t\t\treturn append(errs[:i], errs[i+1:]...)\n", "\t\t\treturn dropStrict(append(errs[:i], errs[i+1:]...), strict)\n"},
	{"duplicate by expected items", "recovered.go", "\tif len(a.Messages) > 0 || len(b.Messages) > 0 {\n\t\treturn slices.Equal(a.Messages, b.Messages)\n",
		"\tif !slices.Equal(a.Expected, b.Expected) {\n\t\treturn false\n\t}\n\tif len(a.Messages) > 0 || len(b.Messages) > 0 {\n\t\treturn slices.Equal(a.Messages, b.Messages)\n"},
}

// TestGeneratedRecoveryPasses checks R1 to R3 on generated Go parsers against the Closure, in every
// entry point, with recovery enabled and with WithoutRecovery, and the compute and depth stops of the
// passes; with each mutant of the driver, some line must differ.
func TestGeneratedRecoveryPasses(t *testing.T) {
	t.Parallel()
	codegentest.NeedsBudgetControls(t)
	if testing.Short() {
		t.Skip("builds generated code")
	}
	goBin := "go"
	defaults := defaultLimitCases(t)
	cases := append(append(passCases(t), stopsCases(t)...), defaults...)
	cases = append(cases, resumedPassCase())
	for _, m := range generatedPassMismatches(t, goBin, codegentest.LibCopy(), cases) {
		t.Error(m)
	}
	small := append(append(passCases(t)[:12], stopsCases(t)...), defaults...)
	for _, mut := range passMutants {
		lib := codegentest.LibCopyWith(t, func(name, src string) string {
			if name != mut.file {
				return src
			}
			if !strings.Contains(src, mut.old) {
				t.Fatalf("%s: %s does not contain %q", mut.name, name, mut.old)
			}
			return strings.Replace(src, mut.old, mut.new, 1)
		}, nil)
		if len(generatedPassMismatches(t, goBin, lib, small)) == 0 {
			t.Errorf("mutant %q not caught", mut.name)
		}
	}
}

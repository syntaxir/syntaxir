package codegentest

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/driver"
	"syntaxir.dev/sxir/internal/frontend/check"
	"syntaxir.dev/sxir/internal/pass"
	"syntaxir.dev/sxir/internal/testing/childexec"
	"syntaxir.dev/sxir/internal/testing/compiletest"
	"syntaxir.dev/sxir/pkg/runtime/value"
)

// ReferenceParse parses input with a program compiled for Reference: with positions in bytes if
// bytes is set, otherwise in code points, as a recognition (no tree) if recognize is set, and with
// the limit of missing tokens missing (WithMissingTokens). It returns the tree and the error, and
// stores the compute units of the parse in *units when units is not nil.
type ReferenceParse func(input string, bytes, recognize bool, missing int, units *uint64) (value.Node, error)

// Reference compiles src with opts for the comparisons of generated parsers with the engine and
// returns the parse function of its rule main. The test package sets it, as it sets Compile: this
// package cannot import the engine. It fails the test if src does not compile.
var Reference func(t *testing.T, src string, opts check.Options) ReferenceParse

// ReferenceStreamParse parses input as a stream (ParseStream) with a program compiled for
// ReferenceStream, with positions in bytes if bytes is set and otherwise in code points, delivering its
// elements to no callback, and stores the compute units of the parse in *units. It returns the error.
type ReferenceStreamParse func(input string, bytes bool, units *uint64) error

// ReferenceStream is Reference for the stream parses that GeneratedParsersUnitsMismatches compares:
// it compiles src with opts and the optimization settings s, as ReferenceWithSettings does, and
// returns the stream parse of its rule main. The zero s is the default settings.
var ReferenceStream func(t *testing.T, src string, opts check.Options, s pass.Settings) ReferenceStreamParse

func refProgram(t *testing.T, src string, opts check.Options) ReferenceParse {
	t.Helper()
	if Reference == nil {
		t.Fatal("codegentest.Reference is not set: the test package must set it to compile with the engine")
	}
	return Reference(t, src, opts)
}

// ReferenceWithSettings is Reference for a program built with the optimization settings s. The test
// package sets it, as it sets Reference.
var ReferenceWithSettings func(t *testing.T, src string, opts check.Options, s pass.Settings) ReferenceParse

// refProgramFor is refProgram for the generated parser that opts describes: an experiment that opts
// turns on is an optimization that changes the units of its parses on purpose (record 229), so the
// engine is built with that setting too and compared in the same mode. Every other setting is left
// to the default settings of the engine, which the generated parsers agree with on their units.
func refProgramFor(t *testing.T, src string, opts check.Options, gen common.GenOptions) ReferenceParse {
	t.Helper()
	s, ok := experimentSettings(t, gen)
	if !ok {
		return refProgram(t, src, opts)
	}
	if ReferenceWithSettings == nil {
		t.Fatal("codegentest.ReferenceWithSettings is not set: the test package must set it to compile the experiments with the engine")
	}
	return ReferenceWithSettings(t, src, opts, s)
}

// experimentSettings returns the settings of the experiments that gen turns on, and whether there are
// any: the zero settings otherwise.
func experimentSettings(t *testing.T, gen common.GenOptions) (pass.Settings, bool) {
	t.Helper()
	exp := map[string]int{}
	for _, f := range pass.Flags() {
		if v, ok := gen.Opt[f.Name]; ok && f.Experiment {
			exp[f.Name] = v
		}
	}
	if len(exp) == 0 {
		return pass.Settings{}, false
	}
	s, err := driver.GenSettings(common.GenOptions{Opt: exp})
	if err != nil {
		t.Fatal(err)
	}
	return s, true
}
func ResultJSON(n value.Node, err error) string {
	out := map[string]any{"node": n}
	if err != nil {
		out["err"] = err.Error()
	}
	data, _ := json.Marshal(out)
	return string(data)
}

// NodeViews renders a parse result through the Node API other than JSON: the rule, fields, length
// and text of every node Walk visits, and the String of the result. NodeViewsSource is the same
// function for a generated package, whose name replaces PKG.
func NodeViews(n value.Node) string {
	if !n.IsValid() {
		return "nil"
	}
	// scalar prints a scalar value and only the presence of any other: printing a node inside
	// every visit would print its subtree again.
	scalar := func(x value.Node) string {
		switch {
		case !x.IsValid():
			return "nil"
		case x.Kind() == value.KindValue:
			return fmt.Sprint(x.Value())
		}
		return "value"
	}
	// A node shared by several edges, such as an operand that is also a capture of its
	// operator, is printed once: walking it again on every edge can take exponential time.
	seen := map[value.Node]bool{}
	var b strings.Builder
	err := value.Walk(n, func(v value.WalkVisit) (value.WalkAction, error) {
		fmt.Fprintf(&b, "%d %d %d %s ", v.Depth, v.Edge.Kind, v.Edge.ChildIndex, v.Edge.FieldName)
		if !v.Node.IsValid() || v.Node.Kind() == value.KindValue {
			fmt.Fprintf(&b, "%s;", scalar(v.Node))
			return value.WalkContinue, nil
		}
		if seen[v.Node] {
			b.WriteString("seen;")
			return value.WalkSkip, nil
		}
		seen[v.Node] = true
		// JSON has no rule name of an error value.
		fmt.Fprintf(&b, "%q ", v.Node.Rule())
		for name, x := range v.Node.Fields() {
			fmt.Fprintf(&b, "%s=%s=%t,", name, scalar(x), v.Node.Field(name).IsValid())
		}
		if v.Node.Len() == 0 {
			// The text of a node whose operands are fields spans its subtree: print the
			// length of a long one, or a deep tree prints its input once per level.
			if s := v.Node.Text(); len(s) <= 64 {
				b.WriteString(s)
			} else {
				fmt.Fprintf(&b, "text(%d)", len(s))
			}
		}
		b.WriteString(";")
		return value.WalkContinue, nil
	})
	if err != nil {
		b.WriteString(err.Error())
	}
	return b.String() + n.String()
}

const NodeViewsSource = `func() string {
	n, _ := n.(PKG.Node)
	if !n.IsValid() {
		return "nil"
	}
	// scalar prints a scalar value and only the presence of any other: printing a node inside
	// every visit would print its subtree again.
	scalar := func(x PKG.Node) string {
		switch {
		case !x.IsValid():
			return "nil"
		case x.Kind() == PKG.KindValue:
			return fmt.Sprint(x.Value())
		}
		return "value"
	}
	// A node shared by several edges, such as an operand that is also a capture of its
	// operator, is printed once: walking it again on every edge can take exponential time.
	seen := map[PKG.Node]bool{}
	var b strings.Builder
	err := PKG.Walk(n, func(v PKG.WalkVisit) (PKG.WalkAction, error) {
		fmt.Fprintf(&b, "%d %d %d %s ", v.Depth, v.Edge.Kind, v.Edge.ChildIndex, v.Edge.FieldName)
		if !v.Node.IsValid() || v.Node.Kind() == PKG.KindValue {
			fmt.Fprintf(&b, "%s;", scalar(v.Node))
			return PKG.WalkContinue, nil
		}
		if seen[v.Node] {
			b.WriteString("seen;")
			return PKG.WalkSkip, nil
		}
		seen[v.Node] = true
		// JSON has no rule name of an error value.
		fmt.Fprintf(&b, "%q ", v.Node.Rule())
		for name, x := range v.Node.Fields() {
			fmt.Fprintf(&b, "%s=%s=%t,", name, scalar(x), v.Node.Field(name).IsValid())
		}
		if v.Node.Len() == 0 {
			// The text of a node whose operands are fields spans its subtree: print the
			// length of a long one, or a deep tree prints its input once per level.
			if s := v.Node.Text(); len(s) <= 64 {
				b.WriteString(s)
			} else {
				fmt.Fprintf(&b, "text(%d)", len(s))
			}
		}
		b.WriteString(";")
		return PKG.WalkContinue, nil
	})
	if err != nil {
		b.WriteString(err.Error())
	}
	return b.String() + n.String()
}()`

func GeneratedParsersCorpus(t *testing.T, goBin string, cases []Case, opts common.GenOptions) {
	t.Helper()
	for _, m := range GeneratedParsersMismatches(t, goBin, cases, opts, nil) {
		t.Error(m)
	}
}

// GeneratedParsersMismatches generates a Go parser for each case with opts (with opts.Document, the
// result is that of Parse on a new Document), changes the source of
// each with mutate (when not nil), runs them and returns a description of every result that differs
// from the engine's. GeneratedParsersCorpus fails on them; a negative control passes a mutation and
// requires some.
func GeneratedParsersMismatches(t *testing.T, goBin string, cases []Case, opts common.GenOptions, mutate func([]byte) []byte) []string {
	t.Helper()
	return GeneratedParsersMismatchesWithLib(t, goBin, LibCopy(), cases, opts, mutate)
}

// GeneratedParsersMismatchesWithLib is GeneratedParsersMismatches with the parsers built against
// the copy of the library in the module directory lib (LibCopyWith, LibRunHotSpan).
func GeneratedParsersMismatchesWithLib(t *testing.T, goBin, lib string, cases []Case, opts common.GenOptions, mutate func([]byte) []byte) []string {
	t.Helper()
	got, want := generatedParsersOutputs(t, goBin, lib, cases, opts, mutate, false, false, 0)
	return outputMismatches(cases, got, want)
}

// GeneratedParsersInsertionMismatches is GeneratedParsersMismatches for parses with the limit of
// missing tokens missing (WithMissingTokens), which the generated parsers and the engine both take,
// and with the compute units of the node parse, and with opts.Types of the typed parse, compared too
// when the fixtures have limit controls (FixtureBudgetControls). The typed values are compared by
// GeneratedTypesInsertionMismatches.
func GeneratedParsersInsertionMismatches(t *testing.T, goBin string, cases []Case, opts common.GenOptions, missing int, mutate func([]byte) []byte) []string {
	t.Helper()
	return GeneratedParsersInsertionMismatchesWithLib(t, goBin, LibCopy(), cases, opts, missing, mutate)
}

// GeneratedParsersInsertionMismatchesWithLib is GeneratedParsersInsertionMismatches with the parsers
// built against the copy of the library in the module directory lib (LibCopyWith, LibFramePoison).
func GeneratedParsersInsertionMismatchesWithLib(t *testing.T, goBin, lib string, cases []Case, opts common.GenOptions, missing int, mutate func([]byte) []byte) []string {
	t.Helper()
	if opts.Document {
		t.Fatal("parses with missing tokens are compared on parses from scratch")
	}
	got, want := generatedParsersOutputs(t, goBin, lib, cases, opts, mutate, false, FixtureBudgetControls(t), missing)
	return outputMismatches(cases, got, want)
}

// GeneratedParsersEmbedCorpus is GeneratedParsersCorpus with packages that carry their own copy of
// the library, as sxir gen writes them with -lib embed, generated with opts (whose Lib is ignored)
// with comments and the limit controls of the fixtures.
func GeneratedParsersEmbedCorpus(t *testing.T, goBin string, cases []Case, opts common.GenOptions) {
	t.Helper()
	got, want := generatedParsersOutputs(t, goBin, LibCopy(), cases, opts, nil, true, false, 0)
	for _, m := range outputMismatches(cases, got, want) {
		t.Error(m)
	}
}

// outputMismatches describes the results of got that differ from those of want, as
// GeneratedParsersOutputs orders them.
func outputMismatches(cases []Case, got, want []string) []string {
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

// GeneratedParsersOutputs generates and runs the parsers as GeneratedParsersMismatches does, and
// returns their results and the engine's, one line for each input of each case in code points and
// then in bytes. A line starts with the JSON object of the node, "null" for a failed parse, and the
// error.
func GeneratedParsersOutputs(t *testing.T, goBin string, cases []Case, opts common.GenOptions, mutate func([]byte) []byte) (got, want []string) {
	t.Helper()
	return generatedParsersOutputs(t, goBin, LibCopy(), cases, opts, mutate, false, false, 0)
}

// GeneratedParsersUnitsMismatches is GeneratedParsersMismatches that also compares the compute units of
// each parse with the engine's: the parsers are generated with types (opts.Types), and the node parse
// (Parse) and the typed parse (ParseValue) of each input must each count the units of the engine's
// parse, and its recognition (Recognize) those of the engine's recognition. The parsers must be generated with limit controls, which the option of the report needs
// (NeedsBudgetControls); opts.Document is not supported.
func GeneratedParsersUnitsMismatches(t *testing.T, goBin string, cases []Case, opts common.GenOptions, mutate func([]byte) []byte) []string {
	t.Helper()
	return GeneratedParsersUnitsMismatchesWithLib(t, goBin, LibCopy(), cases, opts, mutate)
}

// GeneratedParsersUnitsMismatchesWithLib is GeneratedParsersUnitsMismatches with the parsers built
// against the copy of the library in the module directory lib (LibCopyWith), for negative controls
// that change what the library counts.
func GeneratedParsersUnitsMismatchesWithLib(t *testing.T, goBin, lib string, cases []Case, opts common.GenOptions, mutate func([]byte) []byte) []string {
	t.Helper()
	if opts.Document || opts.NoLimitControls {
		t.Fatal("the units of generated parsers are compared on parses from scratch with limit controls")
	}
	opts.Types = true
	got, want := generatedParsersOutputs(t, goBin, lib, cases, opts, mutate, false, true, 0)
	return outputMismatches(cases, got, want)
}

// generatedParsersOutputs is GeneratedParsersOutputs, with packages that carry their own copy of
// the library if embed is set, and otherwise import the copy of the library in the module
// directory lib. With units, each line ends with the compute units of the node parse and of the typed
// parse, "units: N/M", which the engine's line gives as those of its parse, and with those of the
// recognition, "recognize units: R", which the engine's line gives as those of its recognition
// (GeneratedParsersUnitsMismatches);
// without types, of the node parse alone. Every parse has the limit of missing tokens missing.
func generatedParsersOutputs(t *testing.T, goBin, lib string, cases []Case, opts common.GenOptions, mutate func([]byte) []byte, embed, units bool, missing int) (got, want []string) {
	t.Helper()
	dir := t.TempDir()
	write := func(name, content string) {
		path := filepath.Join(dir, name)
		os.MkdirAll(filepath.Dir(path), 0o755)
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("go.mod", GoModAt("codegentest", lib))
	var imports, parsers, recognizers, viewers, counters strings.Builder
	streams := make([]bool, len(cases)) // the cases parsed as streams too (units)
	anyStream := false                  // whether main.go parses a stream, and so imports testing/iotest
	var inputs [][]string
	// missingOpt is the option of the limit of missing tokens that every generated parse takes.
	missingOpt := ""
	if missing != 0 {
		missingOpt = fmt.Sprintf(", sxirruntime.WithMissingTokens(%d)", missing)
	}
	for i, c := range cases {
		g, err := compiletest.Parse(c.Src)
		if err != nil {
			t.Fatalf("%s: %v", c.Name, err)
		}
		opts.Package, opts.Start, opts.Recognize = fmt.Sprintf("g%d", i), "main", true
		if embed {
			// The package carries its own copy of the library, as sxir gen writes it. Limit controls
			// asked for by opts stay on whatever the fixture form, so that the budget code of a
			// narrowed copy runs: the default compute limit gives every parse a budget control.
			o := opts
			o.Lib, o.Module, o.KeepComments = common.LibEmbed, "codegentest/"+o.Package, true
			o.NoLimitControls = !FixtureBudgetControls(t) && opts.NoLimitControls
			files, err := Generate(t, g, o)
			if err != nil {
				t.Fatalf("%s: %v", c.Name, err)
			}
			for _, f := range files {
				content := f.Content
				if mutate != nil && f.Path == "parser.go" {
					content = mutate(content)
				}
				write(o.Package+"/"+f.Path, string(content))
			}
		} else if opts.Types {
			// The types package stays apart, as generated (GeneratePackage): joined into the parser
			// package, a grammar type named like a name of that package (Node, Span) would not compile.
			o := opts
			o.Lib, o.Module, o.KeepComments = common.LibImport, "codegentest/"+o.Package, true
			o.NoLimitControls = !FixtureBudgetControls(t)
			// With units, a grammar with a #stream repetition at its start is parsed as a stream too,
			// which the reference stream parse, without missing tokens, counts.
			o.Stream = units && missing == 0 && strings.Contains(c.Src, "#stream")
			files, err := Generate(t, g, o)
			if err != nil && o.Stream && strings.Contains(err.Error(), "needs a #stream repetition") {
				o.Stream = false // the #stream repetition is not where a stream parse needs it
				files, err = Generate(t, g, o)
			}
			if err != nil {
				t.Fatalf("%s: %v", c.Name, err)
			}
			streams[i] = o.Stream
			for _, f := range files {
				content := f.Content
				if mutate != nil && f.Path == "parser.go" {
					content = mutate(content)
				}
				write(o.Package+"/"+f.Path, string(content))
			}
		} else {
			code, err := GenerateCode(t, g, opts)
			if err != nil {
				t.Fatalf("%s: %v", c.Name, err)
			}
			if mutate != nil {
				code = mutate(code)
			}
			write(fmt.Sprintf("g%d/parser.go", i), string(code))
		}
		fmt.Fprintf(&imports, "\tg%d \"codegentest/g%d\"\n", i, i)
		if opts.Document {
			// The Document route: parse the text of a new Document, as an editor does before its first edit.
			fmt.Fprintf(&parsers, "\tfunc(s string, b bool) (any, error) { u := g%d.CodePoints; if b { u = g%d.Bytes }; d, err := g%d.NewDocument(s, g%[3]d.WithUnit(u)%[4]s); if err != nil { return nil, err }; n, err := d.Parse(); return n, err },\n", i, i, i, missingOpt)
		} else {
			fmt.Fprintf(&parsers, "\tfunc(s string, b bool) (any, error) { u := g%d.CodePoints; if b { u = g%d.Bytes }; n, err := g%d.Parse(s, g%[3]d.WithUnit(u)%[4]s); return n, err },\n", i, i, i, missingOpt)
		}
		fmt.Fprintf(&recognizers, "\tfunc(s string, b bool) error { u := g%d.CodePoints; if b { u = g%d.Bytes }; return g%d.Recognize(s, g%[3]d.WithUnit(u)%[4]s) },\n", i, i, i, missingOpt)
		if units && !opts.Types {
			// The units of the node parse alone, which the engine's line repeats.
			fmt.Fprintf(&counters, "\tfunc(s string, b bool) string { u := g%d.CodePoints; if b { u = g%d.Bytes }; var n uint64; g%d.Parse(s, g%[3]d.WithUnit(u), sxirruntime.WithComputeReport(&n)%[4]s); var r uint64; g%[3]d.Recognize(s, g%[3]d.WithUnit(u), sxirruntime.WithComputeReport(&r)%[4]s); return fmt.Sprintf(\" units: %%d/%%d recognize units: %%d\", n, n, r) },\n", i, i, i, missingOpt)
		} else if units {
			// The units of the node parse and of the typed parse of the input, and of its stream parse,
			// read one byte at a time, for a stream grammar.
			stream := ""
			if streams[i] {
				anyStream = true
				stream = fmt.Sprintf("var st uint64; g%d.ParseStream(iotest.OneByteReader(strings.NewReader(s)), nil, g%[1]d.WithUnit(u), sxirruntime.WithComputeReport(&st)); out += fmt.Sprintf(\" stream: %%d\", st); ", i)
			}
			fmt.Fprintf(&counters, "\tfunc(s string, b bool) string { u := g%d.CodePoints; if b { u = g%d.Bytes }; var n, v uint64; g%d.Parse(s, g%[3]d.WithUnit(u), sxirruntime.WithComputeReport(&n)%[5]s); g%[3]d.ParseValue(s, g%[3]d.WithUnit(u), sxirruntime.WithComputeReport(&v)%[5]s); var r uint64; g%[3]d.Recognize(s, g%[3]d.WithUnit(u), sxirruntime.WithComputeReport(&r)%[5]s); out := fmt.Sprintf(\" units: %%d/%%d recognize units: %%d\", n, v, r); %[4]sreturn out },\n", i, i, i, stream, missingOpt)
		} else {
			counters.WriteString("\tfunc(string, bool) string { return \"\" },\n")
		}
		fmt.Fprintf(&viewers, "\tfunc(n any) string { return %s },\n", strings.ReplaceAll(NodeViewsSource, "PKG", fmt.Sprintf("g%d", i)))
		inputs = append(inputs, c.Inputs)
		// The reference projects repetitions as the generated code does, since the projection decides
		// which calls evaluate value-free twins and so the units, and records source information as asked.
		prog := refProgramFor(t, c.Src, check.Options{SourceInfo: opts.SourceInfo}, opts)
		var refStream ReferenceStreamParse
		if streams[i] {
			if ReferenceStream == nil {
				t.Fatal("codegentest.ReferenceStream is not set: the test package must set it to compare stream parses with the engine")
			}
			// The stream parses are compared in the same mode as the generated parser, as prog is (refProgramFor).
			s, _ := experimentSettings(t, opts)
			refStream = ReferenceStream(t, c.Src, check.Options{SourceInfo: opts.SourceInfo}, s)
		}
		for _, in := range c.Inputs {
			for _, bytes := range []bool{false, true} {
				var used uint64
				report := (*uint64)(nil)
				if units {
					report = &used
				}
				n, err := prog(in, bytes, false, missing, report)
				out := ResultJSON(n, err) + " views: " + strconv.Quote(NodeViews(n))
				var recognized uint64
				if units {
					report = &recognized
				}
				_, err = prog(in, bytes, true, missing, report)
				out += " recognize: " + strconv.Quote(fmt.Sprint(err))
				if units {
					out += fmt.Sprintf(" units: %d/%d recognize units: %d", used, used, recognized)
				}
				if refStream != nil {
					var st uint64
					_ = refStream(in, bytes, &st)
					out += fmt.Sprintf(" stream: %d", st)
				}
				want = append(want, out)
			}
		}
	}
	if units || missing != 0 {
		imports.WriteString("\tsxirruntime \"syntaxir.dev/sxir/pkg/runtime\"\n")
	}
	if anyStream {
		// Only a stream parse reads its input one byte at a time.
		imports.WriteString("\t\"testing/iotest\"\n")
	}
	write("main.go", `package main

import (
	"encoding/json"
	"fmt"
	"os"
	"strconv"
	"strings"
`+imports.String()+`)

var parsers = []func(string, bool) (any, error){
`+parsers.String()+`}

var recognizers = []func(string, bool) error{
`+recognizers.String()+`}

var viewers = []func(any) string{
`+viewers.String()+`}

var counters = []func(string, bool) string{
`+counters.String()+`}

func main() {
	var inputs [][][]byte
	data, _ := os.ReadFile(os.Args[1])
	json.Unmarshal(data, &inputs)
	for i, in := range inputs {
		for _, b := range in {
			s := string(b)
			for _, bytes := range []bool{false, true} {
				n, err := parsers[i](s, bytes)
				out := map[string]any{"node": n}
				if err != nil {
					out["err"] = err.Error()
				}
				b, _ := json.Marshal(out)
				fmt.Println(string(b) + " views: " + strconv.Quote(viewers[i](n)) + " recognize: " + strconv.Quote(fmt.Sprint(recognizers[i](s, bytes))) + counters[i](s, bytes))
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
	got = strings.Split(strings.TrimSuffix(string(out), "\n"), "\n")
	if len(got) != len(want) {
		t.Fatalf("got %d results, want %d\n%s", len(got), len(want), out)
	}
	return got, want
}

// GeneratedTypesCorpus generates the typed Go parser of each case and the same parser through the
// reference route of reference, and fails the test where their values or errors differ, or differ from
// the engine's (GeneratedTypesMismatches).
func GeneratedTypesCorpus(t *testing.T, goBin string, cases []Case, reference common.GenOptions, requiredTyped ...int) {
	t.Helper()
	for _, m := range GeneratedTypesMismatches(t, goBin, cases, reference, nil, requiredTyped...) {
		t.Error(m)
	}
}

// GeneratedTypesCorpusTyped is GeneratedTypesCorpus with the typed parser generated with the options
// typed, on top of the start rule and the types of the typed route, so that a focused test can check a
// setting off in the parser under test, not only in the reference route.
func GeneratedTypesCorpusTyped(t *testing.T, goBin string, cases []Case, typed, reference common.GenOptions, requiredTyped ...int) {
	t.Helper()
	for _, m := range generatedTypesMismatches(t, goBin, LibCopy(), cases, typed, reference, nil, nil, 0, requiredTyped...) {
		t.Error(m)
	}
}

// GeneratedTypesMismatchesTyped runs the comparisons of GeneratedTypesCorpusTyped and returns a description of
// each difference instead of failing on it, with the Go files of each typed parser changed with mutate when
// it is not nil.
func GeneratedTypesMismatchesTyped(t *testing.T, goBin string, cases []Case, typed, reference common.GenOptions, mutate func([]byte) []byte, requiredTyped ...int) []string {
	t.Helper()
	return generatedTypesMismatches(t, goBin, LibCopy(), cases, typed, reference, mutate, nil, 0, requiredTyped...)
}

// GeneratedTypesMismatchesTypedWithLib is GeneratedTypesMismatchesTyped, without a change of the parsers, with
// the parsers built against the copy of the library in the module directory lib (LibCopyWith).
func GeneratedTypesMismatchesTypedWithLib(t *testing.T, goBin, lib string, cases []Case, typed, reference common.GenOptions, requiredTyped ...int) []string {
	t.Helper()
	return generatedTypesMismatches(t, goBin, lib, cases, typed, reference, nil, nil, 0, requiredTyped...)
}

// GeneratedTypesMismatches runs the comparisons of GeneratedTypesCorpus and returns a description of each
// difference instead of failing on it. The Go files of each typed parser (not those of the reference
// route) are changed with mutate when it is not nil, so that a negative control can require some.
func GeneratedTypesMismatches(t *testing.T, goBin string, cases []Case, reference common.GenOptions, mutate func([]byte) []byte, requiredTyped ...int) []string {
	t.Helper()
	return GeneratedTypesMismatchesWithLib(t, goBin, LibCopy(), cases, reference, mutate, requiredTyped...)
}

// GeneratedTypesMismatchesWithLib is GeneratedTypesMismatches with the parsers built against the
// copy of the library in the module directory lib (LibCopyWith, LibRunHotSpan).
func GeneratedTypesMismatchesWithLib(t *testing.T, goBin, lib string, cases []Case, reference common.GenOptions, mutate func([]byte) []byte, requiredTyped ...int) []string {
	t.Helper()
	return generatedTypesMismatches(t, goBin, lib, cases, common.GenOptions{}, reference, mutate, nil, 0, requiredTyped...)
}

// GeneratedTypesReferenceMismatches is GeneratedTypesMismatches with the Go files of the parsers of the
// reference route, instead of those of the typed parsers, changed with mutateRef: a negative control of
// the conversions that only the reference route makes, which the comparison of the routes detects.
func GeneratedTypesReferenceMismatches(t *testing.T, goBin string, cases []Case, reference common.GenOptions, mutateRef func([]byte) []byte, requiredTyped ...int) []string {
	t.Helper()
	return generatedTypesMismatches(t, goBin, LibCopy(), cases, common.GenOptions{}, reference, nil, mutateRef, 0, requiredTyped...)
}

// GeneratedTypesInsertionMismatches is GeneratedTypesMismatches for parses with the limit of missing
// tokens missing (WithMissingTokens), which the typed parsers, those of the reference route and the
// engine all take.
func GeneratedTypesInsertionMismatches(t *testing.T, goBin string, cases []Case, reference common.GenOptions, missing int, requiredTyped ...int) []string {
	t.Helper()
	return generatedTypesMismatches(t, goBin, LibCopy(), cases, common.GenOptions{}, reference, nil, nil, missing, requiredTyped...)
}

// generatedTypesMismatches is GeneratedTypesMismatchesWithLib with the limit of missing tokens missing
// in every parse, the typed parsers generated with the options typedGen, and the parsers of the reference
// route changed with mutateRef when it is not nil.
func generatedTypesMismatches(t *testing.T, goBin, lib string, cases []Case, typedGen, reference common.GenOptions, mutate, mutateRef func([]byte) []byte, missing int, requiredTyped ...int) []string {
	t.Helper()
	var mismatches []string
	fail := func(format string, args ...any) { mismatches = append(mismatches, fmt.Sprintf(format, args...)) }
	dir := t.TempDir()
	write := func(name, content string) {
		path := filepath.Join(dir, name)
		os.MkdirAll(filepath.Dir(path), 0o755)
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("go.mod", GoModAt("codegentest", lib))
	var imports, parsers, converters strings.Builder
	var inputs [][]string
	var wantErr []string
	// wantValue holds the canonical form of the engine's value of each input, and accepted tells
	// which inputs the engine returns a value for, with or without errors; the canonical typed values of
	// those inputs must equal it.
	var wantValue []any
	var accepted []bool
	typedLib := 0
	// missingOpt is the option of the limit of missing tokens that every typed parse takes.
	missingOpt := ""
	if missing != 0 {
		missingOpt = fmt.Sprintf(", sxirruntime.WithMissingTokens(%d)", missing)
		imports.WriteString("\tsxirruntime \"syntaxir.dev/sxir/pkg/runtime\"\n")
	}
	for i, c := range cases {
		g, err := compiletest.Parse(c.Src)
		if err != nil {
			t.Fatalf("%s: %v", c.Name, err)
		}
		typedOpts := typedGen
		typedOpts.Start, typedOpts.Types, typedOpts.SourceInfo = "main", true, true
		code := GeneratePackage(t, dir, fmt.Sprintf("g%d", i), g, typedOpts)
		if mutate != nil {
			mutatePackage(t, filepath.Join(dir, fmt.Sprintf("g%d", i)), mutate)
		}
		if strings.Contains(code, "TParse(trules") {
			typedLib++
		}
		if c.Name == "OperatorsRule prefix-part cuts" && !strings.Contains(code, "TParse(trules") {
			fail("OperatorsRule prefix-part cuts: typed library is not exercised")
		}
		// The same through the reference route: Node conversion for the full
		// corpus, or a disabled optimization for focused differential tests.
		refOpts := reference
		refOpts.Start, refOpts.Types = "main", true
		refOpts.SourceInfo = true
		GeneratePackage(t, dir, fmt.Sprintf("c%d", i), g, refOpts)
		if mutateRef != nil {
			mutatePackage(t, filepath.Join(dir, fmt.Sprintf("c%d", i)), mutateRef)
		}
		fmt.Fprintf(&imports, "\tg%d \"codegentest/g%d\"\n\tc%d \"codegentest/c%d\"\n", i, i, i, i)
		fmt.Fprintf(&parsers, "\tfunc(s string, b bool) (any, error) { u := g%d.CodePoints; if b { u = g%d.Bytes }; return g%d.ParseValue(s, g%[3]d.WithUnit(u)%[4]s) },\n", i, i, i, missingOpt)
		fmt.Fprintf(&converters, "\tfunc(s string, b bool) (any, error) { u := c%d.CodePoints; if b { u = c%d.Bytes }; return c%d.ParseValue(s, c%[3]d.WithUnit(u)%[4]s) },\n", i, i, i, missingOpt)
		inputs = append(inputs, c.Inputs)
		prog := refProgram(t, c.Src, check.Options{SourceInfo: true})
		for _, in := range c.Inputs {
			n, err := prog(in, false, false, missing, nil)
			wantErr = append(wantErr, fmt.Sprint(err))
			accepted = append(accepted, n.IsValid())
			var val any
			if n.IsValid() {
				var err error
				if val, err = canonicalEngineValue(n); err != nil {
					t.Fatalf("%s: input %q: %v", c.Name, in, err)
				}
			}
			wantValue = append(wantValue, val)
		}
	}
	write("main.go", `package main

import (
	"encoding/json"
	"fmt"
	"os"
	"reflect"
	"strings"
	"sync"
`+imports.String()+`)

var parsers = []func(string, bool) (any, error){
`+parsers.String()+`}

var converters = []func(string, bool) (any, error){
`+converters.String()+`}

// typeName is the dynamic type of v without package qualifiers, also inside type arguments.
func typeName(v any) string {
	var out []byte
	word := 0 // where the current qualified name starts in out
	for _, c := range []byte(fmt.Sprintf("%T", v)) {
		switch {
		case c == '.':
			out = out[:word] // drop the package qualifier
		case c == '_' || c == '/' || '0' <= c && c <= '9' || 'a' <= c && c <= 'z' || 'A' <= c && c <= 'Z':
			out = append(out, c)
		default:
			out = append(out, c)
			word = len(out)
		}
	}
	return string(out)
}

`+CanonicalValueSource+`
func main() {
	var inputs [][][]byte
	data, _ := os.ReadFile(os.Args[1])
	json.Unmarshal(data, &inputs)
	for i, in := range inputs {
		for _, b := range in {
			s := string(b)
			for _, bytes := range []bool{false, true} {
				v, err := parsers[i](s, bytes)
				cv, cerr := converters[i](s, bytes)
				typed, _ := json.Marshal(map[string]any{"value": v, "err": fmt.Sprint(err)})
				conv, _ := json.Marshal(map[string]any{"value": cv, "err": fmt.Sprint(cerr)})
				if string(typed) != string(conv) || typeName(v) != typeName(cv) {
					fmt.Fprintf(os.Stderr, "MISMATCH %d %q (bytes: %v)\n typed %s %s\n conv  %s %s\n", i, s, bytes, typeName(v), typed, typeName(cv), conv)
				}
				if !bytes {
					b, _ := json.Marshal(map[string]any{"value": v, "canonical": canonicalValue(reflect.ValueOf(v)), "type": fmt.Sprintf("%T", v), "err": fmt.Sprint(err)})
					fmt.Println(string(b))
				}
			}
		}
	}
	// Parsers of the typed library are pooled: parsing concurrently gives the same results.
	var wg sync.WaitGroup
	for g := 0; g < 8; g++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i, in := range inputs {
				for _, b := range in {
					s := string(b)
					v, err := parsers[i](s, false)
					cv, cerr := converters[i](s, false)
					a, _ := json.Marshal(map[string]any{"value": v, "err": fmt.Sprint(err)})
					b, _ := json.Marshal(map[string]any{"value": cv, "err": fmt.Sprint(cerr)})
					if string(a) != string(b) {
						fmt.Fprintf(os.Stderr, "CONCURRENT MISMATCH %d %q\n", i, s)
					}
				}
			}
		}()
	}
	wg.Wait()
}
`)
	data, _ := json.Marshal(inputBytes(inputs))
	write("inputs.json", string(data))
	cmd := childexec.Command(goBin, "run", CorpusGCFlags, ".", "inputs.json")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), GoFlagsEnv, "GOTOOLCHAIN=local")
	var stderr strings.Builder
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("go run: %v\n%s", err, stderr.String())
	}
	for _, m := range strings.SplitAfter(stderr.String(), "\n") {
		if m != "" {
			fail("the typed library differs from the reference route: %s", m)
		}
	}
	minimum := 5
	if len(requiredTyped) != 0 {
		minimum = requiredTyped[0]
	}
	if typedLib < minimum {
		fail("only %d of %d grammars use the typed library", typedLib, len(cases))
	}
	t.Logf("%d of %d grammars use the typed library", typedLib, len(cases))
	lines := strings.Split(strings.TrimSuffix(string(out), "\n"), "\n")
	if len(lines) != len(wantErr) {
		t.Fatalf("got %d results, want %d\n%s", len(lines), len(wantErr), out)
	}
	var got []struct {
		Value json.RawMessage
		Type  string
		Err   string
	}
	for _, l := range lines {
		var r struct {
			Value json.RawMessage
			Type  string
			Err   string
		}
		if err := json.Unmarshal([]byte(l), &r); err != nil {
			t.Fatalf("%v: %s", err, l)
		}
		got = append(got, r)
	}
	canonical := make([]json.RawMessage, len(lines))
	for i, l := range lines {
		var r struct{ Canonical json.RawMessage }
		if err := json.Unmarshal([]byte(l), &r); err != nil {
			t.Fatalf("%v: %s", err, l)
		}
		canonical[i] = r.Canonical
	}
	k := 0
	for _, c := range cases {
		zeros := FieldZerosOf(t, c)
		for _, in := range c.Inputs {
			if got[k].Err != wantErr[k] {
				fail("%s: input %q: error %s, want %s", c.Name, in, got[k].Err, wantErr[k])
			}
			if accepted[k] {
				if err := CanonicalTypedMatches(canonical[k], wantValue[k], zeros); err != nil {
					fail("%s: input %q: typed value %s: %v", c.Name, in, got[k].Value, err)
				}
			}
			if want, ok := aliasTypedGoldens[c.Name]; ok && in == "éé" && string(got[k].Value) != want {
				fail("%s: typed alias value is %s, want %s", c.Name, got[k].Value, want)
			}
			k++
		}
	}
	if cases[len(cases)-1].Name != "typed" {
		return mismatches
	}
	typed := got[len(got)-3:]
	for i, want := range []string{
		`{"Value":[` +
			`{"Start":0,"End":9,"Fn":{"Start":0,"End":1,"Text":"f"},"Args":[{"Start":2,"End":3,"Text":"1"},{"Start":4,"End":5,"Text":"x"}],"Span_":{"Value":"!","Start":6,"End":7},"N":2,"Opt":{"Value":"?","Start":7,"End":8},"Rows":[[]],"Ok":true},` +
			`{"Value":[{"Value":"[","Start":9,"End":10},{"Start":10,"End":11,"Text":"3"},{"Value":"]","Start":11,"End":12},{"Value":";","Start":12,"End":13}],"Start":9,"End":13},` +
			`{"Start":13,"End":15,"Text":"zz"}],"Type":"[]types.Node","Err":"<nil>"}`,
		`{"Value":[` +
			`{"Start":0,"End":1,"Text":"f"},` +
			`{"Start":1,"End":6,"Message":"1:2: syntax error: expected \"[\", [0-9], [a-z]"},` +
			`{"Start":6,"End":7,"Text":"g"},` +
			`{"Start":7,"End":10,"Message":"1:8: syntax error: expected \"[\", [0-9], [a-z]"}],"Type":"[]types.Node","Err":"1:2: syntax error: expected \"[\", [0-9], [a-z]\n1:8: syntax error: expected \"[\", [0-9], [a-z]"}`,
		`{"Value":[{"Start":0,"End":5,"Fn":{"Start":0,"End":1,"Text":"f"},"Args":[{"Start":2,"End":3,"Text":"a"}],"Span_":{"Value":"","Start":4,"End":4},"N":1,"Opt":null,"Rows":[[]],"Ok":true}],"Type":"[]types.Node","Err":"<nil>"}`,
	} {
		var b strings.Builder
		enc := json.NewEncoder(&b)
		enc.SetEscapeHTML(false)
		enc.Encode(typed[i])
		want = strings.ReplaceAll(want, "g37", fmt.Sprintf("g%d", len(cases)-1))
		if got := strings.TrimSuffix(b.String(), "\n"); got != want {
			fail("typed %q:\n got %s\nwant %s", cases[len(cases)-1].Inputs[i], got, want)
		}
	}
	return mismatches
}

// canonicalEngineValue returns the canonical form of the engine's value n (CanonicalEngine), from
// its JSON.
func canonicalEngineValue(n value.Node) (any, error) {
	b, err := json.Marshal(n)
	if err != nil {
		return nil, err
	}
	var engineJSON any
	if err := json.Unmarshal(b, &engineJSON); err != nil {
		return nil, err
	}
	val, err := CanonicalEngine(engineJSON)
	if err != nil {
		return nil, fmt.Errorf("engine value: %v", err)
	}
	return val, nil
}

// mutatePackage changes every Go file under dir with mutate.
func mutatePackage(t *testing.T, dir string, mutate func([]byte) []byte) {
	t.Helper()
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") {
			return err
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		return os.WriteFile(path, mutate(data), 0o644)
	})
	if err != nil {
		t.Fatal(err)
	}
}

// inputBytes returns inputs as byte slices, which JSON carries exactly (as base64); JSON
// strings would replace invalid UTF-8 with U+FFFD.
func inputBytes(inputs [][]string) [][][]byte {
	out := make([][][]byte, len(inputs))
	for i, in := range inputs {
		for _, s := range in {
			out[i] = append(out[i], []byte(s))
		}
	}
	return out
}

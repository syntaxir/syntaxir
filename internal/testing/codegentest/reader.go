package codegentest

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/testing/childexec"
	"syntaxir.dev/sxir/internal/testing/compiletest"
)

// ReaderTextCase is a grammar that takes texts and positions of characters of every width, of
// invalid UTF-8 and across lines, and inputs of ASCII, two-, three- and four-byte characters, lone
// continuation bytes, truncated and overlong sequences and surrogates, an input that fails at its
// end and one longer than the blocks of the reads, so that the values and errors of a reader parse
// compare the conversions of the reader's input with those of a string's.
func ReaderTextCase() Case {
	return Case{
		Name: "texts and positions",
		Src: `type Item = { Text string; At int; Len int }
rule main = items:item* $$ => $items
rule item Item = w:word sep => Item{Text: text($w), At: $w.Start, Len: len($w)}
rule word = (!sep .)+
rule sep = "," / "\n" / &$$`,
		Inputs: []string{
			"", "a,bc\nd", "é,日本\n𝄞x,y", "a\x80b,\xe6\x97,\xc0\xaf\n\xed\xa0\x80z", "a,,b", strings.Repeat("ab,é\n", 2000),
		},
	}
}

// GeneratedReaderMismatches generates the typed Go parser of each case and returns where a reader
// entry point (ParseReader, RecognizeReader, ParseValueReader and their ReaderAt forms) differs from
// the entry point of strings for an input: in the result, the error or the compute units, in either
// unit, whatever the sizes of the reads of the reader (the whole input, one byte, half of what is
// asked, chunks of three bytes) or as a source with a size.
func GeneratedReaderMismatches(t *testing.T, goBin string, cases []Case) []string {
	t.Helper()
	return GeneratedReaderMismatchesOpt(t, goBin, cases, nil)
}

// GeneratedReaderMismatchesOpt is GeneratedReaderMismatches for parsers generated with the settings opt.
func GeneratedReaderMismatchesOpt(t *testing.T, goBin string, cases []Case, opt map[string]int) []string {
	t.Helper()
	dir := t.TempDir()
	write := func(name, content string) {
		path := filepath.Join(dir, name)
		os.MkdirAll(filepath.Dir(path), 0o755)
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("go.mod", GoMod("codegentest"))
	var imports, checks strings.Builder
	var inputs [][]string
	for i, c := range cases {
		g, err := compiletest.Parse(c.Src)
		if err != nil {
			t.Fatalf("%s: %v", c.Name, err)
		}
		GeneratePackage(t, dir, fmt.Sprintf("g%d", i), g, common.GenOptions{Start: "main", Types: true, Recognize: true, Opt: opt})
		fmt.Fprintf(&imports, "\tg%d \"codegentest/g%d\"\n", i, i)
		fmt.Fprintf(&checks, readerCheckSource, i)
		inputs = append(inputs, c.Inputs)
	}
	write("main.go", `package main

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"
	"testing/iotest"

	sxirruntime "syntaxir.dev/sxir/pkg/runtime"
`+imports.String()+`)

`+readerMainSource+`
var checks = []func(s string, bytes bool){
`+checks.String()+`}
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
	var mismatches []string
	for _, l := range strings.Split(strings.TrimSuffix(string(out), "\n"), "\n") {
		if l == "" {
			continue
		}
		var k int
		var rest string
		if _, err := fmt.Sscanf(l, "%d", &k); err != nil || k < 0 || k >= len(cases) {
			t.Fatalf("unexpected output: %s", l)
		}
		_, rest, _ = strings.Cut(l, " ")
		mismatches = append(mismatches, cases[k].Name+": "+rest)
	}
	return mismatches
}

// readerMainSource is the part of the program of GeneratedReaderMismatches that does not depend on
// the cases: the shapes of the reads and the comparison. Each check prints a line for each entry point
// that differs, which starts with the index of the case.
const readerMainSource = `// chunkReader returns its input in reads of at most three bytes.
type chunkReader struct{ s string }

func (r *chunkReader) Read(b []byte) (int, error) {
	if r.s == "" {
		return 0, io.EOF
	}
	n := copy(b[:min(len(b), 3)], r.s)
	r.s = r.s[n:]
	return n, nil
}

// shapes are the readers of chunks of an input; a nil reader stands for a source with a size.
var shapes = []struct {
	name string
	r    func(s string) io.Reader
}{
	{"whole", func(s string) io.Reader { return strings.NewReader(s) }},
	{"bytes", func(s string) io.Reader { return iotest.OneByteReader(strings.NewReader(s)) }},
	{"half", func(s string) io.Reader { return iotest.HalfReader(strings.NewReader(s)) }},
	{"chunks of 3", func(s string) io.Reader { return &chunkReader{s} }},
	{"at", nil},
}

// render is a result with its units, as the comparison sees it.
func render(v any, err error, units uint64) string {
	b, _ := json.Marshal(v)
	return fmt.Sprintf("%T %s err %v units %d", v, b, err, units)
}

func compare(i int, entry, s string, bytes bool, shape, got, want string) {
	if got != want {
		fmt.Printf("%d %s of %q (bytes %v) read as %s: %s, the string gives %s\n", i, entry, s, bytes, shape, got, want)
	}
}

func main() {
	var inputs [][][]byte
	data, _ := os.ReadFile(os.Args[1])
	json.Unmarshal(data, &inputs)
	for i, in := range inputs {
		for _, b := range in {
			for _, bytes := range []bool{false, true} {
				checks[i](string(b), bytes)
			}
		}
	}
}
`

// readerCheckSource is the check of the case %[1]d of GeneratedReaderMismatches.
const readerCheckSource = `	func(s string, bytes bool) {
		i := %[1]d
		u := g%[1]d.CodePoints
		if bytes {
			u = g%[1]d.Bytes
		}
		// fresh returns the option that reports the units of a parse, after it resets them, so that a
		// parse that reports none shows.
		var units uint64
		report := sxirruntime.WithComputeReport(&units)
		fresh := func() sxirruntime.ParseOption { units = ^uint64(0); return report }
		n, err := g%[1]d.Parse(s, g%[1]d.WithUnit(u), fresh())
		parse := render(n, err, units)
		err = g%[1]d.Recognize(s, g%[1]d.WithUnit(u), fresh())
		recognize := render(nil, err, units)
		v, err := g%[1]d.ParseValue(s, g%[1]d.WithUnit(u), fresh())
		value := render(v, err, units)
		for _, sh := range shapes {
			if sh.r == nil {
				at := func() *strings.Reader { return strings.NewReader(s) }
				n, err := g%[1]d.ParseReaderAt(at(), int64(len(s)), g%[1]d.WithUnit(u), fresh())
				compare(i, "ParseReaderAt", s, bytes, sh.name, render(n, err, units), parse)
				err = g%[1]d.RecognizeReaderAt(at(), int64(len(s)), g%[1]d.WithUnit(u), fresh())
				compare(i, "RecognizeReaderAt", s, bytes, sh.name, render(nil, err, units), recognize)
				v, err := g%[1]d.ParseValueReaderAt(at(), int64(len(s)), g%[1]d.WithUnit(u), fresh())
				compare(i, "ParseValueReaderAt", s, bytes, sh.name, render(v, err, units), value)
				continue
			}
			n, err := g%[1]d.ParseReader(sh.r(s), g%[1]d.WithUnit(u), fresh())
			compare(i, "ParseReader", s, bytes, sh.name, render(n, err, units), parse)
			err = g%[1]d.RecognizeReader(sh.r(s), g%[1]d.WithUnit(u), fresh())
			compare(i, "RecognizeReader", s, bytes, sh.name, render(nil, err, units), recognize)
			v, err := g%[1]d.ParseValueReader(sh.r(s), g%[1]d.WithUnit(u), fresh())
			compare(i, "ParseValueReader", s, bytes, sh.name, render(v, err, units), value)
		}
	},
`

// ReaderEndCases returns the cases of the parses that their input ends, by an error of the reader or by
// the Input limit, whose compute limit decides first: streams that demand their input in calls of
// rules, literals, sequences of classes, scans, lookaheads and characters of several bytes. The last
// matches parts without values, whose classes the typed parsers match in one call. Every input is a
// sentence. No alternative of a choice calls a rule or skips trivia before its first terminal.
func ReaderEndCases() []Case {
	return []Case{
		{Name: "calls", Src: "rule main = items:item* #stream $$\nrule item = one two\nrule one = \"a\"\nrule two = \"b\"\n", Inputs: []string{"ababab"}},
		{Name: "scans and literals", Src: "rule main = items:item* #stream $$\nrule item = [a-z]+ \";\" / [0-9] [0-9] [a-z] \"é\" / &\"=\" \"==\"\n", Inputs: []string{"abc;12xé=="}},
		{Name: "classes without values", Src: "rule main = items:item* #stream $$\nrule item = -([xyz] [0-9] [0-9] [a-z] \";\") / &([0-9] [0-9]) [0-9]+ / .\n", Inputs: []string{"x12a;12ab3é"}},
	}
}

// GuardDemandCases returns streams whose choices have alternatives that a guard skips past units which
// their evaluation counts before its first terminal: the calls and the characters of trivia, and the
// calls of a rule that several alternatives use.
func GuardDemandCases() []Case {
	return []Case{
		{Name: "trivia", Src: "rule main = items:item* #stream $$\nrule item = -(ws \"a\" / ws \"b\")\nrule ws = [ ]*\n", Inputs: []string{"  b a"}},
		{Name: "calls", Src: "rule main = items:item* #stream $$\nrule item = one \"x\" / one \"y\" / \"b\"\nrule one = \"a\"\n", Inputs: []string{"bayb"}},
	}
}

// NoGuards are the optimizations that skip alternatives. A parser without them evaluates every
// alternative, so its demands are those of the plain evaluation.
var NoGuards = []string{"dispatch", "guards", "trivia-guards"}

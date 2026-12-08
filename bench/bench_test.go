package bench

import (
	"encoding/csv"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"go/parser"
	"io"
	"os"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"

	"syntaxir.dev/sxir/internal/bench/inputs"
	gcalc "syntaxir.dev/sxir/internal/bench/parsers/calc"
	gcalclr "syntaxir.dev/sxir/internal/bench/parsers/calclr"
	gcsv "syntaxir.dev/sxir/internal/bench/parsers/csv"
	gcsvdoc "syntaxir.dev/sxir/internal/bench/parsers/csvdoc"
	gcsvstream "syntaxir.dev/sxir/internal/bench/parsers/csvstream"
	gjson "syntaxir.dev/sxir/internal/bench/parsers/json"
	gminilang "syntaxir.dev/sxir/internal/bench/parsers/minilang"
	gminilangdoc "syntaxir.dev/sxir/internal/bench/parsers/minilangdoc"
	gminilangtdoc "syntaxir.dev/sxir/internal/bench/parsers/minilangtdoc"
	goutline "syntaxir.dev/sxir/internal/bench/parsers/outline"
	gxml "syntaxir.dev/sxir/internal/bench/parsers/xml"
	"syntaxir.dev/sxir/internal/runtime/engine"
	"syntaxir.dev/sxir/internal/testing/enginetest"
	sxirruntime "syntaxir.dev/sxir/pkg/runtime"
	sxirinput "syntaxir.dev/sxir/pkg/runtime/input"
	"syntaxir.dev/sxir/pkg/runtime/value"
)

// workload is the grammar and input of one benchmark.
type workload struct {
	name    string
	grammar string                 // path of a grammar in examples/
	input   func(scale int) string // input of 1/scale of the full size (benchmarks use 1)
	// gen parses with the generated parser (in byte positions if bytes is set), and rec recognizes
	// with it under the options.
	gen func(input string, bytes bool) error
	rec func(input string, opts ...sxirruntime.ParseOption) error
	// tree parses with the generated parser under the options.
	tree func(input string, opts ...sxirruntime.ParseOption) (*value.Node, error)
	// ast parses into typed values with the generated parser's ParseValue (nil if not generated).
	ast func(input string) error
	// std is the standard library parser to compare with (nil if there is none).
	std     func(input string) error
	stdName string
	// partial treats a parse that recovered from errors as successful when it returns a tree.
	partial bool
}

func genErr[N any](_ N, err error) error { return err }

// run parses with the generated parser under the options and reports whether it returned a tree.
func (w *workload) run(input string, opts ...sxirruntime.ParseOption) (bool, error) {
	n, err := w.tree(input, opts...)
	return n != nil, err
}

var workloads = []workload{
	{
		name: "JSON", grammar: "../testdata/grammars/json/json.sxir", input: func(k int) string { return inputs.JSONInput(256 << 10 / k) },
		gen: func(s string, b bool) error {
			if b {
				return genErr(gjson.Parse(s, gjson.WithUnit(gjson.Bytes)))
			}
			return genErr(gjson.Parse(s))
		},
		tree:    func(s string, o ...sxirruntime.ParseOption) (*value.Node, error) { return gjson.Parse(s, o...) },
		rec:     func(s string, o ...sxirruntime.ParseOption) error { return gjson.Recognize(s, o...) },
		ast:     func(s string) error { return genErr(gjson.ParseValue(s)) },
		stdName: "encoding_json", std: func(s string) error {
			var v any
			return json.Unmarshal([]byte(s), &v)
		},
	},
	{
		// JSON_CJK is JSON whose string values are Japanese text: mostly multi-byte characters.
		name: "JSON_CJK", grammar: "../testdata/grammars/json/json.sxir", input: func(k int) string { return inputs.JSONCJKInput(256 << 10 / k) },
		gen: func(s string, b bool) error {
			if b {
				return genErr(gjson.Parse(s, gjson.WithUnit(gjson.Bytes)))
			}
			return genErr(gjson.Parse(s))
		},
		tree:    func(s string, o ...sxirruntime.ParseOption) (*value.Node, error) { return gjson.Parse(s, o...) },
		rec:     func(s string, o ...sxirruntime.ParseOption) error { return gjson.Recognize(s, o...) },
		ast:     func(s string) error { return genErr(gjson.ParseValue(s)) },
		stdName: "encoding_json", std: func(s string) error {
			var v any
			return json.Unmarshal([]byte(s), &v)
		},
	},
	{
		name: "CSV", grammar: "../testdata/grammars/csv/csv.sxir", input: func(k int) string { return inputs.CSVInput(5000 / k) },
		gen: func(s string, b bool) error {
			if b {
				return genErr(gcsv.Parse(s, gcsv.WithUnit(gcsv.Bytes)))
			}
			return genErr(gcsv.Parse(s))
		},
		tree:    func(s string, o ...sxirruntime.ParseOption) (*value.Node, error) { return gcsv.Parse(s, o...) },
		rec:     func(s string, o ...sxirruntime.ParseOption) error { return gcsv.Recognize(s, o...) },
		ast:     func(s string) error { return genErr(gcsv.ParseValue(s)) },
		stdName: "encoding_csv", std: func(s string) error {
			r := csv.NewReader(strings.NewReader(s))
			r.FieldsPerRecord = -1
			_, err := r.ReadAll()
			return err
		},
	},
	{
		name: "XML", grammar: "../testdata/grammars/xml/xml.sxir", input: func(k int) string { return inputs.XMLInput(256 << 10 / k) },
		gen: func(s string, b bool) error {
			if b {
				return genErr(gxml.Parse(s, gxml.WithUnit(gxml.Bytes)))
			}
			return genErr(gxml.Parse(s))
		},
		tree:    func(s string, o ...sxirruntime.ParseOption) (*value.Node, error) { return gxml.Parse(s, o...) },
		rec:     func(s string, o ...sxirruntime.ParseOption) error { return gxml.Recognize(s, o...) },
		ast:     func(s string) error { return genErr(gxml.ParseValue(s)) },
		stdName: "encoding_xml", std: func(s string) error {
			d := xml.NewDecoder(strings.NewReader(s))
			for {
				if _, err := d.Token(); err == io.EOF {
					return nil
				} else if err != nil {
					return err
				}
			}
		},
	},
	{
		name: "Arith_OperatorsRule", grammar: "../examples/calculator/calc.sxir", input: func(k int) string { return inputs.ArithInput(20000 / k) },
		gen: func(s string, b bool) error {
			if b {
				return genErr(gcalc.Parse(s, gcalc.WithUnit(gcalc.Bytes)))
			}
			return genErr(gcalc.Parse(s))
		},
		tree:    func(s string, o ...sxirruntime.ParseOption) (*value.Node, error) { return gcalc.Parse(s, o...) },
		rec:     func(s string, o ...sxirruntime.ParseOption) error { return gcalc.Recognize(s, o...) },
		ast:     func(s string) error { return genErr(gcalc.ParseValue(s)) },
		stdName: "go_parser", std: func(s string) error { return genErr(parser.ParseExpr(s)) },
	},
	{
		name: "Arith_LeftRec", grammar: "../examples/calculator/calc_lr.sxir", input: func(k int) string { return inputs.ArithInput(20000 / k) },
		gen: func(s string, b bool) error {
			if b {
				return genErr(gcalclr.Parse(s, gcalclr.WithUnit(gcalclr.Bytes)))
			}
			return genErr(gcalclr.Parse(s))
		},
		tree:    func(s string, o ...sxirruntime.ParseOption) (*value.Node, error) { return gcalclr.Parse(s, o...) },
		rec:     func(s string, o ...sxirruntime.ParseOption) error { return gcalclr.Recognize(s, o...) },
		ast:     func(s string) error { return genErr(gcalclr.ParseValue(s)) },
		stdName: "go_parser", std: func(s string) error { return genErr(parser.ParseExpr(s)) },
	},
	{
		name: "Minilang", grammar: "../examples/minilang/minilang.sxir", input: func(k int) string { return inputs.MinilangInput(300/k, 0) },
		gen: func(s string, b bool) error {
			if b {
				return genErr(gminilang.Parse(s, gminilang.WithUnit(gminilang.Bytes)))
			}
			return genErr(gminilang.Parse(s))
		},
		tree: func(s string, o ...sxirruntime.ParseOption) (*value.Node, error) { return gminilang.Parse(s, o...) },
		rec:  func(s string, o ...sxirruntime.ParseOption) error { return gminilang.Recognize(s, o...) },
		ast:  func(s string) error { return genErr(gminilang.ParseValue(s)) },
	},
	{
		name: "Recovery", grammar: "../examples/minilang/minilang.sxir", input: func(k int) string { return inputs.MinilangInput(300/k, 7) },
		partial: true,
		gen: func(s string, b bool) error {
			u := gminilang.CodePoints
			if b {
				u = gminilang.Bytes
			}
			if n, _ := gminilang.Parse(s, gminilang.WithUnit(u)); n == nil {
				return io.ErrUnexpectedEOF
			}
			return nil
		},
		tree: func(s string, o ...sxirruntime.ParseOption) (*value.Node, error) { return gminilang.Parse(s, o...) },
		rec:  func(s string, o ...sxirruntime.ParseOption) error { return gminilang.Recognize(s, o...) },
		ast: func(s string) error {
			if v, _ := gminilang.ParseValue(s); v == nil {
				return io.ErrUnexpectedEOF
			}
			return nil
		},
	},
	{
		name: "Outline", grammar: "../examples/outline/outline.sxir", input: func(k int) string { return inputs.OutlineInput(5000 / k) },
		gen: func(s string, b bool) error {
			if b {
				return genErr(goutline.Parse(s, goutline.WithUnit(goutline.Bytes)))
			}
			return genErr(goutline.Parse(s))
		},
		tree: func(s string, o ...sxirruntime.ParseOption) (*value.Node, error) { return goutline.Parse(s, o...) },
		rec:  func(s string, o ...sxirruntime.ParseOption) error { return goutline.Recognize(s, o...) },
		ast:  func(s string) error { return genErr(goutline.ParseValue(s)) },
	},
}

var backends = []struct {
	name string
	b    engine.Backend
}{
	{"closure", engine.Closure},
	{"bytecode", engine.Bytecode},
	{"iterative", engine.BytecodeIterative},
}

var units = []struct {
	name string
	u    sxirinput.PositionUnit
}{
	{"codepoints", sxirinput.CodePoints},
	{"bytes", sxirinput.Bytes},
}

func load(tb testing.TB, path string) *engine.Parser {
	tb.Helper()
	src, err := os.ReadFile(path)
	if err != nil {
		tb.Fatal(err)
	}
	p, err := enginetest.CompileSource(string(src), "main")
	if err != nil {
		tb.Fatal(err)
	}
	return p
}

func parseOK(p *engine.Parser, w *workload, input string, opts ...engine.ParseOption) error {
	n, err := p.Parse(input, opts...)
	if w.partial && n != nil {
		return nil
	}
	return err
}

// TestWorkloads checks that every input parses on every backend and that the SyntaxIR backends agree.
func TestWorkloads(t *testing.T) {
	for i := range workloads {
		w := &workloads[i]
		t.Run(w.name, func(t *testing.T) {
			p := load(t, w.grammar)
			input := w.input(10)
			var want string
			for _, be := range backends {
				for _, u := range units {
					n, err := p.Parse(input, engine.WithBackend(be.b), engine.WithUnit(u.u))
					if err != nil && !(w.partial && n != nil) {
						t.Fatalf("%s/%s: %v", be.name, u.name, err)
					}
					if u.u == sxirinput.Bytes {
						continue
					}
					got, _ := json.Marshal(n)
					if want == "" {
						want = string(got)
					} else if string(got) != want {
						t.Errorf("%s: result differs from closure", be.name)
					}
				}
			}
			for _, b := range []bool{false, true} {
				if err := w.gen(input, b); err != nil {
					t.Errorf("generated (bytes %v): %v", b, err)
				}
			}
			if w.ast != nil {
				if err := w.ast(input); err != nil {
					t.Errorf("generated ParseValue: %v", err)
				}
			}
			if w.std != nil {
				if err := w.std(input); err != nil {
					t.Errorf("%s: %v", w.stdName, err)
				}
			}
			if w.partial {
				if _, err := p.Parse(input); err == nil {
					t.Error("expected recovered errors")
				}
			}
		})
	}
}

// TestGeneratedDocumentAndStream checks, on reduced inputs, that the generated Document parsers of
// BenchmarkIncremental and BenchmarkIncrementalLong return the tree of a fresh parse after each edit,
// and that the generated stream parser of BenchmarkStream emits the records of the engine's stream.
func TestGeneratedDocumentAndStream(t *testing.T) {
	type document interface {
		Edit(start, end int, text string) error
		Parse(...sxirruntime.ParseOption) (*value.Node, error)
	}
	check := func(t *testing.T, input, marker string, newDoc func(string) (document, error), parse func(string, ...sxirruntime.ParseOption) (*value.Node, error)) {
		at := utf8.RuneCountInString(input[:strings.Index(input, marker)+len(marker)])
		doc, err := newDoc(input)
		if err != nil {
			t.Fatal(err)
		}
		text := []rune(input)
		same := func(step string) {
			t.Helper()
			got, err := doc.Parse()
			if err != nil {
				t.Fatalf("%s: %v", step, err)
			}
			want, err := parse(string(text))
			if err != nil {
				t.Fatalf("%s: fresh parse: %v", step, err)
			}
			g, _ := json.Marshal(got)
			w, _ := json.Marshal(want)
			if string(g) != string(w) {
				t.Errorf("%s: Document tree differs from a fresh parse", step)
			}
		}
		same("initial parse")
		for i, e := range []struct {
			start, end int
			text       string
		}{{at, at, "z"}, {at, at + 1, ""}, {at, at, "zz"}} {
			if err := doc.Edit(e.start, e.end, e.text); err != nil {
				t.Fatal(err)
			}
			text = append(text[:e.start:e.start], append([]rune(e.text), text[e.end:]...)...)
			same(fmt.Sprintf("edit %d", i))
		}
	}
	t.Run("Incremental", func(t *testing.T) {
		check(t, inputs.MinilangInput(30, 0), "fn f15(",
			func(s string) (document, error) { return gminilangdoc.NewDocument(s) }, gminilang.Parse)
	})
	t.Run("IncrementalLong", func(t *testing.T) {
		check(t, inputs.CSVInput(500), "\n250,",
			func(s string) (document, error) { return gcsvdoc.NewDocument(s) }, gcsv.Parse)
	})
	t.Run("Stream", func(t *testing.T) {
		input := inputs.CSVInput(500)
		p := load(t, "../testdata/grammars/csv/csv.sxir")
		var want, got []string
		if err := p.ParseStream(strings.NewReader(input), func(n *value.Node) error {
			b, err := json.Marshal(n)
			want = append(want, string(b))
			return err
		}); err != nil {
			t.Fatal(err)
		}
		if err := gcsvstream.ParseStream(strings.NewReader(input), func(n *gcsvstream.Node) error {
			b, err := json.Marshal(n)
			got = append(got, string(b))
			return err
		}); err != nil {
			t.Fatal(err)
		}
		if len(got) != 501 || !slices.Equal(got, want) {
			t.Errorf("generated stream emits %d records, engine %d; equal %v", len(got), len(want), slices.Equal(got, want))
		}
	})
}

// BenchmarkParse parses each workload with every SyntaxIR backend (closure, recursive and iterative bytecode,
// generated Go) in both position units, and with the standard library parser where one exists.
func BenchmarkParse(b *testing.B) {
	for i := range workloads {
		w := &workloads[i]
		b.Run(w.name, func(b *testing.B) {
			p := load(b, w.grammar)
			input := w.input(1)
			for _, be := range backends {
				for _, u := range units {
					b.Run(be.name+"/"+u.name, func(b *testing.B) {
						b.SetBytes(int64(len(input)))
						b.ReportAllocs()
						for b.Loop() {
							if err := parseOK(p, w, input, engine.WithBackend(be.b), engine.WithUnit(u.u)); err != nil {
								b.Fatal(err)
							}
						}
					})
				}
			}
			for _, u := range units {
				b.Run("generated/"+u.name, func(b *testing.B) {
					b.SetBytes(int64(len(input)))
					b.ReportAllocs()
					for b.Loop() {
						if err := w.gen(input, u.u == sxirinput.Bytes); err != nil {
							b.Fatal(err)
						}
					}
				})
			}
			if w.ast != nil {
				b.Run("generated_ast", func(b *testing.B) {
					b.SetBytes(int64(len(input)))
					b.ReportAllocs()
					for b.Loop() {
						if err := w.ast(input); err != nil {
							b.Fatal(err)
						}
					}
				})
			}
			if w.std != nil {
				b.Run(w.stdName, func(b *testing.B) {
					b.SetBytes(int64(len(input)))
					b.ReportAllocs()
					for b.Loop() {
						if err := w.std(input); err != nil {
							b.Fatal(err)
						}
					}
				})
			}
		})
	}
}

// walkSink keeps the positions that BenchmarkWalk reads, so that the reads stay.
var walkSink int

// readPositions returns the sum of the start and end of n and of every node below it, reached as
// value.Walk reaches them (elements, then fields, nested []any included) but without its
// bookkeeping, so that the reads of the positions dominate.
func readPositions(n *value.Node) int {
	if n == nil {
		return 0
	}
	sum := n.Start() + n.End()
	for i, k := 0, n.Len(); i < k; i++ {
		sum += readPositions(n.Elem(i))
	}
	for _, v := range n.Fields() {
		sum += readFieldPositions(v)
	}
	return sum
}

// readFieldPositions is readPositions over the value of a field.
func readFieldPositions(v any) int {
	switch v := v.(type) {
	case *value.Node:
		return readPositions(v)
	case []any:
		sum := 0
		for _, x := range v {
			sum += readFieldPositions(x)
		}
		return sum
	}
	return 0
}

// BenchmarkWalk walks the tree of each workload, parsed once by the closure engine and once by the
// generated Go parser, and reads the start and end of every node it reaches: the cost of reading
// positions from a result, apart from building it. The rows closure and generated walk with
// value.Walk, as a program would; the rows closure-direct and generated-direct recurse over the
// elements and fields themselves, so that the reads of the positions take most of the time.
func BenchmarkWalk(b *testing.B) {
	for i := range workloads {
		w := &workloads[i]
		b.Run(w.name, func(b *testing.B) {
			input := w.input(1)
			p := load(b, w.grammar)
			closure, err := p.Parse(input, engine.WithBackend(engine.Closure))
			if closure == nil {
				b.Fatal(err)
			}
			generated, err := w.tree(input)
			if generated == nil {
				b.Fatal(err)
			}
			for _, t := range []struct {
				name string
				root *value.Node
			}{{"closure", closure}, {"generated", generated}} {
				b.Run(t.name, func(b *testing.B) {
					b.ReportAllocs()
					for b.Loop() {
						sum := 0
						if err := value.Walk(t.root, func(v value.WalkVisit) (value.WalkAction, error) {
							if v.Node != nil {
								sum += v.Node.Start() + v.Node.End()
							}
							return value.WalkContinue, nil
						}); err != nil {
							b.Fatal(err)
						}
						walkSink += sum
					}
				})
			}
			for _, t := range []struct {
				name string
				root *value.Node
			}{{"closure-direct", closure}, {"generated-direct", generated}} {
				b.Run(t.name, func(b *testing.B) {
					b.ReportAllocs()
					for b.Loop() {
						walkSink += readPositions(t.root)
					}
				})
			}
		})
	}
}

// BenchmarkRecognize measures recognition without a tree (RecognizeOnly) and compares it with the standard
// library validator that also builds nothing (json.Valid) where one exists.
func BenchmarkRecognize(b *testing.B) {
	for i := range workloads {
		w := &workloads[i]
		b.Run(w.name, func(b *testing.B) {
			p := load(b, w.grammar)
			input := w.input(1)
			for _, be := range backends {
				b.Run(be.name, func(b *testing.B) {
					b.SetBytes(int64(len(input)))
					b.ReportAllocs()
					for b.Loop() {
						if _, err := p.Parse(input, engine.WithBackend(be.b), engine.WithRecognize()); err != nil && !w.partial {
							b.Fatal(err)
						}
					}
				})
			}
			b.Run("generated", func(b *testing.B) {
				b.SetBytes(int64(len(input)))
				b.ReportAllocs()
				for b.Loop() {
					if err := w.rec(input); err != nil && !w.partial {
						b.Fatal(err)
					}
				}
			})
			if w.name == "JSON" {
				b.Run("json_Valid", func(b *testing.B) {
					b.SetBytes(int64(len(input)))
					b.ReportAllocs()
					data := []byte(input)
					for b.Loop() {
						if !json.Valid(data) {
							b.Fatal("invalid")
						}
					}
				})
			}
		})
	}
}

// documentEdits repeats a one-character edit at a followed by a parse: it adds a character, then
// removes it, keeping the text size stable.
func documentEdits(b *testing.B, at int, edit func(start, end int, text string) error, parse func() error) {
	b.Helper()
	if err := parse(); err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	i := 0
	for b.Loop() {
		var err error
		if i%2 == 0 {
			err = edit(at, at, "z")
		} else {
			err = edit(at, at+1, "")
		}
		i++
		if err != nil {
			b.Fatal(err)
		}
		if err := parse(); err != nil {
			b.Fatal(err)
		}
	}
}

// BenchmarkIncremental repeats a one-character edit to a large program followed by a parse, with a
// Document (incremental) and with a fresh parse each time, on every backend and with the generated
// parser (generated with -document; its fresh parse is the same package's Parse).
func BenchmarkIncremental(b *testing.B) {
	p := load(b, "../examples/minilang/minilang.sxir")
	input := inputs.MinilangInput(300, 0)
	// Document positions are in code points.
	at := utf8.RuneCountInString(input[:strings.Index(input, "fn f150(")+len("fn f150(")])
	for _, be := range backends {
		b.Run(be.name+"/document", func(b *testing.B) {
			doc, err := p.NewDocument(input, engine.WithBackend(be.b))
			if err != nil {
				b.Fatal(err)
			}
			if _, err := doc.Parse(); err != nil {
				b.Fatal(err)
			}
			b.ReportAllocs()
			i := 0
			for b.Loop() {
				// Add a character to a parameter name, then remove it, keeping the text size stable.
				if i%2 == 0 {
					doc.Edit(at, at, "z")
				} else {
					doc.Edit(at, at+1, "")
				}
				i++
				if _, err := doc.Parse(); err != nil {
					b.Fatal(err)
				}
			}
		})
		b.Run(be.name+"/fresh", func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				if _, err := p.Parse(input, engine.WithBackend(be.b)); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
	b.Run("generated/document", func(b *testing.B) {
		doc, err := gminilangdoc.NewDocument(input)
		if err != nil {
			b.Fatal(err)
		}
		documentEdits(b, at, doc.Edit, func() error { return genErr(doc.Parse()) })
	})
	b.Run("generated-typed/document", func(b *testing.B) {
		doc, err := gminilangtdoc.NewDocument(input)
		if err != nil {
			b.Fatal(err)
		}
		documentEdits(b, at, doc.Edit, func() error { return genErr(doc.ParseValue()) })
	})
	b.Run("generated/fresh", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			if _, err := gminilangdoc.Parse(input); err != nil {
				b.Fatal(err)
			}
		}
	})
}

// BenchmarkIncrementalLong repeats a one-character edit in the middle of a long CSV file (50000
// records) followed by a parse with a Document, on every backend and with the generated parser
// (generated with -document).
func BenchmarkIncrementalLong(b *testing.B) {
	p := load(b, "../testdata/grammars/csv/csv.sxir")
	input := inputs.CSVInput(50000)
	at := utf8.RuneCountInString(input[:strings.Index(input, "\n25000,")+len("\n25000,")])
	for _, be := range backends {
		b.Run(be.name, func(b *testing.B) {
			doc, err := p.NewDocument(input, engine.WithBackend(be.b))
			if err != nil {
				b.Fatal(err)
			}
			if _, err := doc.Parse(); err != nil {
				b.Fatal(err)
			}
			b.ReportAllocs()
			i := 0
			for b.Loop() {
				if i%2 == 0 {
					doc.Edit(at, at, "z")
				} else {
					doc.Edit(at, at+1, "")
				}
				i++
				if _, err := doc.Parse(); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
	b.Run("generated", func(b *testing.B) {
		doc, err := gcsvdoc.NewDocument(input)
		if err != nil {
			b.Fatal(err)
		}
		documentEdits(b, at, doc.Edit, func() error { return genErr(doc.Parse()) })
	})
}

// BenchmarkStream parses CSV as a stream, receiving one record at a time, on every backend, with the
// generated parser (generated with -stream) and with encoding/csv.
func BenchmarkStream(b *testing.B) {
	p := load(b, "../testdata/grammars/csv/csv.sxir")
	input := inputs.CSVInput(50000)
	for _, be := range backends {
		b.Run(be.name, func(b *testing.B) {
			b.SetBytes(int64(len(input)))
			b.ReportAllocs()
			for b.Loop() {
				n := 0
				err := p.ParseStream(strings.NewReader(input), func(*value.Node) error { n++; return nil }, engine.WithBackend(be.b))
				if err != nil || n != 50001 {
					b.Fatalf("%d records: %v", n, err)
				}
			}
		})
	}
	b.Run("generated", func(b *testing.B) {
		b.SetBytes(int64(len(input)))
		b.ReportAllocs()
		for b.Loop() {
			n := 0
			err := gcsvstream.ParseStream(strings.NewReader(input), func(*gcsvstream.Node) error { n++; return nil })
			if err != nil || n != 50001 {
				b.Fatalf("%d records: %v", n, err)
			}
		}
	})
	b.Run("encoding_csv", func(b *testing.B) {
		b.SetBytes(int64(len(input)))
		b.ReportAllocs()
		for b.Loop() {
			r := csv.NewReader(strings.NewReader(input))
			r.FieldsPerRecord = -1
			n := 0
			for {
				_, err := r.Read()
				if err == io.EOF {
					break
				}
				if err != nil {
					b.Fatal(err)
				}
				n++
			}
		}
	})
}

// BenchmarkPrepare compares compiling a grammar from source, alone and with the first parse on the
// default backend, with loading a compiled grammar of each mode, including backend setup on the
// first parse after loading. The source and load rows report the size of the file they start from
// as file-bytes.
func BenchmarkPrepare(b *testing.B) {
	for _, path := range []string{"../testdata/grammars/json/json.sxir", "../examples/minilang/minilang.sxir"} {
		name := strings.TrimSuffix(path[strings.LastIndex(path, "/")+1:], ".sxir")
		src, err := os.ReadFile(path)
		if err != nil {
			b.Fatal(err)
		}
		p := load(b, path)
		b.Run(name+"/source", func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				if _, err := enginetest.CompileSource(string(src), "main"); err != nil {
					b.Fatal(err)
				}
			}
			b.ReportMetric(float64(len(src)), "file-bytes") // after the loop, which resets metrics
		})
		// The first parse after compiling from source builds the backend of the parse, which a
		// compiled grammar of the matching mode builds when it is loaded.
		for _, c := range []struct {
			name string
			opts []engine.ParseOption
		}{
			{"parse", nil},
			{"document", []engine.ParseOption{engine.WithTrace(func(engine.TraceEvent) {})}},
		} {
			b.Run(name+"/first/"+c.name, func(b *testing.B) {
				b.ReportAllocs()
				for b.Loop() {
					cp, err := enginetest.CompileSource(string(src), "main")
					if err != nil {
						b.Fatal(err)
					}
					cp.Parse("", c.opts...) // set up the backend (the parse may fail)
				}
			})
		}
		for _, c := range []struct {
			mode engine.CompiledMode
			opts []engine.ParseOption // a parse the mode serves
		}{
			{engine.CompiledParse, nil},
			{engine.CompiledRecognize, []engine.ParseOption{engine.WithRecognize()}},
			{engine.CompiledDocument, []engine.ParseOption{engine.WithTrace(func(engine.TraceEvent) {})}},
		} {
			data, err := p.Marshal(c.mode)
			if err != nil {
				b.Fatal(err)
			}
			opts := append([]engine.ParseOption{engine.WithBackend(engine.Bytecode)}, c.opts...)
			b.Run(name+"/sxirc/"+c.mode.String()+"/bytecode", func(b *testing.B) {
				b.ReportAllocs()
				for b.Loop() {
					lp, err := engine.LoadParser(data)
					if err != nil {
						b.Fatal(err)
					}
					lp.Parse("", opts...) // set up the backend (the parse may fail)
				}
				b.ReportMetric(float64(len(data)), "file-bytes") // after the loop, which resets metrics
			})
		}
	}
}

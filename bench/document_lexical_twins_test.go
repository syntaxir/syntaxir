package bench

import (
	"fmt"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/bench/inputs"
	gcsvdoc "syntaxir.dev/sxir/internal/bench/parsers/csvdoc"
	gminilangdoc "syntaxir.dev/sxir/internal/bench/parsers/minilangdoc"
	gminilangtdoc "syntaxir.dev/sxir/internal/bench/parsers/minilangtdoc"
	"syntaxir.dev/sxir/internal/runtime/engine"
	"syntaxir.dev/sxir/internal/runtime/state"
	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/internal/testing/enginetest"
	sxirruntime "syntaxir.dev/sxir/pkg/runtime"
	"syntaxir.dev/sxir/pkg/runtime/value"
)

// lexicalTraceDoc is a Document of one backend under an edit trace: its edits, a parse that reports its
// tree and error, the parse of the same text from scratch on the same backend, and the counters.
type lexicalTraceDoc struct {
	name    string
	edit    func(start, end int, text string) error
	parse   func() (value.Node, error)
	scratch func(text string) (value.Node, error)
	stats   func() sxirruntime.ParseStats
	cache   func() sxirruntime.CacheStats
}

// TestDocumentEditTraceAgreesAcrossBackends runs seeded edit traces of Minilang and CSV texts on the
// engine's Document on every backend and on the generated Documents, node and typed. Which results a
// Document reuses is normative and the same on every backend, the evaluations of value-less lexical
// twins that it stores included (spec/runtime/documents.md, Reuse), so after each edit every Document counts
// the same compute units, memo hits, resumed elements and memo entries. Each parse that completes
// returns what a parse of its text from scratch on the same backend returns: the same tree, by
// value.Equal, or the same error. The typed Document's ParseValue is held to the units and counts only.
func TestDocumentEditTraceAgreesAcrossBackends(t *testing.T) {
	if !state.BudgetControlsEnabled {
		t.Skip("the reference build has no controls to count units")
	}
	mini := load(t, "../examples/minilang/minilang.sxir")
	csv := load(t, "../testdata/grammars/csv/csv.sxir")
	for _, c := range []struct {
		name   string
		text   string
		pieces []string
		docs   func(text string, units *uint64) []lexicalTraceDoc
	}{
		{"minilang", commentedMinilang(12), codegentest.MinilangEditPieces, func(text string, units *uint64) []lexicalTraceDoc {
			report := sxirruntime.WithComputeReport(units)
			gd, err := gminilangdoc.NewDocument(text, report)
			if err != nil {
				t.Fatal(err)
			}
			td, err := gminilangtdoc.NewDocument(text, report)
			if err != nil {
				t.Fatal(err)
			}
			docs := []lexicalTraceDoc{
				{"generated", gd.Edit, func() (value.Node, error) { return gd.Parse() }, func(s string) (value.Node, error) { return gminilangdoc.Parse(s) }, gd.Stats, gd.CacheStats},
				{"generated-typed", td.Edit, func() (value.Node, error) { _, err := td.ParseValue(); return value.Node{}, err }, nil, td.Stats, td.CacheStats},
			}
			return append(docs, engineTraceDocs(t, mini, text, report)...)
		}},
		{"csv", inputs.CSVInput(60), codegentest.CSVEditPieces, func(text string, units *uint64) []lexicalTraceDoc {
			report := sxirruntime.WithComputeReport(units)
			gd, err := gcsvdoc.NewDocument(text, report)
			if err != nil {
				t.Fatal(err)
			}
			docs := []lexicalTraceDoc{{"generated", gd.Edit, func() (value.Node, error) { return gd.Parse() }, func(s string) (value.Node, error) { return gcsvdoc.Parse(s) }, gd.Stats, gd.CacheStats}}
			return append(docs, engineTraceDocs(t, csv, text, report)...)
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			doc := codegentest.EditedDocument{Text: c.text, Pieces: c.pieces}
			edits := doc.Trace(200, 0x5eed)
			var units uint64
			docs := c.docs(c.text, &units)
			var want []string
			for i, d := range docs {
				text := c.text
				var got []string
				for step := 0; step <= len(edits); step++ {
					if step > 0 {
						e := edits[step-1]
						if err := d.edit(e.Start, e.End, e.Text); err != nil {
							t.Fatalf("%s: edit %d: %v", d.name, step, err)
						}
						text = doc.Apply(text, e)
					}
					units = 0
					tree, err := d.parse()
					s, cs := d.stats(), d.cache()
					got = append(got, fmt.Sprintf("%d units, %v, %d hits, %d resumed, %d live, %d retired", units, err == nil, s.MemoHits, s.ResumedElements, cs.LiveMemoEntries, cs.RetiredMemoEntries))
					if d.scratch == nil {
						continue
					}
					fresh, ferr := d.scratch(text)
					if (err == nil) != (ferr == nil) || err != nil && err.Error() != ferr.Error() {
						t.Fatalf("%s: parse after edit %d: error %v, from scratch %v", d.name, step, err, ferr)
					}
					if err == nil && !value.Equal(tree, fresh) {
						t.Fatalf("%s: parse after edit %d returns another tree than a parse from scratch", d.name, step)
					}
				}
				if i == 0 {
					want = got
					continue
				}
				for step := range got {
					if got[step] != want[step] {
						t.Fatalf("%s: parse after edit %d: %s; %s: %s", d.name, step, got[step], docs[0].name, want[step])
					}
				}
			}
			t.Logf("%d parses agree; first %s, last %s", len(want), want[0], want[len(want)-1])
			if all := strings.Join(want, "\n"); !strings.Contains(all, "false") || strings.Count(all, "true") < len(edits)/2 {
				t.Errorf("the parses of the trace do not both fail and succeed")
			}
		})
	}
}

// commentedMinilang returns a program of funcs functions with a long comment after each line that opens
// a block.
func commentedMinilang(funcs int) string {
	return strings.ReplaceAll(inputs.MinilangInput(funcs, 0), "{\n", "{ // "+strings.Repeat("comment ", 12)+"\n")
}

// engineTraceDocs returns the engine's Documents of text on every backend, with opts, and the parses
// from scratch of the same backends.
func engineTraceDocs(t *testing.T, p *engine.Parser, text string, opts ...sxirruntime.ParseOption) []lexicalTraceDoc {
	var docs []lexicalTraceDoc
	for _, be := range backends {
		d, err := p.NewDocument(text, engineOptions(be.b, opts)...)
		if err != nil {
			t.Fatal(err)
		}
		b := be.b
		docs = append(docs, lexicalTraceDoc{be.name, d.Edit, func() (value.Node, error) { return d.Parse() },
			func(s string) (value.Node, error) { return p.Parse(s, engine.WithBackend(b)) }, d.Stats, d.CacheStats})
	}
	return docs
}

// A Document stores of a value-less lexical twin only the evaluations that go far
// (spec/runtime/documents.md, Results that are stored), and every evaluation of the other twins of
// transient rules. Here a and b each call the twin of ws at 0, and only b matches. On blanks shorter than
// 16 units the first parse of a Document evaluates them twice and counts the units of a parse from
// scratch; on longer ones, or when a capture in ws makes its twin build a value, it evaluates them
// once and counts fewer, on every backend.
func TestDocumentStoresFarLexicalTwins(t *testing.T) {
	if !state.BudgetControlsEnabled {
		t.Skip("the reference build has no controls to count units")
	}
	for _, c := range []struct {
		ws     string
		blanks int
		fewer  bool
	}{{`" "*`, 4, false}, {`" "*`, 15, false}, {`" "*`, 16, true}, {`s:" "*`, 4, true}} {
		p, err := enginetest.CompileSource("@start\nrule main = a / b\nrule a = -ws \"x\"\nrule b = -ws \"y\"\nrule ws = "+c.ws+"\n", "main")
		if err != nil {
			t.Fatal(err)
		}
		text := strings.Repeat(" ", c.blanks) + "y"
		for _, be := range backends {
			var scratch, doc uint64
			if _, err := p.Parse(text, engine.WithBackend(be.b), engine.Use(sxirruntime.WithComputeReport(&scratch))); err != nil {
				t.Fatal(err)
			}
			d, err := p.NewDocument(text, engineOptions(be.b, []sxirruntime.ParseOption{sxirruntime.WithComputeReport(&doc)})...)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := d.Parse(); err != nil {
				t.Fatal(err)
			}
			if fewer := doc < scratch; fewer != c.fewer || doc > scratch {
				t.Errorf("ws = %s on %d blanks, %s: the first Document parse counts %d units, a parse from scratch %d; want fewer: %v", c.ws, c.blanks, be.name, doc, scratch, c.fewer)
			}
		}
	}
}

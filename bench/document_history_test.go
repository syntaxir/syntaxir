package bench

import (
	"runtime"
	"strings"
	"testing"
	"unicode/utf8"

	"syntaxir.dev/sxir/internal/bench/inputs"
	gminilangdoc "syntaxir.dev/sxir/internal/bench/parsers/minilangdoc"
	gminilangtdoc "syntaxir.dev/sxir/internal/bench/parsers/minilangtdoc"
	"syntaxir.dev/sxir/internal/runtime/engine"
	sxirruntime "syntaxir.dev/sxir/pkg/runtime"
)

// liveHeap returns the bytes of the live heap after a full collection.
func liveHeap() uint64 {
	runtime.GC()
	runtime.GC()
	var m runtime.MemStats
	runtime.ReadMemStats(&m)
	return m.HeapAlloc
}

// TestDocumentHistoryStaysBounded edits one point of a minilang Document many times, an insert and
// its deletion in turn, parsing after each edit, with every backend and with the generated parsers
// of both forms. A Document retains the reuse history of its current text: an entry that a later
// parse replaced holds no values, so the live heap after the edits stays near the live heap after
// the first parse, and the generated Document keeps the memo entries the engine keeps, live and
// retired.
func TestDocumentHistoryStaysBounded(t *testing.T) { checkDocumentHistory(t) }

// TestDocumentHistoryStaysBoundedUnlimited is TestDocumentHistoryStaysBounded for Documents with no
// context and no limit, whose parses have no control: the bound on the history a Document retains
// does not depend on a limit, so the engine and the generated parsers retire the same entries.
func TestDocumentHistoryStaysBoundedUnlimited(t *testing.T) {
	checkDocumentHistory(t, sxirruntime.WithLimits(sxirruntime.Limits{Compute: sxirruntime.Unlimited}))
}

func checkDocumentHistory(t *testing.T, opts ...sxirruntime.ParseOption) {
	const edits = 600
	input := inputs.MinilangInput(100, 0)
	at := utf8.RuneCountInString(input[:strings.Index(input, "fn f50(")+len("fn f50(")])
	p := load(t, "../examples/minilang/minilang.sxir")
	type document struct {
		edit  func(start, end int, text string) error
		parse func() error
		stats func() sxirruntime.CacheStats
	}
	docs := []struct {
		name string
		make func() (document, error)
	}{
		{"generated", func() (document, error) {
			d, err := gminilangdoc.NewDocument(input, opts...)
			if err != nil {
				return document{}, err
			}
			return document{d.Edit, func() error { return genErr(d.Parse()) }, d.CacheStats}, nil
		}},
		{"generated-typed", func() (document, error) {
			d, err := gminilangtdoc.NewDocument(input, opts...)
			if err != nil {
				return document{}, err
			}
			return document{d.Edit, func() error { return genErr(d.ParseValue()) }, d.CacheStats}, nil
		}},
	}
	for _, be := range backends {
		docs = append(docs, struct {
			name string
			make func() (document, error)
		}{be.name, func() (document, error) {
			d, err := p.NewDocument(input, engineOptions(be.b, opts)...)
			if err != nil {
				return document{}, err
			}
			return document{d.Edit, func() error { return genErr(d.Parse()) }, d.CacheStats}, nil
		}})
	}
	kept := map[string]sxirruntime.CacheStats{}
	for _, doc := range docs {
		t.Run(doc.name, func(t *testing.T) {
			base := liveHeap()
			d, err := doc.make()
			if err != nil {
				t.Fatal(err)
			}
			if err := d.parse(); err != nil {
				t.Fatal(err)
			}
			first := liveHeap()
			first -= min(base, first)
			for i := range edits {
				if i%2 == 0 {
					err = d.edit(at, at, "z")
				} else {
					err = d.edit(at, at+1, "")
				}
				if err != nil {
					t.Fatal(err)
				}
				if err := d.parse(); err != nil {
					t.Fatal(err)
				}
			}
			last := liveHeap()
			last -= min(base, last)
			// The bound leaves room for the edit log and for what one parse allocates beside the
			// retained history; a Document that kept the values of earlier parses passes it within a
			// few hundred edits.
			if limit := first + first/4 + 2<<20; last > limit {
				t.Errorf("live heap after %d edits: %d KB, after the first parse: %d KB (limit %d KB)", edits, last>>10, first>>10, limit>>10)
			}
			kept[doc.name] = d.stats()
			runtime.KeepAlive(d)
		})
	}
	gen := kept["generated"]
	for _, be := range backends {
		if s := kept[be.name]; s.LiveMemoEntries != gen.LiveMemoEntries || s.RetiredMemoEntries != gen.RetiredMemoEntries {
			t.Errorf("memo entries after the edits: %s %d live, %d retired; generated %d live, %d retired", be.name, s.LiveMemoEntries, s.RetiredMemoEntries, gen.LiveMemoEntries, gen.RetiredMemoEntries)
		}
	}
}

// engineOptions returns the options of an engine Document on the backend b, with opts.
func engineOptions(b engine.Backend, opts []sxirruntime.ParseOption) []engine.ParseOption {
	out := []engine.ParseOption{engine.WithBackend(b)}
	for _, o := range opts {
		out = append(out, engine.Use(o))
	}
	return out
}

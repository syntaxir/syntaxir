package libgo_test

import (
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"
	"unicode/utf8"

	"syntaxir.dev/sxir/internal/bench/inputs"
	minip "syntaxir.dev/sxir/internal/bench/parsers/minilangtdoc"
	sxirruntime "syntaxir.dev/sxir/pkg/runtime"
)

// earlierResultsSubject is one way to parse a Document of a generated Go parser: parse returns the
// result of a parse with the options, and freeze a form of it that a later parse cannot change.
type earlierResultsSubject struct {
	name   string
	parse  func(*minip.Document, ...sxirruntime.ParseOption) (any, error)
	freeze func(*testing.T, any) any
}

var earlierResultsSubjects = []earlierResultsSubject{
	{"Parse", func(d *minip.Document, opts ...sxirruntime.ParseOption) (any, error) { return d.Parse(opts...) },
		func(t *testing.T, v any) any {
			b, err := json.Marshal(v)
			if err != nil {
				t.Fatal(err)
			}
			return string(b)
		}},
	{"ParseValue", func(d *minip.Document, opts ...sxirruntime.ParseOption) (any, error) { return d.ParseValue(opts...) },
		func(_ *testing.T, v any) any {
			return deepCopy(reflect.ValueOf(v), map[uintptr]reflect.Value{}).Interface()
		}},
}

// TestDocumentEarlierResultsKeepPositions checks that no parse of a generated Go Document changes a
// result that an earlier parse returned (Parsing in spec/runtime/documents.md), for Parse, which places
// reused values under shifts, and for ParseValue, which copies them: after an edit that changes the
// length before reused results, the result of the parse before it reads as it did, whether the parse
// after the edit completes or a Compute limit stops it, and the parse after a stopped one returns what
// a parse from scratch returns.
func TestDocumentEarlierResultsKeepPositions(t *testing.T) {
	text := inputs.MinilangInput(6, 0)
	// The edit inserts a function before the second, so that the functions after it are reused at
	// other positions.
	at := strings.Index(text[1:], "// function") + 1
	if at == 0 {
		t.Fatal("the input has one function")
	}
	const ins = "fn g(a) {\n    let t = \"edit\";\n    return a;\n}\n"
	edited := text[:at] + ins + text[at:]
	at = utf8.RuneCountInString(text[:at]) // the Document counts code points
	for _, s := range earlierResultsSubjects {
		t.Run(s.name, func(t *testing.T) {
			fresh, err := s.parse(mustDocument(t, edited))
			if err != nil {
				t.Fatal(err)
			}
			want := s.freeze(t, fresh)
			// first returns a Document after its first parse and edit, that parse's result and a frozen
			// form of it.
			first := func() (*minip.Document, any, any) {
				d := mustDocument(t, text)
				v, err := s.parse(d)
				if err != nil {
					t.Fatal(err)
				}
				if err := d.Edit(at, at, ins); err != nil {
					t.Fatal(err)
				}
				return d, v, s.freeze(t, v)
			}
			d, v1, before := first()
			var need uint64
			got, err := s.parse(d, sxirruntime.WithComputeReport(&need))
			if err != nil || !reflect.DeepEqual(s.freeze(t, got), want) {
				t.Fatalf("the parse after the edit differs from a parse from scratch (%v)", err)
			}
			if d.Stats().Reused == 0 {
				t.Fatal("the parse after the edit reused nothing")
			}
			if !reflect.DeepEqual(s.freeze(t, v1), before) {
				t.Fatal("the parse after the edit changed the result of the parse before it")
			}
			// Stops spread over the parse; each parse stopped before its end reuses some of the values
			// before it stops, as the reused functions follow the edit from its start to its end.
			stride := max(need/97, 1)
			for limit := uint64(1); limit < need; limit += stride {
				d, v1, before := first()
				lim := sxirruntime.WithLimits(sxirruntime.Limits{Compute: limit})
				if _, err := s.parse(d, lim); !errors.Is(err, sxirruntime.ErrLimit) {
					t.Fatalf("limit %d of %d: %v", limit, need, err)
				}
				if !reflect.DeepEqual(s.freeze(t, v1), before) {
					t.Fatalf("a parse stopped at unit %d of %d changed the result of the parse before it", limit, need)
				}
				got, err := s.parse(d)
				if err != nil || !reflect.DeepEqual(s.freeze(t, got), want) {
					t.Fatalf("limit %d: the parse after the stopped one differs from a parse from scratch (%v)", limit, err)
				}
				if !reflect.DeepEqual(s.freeze(t, v1), before) {
					t.Fatalf("limit %d: the parse after the stopped one changed the result of the first", limit)
				}
			}
		})
	}
}

func mustDocument(t *testing.T, text string) *minip.Document {
	t.Helper()
	d, err := minip.NewDocument(text)
	if err != nil {
		t.Fatal(err)
	}
	return d
}

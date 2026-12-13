package libgo

import (
	"strings"
	"testing"

	sxirruntime "syntaxir.dev/sxir/pkg/runtime"
	sxirinput "syntaxir.dev/sxir/pkg/runtime/input"
	"syntaxir.dev/sxir/pkg/runtime/instrument"
	valueimpl "syntaxir.dev/sxir/pkg/runtime/value/impl"
)

// TestUntrackedInPlaceSetters checks that Parser.UntrackedInPlace follows the input and the tracking in
// either order of setSource and setTracking, as the entry points set them: true only with an input read
// in place and no Document or observation.
func TestUntrackedInPlaceSetters(t *testing.T) {
	for _, c := range []struct {
		name     string
		src      string
		document bool
		observe  bool
		want     bool
	}{
		{"in place", "x", false, false, true},
		{"empty input", "", false, false, false},
		{"Document", "x", true, false, false},
		{"observed", "x", false, true, false},
	} {
		for _, sourceFirst := range []bool{false, true} {
			p := &Parser{}
			if c.document {
				p.Document = &documentState{}
			}
			if c.observe {
				p.Observation = &observation{}
			}
			if sourceFirst {
				p.setSource(c.src, sxirinput.Bytes)
				p.setTracking()
			} else {
				p.setTracking()
				p.setSource(c.src, sxirinput.Bytes)
			}
			if p.UntrackedInPlace != c.want {
				t.Errorf("%s (source first: %v): UntrackedInPlace = %v, want %v", c.name, sourceFirst, p.UntrackedInPlace, c.want)
			}
			// The end of an observation ends the tracking (releaseObservation).
			if c.observe {
				p.Observation = nil
				p.setTracking()
				if !p.UntrackedInPlace {
					t.Errorf("%s: UntrackedInPlace stays false after the observation ends", c.name)
				}
			}
		}
	}
}

// TestUntrackedInPlaceParses checks Parser.UntrackedInPlace as a rule's body reads it in the parses of
// the entry points, one after another on the pooled parsers, so that none keeps the value of the parse
// before it: a string parse reads in place untracked; an observed parse tracks; a reader and a stream
// read no input in place. Tracking does not start during a parse: setTracking runs only where a parse
// begins and where its observation ends after it (releaseObservation).
func TestUntrackedInPlaceParses(t *testing.T) {
	g := NewGrammar(100)
	// The observed parse needs a grammar generated with observability.
	g.Observable = true
	var seen []bool
	r := &Rule{Name: "S", Body: func(p *Parser, _ int) (*valueimpl.Node, bool) {
		seen = append(seen, p.UntrackedInPlace)
		p.Pos = len(p.Src)
		return nil, true
	}}
	// An observed parse runs the rule's traced copy, which runs the same body here.
	TraceRule(r).Body = r.Body
	g.SetRules([]*Rule{r}, 0)
	for _, c := range []struct {
		name  string
		parse func() error
		want  bool
	}{
		{"string", func() error { _, err := RunParse(r, "x", nil); return err }, true},
		{"observed", func() error {
			_, err := RunParse(r, "x", []sxirruntime.ParseOption{sxirruntime.WithTrace(func(instrument.TraceEvent) {})})
			return err
		}, false},
		{"string again", func() error { _, err := RunParse(r, "x", nil); return err }, true},
		{"reader", func() error { _, err := RunParseSource(r, ReaderInput(strings.NewReader("")), nil); return err }, false},
		{"string after the reader", func() error { _, err := RunParse(r, "x", nil); return err }, true},
	} {
		seen = seen[:0]
		if err := c.parse(); err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		if len(seen) == 0 {
			t.Fatalf("%s: the rule did not run", c.name)
		}
		for _, got := range seen {
			if got != c.want {
				t.Errorf("%s: UntrackedInPlace = %v, want %v", c.name, got, c.want)
			}
		}
	}
}

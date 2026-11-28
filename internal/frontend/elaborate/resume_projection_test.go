package elaborate_test

import (
	"fmt"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/frontend/check"
	"syntaxir.dev/sxir/internal/frontend/elaborate"
	"syntaxir.dev/sxir/internal/ir/core"
	"syntaxir.dev/sxir/internal/testing/compiletest"
	"syntaxir.dev/sxir/internal/testing/factstest"
)

// TestResumeAcrossProjections checks that every repetition of the corpus grammars is resumed in a
// Document parse, with the same number and shiftable fact, whether the program projects its
// repetitions, leaves them out (check.Options.NoProjections) or the build decides them off
// (elaborate.Projections): a projection is an optimization, and the compute units of a Document reparse
// and the results it reuses are those of the grammar as written (Compute Units in
// spec/runtime/parsing.md, Statistics in spec/runtime/documents.md).
func TestResumeAcrossProjections(t *testing.T) {
	projectedResumed := 0
	for _, path := range factstest.Corpus {
		g, err := compiletest.Parse(factstest.Read(t, path))
		if err != nil {
			t.Fatalf("%s: %v", path, err)
		}
		facts := func(opts check.Options, decide elaborate.Decide) (string, int) {
			prog, err := compiletest.Compile(g, opts)
			if err != nil {
				t.Fatalf("%s: %v", path, err)
			}
			m, err := elaborate.CoreDecided(prog, false, true, nil, decide)
			if err != nil {
				t.Fatalf("%s: %v", path, err)
			}
			var b strings.Builder
			projected := 0
			for _, r := range m.Rules {
				if r == nil {
					continue
				}
				bodies := []core.Node{r.Body}
				if r.Twin != nil {
					bodies = append(bodies, r.Twin.Body)
				}
				for _, body := range bodies {
					core.Walk(body, func(n core.Node) {
						if rep, ok := n.(*core.Repeat); ok {
							fmt.Fprintf(&b, "%s: resume=%d shiftable=%v\n", r.Name, rep.Resume, rep.Shiftable)
							if rep.Project != "" && rep.Resume != 0 {
								projected++
							}
						}
					})
				}
			}
			return b.String(), projected
		}
		got, projected := facts(check.Options{}, nil)
		want, _ := facts(check.Options{NoProjections: true}, nil)
		if got != want {
			t.Errorf("%s: the repetitions are resumed otherwise with projections:\n%s\nwithout:\n%s", path, got, want)
		}
		off, offProjected := facts(check.Options{}, func(param string, _ any) bool { return param != elaborate.Projections })
		if off != want || offProjected != 0 {
			t.Errorf("%s: with projections decided off, %d repetitions are projected and resumed, and the repetitions are resumed otherwise:\n%s\nwithout:\n%s", path, offProjected, off, want)
		}
		projectedResumed += projected
	}
	if projectedResumed == 0 {
		t.Fatal("no projected repetition of the corpus is resumed")
	}
}

// TestProjectionSites checks the sites of Projections: the build asks once per projected capture, rule
// by rule in the order the captures are written, labels each with its rule and capture, and builds
// as written the repetition of a capture decided off while projecting the others.
func TestProjectionSites(t *testing.T) {
	g, err := compiletest.Parse(`rule main = a:item rest:(-"," r:item)* tail $$ => concat(list($a), map($rest, (e) => e.$r))
rule item = [a-z]+ #atomic
rule tail = ys:(-";" y:item)* zs:(-"." z:item)* => concat(map($ys, (e) => e.$y), map($zs, (e) => e.$z))`)
	if err != nil {
		t.Fatal(err)
	}
	prog, err := compiletest.Compile(g, check.Options{})
	if err != nil {
		t.Fatal(err)
	}
	var asked []string
	m, err := elaborate.CoreDecided(prog, false, true, nil, func(param string, site any) bool {
		if param != elaborate.Projections {
			return true
		}
		s, ok := site.(elaborate.CaptureSite)
		if !ok {
			t.Fatalf("site %T of %s, want elaborate.CaptureSite", site, param)
		}
		asked = append(asked, s.SiteLabel())
		return s.Capture != "ys"
	})
	if err != nil {
		t.Fatal(err)
	}
	if got, want := strings.Join(asked, " "), "main/$rest tail/$ys tail/$zs"; got != want {
		t.Errorf("asked about %s, want %s", got, want)
	}
	var projected []string
	for _, r := range m.Rules {
		if r == nil {
			continue
		}
		core.Walk(r.Body, func(n core.Node) {
			if c, ok := n.(*core.Capture); ok && c.Project != "" {
				projected = append(projected, r.Name+"/$"+c.Name)
			}
		})
	}
	if got, want := strings.Join(projected, " "), "main/$rest tail/$zs"; got != want {
		t.Errorf("projected %s, want %s", got, want)
	}
}

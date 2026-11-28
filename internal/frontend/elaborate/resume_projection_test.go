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
// Document parse, with the same number and shiftable fact, whether or not the program projects
// its repetitions: a projection is an optimization, and the compute units of a Document reparse
// and the results it reuses are those of the grammar as written (Compute Units in
// spec/runtime/parsing.md, Statistics in spec/runtime/documents.md).
func TestResumeAcrossProjections(t *testing.T) {
	projectedResumed := 0
	for _, path := range factstest.Corpus {
		g, err := compiletest.Parse(factstest.Read(t, path))
		if err != nil {
			t.Fatalf("%s: %v", path, err)
		}
		facts := func(opts check.Options) (string, int) {
			prog, err := compiletest.Compile(g, opts)
			if err != nil {
				t.Fatalf("%s: %v", path, err)
			}
			m, err := elaborate.CoreFrom(prog, false)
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
		got, projected := facts(check.Options{})
		want, _ := facts(check.Options{NoProjections: true})
		if got != want {
			t.Errorf("%s: the repetitions are resumed otherwise with projections:\n%s\nwithout:\n%s", path, got, want)
		}
		projectedResumed += projected
	}
	if projectedResumed == 0 {
		t.Fatal("no projected repetition of the corpus is resumed")
	}
}

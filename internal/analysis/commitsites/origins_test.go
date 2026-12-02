package commitsites

import (
	"os"
	"path/filepath"
	"testing"

	"syntaxir.dev/sxir/internal/frontend"
	"syntaxir.dev/sxir/internal/frontend/parser"
	"syntaxir.dev/sxir/internal/ir/core"
	"syntaxir.dev/sxir/internal/middleend/checkfacts"
	"syntaxir.dev/sxir/pkg/grammar/ast"
)

// TestCommitsOrigins checks the two facts on which keying the analysis by the grammar's
// expressions relies, over the corpus and grammars with the forms that the front end expands: each
// repetition of the grammar is the origin of at most one repetition of the module that the analysis
// runs on, so that no repetition is both a commit site and refused and no verdict hides another;
// and the module's rule IDs are the indices of the rule list of the program, from which the
// analysis takes which rules declare a type.
func TestCommitsOrigins(t *testing.T) {
	t.Parallel()
	srcs := map[string]string{
		"expanded repetitions": "@start\nrule main = xs:item+ ys:(item #repeat(2, 5)) zs:item #repeat(3) \";\"\nrule item = [a-z]",
		"inline actions":       "@start\nrule main = (xs:item* => len($xs)) (ys:item+ => len($ys)) \";\"\nrule item = [a-z]",
		"recovery":             "@start\nrule main = (\"h\" #recover(skip=[a-z]*)) \";\" xs:item* \"!\"\nrule item = [0-9]",
		"stream":               "@start\nrule main = xs:rec* #stream\nrule rec = [a-z]+ \";\"",
		"typed":                "@start\nrule main = h:header items:rec* { text($h) != \"\" }\nrule header = [a-z]+ \":\"\nrule rec = [a-z]+ \";\"",
	}
	files, err := filepath.Glob("../../../testdata/grammars/*/*.sxir")
	if err != nil || len(files) == 0 {
		t.Fatalf("corpus: %v, %d grammars", err, len(files))
	}
	for _, f := range files {
		src, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		srcs[filepath.Base(f)] = string(src)
	}
	for name, src := range srcs {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			g, err := parser.Parse(src)
			if err != nil {
				t.Fatal(err)
			}
			res, err := frontend.RunDefault(g, checkfacts.Source{}, nil)
			if err != nil {
				t.Fatal(err)
			}
			m := res.Structural.Module
			if len(m.Rules) != len(res.Model.RuleList) {
				t.Errorf("module has %d rules, program %d", len(m.Rules), len(res.Model.RuleList))
			}
			for i, r := range m.Rules {
				if r == nil || i >= len(res.Model.RuleList) {
					continue
				}
				if r.ID != i || r.Name != res.Model.RuleList[i].Def.Name {
					t.Errorf("module rule %d is %q (ID %d), program rule %d is %q", i, r.Name, r.ID, i, res.Model.RuleList[i].Def.Name)
				}
			}
			origins := map[*ast.Repeat]int{}
			for _, r := range m.Rules {
				if r == nil {
					continue
				}
				core.Walk(r.Body, func(x core.Node) {
					if n, ok := x.(*core.Repeat); ok {
						if e, ok := m.Origin.Of(n).(*ast.Repeat); ok {
							origins[e]++
							if origins[e] == 2 {
								t.Errorf("repetition at %v is the origin of more than one module repetition", e.Diagnostic())
							}
						}
					}
				})
			}
			c := checkfacts.Source{}.Commits(res.Structural.Analyses, m, res.Model, nil)
			for e := range c.Sites {
				if _, ok := c.Refused[e]; ok {
					t.Errorf("repetition at %v is both a commit site and refused: %s", e.Diagnostic(), c.Refused[e])
				}
			}
			if len(origins) == 0 {
				t.Fatal("no repetitions")
			}
			if len(c.Sites)+len(c.Refused) != len(origins) {
				t.Errorf("%d sites and %d refused, want %d repetitions in all", len(c.Sites), len(c.Refused), len(origins))
			}
		})
	}
}

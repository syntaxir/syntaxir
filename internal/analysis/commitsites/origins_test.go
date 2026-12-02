package commitsites

import (
	"os"
	"path/filepath"
	"testing"

	"syntaxir.dev/sxir/internal/frontend"
	"syntaxir.dev/sxir/internal/frontend/parser"
	"syntaxir.dev/sxir/internal/ir/core"
	"syntaxir.dev/sxir/internal/middleend/checkfacts"
	"syntaxir.dev/sxir/internal/middleend/corepass"
	"syntaxir.dev/sxir/pkg/grammar/ast"
)

// copiesSrcs are grammars with the forms that the front end expands and the Core passes replace:
// expanded repetitions, inline actions, recovery, streams, typed rules, value-free twins and scans.
var copiesSrcs = map[string]string{
	"expanded repetitions": "@start\nrule main = xs:item+ ys:(item #repeat(2, 5)) zs:item #repeat(3) \";\"\nrule item = [a-z]",
	"inline actions":       "@start\nrule main = (xs:item* => len($xs)) (ys:item+ => len($ys)) \";\"\nrule item = [a-z]",
	"recovery":             "@start\nrule main = (\"h\" #recover(skip=[a-z]*)) \";\" xs:item* \"!\"\nrule item = [0-9]",
	"stream":               "@start\nrule main = xs:rec* #stream\nrule rec = [a-z]+ \";\"",
	"typed":                "@start\nrule main = h:header items:rec* { text($h) != \"\" }\nrule header = [a-z]+ \":\"\nrule rec = [a-z]+ \";\"",
	"twin":                 "@start\nrule main = (-(r))? x:r\nrule r = xs:item* \"end\"\nrule item = \"a\" / \"b\"",
	"scan":                 "@start\nrule main = \"<\" xs:item* \">\" -(.*)\nrule item = \"a\" / \"b\"",
}

// TestCommitsCopies checks the facts on which the report of a grammar's repetitions relies, over
// the corpus and grammars with the forms that the front end expands and the passes replace: every
// repetition and scan of the executed module has exactly one verdict, and the report gives each
// repetition of the grammar that has a copy in the module exactly one verdict, a site exactly when
// every copy is one. The twin and scan grammars must have a repetition with two copies and a scan.
func TestCommitsCopies(t *testing.T) {
	t.Parallel()
	srcs := map[string]string{}
	for k, v := range copiesSrcs {
		srcs[k] = v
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
			m, err := Executed(res, nil)
			if err != nil {
				t.Fatal(err)
			}
			c := corepass.CommitsOf(corepass.NewAnalyses(nil), m)
			nodes, scans := 0, 0
			copies := map[*ast.Repeat]int{}
			allSites := map[*ast.Repeat]bool{}
			for _, r := range m.Rules {
				if r == nil {
					continue
				}
				core.Walk(r.Body, func(x core.Node) {
					switch x.(type) {
					case *core.Repeat:
					case *core.Scan:
						scans++
					default:
						return
					}
					nodes++
					_, site := c.Sites[x]
					_, refused := c.Refused[x]
					if site == refused {
						t.Errorf("a %T in rule %s is a site: %v, refused: %v", x, r.Name, site, refused)
					}
					if e, ok := m.Origin.Of(x).(*ast.Repeat); ok {
						if copies[e] == 0 {
							allSites[e] = true
						}
						copies[e]++
						allSites[e] = allSites[e] && site
					}
				})
			}
			if nodes != len(c.Sites)+len(c.Refused) {
				t.Errorf("%d sites and %d refused, want %d repetitions and scans in all", len(c.Sites), len(c.Refused), nodes)
			}
			if len(copies) == 0 {
				t.Fatal("no repetitions")
			}
			rep, err := Analyze(g, nil)
			if err != nil {
				t.Fatal(err)
			}
			if len(rep.Sites)+len(rep.Refused) != len(copies) {
				t.Errorf("reported %d sites and %d refused, want %d repetitions in all", len(rep.Sites), len(rep.Refused), len(copies))
			}
			sites := 0
			for _, ok := range allSites {
				if ok {
					sites++
				}
			}
			if len(rep.Sites) != sites {
				t.Errorf("reported %d sites, want the %d repetitions whose every copy is a site", len(rep.Sites), sites)
			}
			multi := false
			for _, n := range copies {
				multi = multi || n > 1
			}
			if name == "twin" && !multi {
				t.Error("no repetition has two copies")
			}
			if name == "scan" && scans == 0 {
				t.Error("no scan")
			}
		})
	}
}

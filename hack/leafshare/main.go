// Command leafshare measures the leaf share of record 095 (log 218): per corpus grammar, the
// evaluations of leaf rules that a slot, the rule's last evaluation, would answer. It is an upper
// bound that ignores the expectation, limit and growth conditions of a reuse.
//
//	go run ./hack/leafshare "$PWD" json csv cel cue duckdb golang python typescript xml yaml
package main

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"syntaxir.dev/sxir/internal/analysis/commitsites"
	"syntaxir.dev/sxir/internal/frontend"
	"syntaxir.dev/sxir/internal/frontend/parser"
	"syntaxir.dev/sxir/internal/middleend/checkfacts"
	"syntaxir.dev/sxir/pkg/compiler"
	"syntaxir.dev/sxir/pkg/grammar"
	sxirruntime "syntaxir.dev/sxir/pkg/runtime"
	"syntaxir.dev/sxir/pkg/runtime/instrument"
)

type frame struct {
	rule  string
	pos   int
	inner int // evaluations nested inside
}

type stat struct {
	evals, hits, hitInner int
}

func main() {
	root := os.Args[1]
	var gTotal, gLeaf, gHit, gInnerAll, gHitInner int
	for _, name := range os.Args[2:] {
		dir := filepath.Join(root, "testdata/grammars", name)
		src, err := os.ReadFile(filepath.Join(dir, name+".sxir"))
		if err != nil {
			panic(err)
		}
		g, err := parser.Parse(string(src))
		if err != nil {
			panic(err)
		}
		res, err := frontend.RunDefault(g, checkfacts.Source{}, nil)
		if err != nil {
			panic(err)
		}
		m, err := commitsites.Executed(res, nil)
		if err != nil {
			panic(err)
		}
		leaf := map[string]bool{}
		var leaves []string
		for _, r := range m.Rules {
			if r != nil && r.Policy.Leaf {
				leaf[r.Name] = true
				leaves = append(leaves, r.Name)
			}
		}
		sort.Strings(leaves)
		p, err := compiler.NewReferenceParser(grammar.FromBytes(name+".sxir", src))
		if err != nil {
			panic(err)
		}
		files, _ := filepath.Glob(filepath.Join(dir, "*.txt"))
		per := map[string]*stat{}
		total, innerAll := 0, 0
		for _, f := range files {
			in, _ := os.ReadFile(f)
			last := map[string]int{}
			var stack []frame
			trace := func(e instrument.TraceEvent) {
				switch e.Kind {
				case instrument.TraceEnter:
					stack = append(stack, frame{rule: e.Rule, pos: e.Pos})
				case instrument.TraceExit:
					fr := stack[len(stack)-1]
					stack = stack[:len(stack)-1]
					if e.Memo || e.Evals == 0 {
						return
					}
					total++
					innerAll += fr.inner + 1
					if len(stack) > 0 {
						stack[len(stack)-1].inner += fr.inner + 1
					}
					if !leaf[e.Rule] {
						return
					}
					s := per[e.Rule]
					if s == nil {
						s = &stat{}
						per[e.Rule] = s
					}
					s.evals++
					if lp, ok := last[e.Rule]; ok && lp == e.Pos {
						s.hits++
						s.hitInner += fr.inner + 1
					}
					last[e.Rule] = e.Pos
				}
			}
			_, _ = p.Parse(string(in), sxirruntime.WithTrace(trace))
		}
		lev, hit, hin := 0, 0, 0
		for _, s := range per {
			lev += s.evals
			hit += s.hits
			hin += s.hitInner
		}
		fmt.Printf("%-10s leaves=%d evals=%d leafEvals=%d slotHits=%d (%.1f%% of evals) hitWork=%d/%d (%.1f%%)\n",
			name, len(leaves), total, lev, hit, 100*float64(hit)/float64(max(total, 1)), hin, innerAll, 100*float64(hin)/float64(max(innerAll, 1)))
		var top []string
		for r, s := range per {
			if s.hits > 0 {
				top = append(top, fmt.Sprintf("%s:%d/%d", r, s.hits, s.evals))
			}
		}
		sort.Strings(top)
		if len(top) > 0 {
			fmt.Printf("           %s\n", strings.Join(top, " "))
		}
		gTotal += total
		gLeaf += lev
		gHit += hit
		gInnerAll += innerAll
		gHitInner += hin
	}
	fmt.Printf("ALL evals=%d leafEvals=%d slotHits=%d (%.2f%%) hitWork %.2f%%\n", gTotal, gLeaf, gHit, 100*float64(gHit)/float64(max(gTotal, 1)), 100*float64(gHitInner)/float64(max(gInnerAll, 1)))
}

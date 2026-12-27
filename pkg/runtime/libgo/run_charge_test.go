package libgo

import (
	"math/rand/v2"
	"strings"
	"testing"

	sxirruntime "syntaxir.dev/sxir/pkg/runtime"
	sxirinput "syntaxir.dev/sxir/pkg/runtime/input"
	valueimpl "syntaxir.dev/sxir/pkg/runtime/value/impl"
)

// unlistedRunRules returns the rule main = item* $$ whose repetition resumes its run and builds no list,
// with the item of runTestRules.
func unlistedRunRules() *Rule {
	item := &Rule{Id: 1, Name: "item", Memo: true, DocMemo: true, Seen: -1}
	item.Body = func(p *Parser, _ int) (*valueimpl.Node, bool) {
		start := p.Pos
		for _, alt := range []string{"a;", "b;"} {
			if _, ok := p.MatchLiteral([]rune(alt), alt, IdAny, true); ok {
				return p.buildNode(valueimpl.NewData(valueimpl.SeqKind, int32(start), int32(p.Pos), 0)), true
			}
		}
		return nil, false
	}
	main := &Rule{Id: 0, Name: "main", Memo: true, DocMemo: true, Seen: -1}
	main.Body = func(p *Parser, _ int) (*valueimpl.Node, bool) {
		start := p.Pos
		var r *RunState
		on := p.ResumeOn()
		if on {
			r = p.ResumeStart(1, 0, -1, true, false, false)
		}
		for {
			if on {
				if !p.ResumeMore(r) {
					break
				}
				if _, ok := p.ResumeTake(r); ok {
					continue
				}
			}
			m := p.Mark()
			if on {
				p.ResumeBegin(r)
			}
			v, ok := p.Call(item, 0)
			if on {
				p.ResumeEnd(r, ok, v)
			}
			if !ok {
				p.Reset(m)
				break
			}
		}
		if on {
			p.ResumeFinish(r)
		}
		if !p.AtEnd() {
			return nil, false
		}
		return p.buildNode(valueimpl.NewData(valueimpl.SeqKind, int32(start), int32(p.Pos), 0)), true
	}
	return main
}

// groupRules returns the rules of several runs: main = group* $$, where group is the first of
// "(" other+ ")", "(" item* "!)", "(" item* ")" and "<" item* item* ".>", the two repetitions of the last one
// run of one site where the first started, so that the second takes over the record of the first. The text
// holds no element of other.
func groupRules() *Rule {
	literal := func(id int, name string, alts ...string) *Rule {
		r := &Rule{Id: id, Name: name, Memo: true, DocMemo: true, Seen: -1}
		r.Body = func(p *Parser, _ int) (*valueimpl.Node, bool) {
			start := p.Pos
			for _, alt := range alts {
				if _, ok := p.MatchLiteral([]rune(alt), alt, IdAny, true); ok {
					return p.buildNode(valueimpl.NewData(valueimpl.SeqKind, int32(start), int32(p.Pos), 0)), true
				}
			}
			return nil, false
		}
		return r
	}
	item, other := literal(1, "item", "a;", "b;"), literal(2, "other", "c;")
	repeat := func(p *Parser, site, minimum int, elem *Rule) bool {
		start, base, count := p.Pos, len(p.KidStack), 0
		on := p.ResumeOn()
		var r *RunState
		if on {
			r = p.ResumeStart(site, minimum, -1, true, false, true)
		}
		for {
			if on {
				if !p.ResumeMore(r) {
					break
				}
				if n, ok := p.ResumeTake(r); ok {
					count += n
					continue
				}
			}
			m := p.Mark()
			if on {
				p.ResumeBegin(r)
			}
			v, ok := p.Call(elem, 0)
			if on {
				p.ResumeEnd(r, ok, v)
			}
			if !ok {
				p.Reset(m)
				break
			}
			p.KidStack = append(p.KidStack, v)
			count++
		}
		if on {
			p.ResumeFinish(r)
			p.KidStack = append(p.KidStack[:base], p.ResumeList(r, p.At(start), p.At(p.Pos), 0))
		} else {
			list := p.NewBranch(ListKind, p.At(start), p.At(p.Pos), p.Kids(base), 0)
			p.KidStack = append(p.KidStack, list)
		}
		return count >= minimum
	}
	literalAt := func(p *Parser, s string) bool {
		_, ok := p.MatchLiteral([]rune(s), s, IdAny, true)
		return ok
	}
	group := &Rule{Id: 3, Name: "group", Memo: true, DocMemo: true, Seen: -1}
	group.Body = func(p *Parser, _ int) (*valueimpl.Node, bool) {
		start, base := p.Pos, len(p.KidStack)
		done := func() (*valueimpl.Node, bool) {
			return p.NewBranch(SeqKind, p.At(start), p.At(p.Pos), p.Kids(base), 0), true
		}
		m := p.Mark()
		if literalAt(p, "(") {
			for _, alt := range []struct {
				site, minimum int
				elem          *Rule
				end           string
			}{{2, 1, other, ")"}, {3, 0, item, "!)"}, {4, 0, item, ")"}} {
				in := p.Mark()
				if repeat(p, alt.site, alt.minimum, alt.elem) && literalAt(p, alt.end) {
					return done()
				}
				p.Reset(in)
				p.KidStack = p.KidStack[:base]
			}
		}
		p.Reset(m)
		if literalAt(p, "<") {
			in := p.Mark()
			repeat(p, 5, 0, item)
			p.Reset(in)
			p.KidStack = p.KidStack[:base]
			if repeat(p, 5, 0, item) && literalAt(p, ".>") {
				return done()
			}
		}
		p.Reset(m)
		p.KidStack = p.KidStack[:base]
		return nil, false
	}
	main := &Rule{Id: 0, Name: "main", Memo: true, DocMemo: true, Seen: -1}
	main.Body = func(p *Parser, _ int) (*valueimpl.Node, bool) {
		start, base := p.Pos, len(p.KidStack)
		repeat(p, 1, 0, group)
		if !p.AtEnd() {
			return nil, false
		}
		return p.NewBranch(SeqKind, p.At(start), p.At(p.Pos), p.Kids(base), 0), true
	}
	return main
}

// runGroups is a text of groups of items, which random edits change: within a group, by a whole group,
// which moves the runs after it, and by a byte that no parse matches.
type runGroups struct {
	rng    *rand.Rand
	groups []string
	junk   bool
}

func (g *runGroups) items(n int) string {
	var b strings.Builder
	for range n {
		b.WriteString([]string{"a;", "b;"}[g.rng.IntN(2)])
	}
	return b.String()
}

func (g *runGroups) group() string {
	kind := [][2]string{{"(", ")"}, {"(", "!)"}, {"<", ".>"}}[g.rng.IntN(3)]
	return kind[0] + g.items(g.rng.IntN(60)) + kind[1]
}

func (g *runGroups) text() string { return strings.Join(g.groups, "") }

// edit returns the next edit of the text, and false for a parse without one.
func (g *runGroups) edit() (start, end int, text string, ok bool) {
	if g.junk {
		g.junk = false
		n := len(g.text())
		return n, n + 1, "", true
	}
	i := g.rng.IntN(len(g.groups))
	at := len(strings.Join(g.groups[:i], ""))
	switch g.rng.IntN(8) {
	case 0:
		return 0, 0, "", false
	case 1:
		g.junk = true
		n := len(g.text())
		return n, n, "?", true
	case 2:
		added := g.group()
		g.groups = append(g.groups[:i], append([]string{added}, g.groups[i:]...)...)
		return at, at, added, true
	case 3:
		if len(g.groups) > 3 {
			old := len(g.groups[i])
			g.groups = append(g.groups[:i], g.groups[i+1:]...)
			return at, at + old, "", true
		}
	}
	old := g.groups[i]
	tail := 1
	if strings.HasSuffix(old, "!)") || strings.HasSuffix(old, ".>") {
		tail = 2
	}
	n := (len(old) - 1 - tail) / 2
	k := g.rng.IntN(n + 1)
	del := g.rng.IntN(min(4, n-k) + 1)
	added := g.items(g.rng.IntN(4))
	at += 1 + 2*k
	g.groups[i] = old[:1+2*k] + added + old[1+2*(k+del):]
	return at, at + 2*del, added, true
}

// What a Document parse under a memory limit charges for its run records, with what was counted for those
// retained at its start, covers those it leaves: over random edits, for a repetition that builds a list and
// one that builds none, and for several repetitions at several positions (groupRules). The slots of a list
// are counted with its list node, so the records are taken without them.
func TestDocumentRunsChargedCoverRetained(t *testing.T) {
	if usedFeatures&featureBudget == 0 {
		t.Skip("a build without budget controls counts no memory")
	}
	records := func(runs map[runKey]*runRecord) uint64 {
		n := runBytes(runs)
		for _, r := range runs {
			n -= uint64(r.listLen()) * ptrBytes
		}
		return n
	}
	for _, c := range []struct {
		name     string
		main     *Rule
		takeHere bool
	}{{"list", runTestRules(nil), false}, {"no list", unlistedRunRules(), false}, {"several runs", groupRules(), true}} {
		t.Run(c.name, func(t *testing.T) {
			g := &runGroups{rng: rand.New(rand.NewPCG(31, 32))}
			items, flat := 100, strings.Repeat("a;", 100)
			if c.takeHere {
				for range 6 {
					g.groups = append(g.groups, g.group())
				}
				flat = g.text()
			}
			d := testDocumentState(c.main, flat, sxirinput.CodePoints)
			o := parseOptions{unit: sxirinput.CodePoints, maxDepth: defaultMaxDepth, limits: sxirruntime.Limits{Memory: 1 << 40}}
			if _, err := d.parse(o); err != nil {
				t.Fatal(err)
			}
			// A run that takes over a record of the same parse charges the record again.
			got := records(d.runs)
			if exact := d.runCharged == got || c.takeHere && d.runCharged > got && d.stats.Resumed > 0; len(d.runs) == 0 || !exact {
				t.Fatalf("a first parse charges %d bytes for %d records of %d bytes and resumes %d elements", d.runCharged, len(d.runs), got, d.stats.Resumed)
			}
			resumed := 0
			for step := range 300 {
				before := records(d.runs)
				start, end, text, edited := 0, 0, "", true
				if c.takeHere {
					start, end, text, edited = g.edit()
				} else {
					i := g.rng.IntN(items + 1)
					del := g.rng.IntN(min(4, items-i) + 1)
					if step%20 == 19 {
						i, del = 0, items // no element is left to reuse
					}
					ins := g.rng.IntN(4)
					if items-del+ins < 30 {
						ins += 30
					}
					start, end, text = 2*i, 2*(i+del), g.items(ins)
					items += ins - del
				}
				if edited {
					if err := d.edit(start, end, text); err != nil {
						t.Fatal(err)
					}
				}
				if _, err := d.parse(o); (err != nil) != g.junk {
					t.Fatalf("step %d: %v", step, err)
				}
				resumed += d.stats.Resumed
				if after := records(d.runs); before+d.runCharged < after {
					t.Fatalf("step %d: %d bytes retained before and %d charged, %d retained after", step, before, d.runCharged, after)
				}
			}
			if resumed == 0 {
				t.Fatal("no run reused an element")
			}
		})
	}
}

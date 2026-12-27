//go:build !sxir_budget_controls_reference

package document_test

import (
	"math/rand/v2"
	"strings"
	"testing"

	. "syntaxir.dev/sxir/internal/runtime/engine"
	"syntaxir.dev/sxir/internal/runtime/state"
	"syntaxir.dev/sxir/pkg/runtime"
)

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
// retained at its start, covers those it leaves: over random edits, on every backend, for a repetition that
// builds a list and one that builds none, and for several repetitions at several positions, among them
// repetitions of alternatives that fail after them or before they record, and repetitions that run again
// where they ran, which take over the record of the parse itself. The slots of a list are counted with its
// list node, so the records are taken without them.
func TestDocumentRunsChargedCoverRetained(t *testing.T) {
	t.Parallel()
	records := func(runs map[state.RunKey]*state.RunRecord) (n, lists uint64) {
		for _, r := range runs {
			n += r.Bytes() - r.ListBytes()
			lists += r.ListBytes()
		}
		return n, lists
	}
	const several = `rule main = group* $$
rule group = "(" other+ ")" / "(" item* "!)" / "(" item* ")" / "<" loop ".>"
rule loop = &(item*) loop "+" / item*
rule item = [ab] ";"
rule other = "c" ";"`
	for _, c := range []struct {
		name, grammar  string
		list, takeHere bool
	}{
		{"list", "rule main = item* $$\nrule item = [ab] \";\"", true, false},
		{"no list", "rule main = item* $$ => 1\nrule item = [ab] \";\"", false, false},
		{"several runs", several, true, true},
	} {
		prog := mustCompile(t, c.grammar)
		for _, b := range []Backend{Closure, Bytecode, BytecodeIterative} {
			t.Run(c.name+"/"+b.String(), func(t *testing.T) {
				t.Parallel()
				g := &runGroups{rng: rand.New(rand.NewPCG(31, 32))}
				flat := strings.Repeat("a;", 100)
				if c.takeHere {
					for range 6 {
						g.groups = append(g.groups, g.group())
					}
					flat = g.text()
				}
				d, err := prog.NewDocumentWith("main", flat, ParseOptions{Backend: b})
				if err != nil {
					t.Fatal(err)
				}
				o := ParseOptions{Backend: b, Limits: runtime.Limits{Memory: 1 << 40}}
				if _, err := d.ParseWith(o); err != nil {
					t.Fatal(err)
				}
				got, lists := records(d.Runs())
				// A run that takes over a record of the same parse charges the record again.
				exact := d.RunCharged() == got || c.takeHere && d.RunCharged() > got && d.Resumed() > 0
				if len(d.Runs()) == 0 || !exact || (lists != 0) != c.list {
					t.Fatalf("a first parse charges %d bytes for %d records of %d bytes, %d of lists, and resumes %d elements", d.RunCharged(), len(d.Runs()), got, lists, d.Resumed())
				}
				items, resumed := 100, 0
				for step := range 300 {
					before, _ := records(d.Runs())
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
						if err := d.Edit(start, end, text); err != nil {
							t.Fatal(err)
						}
					}
					if _, err := d.ParseWith(o); (err != nil) != g.junk {
						t.Fatalf("step %d: %v", step, err)
					}
					resumed += d.Resumed()
					if after, _ := records(d.Runs()); before+d.RunCharged() < after {
						t.Fatalf("step %d: %d bytes retained before and %d charged, %d retained after", step, before, d.RunCharged(), after)
					}
				}
				if resumed == 0 {
					t.Fatal("no run reused an element")
				}
			})
		}
	}
}

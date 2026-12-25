package engine

import (
	"fmt"
	"strings"
	"testing"
)

// TestDocumentSiteRecordsStayLinear checks that a Document keeps the records of run sites and scan
// sites, every site hot from the start of each parse (spec/runtime/parsing.md, "Run Sites"), so
// that the walks of a site that restart at each position share their work as in a parse from
// scratch. Without them the walks of e* that restart at each position of x^n below re-read the rest
// of the run through memo hits of e, and the first parse of the Document counts in proportion to n²
// where a parse from scratch counts in proportion to n.
//
// On the closure engine and both VMs, for each grammar and each length n:
//   - the first parse counts at most the units of the parse of its text from scratch (normative,
//     spec/runtime/documents.md, "Bound of a Document Parse", item 1): no site stays cold, or
//     keeps fewer records, where the parse from scratch keeps them, in or out of a lookahead;
//   - so does each parse after an edit (argued and tested, not proved): an iteration that a parse
//     resumes or takes from a record counts no more than the parse from scratch counts for it,
//     for walks that build lists too;
//   - every parse counts in proportion to n: doubling n at most a little more than doubles the
//     units. Each iteration that a walk evaluates again counts at least the unit of a call, a memo
//     hit included, so this also bounds how often a position is walked, whatever the Document
//     reuses around it.
//     A case with a gap skips this check, naming why the parse from scratch is not linear either,
//     so that it asserts once the gap closes.
func TestDocumentSiteRecordsStayLinear(t *testing.T) {
	// Each grammar parses x^n followed by end, and x^n with mid inserted in its middle; a gap names
	// why the units of its parses are not yet linear in n, which the case then logs instead of
	// asserting, while it still holds every parse to the parse from scratch.
	type grammarCase struct{ grammar, end, mid, gap string }
	grammars := []grammarCase{
		{grammar: "rule main = y* $$\nrule y = e* \"!\" / \"x\"\nrule e = \"x\"", mid: "!"},
		{grammar: "rule main = y* $$\nrule y = e+ \"!\" / \"x\"\nrule e = \"x\"", mid: "!"},
		{grammar: "rule main = y* $$\nrule y = e* \"!\" / z\nrule z = x:\"x\" => $x.Start\nrule e = \"x\"", mid: "!"},
		{grammar: "rule main = y* $$\nrule y = (e \"-\"?)* \"!\" / \"x\"\nrule e = \"x\"", mid: "!"},
		// Walks of one site in and out of a lookahead, which keep their records apart.
		{grammar: "rule main = y* $$\nrule y = &(e* \"?\") e* \"?\" / e* \"!\" / \"x\"\nrule e = \"x\"", mid: "!"},
		// A site whose walks build lists, which share the recorded suffixes.
		{grammar: "rule main = y* $$\nrule y = v:e* \"!\" / w:\"x\"\nrule e = \"x\"", mid: "!"},
		// A scan site, a repetition of one character: a parse from scratch walks it again from each
		// position too.
		{grammar: "rule main = y* $$\nrule y = [x]* \"!\" / \"x\"", mid: "!",
			gap: "class scans have no run-site-like records yet, so the parse from scratch is quadratic too"},
		// Linear-class grammars (sxir lint -classify), whose walks restart at the same positions.
		{grammar: "rule main = (s \";\" / s \".\")* $$\nrule s = e*\nrule e = \"x\"", end: ".", mid: "."},
		{grammar: "rule main = (l \";\" / l \".\")* $$\nrule l = e e*\nrule e = \"x\" \"y\"?", end: ".", mid: "."},
	}
	type edit struct {
		name string
		// at returns the edit of a text of length n of the case c: replace [a, b) by ins.
		at func(n int, c grammarCase) (a, b int, ins string)
	}
	edits := []edit{
		{"an append", func(n int, c grammarCase) (int, int, string) { return n - len(c.end), n - len(c.end), "x" }},
		{"an insertion in the middle", func(n int, c grammarCase) (int, int, string) { return n / 2, n / 2, c.mid }},
		{"the deletion of that insertion", func(n int, _ grammarCase) (int, int, string) { return n / 2, n/2 + 1, "" }},
		{"a replacement at the start", func(int, grammarCase) (int, int, string) { return 0, 1, "x" }},
	}
	sizes := []int{200, 400, 800, 1600}
	for _, g := range grammars {
		prog := mustCompile(t, g.grammar)
		for _, b := range []Backend{Closure, Bytecode, BytecodeIterative} {
			// units[k][i] are the units of parse k (0 the first, k the parse after edit k) at sizes[i].
			units := make([][]uint64, 1+len(edits))
			for k := range units {
				units[k] = make([]uint64, len(sizes))
			}
			for i, n := range sizes {
				text := strings.Repeat("x", n) + g.end
				d, err := prog.NewDocumentWith("main", text, ParseOptions{Backend: b})
				if err != nil {
					t.Fatal(err)
				}
				for k := 0; k <= len(edits); k++ {
					what := "the first parse"
					if k > 0 {
						e := edits[k-1]
						what = "the parse after " + e.name
						a, z, ins := e.at(len(text), g)
						if err := d.Edit(a, z, ins); err != nil {
							t.Fatal(err)
						}
						text = text[:a] + ins + text[z:]
					}
					if _, err := d.ParseWith(withComputeReport(d, &units[k][i])); err != nil {
						t.Fatal(err)
					}
					var u0 uint64
					if _, err := prog.ParseWith("main", text, ParseOptions{Backend: b, ComputeReport: &u0}); err != nil {
						t.Fatal(err)
					}
					if units[k][i] > u0 {
						t.Errorf("%q %s n=%d: %s counts %d units, the parse of its text from scratch %d", g.grammar, b, n, what, units[k][i], u0)
					}
				}
			}
			t.Run(fmt.Sprintf("%q/%s/linear", g.grammar, b), func(t *testing.T) {
				if g.gap != "" {
					t.Skipf("not yet linear: %s; units by parse and n %v", g.gap, units)
				}
				for k := range units {
					for i := 1; i < len(sizes); i++ {
						if units[k][i] > units[k][i-1]*9/4 {
							t.Errorf("parse %d counts %d units at n=%d and %d at n=%d: not linear", k, units[k][i-1], sizes[i-1], units[k][i], sizes[i])
						}
					}
				}
			})
		}
	}
}

// withComputeReport returns the parse options of the Document d with the total of its units reported to u.
func withComputeReport(d interface{ ParseDefaults() ParseOptions }, u *uint64) ParseOptions {
	o := d.ParseDefaults()
	o.ComputeReport = u
	return o
}

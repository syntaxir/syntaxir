package flowlower_test

import (
	"context"
	"regexp"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/analysis/commitsites"
	"syntaxir.dev/sxir/internal/frontend"
	"syntaxir.dev/sxir/internal/frontend/parser"
	"syntaxir.dev/sxir/internal/ir/code"
	"syntaxir.dev/sxir/internal/ir/code/flow"
	"syntaxir.dev/sxir/internal/middleend/checkfacts"
	"syntaxir.dev/sxir/internal/middleend/corepass"
	"syntaxir.dev/sxir/internal/middleend/execlower"
	"syntaxir.dev/sxir/internal/middleend/flowlower"
	"syntaxir.dev/sxir/internal/middleend/flowlower/lowerdata"
	"syntaxir.dev/sxir/internal/middleend/flowpass"
	"syntaxir.dev/sxir/internal/pass/pipe"
)

// lowerCommits lowers the local rules of the Node table that the default settings build of src, with
// the commit points of its module when commits is set, and returns each rule's function as text by
// rule name and kind. Each function then runs through the Flow passes, verified after each, and is
// converted to the Exec stage, which checks that every operation it calls has a primitive.
func lowerCommits(t *testing.T, src string, commits bool) map[string]string {
	t.Helper()
	return lowerCommitsWith(t, src, commits, lowerdata.Options{})
}

// lowerCommitsWith is lowerCommits with the options base, to which it adds the commit points and,
// for the framed functions, Node.
func lowerCommitsWith(t *testing.T, src string, commits bool, base lowerdata.Options) map[string]string {
	t.Helper()
	g, err := parser.Parse(src)
	if err != nil {
		t.Fatal(err)
	}
	res, err := frontend.RunDefault(g, checkfacts.Source{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	m, err := commitsites.Executed(res, nil)
	if err != nil {
		t.Fatal(err)
	}
	var c *corepass.Commits
	if commits {
		c = corepass.ComputeCommits(m, corepass.Compute(m, nil), nil)
	}
	out := map[string]string{}
	add := func(key string, f *code.Module, err error) {
		if err != nil {
			t.Fatalf("%s: %v", key, err)
		}
		out[key] = code.FuncStringIn(f, flow.FuncOf(f))
		f, _, err = flowpass.Run(f, flowpass.RunOptions{VerifyEach: true})
		if err != nil {
			t.Fatalf("%s in the Flow passes: %v", key, err)
		}
		u, err := pipe.Execute(context.Background(), &pipe.Run{Stop: true}, pipe.Of(flowpass.Finishing), code.At[code.Flow]{}.With(f))
		if err != nil {
			t.Fatalf("%s at the end of the Flow passes: %v", key, err)
		}
		if _, err := execlower.Lower(u.Module()); err != nil {
			t.Fatalf("%s at the Exec stage: %v", key, err)
		}
	}
	for _, r := range m.Rules {
		if r == nil {
			continue
		}
		// The local function of the typed runtime and the framed function of the Node runtime.
		if flowlower.LocalRule(r) {
			o := base
			o.Commits = c
			f, err := flowlower.Lower(m, r, r.Name, o)
			add(r.Name+" local", f, err)
		}
		if flowlower.FramedBody(r.Body) {
			o := base
			o.Node, o.Commits = true, c
			f, err := flowlower.LowerFrame(m, r, r.Body, r.Scope, r.Want, r.Name, o)
			add(r.Name+" framed", f, err)
		}
	}
	return out
}

// commitOps are the operations and the immediate that only a lowering with commit points emits.
var commitOps = []string{"flow.commit(", "flow.minReached(", "flow.scanHot(", "flow.anchor(", "flow.unanchor(", " commit])"}

// TestLowerCommits checks the commit points that the lowering emits with the commit sites of the
// module: an anchor at the start of every node on a path to a site or to a committed call, released
// where the node matches; a commit after the zero-progress check of a repetition's iteration, and
// after the chunk check of a scan's, guarded by the counts of the enclosing repetitions with a
// minimum (and of the scan, against its hot threshold); a committed call to a frame that reaches a
// site, and none to one that does not; and a choice's anchor keeping what its later alternatives
// read. Without the commit sites the same functions have none of these operations.
func TestLowerCommits(t *testing.T) {
	t.Parallel()
	anchor := regexp.QuoteMeta("flow.anchor([keep 0 utf16 0], $pos)")
	for _, tc := range []struct {
		name, src string
		// want lists, by function, patterns that its text matches in this order.
		want map[string][]string
		// none lists the functions with no commit point.
		none []string
	}{
		{"repetition", "@start\nrule main = xs:item* $$\nrule item = [a-z]",
			map[string][]string{
				"main local": {anchor, anchor, anchor, `loop loop\.1`, `flow\.callRule\(\[rule 1 level 0\]\)`,
					`if \(\$pos == x\d+\) \{\n\s*break loop\.1\n\s*\}\n\s*flow\.commit\(\)\n\s*continue loop\.1`,
					`flow\.unanchor\(x7\)`, `flow\.unanchor\(x4\)`, `flow\.atEnd`, `flow\.unanchor\(x1\)`},
			}, []string{"item local", "item framed"}},
		{"guard of an enclosing repetition", "@start\nrule main = ((hdr rec*) #repeat(2))? tail\nrule hdr = \"h\"\nrule rec = \"r\"\nrule tail = \"t\"",
			map[string][]string{
				"main local": {`flow\.callRule\(\[rule 2 level 0\]\)`, `x\d+ = flow\.minReached\(x12, 2\)\n\s*flow\.commit\(x\d+\)`,
					`x\d+ = flow\.minReached\(x12, 2\)\n\s*flow\.commit\(x\d+\)`, `flow\.callRule\(\[rule 3 level 0\]\)`},
			}, []string{"hdr local", "rec local", "tail local"}},
		{"scan and committed calls", "@start\nrule main = (h \"!\")? (h \"?\")? h rest\nrule h = cs:[a-z]*\nrule rest = .*",
			map[string][]string{
				"main local": {anchor, `flow\.callRule\(\[rule 1 level 0\]\)`, `flow\.callRule\(\[rule 1 level 0\]\)`,
					`flow\.callRule\(\[rule 1 level 0 commit\]\)`, `flow\.callRule\(\[rule 2 level 0 commit\]\)`, `flow\.unanchor\(x1\)`},
				"h local": {anchor, anchor, `x8 = flow\.scanHot\(\[site 2\]\)`, `loop loop\.1`, `flow\.scanReach`,
					`x\d+ = flow\.minReached\(x6, x8\)\n\s*flow\.commit\(x\d+\)\n\s*continue loop\.1`},
				"rest local": {anchor, `x5 = flow\.scanHot\(\[site 4\]\)`, `flow\.minReached\(x3, x5\)`},
			}, nil},
		{"committed call", "@start\nrule main = \"a\" r\nrule r = xs:item* $$\nrule item = [a-z]",
			map[string][]string{
				"main local":  {anchor, `flow\.matchLit`, `flow\.callRule\(\[rule 1 level 0 commit\]\)`, `flow\.unanchor\(x1\)`},
				"main framed": {anchor, `flow\.callRule\(\[rule 1 level 0 commit\]\)`},
				"r local":     {`flow\.callRule\(\[rule 2 level 0\]\)`, `flow\.commit\(\)`},
			}, []string{"item local"}},
		{"choice", "@start\nrule main = \"[\" xs:item* \"]\" / \"#\" rest\nrule item = [a-z] \",\"?\nrule rest = .*",
			map[string][]string{
				"main local": {regexp.QuoteMeta("x1 = flow.anchor([keep 4 utf16 2], $pos)"), `flow\.callRule\(\[rule 1 level 0\]\)`,
					`flow\.commit\(\)`, `flow\.callRule\(\[rule 2 level 0 commit\]\)`, `flow\.unanchor\(x1\)`},
			}, []string{"item local"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			on := lowerCommits(t, tc.src, true)
			for key, parts := range tc.want {
				text, ok := on[key]
				if !ok {
					t.Fatalf("no function %q", key)
				}
				at := 0
				for _, part := range parts {
					loc := regexp.MustCompile(part).FindStringIndex(text[at:])
					if loc == nil {
						t.Fatalf("%s: no %s after offset %d in\n%s", key, part, at, text)
					}
					at += loc[1]
				}
			}
			for key, text := range on {
				if a, u := strings.Count(text, "flow.anchor("), strings.Count(text, "flow.unanchor("); a != u {
					t.Errorf("%s: %d anchors and %d releases in\n%s", key, a, u, text)
				}
			}
			for _, key := range tc.none {
				if _, ok := on[key]; !ok {
					t.Fatalf("no function %q", key)
				}
				if op := commitOp(on[key]); op != "" {
					t.Errorf("%s: %s in a function with no commit point:\n%s", key, op, on[key])
				}
			}
			for key, text := range lowerCommits(t, tc.src, false) {
				if op := commitOp(text); op != "" {
					t.Errorf("%s: %s without the commit sites:\n%s", key, op, text)
				}
			}
		})
	}
}

// TestLowerCommitsWithoutSites checks that the commit sites of a module with none leave its
// functions as the lowering without them makes them, byte for byte.
func TestLowerCommitsWithoutSites(t *testing.T) {
	t.Parallel()
	for _, src := range []string{
		"@start\nrule main = \"a\" \"b\"",
		"@start\nrule main = &(xs:item*) [a-z] \"!\"\nrule item = [a-z]",
		"@start\nrule main = (xs:item* \";\")? \"!\"\nrule item = [a-z]",
	} {
		on, off := lowerCommits(t, src, true), lowerCommits(t, src, false)
		if len(on) != len(off) {
			t.Fatalf("%q: %d functions with the commit sites, %d without", src, len(on), len(off))
		}
		for key, text := range off {
			if on[key] != text {
				t.Errorf("%q: %s differs with the commit sites:\n%s\nwithout:\n%s", src, key, on[key], text)
			}
		}
	}
}

// commitOp returns the first of commitOps in text, or "".
func commitOp(text string) string {
	for _, op := range commitOps {
		if strings.Contains(text, op) {
			return op
		}
	}
	return ""
}

// TestLowerCommitsResumedScan checks that the walk of a scan that resumes its run in a Document
// parse is no commit site: a Document parse runs in no committed frame. Lowered with Resume, the scan
// of rest, a commit site, has a resuming walk beside its ordinary walk, and the function holds the
// commit points of the ordinary walk only, as many as without Resume.
func TestLowerCommitsResumedScan(t *testing.T) {
	t.Parallel()
	const src = "@start\nrule main = (h \"!\")? (h \"?\")? h rest\nrule h = cs:[a-z]*\nrule rest = .*"
	plain := lowerCommitsWith(t, src, true, lowerdata.Options{Document: true})
	resumed := lowerCommitsWith(t, src, true, lowerdata.Options{Document: true, Resume: true})
	const key = "rest local"
	if !strings.Contains(resumed[key], "flow.resumeStart(") || strings.Contains(plain[key], "flow.resumeStart(") {
		t.Fatalf("%s: only the lowering with Resume resumes the scan\n with Resume:\n%s\n without:\n%s", key, resumed[key], plain[key])
	}
	for _, op := range []string{"flow.commit(", "flow.scanHot("} {
		if n, want := strings.Count(resumed[key], op), strings.Count(plain[key], op); n != want || want == 0 {
			t.Errorf("%s: %d calls of %s with Resume, %d without: the resuming walk commits\n%s", key, n, op, want, resumed[key])
		}
	}
}

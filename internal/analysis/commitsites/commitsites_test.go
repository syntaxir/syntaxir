package commitsites

import (
	"fmt"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/frontend"
	"syntaxir.dev/sxir/internal/frontend/parser"
	"syntaxir.dev/sxir/internal/ir/core"
	"syntaxir.dev/sxir/internal/middleend/checkfacts"
	"syntaxir.dev/sxir/internal/middleend/corepass"
	"syntaxir.dev/sxir/internal/pass"
	"syntaxir.dev/sxir/pkg/grammar/ast"
)

// verdicts reports the commit sites of src as "rule@line:col: verdict", a verdict being "site",
// "site, minimum tested" or the reason.
func verdicts(t *testing.T, src string) map[string]string {
	t.Helper()
	g, err := parser.Parse(src)
	if err != nil {
		t.Fatal(err)
	}
	r, err := Analyze(g, nil)
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]string{}
	for _, s := range r.Sites {
		v := "site"
		if s.MinTested {
			v += ", minimum tested"
		}
		out[fmt.Sprintf("%s@%d:%d", s.Rule, s.Pos.Line, s.Pos.Col)] = v
	}
	for _, s := range r.Refused {
		out[fmt.Sprintf("%s@%d:%d", s.Rule, s.Pos.Line, s.Pos.Col)] = s.Reason
	}
	return out
}

// TestCommitSites checks the verdicts on the grammars that record 088's tests and the reader-input
// proof name: repetitions that the conditions keep from being commit sites, and ones that are.
func TestCommitSites(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, src string
		// want maps a repetition, rule@line:col, to a prefix of its verdict.
		want map[string]string
	}{
		{"top level", "@start\nrule main = xs:item* $$\nrule item = [a-z]",
			map[string]string{"main@2:16": "site"}},
		{"stream with text", "@start\nrule main = xs:rec* #stream => text($xs)\nrule rec = [a-z]+ \";\"",
			map[string]string{"main@2:16": "condition 4", "rec@3:12": "rule rec never runs"}},
		{"predicate text", "@start\nrule main = h:header items:rec* { text($h) != \"\" }\nrule header = [a-z]+ \":\"\nrule rec = [a-z]+ \";\"",
			map[string]string{"main@2:28": "condition 4"}},
		{"string node text", "@start\nrule main = h:header items:rec* { text($h) != \"\" }\nrule header = \"h\"\nrule rec = [a-z]+ \";\"",
			map[string]string{"main@2:28": "site", "rec@4:12": "condition 2"}},
		{"trivia before both", "@start\nrule main = ws \"[\" xs:item* \"]\" / ws \"#\" rest\nrule ws = \" \"*\nrule item = [a-z] \",\"?\nrule rest = .*",
			map[string]string{"main@2:23": "condition 3", "ws@3:11": "site", "rest@5:13": "site"}},
		{"disjoint alternatives", "@start\nrule main = \"[\" xs:item* \"]\" / \"#\" rest\nrule item = [a-z] \",\"?\nrule rest = .*",
			map[string]string{"main@2:20": "site", "rest@4:13": "site"}},
		{"repeat two", "@start\nrule main = ((hdr rec*) #repeat(2))? tail\nrule hdr = \"h\"\nrule rec = \"r\"\nrule tail = \"t\"",
			map[string]string{"main@2:14": "site, minimum tested", "main@2:19": "site, minimum tested"}},
		{"missing later", "@start\nrule main = \"[\" xs:item* \"]\" / \";\" #missing tail\nrule item = [a-z]\nrule tail = \"t\"",
			map[string]string{"main@2:20": "condition 3"}},
		{"missing taken", "@start\nrule main = \";\" #missing \"[\" xs:item* \"]\" / \"[\" tail\nrule item = [a-z] \",\"?\nrule tail = \"t\"",
			map[string]string{"main@2:33": "condition 3: alternative 1"}},
		{"call under optional", "@start\nrule main = (r)? \"x\"\nrule r = items:item* \"end\"\nrule item = [a-z]",
			map[string]string{"r@3:16": "condition 2"}},
		{"call under repetition", "@start\nrule main = r*\nrule r = item+ \";\"\nrule item = [a-z]",
			map[string]string{"main@2:13": "site", "r@3:10": "condition 2"}},
		{"cut under optional", "@start\nrule main = (\"<\" xs:(\"a\" #cut \"b\")*)? tail\nrule tail = \"t\"",
			map[string]string{"main@2:21": "condition 2: its element has a cut"}},
		{"cut at top", "@start\nrule main = \"<\" xs:(\"a\" #cut \"b\")* tail\nrule tail = \"t\"",
			map[string]string{"main@2:20": "site"}},
		{"discard", "@start\nrule main = \"<\" -(item*) \">\"\nrule item = [a-z]",
			map[string]string{"main@2:19": "site"}},
		{"label", "@start\nrule main = \"<\" (xs:item*) @error(\"items\") \">\"\nrule item = [a-z]",
			map[string]string{"main@2:21": "site"}},
		{"lookahead", "@start\nrule main = &(xs:item*) .*\nrule item = [a-z]",
			map[string]string{"main@2:18": "condition 2: inside a lookahead", "main@2:25": "site"}},
		{"left recursion", "@start\nrule main = e\nrule e = e \"+\" n / n\nrule n = [0-9]+",
			map[string]string{"n@4:10": "rule n never runs"}},
		{"inline action", "@start\nrule main = (xs:item* => len($xs)) \";\"\nrule item = [a-z]",
			map[string]string{"main@2:17": "site"}},
		{"guarded three deep", "@start\nrule main = (a)? \"x\"\nrule a = b\nrule b = c\nrule c = items:item* \"end\"\nrule item = [a-z]",
			map[string]string{"c@5:16": "condition 2"}},
		{"guarded through recursion", "@start\nrule main = p\nrule p = \"(\" q\nrule q = (p)? r\nrule r = items:item* \"end\"\nrule item = [a-z]",
			map[string]string{"r@5:16": "condition 2"}},
		{"loose cut in a rest", "@start\nrule main = (xs:item* (\";\" #cut item)*)? tail\nrule item = [a-z]\nrule tail = .*",
			map[string]string{"main@2:17": "condition 2: an item after it can fail", "main@2:23": "condition 2: its element has a cut", "tail@4:13": "site"}},
		{"loose cut in a guarded rest", "@start\nrule main = (r)? tail\nrule r = xs:item* (\";\" #cut item)*\nrule item = [a-z]\nrule tail = .*",
			map[string]string{"r@3:13": "condition 2: an item after it can fail", "r@3:19": "condition 2: its element has a cut"}},
		{"maximum then predicate", "@start\nrule main = xs:(item #repeat(0, 2)) { false }\nrule item = [a-z]",
			map[string]string{"main@2:17": "site"}},
		{"lookahead in the element", "@start\nrule main = xs:(!\"end\" item)* \"!\"\nrule item = [a-z]",
			map[string]string{"main@2:16": "site"}},
		{"class alternative", "@start\nrule main = \"\u00e9\" xs:item* \"!\" / [\u00e0-\u00e4] \"y\"\nrule item = [a-z]",
			map[string]string{"main@2:20": "site"}},
		{"nullable first terminal", "@start\nrule main = \"q\" xs:item* \"!\" / (\"z\" / _) \"q\" item*\nrule item = [a-z]",
			map[string]string{"main@2:20": "condition 3: alternative 2 of a choice above it is not first-terminal"}},
		{"recovery in the taken alternative", "@start\nrule main = (\"h\" #recover(skip=[a-z]*)) \";\" xs:item* \"!\" / \"z\" \"y\"\nrule item = [0-9]",
			map[string]string{"main@2:48": "condition 3: alternative 1 of a choice above it can begin with"}},
		{"left recursion in the taken alternative", "@start\nrule main = e \";\" xs:item* \"!\" / \"z\" \"y\"\nrule e = e \"+\" \"a\" / \"a\"\nrule item = [0-9]",
			map[string]string{"main@2:22": "condition 3: alternative 1 of a choice above it can begin with"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got := verdicts(t, tc.src)
			for k, want := range tc.want {
				if !strings.HasPrefix(got[k], want) {
					t.Errorf("%s = %q, want a verdict that starts with %q\n%v", k, got[k], want, got)
				}
			}
		})
	}
}

// TestCommitChoiceKeep checks the offsets that a choice on a committed path keeps: every first
// terminal counts as at least the longest encoding of a character, since a guard that tests it
// decodes the whole character at the choice's start.
func TestCommitChoiceKeep(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, src   string
		utf8, utf16 int
	}{
		{"short literal", "@start\nrule main = \"q\" xs:item* \"!\" / \"a\" \"y\"\nrule item = [a-z]", 4, 2},
		{"class", "@start\nrule main = \"é\" xs:item* \"!\" / [à-ä] \"y\"\nrule item = [a-z]", 4, 2},
		{"long literal", "@start\nrule main = \"q\" xs:item* \"!\" / \"abcdef\" \"y\"\nrule item = [a-z]", 6, 6},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			g, err := parser.Parse(tc.src)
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
			if len(c.Choices) != 1 {
				t.Fatalf("got %d kept choices, want 1: %v", len(c.Choices), c.Choices)
			}
			for _, k := range c.Choices {
				if k.KeepUTF8 != tc.utf8 || k.KeepUTF16 != tc.utf16 {
					t.Errorf("the choice keeps %d bytes and %d UTF-16 units, want %d and %d", k.KeepUTF8, k.KeepUTF16, tc.utf8, tc.utf16)
				}
			}
		})
	}
}

// TestCommitCopies checks the verdicts on the copies of a repetition in the executed module: a
// twin is a rule of its own, so the copy of xs:item* in the twin of r, called under an optional, is
// refused while the copy in r is a site, and the report refuses the repetition; a scan that
// replaces a commit site is one.
func TestCommitCopies(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, src string
		// sites and refused count the copies of the repetition at line:col in the module.
		pos            ast.Pos
		sites, refused int
		report         string
	}{
		{"twin", copiesSrcs["twin"], ast.Pos{Line: 3, Col: 13}, 1, 1, "condition 2"},
		{"scan", copiesSrcs["scan"], ast.Pos{Line: 2, Col: 32}, 1, 0, "site"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			g, err := parser.Parse(tc.src)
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
			sites, refused, scans := 0, 0, 0
			for _, r := range m.Rules {
				if r == nil {
					continue
				}
				core.Walk(r.Body, func(x core.Node) {
					e, ok := m.Origin.Of(x).(*ast.Repeat)
					if !ok || e.Diagnostic().Line != tc.pos.Line || e.Diagnostic().Col != tc.pos.Col {
						return
					}
					if _, ok := x.(*core.Scan); ok {
						scans++
					}
					if _, ok := c.Sites[x]; ok {
						sites++
					}
					if _, ok := c.Refused[x]; ok {
						refused++
					}
				})
			}
			if sites != tc.sites || refused != tc.refused {
				t.Errorf("%d copies are sites and %d refused, want %d and %d", sites, refused, tc.sites, tc.refused)
			}
			if tc.name == "scan" && scans != 1 {
				t.Errorf("%d scans, want 1", scans)
			}
			got := verdicts(t, tc.src)
			for k, v := range got {
				if strings.HasSuffix(k, fmt.Sprintf("@%d:%d", tc.pos.Line, tc.pos.Col)) {
					if !strings.HasPrefix(v, tc.report) {
						t.Errorf("%s = %q, want a verdict that starts with %q", k, v, tc.report)
					}
					return
				}
			}
			t.Errorf("no verdict at %d:%d: %v", tc.pos.Line, tc.pos.Col, got)
		})
	}
}

// TestCommitScanSiteRepeats probes the scan sites that stay repetitions in the executed module: a
// scan site that builds a value, and every scan site when the pass scans is off. In
// main = (h "!")? (h "?")? h rest with h = cs:[a-z]*, the walks of the two optionals make the site
// hot, so on 20 letters and ";" the third walk looks up the record of its start at its T-th
// character: the repetition is a commit site, whose commit points must wait for that lookup
// (record 088, Analysed module).
func TestCommitScanSiteRepeats(t *testing.T) {
	t.Parallel()
	src := "@start\nrule main = (h \"!\")? (h \"?\")? h rest\nrule h = cs:[a-z]*\nrule rest = .*"
	for _, tc := range []struct {
		name     string
		settings []string
	}{{"scans on", nil}, {"scans off", []string{corepass.PassScans}}} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			g, err := parser.Parse(src)
			if err != nil {
				t.Fatal(err)
			}
			res, err := frontend.RunDefault(g, checkfacts.Source{}, nil)
			if err != nil {
				t.Fatal(err)
			}
			settings, err := pass.Settings{}.Without(tc.settings...)
			if err != nil {
				t.Fatal(err)
			}
			m, err := executed(res, nil, settings)
			if err != nil {
				t.Fatal(err)
			}
			c := corepass.CommitsOf(corepass.NewAnalyses(nil), m)
			found := false
			for _, r := range m.Rules {
				if r == nil || r.Name != "h" {
					continue
				}
				core.Walk(r.Body, func(x core.Node) {
					if n, ok := x.(*core.Repeat); ok && n.ScanSite != 0 {
						if _, site := c.Sites[n]; site {
							found = true
						}
					}
				})
			}
			if !found {
				t.Errorf("no repetition of h with a scan site is a commit site\n%s", printed(m))
			}
		})
	}
}

func printed(m *core.Module) string {
	var b strings.Builder
	corepass.Print(&b, m)
	return b.String()
}

package commitsites

import (
	"fmt"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/frontend/parser"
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

package elaborate_test

import (
	"slices"
	"testing"

	"syntaxir.dev/sxir/internal/frontend/check"
	"syntaxir.dev/sxir/internal/frontend/elaborate"
	"syntaxir.dev/sxir/internal/ir/core"
	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/internal/testing/compiletest"
)

// TestMergedRules checks which value-free twins the build marks as those of merged rules
// (core.Policy.Merged, "Evaluations of Rules" in spec/runtime/parsing.md): those of the rules reached with
// and without their values that have a run site whose iterations have values, and of the rules reached
// so that these call. The settings that leave out run sites and scan sites do not change them.
func TestMergedRules(t *testing.T) {
	const tail = "\nrule r = e*\nrule e = \"ab\" c\nrule c = \"q\"?\n"
	for _, c := range []struct {
		name, src string
		want      []string
	}{
		{"records", codegentest.MergedRecordsGrammar, []string{"c", "e", "r"}},
		{"text capture", codegentest.MergedCaptureGrammar, []string{"c", "e", "g", "t"}},
		{"no repetition", codegentest.UnmergedTwinGrammar, nil},
		{"only the rule reached", "@start\nrule main = (r \".\")* $$" + tail, nil},
		{"only the twin reached", "@start\nrule main = (-r \".\")* $$" + tail, nil},
		{"only the twin reached from the start rule", "@start\nrule main = (-r \".\")* $$\nrule other = r" + tail, nil},
		{"a repetition walked once from each position", "@start\nrule main = r \"!\" / -r" + tail, nil},
		{"iterations without values", "@start\nrule main = (r \"!\" / -r \".\")* $$\nrule r = \"x\" -(e*)\nrule e = \"ab\" c\nrule c = \"q\"?\n", nil},
		{"iterations of one character", "@start\nrule main = (r \"!\" / -r \".\")* $$\nrule r = [ab]*\n", nil},
		{"calls in a lookahead, a discard, an atomic and a capture", "@start\nrule main = ((r / a / b / d / f) \"!\" / -(r / a / b / d / f) \".\")* $$\n" +
			"rule r = e* &a -b (d) #atomic x:f\nrule e = \"ab\" \"q\"?\nrule a = \"a\" \"1\"\nrule b = \"b\" \"1\"\nrule d = \"d\" \"1\"\nrule f = \"f\" \"1\"\n",
			[]string{"a", "b", "d", "e", "f", "r"}},
		{"rules that only call a merged rule", "@start\nrule main = (p \"!\" / -p \".\")* $$\nrule p = \"p\" r" + tail, []string{"c", "e", "r"}},
	} {
		for _, opts := range []check.Options{{}, {NoRunSites: true}, {NoScanSites: true}} {
			m, err := elaborate.CoreFrom(compiletest.Program(t, c.src, opts), false)
			if err != nil {
				t.Fatal(err)
			}
			if err := core.Verify(m); err != nil {
				t.Fatal(err)
			}
			var got []string
			for _, r := range m.Rules {
				if r != nil && r.Policy.Merged {
					got = append(got, r.Name)
				}
			}
			slices.Sort(got)
			if !slices.Equal(got, c.want) {
				t.Errorf("%s, NoRunSites %v, NoScanSites %v: merged %v, want %v", c.name, opts.NoRunSites, opts.NoScanSites, got, c.want)
			}
		}
	}
}

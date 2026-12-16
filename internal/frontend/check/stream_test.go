package check

import (
	"strings"
	"testing"
)

func TestStreamPragmaRejectsArguments(t *testing.T) {
	t.Parallel()
	if _, err := parseTest(`rule main = "a"* #stream(x="y")`); err == nil {
		t.Fatal("accepted arguments to #stream")
	}
}

// TestStreamPredicatesOfElementSeeItsCaptures requires a predicate inside a #stream repetition to
// see the captures of its own element only (spec/language/predicates.md): a capture of the element
// may have the name of one made before the repetition, which the predicate then does not read, and
// a read of a capture from before the repetition is rejected for its visibility. A variable bound
// before the repetition carries a value into it.
func TestStreamPredicatesOfElementSeeItsCaptures(t *testing.T) {
	t.Parallel()
	const rules = "\nrule header = \"(\" \"y\" \")\"\nrule rec = \"x\" \";\"\n"
	const hidden = "capture $h is not visible in a repetition element"
	for _, tc := range []struct {
		name, src, want string
	}{
		{"shadowing capture", "@start\nrule main = h:header (h:rec {text($h) == \"x;\"})* #stream $$" + rules, ""},
		{"own capture", "@start\nrule main = h:header (r:rec {text($r) == \"x;\"})* #stream $$" + rules, ""},
		{"capture before the repetition", "@start\nrule main = h:header (r:rec {text($h) != \"\"})* #stream $$" + rules, hidden},
		{"variable", "var v string\n@start\nrule main = h:header {v := text($h)} (r:rec {v != \"\"})* #stream $$" + rules, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if tc.want == "" {
				if msg := compileMessage(t, tc.src); msg != "" {
					t.Fatalf("rejected: %s", msg)
				}
				return
			}
			if got := compileError(t, tc.src); !strings.Contains(got, tc.want) {
				t.Fatalf("error %q, want %q", got, tc.want)
			}
		})
	}
}

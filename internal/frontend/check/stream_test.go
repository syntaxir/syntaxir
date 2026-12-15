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

// TestStreamPredicatesOfBodyReadCutText requires the predicates of a #stream repetition's body to
// obey the rule for the predicates after it: a stream does not hold the input before the end of the
// last element it delivered, so a predicate that runs once per element cannot take the text of a
// node made before the repetition. Each element reads the captures of the body itself, which is
// allowed, and a string node before the repetition, whose text a stream keeps, is allowed too.
func TestStreamPredicatesOfBodyReadCutText(t *testing.T) {
	t.Parallel()
	const header = "\nrule header = \"(\" \"y\" \")\"\nrule rec = \"x\" \";\"\n"
	for _, tc := range []struct {
		name, src, want string
	}{
		{"body predicate", "@start\nrule main = h:header (r:rec ?{ text($h) != \"\" })* #stream $$" + header, "text of capture h"},
		{"nested group", "@start\nrule main = h:header ((r:rec) (?{ text($h) != \"\" }))* #stream $$" + header, "text of capture h"},
		{"body alternative", "@start\nrule main = h:header (r:rec / ?{ text($h) != \"\" } rec)* #stream $$" + header, "text of capture h"},
		{"own element capture", "@start\nrule main = h:header (r:rec ?{ text($r) != \"\" })* #stream $$" + header, ""},
		{"string node before", "@start\nrule main = h:\"q\" (r:rec ?{ text($h) != \"\" })* #stream $$" + header, ""},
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

package check

import (
	"strings"
	"testing"
)

// A name is made by an alternative when one of its captures in that alternative is always made,
// as in a sequence, so a choice makes a name when every alternative that may match makes it. A
// capture that may not be made in one alternative leaves the name optional.
func TestChoiceMadeByEveryAlternative(t *testing.T) {
	t.Parallel()
	for _, src := range []string{
		`rule main int = ((x:"a")? x:"b" / x:"c") "d" => $x.Start`,
		`rule main int = (x:"b" (x:"a")? / x:"c") "d" => $x.Start`,
		`rule main int = (x:"a")? x:"b" "d" => $x.Start`,
	} {
		if got := compileMessage(t, src); got != "" {
			t.Errorf("%s\ncompile error = %q", src, got)
		}
	}
	for _, src := range []string{
		`rule main int = ((x:"a")? "b" / x:"c") "d" => $x.Start`,
		`rule main int = ((x:"a")? x:"b" / "c") "d" => $x.Start`,
	} {
		if got := compileMessage(t, src); !strings.Contains(got, "may be nil") {
			t.Errorf("%s\ncompile error = %q, want the may-be-nil error: a name that some alternative does not make is optional", src, got)
		}
	}
}

// A capture of an alternative that never matches adds nothing to a name that a live alternative
// captures, even as a capture that may not be made: it is not nil in the choice, and it is not a
// side capture either.
func TestChoiceNeverMatchingAlternativeKeepsLiveCaptures(t *testing.T) {
	t.Parallel()
	const decls = "rule s string = \"s\" => \"s\"\nrule n int = \"1\" => 1\n"
	for _, src := range []string{
		"rule main *string = ((x:s)? \"b\" / _|_ x:n) \"d\" => $x",
		"rule main bool = ((x:s)? \"b\" / _|_ x:n) \"d\" => $x != nil && $x == \"s\"",
		"rule main *int = y:(((x:n)? \"b\" / _|_ x:s) \"d\") => $y.$x",
	} {
		if got := compileMessage(t, decls+src); got != "" {
			t.Errorf("%s\ncompile error = %q", src, got)
		}
	}
}

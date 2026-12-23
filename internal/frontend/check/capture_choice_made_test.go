package check

import "testing"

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
		if got := compileMessage(t, src); got == "" {
			t.Errorf("%s\ncompiles, want an error: a name that some alternative does not make is optional", src)
		}
	}
}

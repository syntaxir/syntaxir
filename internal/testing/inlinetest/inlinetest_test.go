package inlinetest

import (
	"bytes"
	"testing"
)

// TestDecisionsCompileAnew checks that a second build of the same package prints its decisions too, and under
// another key of the build cache, so that it does not depend on the output that the cache holds.
func TestDecisionsCompileAnew(t *testing.T) {
	for range 2 {
		if out := Decisions(t, "", "."); !bytes.Contains(out, []byte("can inline complete with cost")) && !bytes.Contains(out, []byte("cannot inline complete:")) {
			t.Errorf("no decision about complete in\n%s", out)
		}
	}
}

// TestCompleteRejectsASilentBuild checks that a build that printed nothing, or the output of one package of
// two, is reported as such.
func TestCompleteRejectsASilentBuild(t *testing.T) {
	one := []byte("# example.com/a\n./a.go:1:6: can inline f with cost 4 as: func() {  }\n")
	for _, c := range []struct {
		out []byte
		n   int
		ok  bool
	}{{nil, 1, false}, {one, 1, true}, {one, 2, false}} {
		if err := complete(c.out, c.n); (err == nil) != c.ok {
			t.Errorf("complete(%q, %d) = %v", c.out, c.n, err)
		}
	}
}

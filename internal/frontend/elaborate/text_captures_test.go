package elaborate_test

import (
	"fmt"
	"slices"
	"testing"

	"syntaxir.dev/sxir/internal/frontend/elaborate"
	"syntaxir.dev/sxir/internal/ir/core"
	"syntaxir.dev/sxir/internal/testing/codegentest"
)

// TestTextCaptures checks which captures of codegentest.TextCaptures the build marks as text captures
// (core.Capture.Text), by rule and name: those that the rule reads only as text and that call a
// span-valued rule without an action that is never memoized outside Documents. A capture read as a
// node, one that calls a rule with an action or a rule that calls another, and one whose name another
// capture of the rule shares that is not one, is not one. Text captures are semantics, which no
// setting changes: each calls the twin of the rule whose value it builds (core.Capture.Of), on every
// backend, and its slot is a text slot.
func TestTextCaptures(t *testing.T) {
	marks := textCaptureMarks(t, codegentest.TextCaptures)
	want := []string{"attr/$k:kw", "attr/$q:quoted", "attr/$t:tail", "attr/$u:name", "dual/$d:kw", "dual/$d:name", "el/$c:name", "el/$n:name", "pair/$l:name"}
	if got := marks(nil); !slices.Equal(got, want) {
		t.Errorf("text captures %v, want %v", got, want)
	}
	var asked []string
	off := func(param string, site any) bool {
		asked = append(asked, param)
		return false
	}
	if got := marks(off); !slices.Equal(got, want) {
		t.Errorf("text captures %v with every decision of the build off, want %v", got, want)
	}
	if slices.Contains(asked, "text-captures") {
		t.Errorf("the build decides text-captures: %v", asked)
	}
}

// TestTextCaptureEdges checks the text captures of the edge cases of codegentest.TextCaptureCases:
// none where the rules called are memoized or the grammar has #stream, and those of a grammar with
// #missing outside the rules they call.
func TestTextCaptureEdges(t *testing.T) {
	want := map[string][]string{
		"memoized span-valued callee": nil,
		"missing-token insertion":     {"pair/$k:name", "pair/$v:value"},
		"stream":                      nil,
	}
	for _, c := range codegentest.TextCaptureCases()[1:] {
		w, ok := want[c.Name]
		if !ok {
			t.Fatalf("no expectation for %s", c.Name)
		}
		if got := textCaptureMarks(t, c.Src)(nil); !slices.Equal(got, w) {
			t.Errorf("%s: text captures %v, want %v", c.Name, got, w)
		}
	}
}

// textCaptureMarks returns a function that builds the Core IR of src with decide, verifies it and
// returns its text captures as rule/$name:callee, sorted, checking that each calls the twin of the
// rule whose value it builds and sets a text slot.
func textCaptureMarks(t *testing.T, src string) func(elaborate.Decide) []string {
	t.Helper()
	prog := coreProgram(t, src)
	return func(decide elaborate.Decide) []string {
		m, err := elaborate.CoreDecided(prog, false, true, nil, decide)
		if err != nil {
			t.Fatal(err)
		}
		if err := core.Verify(m); err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, r := range m.Rules {
			if r == nil {
				continue
			}
			core.Walk(r.Body, func(n core.Node) {
				c, ok := n.(*core.Capture)
				if !ok || !c.Text {
					return
				}
				callee := m.Rules[c.Of]
				if called := c.Body.(*core.Call).Rule; callee.Twin == nil || callee.Twin.ID != called {
					t.Errorf("%s/$%s calls rule %d, not the twin of %s", r.Name, c.Name, called, callee.Name)
				}
				if !r.Scope[c.Slot].Text {
					t.Errorf("%s/$%s sets a slot that is no text slot", r.Name, c.Name)
				}
				got = append(got, fmt.Sprintf("%s/$%s:%s", r.Name, c.Name, callee.Name))
			})
		}
		slices.Sort(got)
		return got
	}
}

// TestTextCapturesDeterministic builds the Core IR of codegentest.TextCaptures several times and
// checks that every build numbers the rules and their twins alike: the twins of the rules that text
// captures call are made in the order of the bodies, so the rule tables of the generated parsers do
// not change from one build to the next.
func TestTextCapturesDeterministic(t *testing.T) {
	var first string
	for i := range 16 {
		m, err := elaborate.CoreDecided(coreProgram(t, codegentest.TextCaptures), false, true, nil, nil)
		if err != nil {
			t.Fatal(err)
		}
		got := core.Print(m, true)
		if i == 0 {
			first = got
		} else if got != first {
			t.Fatalf("build %d differs from the first:\n%s\nfirst:\n%s", i, got, first)
		}
	}
}

package common_test

import (
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/testing/codegentest"
)

// TestTypedDocumentSessions runs the typed Document sessions (codegentest.TypedDocumentSessions) on the
// typed Documents of generated Go parsers, which parse directly into typed values or convert the Node
// results, and on the engine's Document: both routes count the evaluations, reuses and compute units
// of the engine after the same edits, since what a parse reuses does not depend on the form of its
// values (spec/runtime/documents.md, Reuse), and return the values of a parse from scratch.
func TestTypedDocumentSessions(t *testing.T) {
	t.Parallel()
	codegentest.NeedsBudgetControls(t)
	if testing.Short() {
		t.Skip("builds generated Go programs")
	}
	for _, c := range codegentest.TypedDocumentSessions() {
		if c.Long {
			continue // the full log drops every entry, as the untyped sessions prove
		}
		t.Run(c.Name, func(t *testing.T) {
			t.Parallel()
			eng := sessionLines(t, "engine", documentSessionEngine(t, c))
			for _, convert := range []bool{false, true} {
				route := "direct"
				if convert {
					route = "conversion"
				}
				var typed [][]string
				for _, l := range strings.Split(strings.TrimSpace(codegentest.RunTypedDocumentSessionGo(t, c, convert)), "\n") {
					typed = append(typed, strings.Fields(l))
				}
				if len(typed) != len(eng) {
					t.Fatalf("%s: %d parses, engine %d", route, len(typed), len(eng))
				}
				for i, l := range typed {
					// The typed transcript has the columns of the engine's but the end.
					want := []string{eng[i][0], eng[i][1], eng[i][2], eng[i][4]}
					if strings.Join(l, " ") != strings.Join(want, " ") {
						t.Errorf("%s: parse %d: evaluated reused units failed %v, engine %v", route, i, l, want)
					}
				}
			}
		})
	}
}

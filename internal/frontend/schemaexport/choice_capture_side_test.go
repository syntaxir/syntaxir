package schemaexport_test

import (
	"testing"

	"syntaxir.dev/sxir/internal/testing/enginetest"
)

// A never-matching alternative that captures a name a live alternative captures does not make the
// name a side capture in the schema: the live alternative keeps the capture where it is.
func TestChoiceNeverMatchingAlternativeIsNotSideInSchema(t *testing.T) {
	t.Parallel()
	p := enginetest.MustCompile(t, "rule main = ((x:\"a\")? \"b\" / _|_ x:\"c\") \"d\"")
	s, err := enginetest.OutputSchema(p, "main", false)
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range s.Rules {
		if r.Name != "main" {
			continue
		}
		if len(r.Result.Captures) != 1 || r.Result.Captures[0].Name != "x" {
			t.Fatalf("captures %+v, want x alone", r.Result.Captures)
		}
		if r.Result.Captures[0].Side {
			t.Errorf("x is a side capture, want it in the tree only")
		}
		return
	}
	t.Fatal("no rule main in the schema")
}

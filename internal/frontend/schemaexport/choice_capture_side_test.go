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
	var ref string
	for _, r := range s.Rules {
		if r.Name == "main" {
			ref = r.Result.Ref
		}
	}
	if ref == "" {
		t.Fatal("no rule main with a result type in the schema")
	}
	// The result of a rule with captures is a reference; its captures are on the type with that ID.
	for _, d := range s.Types {
		if d.ID != ref {
			continue
		}
		if len(d.Shape.Captures) != 1 || d.Shape.Captures[0].Name != "x" {
			t.Fatalf("captures %+v, want x alone", d.Shape.Captures)
		}
		if d.Shape.Captures[0].Side {
			t.Errorf("x is a side capture, want it in the tree only")
		}
		return
	}
	t.Fatalf("no type %s in the schema", ref)
}

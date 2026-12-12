package complexity

import "testing"

// TestClassifyWithoutInsertion requires the classification to be that of the parses without token
// insertion (spec/language/grammar-files.md, "@linear"). The rule l always succeeds in them, but is
// on a left-recursion cycle with insertion, which has no such proof: an alternative or a recovery
// skip after l is never tried without insertion, so neither its cost nor its growing binding counts.
// The controls put a literal that can fail in place of the #missing call of l.
func TestClassifyWithoutInsertion(t *testing.T) {
	const (
		l         = "rule l = \"(\" #missing l \"z\" / \"\"\n"
		canFail   = "rule l = \"(\" #missing \"z\"\n"
		quadratic = "rule bad = ( \"a\"* \"b\" / \"a\" )*\n"
		doubling  = "rule bad = {v := v + v} \"a\" bad / \"b\"\n"
	)
	for _, tc := range []struct {
		name, l, bad string
		class        ComplexityClass
		growing      int
	}{
		{"quadratic", l, quadratic, ClassLinear, 0},
		{"doubling", l, doubling, ClassLinear, 0},
		{"quadratic control", canFail, quadratic, ClassPoly, 0},
		{"doubling control", canFail, doubling, ClassExp, 1},
	} {
		for form, s := range map[string]string{"alternative": "(l / bad)", "skip": "l #recover(skip=bad)"} {
			t.Run(tc.name+" "+form, func(t *testing.T) {
				c := classifySource(t, "var v string = \"x\"\n@start\nrule s = "+s+" $$\n"+tc.l+tc.bad)
				if c.Class != tc.class || len(c.Growing) != tc.growing {
					t.Errorf("class %v with growing bindings %v, want %v with %d\ncauses %v\nreasons %v", c.Class, c.Growing, tc.class, tc.growing, c.Causes, c.Reasons)
				}
			})
		}
	}
}

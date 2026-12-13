package print_test

import (
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/testing/codegentest"
)

// The bodies of a parser without Documents read the next character in place where it is ASCII and
// call the library's read only as the fallback. The test of the end of the input, the test for
// ASCII and the fallback call cost more than the compiler lets a function that it inlines cost, so
// a library method that holds the three stays a call on every character; the printer therefore
// prints the read, and the generated code calls no such method.
func TestGeneratedBodiesReadInPlace(t *testing.T) {
	t.Parallel()
	codegentest.EachMode(t, func(t *testing.T) {
		g, err := parseTest(`rule main = word (" "+ word)* !.
rule word = [a-z] [a-z0-9_]* #atomic
`)
		if err != nil {
			t.Fatal(err)
		}
		const inPlace = "if p.Pos < len(p.Src) && p.Src[p.Pos] < 0x80 {\n"
		for _, types := range []bool{false, true} {
			src, err := codegentest.GenerateCode(t, g, common.GenOptions{Package: "readfixture", Types: types, Recognize: true, Start: "main"})
			if err != nil {
				t.Fatal(err)
			}
			code := string(src)
			if strings.Contains(code, "NextOrdinary") {
				t.Errorf("types=%v: the generated code calls NextOrdinary, which the compiler does not inline", types)
			}
			reads := strings.Count(code, inPlace)
			if reads == 0 {
				t.Errorf("types=%v: no body reads the next character in place", types)
			}
			// Every library read of a body is the fallback of a read in place.
			if calls := strings.Count(code, " = p.PeekOrdinary()\n") + strings.Count(code, " = p.Peek()\n"); calls != reads {
				t.Errorf("types=%v: %d library reads for %d reads in place", types, calls, reads)
			}
		}
	})
}

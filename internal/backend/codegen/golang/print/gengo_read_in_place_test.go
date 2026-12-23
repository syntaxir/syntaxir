package print_test

import (
	"regexp"
	"strconv"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/testing/codegentest"
)

// The bodies of a parser without Documents read the next character in place where it is ASCII and
// call the library's read only as the fallback. The test of the end of the input, the test for
// ASCII and the fallback call cost more than the compiler lets a function that it inlines cost, so
// a library method that holds the three stays a call on every character; the printer therefore
// prints the read, and the generated code calls no such method. The guard of an alternative on an ASCII
// character compared without folding fits when it takes the byte, so the generated code calls the
// library's form for the byte there.
// unfoldedGuard matches a guard that calls the form for any character without folding.
var unfoldedGuard = regexp.MustCompile(`p\.HasCharOrdinary\(([0-9]+), false\)`)

func TestGeneratedBodiesReadInPlace(t *testing.T) {
	t.Parallel()
	codegentest.EachMode(t, func(t *testing.T) {
		g, err := parseTest(`rule main = word (" "+ word)* !.
rule word = [a-z] [a-z0-9_]* #atomic
`)
		if err != nil {
			t.Fatal(err)
		}
		const inPlace = "if uint(p.Pos) < uint(len(p.Src)) && p.Src[p.Pos] < 0x80 {\n"
		for _, types := range []bool{false, true} {
			src, err := codegentest.GenerateCode(t, g, common.GenOptions{Package: "readfixture", Types: types, Recognize: true, Start: "main"})
			if err != nil {
				t.Fatal(err)
			}
			code := string(src)
			// A guard on an ASCII character compared without folding names its byte.
			for _, m := range unfoldedGuard.FindAllStringSubmatch(code, -1) {
				if c, err := strconv.Atoi(m[1]); err != nil || c < 0x80 {
					t.Errorf("types=%v: the generated code calls %s, which the compiler does not inline", types, m[0])
				}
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

// literalCall matches a call of a literal matcher of the library with the text of its literal.
var literalCall = regexp.MustCompile(`\.(MatchLiteral(?:Replacement)?)(?:Ordinary|Traced|Logical)?\([A-Za-z0-9_]+, ("(?:[^"\\]|\\.)*"), `)

// The printer selects the matcher of a literal by whether the literal has U+FFFD: only such a
// literal can match where the input does not hold its text (an invalid byte, in bytes), so only its
// matcher compares the characters one by one there, and the matcher of every other literal fails
// without looking at the literal again.
func TestGeneratedBodiesSelectLiteralMatcher(t *testing.T) {
	t.Parallel()
	codegentest.EachMode(t, func(t *testing.T) {
		g, err := parseTest("rule main = (plain / replaced)+ !.\nrule plain = \"keyword\" \" \"*\nrule replaced = \"bad\uFFFDbyte\" \" \"*\n")
		if err != nil {
			t.Fatal(err)
		}
		for _, types := range []bool{false, true} {
			src, err := codegentest.GenerateCode(t, g, common.GenOptions{Package: "literalfixture", Types: types, Recognize: true, Start: "main"})
			if err != nil {
				t.Fatal(err)
			}
			seen := map[string]bool{}
			for _, m := range literalCall.FindAllStringSubmatch(string(src), -1) {
				text, err := strconv.Unquote(m[2])
				if err != nil {
					t.Fatalf("types=%v: %s: %v", types, m[0], err)
				}
				if want := strings.ContainsRune(text, '\uFFFD'); (m[1] == "MatchLiteralReplacement") != want {
					t.Errorf("types=%v: %s matches %q", types, m[1], text)
				}
				seen[text] = true
			}
			for _, text := range []string{"keyword", "bad\uFFFDbyte"} {
				if !seen[text] {
					t.Errorf("types=%v: no literal matcher is called for %q", types, text)
				}
			}
		}
	})
}

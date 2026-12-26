package print_test

import (
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/testing/codegentest"
)

// TestExactSequenceLists checks that a sequence builds the list of its values as an array literal where
// its node is made, charged at its length, also where an element may be absent (its value is then
// nil), and that the parser's values stay the same. The memory count charges a list at its length; a
// list built by pushes onto an empty array takes the larger backing store of the first push and was
// not charged at all, so the push form fails the test.
func TestExactSequenceLists(t *testing.T) {
	t.Parallel()
	g, err := parseTest("rule main = s:seq o:opt $$\nrule seq = \"a\" \"b\" \"c\"\nrule opt = \"x\" \"y\"? \"z\"\n")
	if err != nil {
		t.Fatal(err)
	}
	code, err := codegentest.GenerateTSBundle(g, common.GenOptions{Start: "main"})
	if err != nil {
		t.Fatal(err)
	}
	src := string(code)
	body := func(comment string) string {
		i := strings.Index(src, "// "+comment+"\n")
		if i < 0 {
			t.Fatalf("no function for %q in the parser", comment)
		}
		end := strings.Index(src[i:], "\n}\n")
		return src[i : i+end]
	}
	seq := body(`"a" "b" "c"`)
	if !strings.Contains(seq, "arrayBytes(3)") || strings.Contains(seq, ".push(") {
		t.Errorf("the list of a sequence of three elements is not a literal charged at its length:\n%s", seq)
	}
	opt := body(`"x" "y"? "z"`)
	if !strings.Contains(opt, "arrayBytes(3)") || strings.Contains(opt, ".push(") {
		t.Errorf("the list of a sequence with an optional element is not a literal charged at its length:\n%s", opt)
	}
	out := codegentest.RunTSGrammarScript(t, g, `import {parse} from "./parser.ts";
for (const s of ["abcxz", "abcxyz"]) console.log(String(parse(s).node));
`)
	if want := "((\"a\" \"b\" \"c\") (\"x\" nil \"z\"))\n((\"a\" \"b\" \"c\") (\"x\" \"y\" \"z\"))\n"; out != want {
		t.Errorf("got\n%s\nwant\n%s", out, want)
	}
}

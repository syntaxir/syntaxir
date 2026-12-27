package print_test

import (
	"encoding/json"
	"regexp"
	"slices"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/testing/codegentest"
)

var tsExpectedText = regexp.MustCompile(`syntax error: expected [^"]*`)

// A TypeScript parser generated without expectations, and one generated with them that a parse
// does not ask to record, return the trees of a parse that records and fail at the same
// positions, with no expected list and no messages, with and without budget controls. A recovering
// parse that records may list one more error (withoutStrictTwin).
func TestGeneratedTSWithoutExpectations(t *testing.T) {
	t.Parallel()
	grammars := []string{
		`rule main = item+ $$
rule item = "x" @error(message="expected an x") / "y" / "(" ^ [a-z]+ ")"`,
		`rule main = stmt* $$
rule stmt = ([a-z]+ #atomic ";") #recover(skip=[^;]+ ";")`,
	}
	const script = `import { parseWithOptions } from "./parser.ts";
for (const s of ["xy", "xz", "z", "(ab)", "(a", "ab;1x;cd;", "ab;cd;", ""]) {
  const r = parseWithOptions(s, OPTIONS);
  const errs = r.error === null ? [] : "errors" in r.error ? r.error.errors : [r.error];
  console.log(JSON.stringify({
    s,
    node: r.node === null ? null : String(r.node).replace(/syntax error: expected [^"]*/g, "syntax error"),
    errors: errs.map((e: any) => [e.pos, e.line, e.col]),
    listed: errs.reduce((n: number, e: any) => n + (e.expected?.length ?? 0) + (e.messages?.length ?? 0), 0),
  }));
}
`
	for _, controls := range []bool{false, true} {
		for i, src := range grammars {
			g, err := parseTest(src)
			if err != nil {
				t.Fatal(err)
			}
			run := func(available, ask bool) []string {
				options := "undefined"
				if ask {
					options = "{ expectations: true }"
				}
				out := codegentest.RunTSGrammarScriptRaw(t, g, strings.Replace(script, "OPTIONS", options, 1), common.GenOptions{Start: "main", Expectations: available, NoLimitControls: !controls})
				return strings.Split(strings.TrimSuffix(out, "\n"), "\n")
			}
			off, avail, on := run(false, false), run(true, false), run(true, true)
			if len(off) != len(on) || len(avail) != len(on) || len(on) == 0 {
				t.Fatalf("grammar %d: %d and %d results", i, len(off), len(on))
			}
			failed := 0
			for k := range off {
				listedOff, listedOn := lastField(off[k]), lastField(on[k])
				if strip(off[k]) != withoutStrictTwin(t, strip(on[k]), strip(off[k])) {
					t.Errorf("grammar %d controls %v: results differ\n off %s\n on  %s", i, controls, off[k], on[k])
				}
				if off[k] != avail[k] {
					t.Errorf("grammar %d controls %v: generating with expectations changes a parse that does not ask\n off   %s\n avail %s", i, controls, off[k], avail[k])
				}
				if listedOff != "0" {
					t.Errorf("grammar %d controls %v: expectations recorded: %s", i, controls, off[k])
				}
				if !strings.Contains(on[k], `"errors":[]`) {
					failed++
					if listedOn == "0" {
						t.Errorf("grammar %d controls %v: no expectations recorded: %s", i, controls, on[k])
					}
				}
			}
			if failed == 0 {
				t.Errorf("grammar %d: no input failed", i)
			}
		}
	}
}

// lastField returns the value of the listed member, the last of a result line.
func lastField(line string) string {
	i := strings.LastIndex(line, `"listed":`)
	return strings.TrimSuffix(line[i+len(`"listed":`):], "}")
}

// strip drops the listed member and the expectations in recovered error texts.
func strip(line string) string {
	line = line[:strings.LastIndex(line, `,"listed":`)]
	return tsExpectedText.ReplaceAllString(line, "syntax error")
}

// withoutStrictTwin returns the result line on of a parse that records expectations as the parse
// that records none returns it, given that one's line off. The diagnostics of a successful recovery
// pass leave out the first recovered error equal to the strict error, and errors without recorded
// expectations are equal when they have the same position (spec/runtime/parsing.md#strict-first-recovery).
// So where the recorded expected lists tell a recovered error apart from the strict error at its
// position, the parse that records lists it, and the one that records none leaves it out: on then
// loses the first error after the strict one at the strict one's position.
func withoutStrictTwin(t *testing.T, on, off string) string {
	type result struct {
		S      string   `json:"s"`
		Node   any      `json:"node"`
		Errors [][3]int `json:"errors"`
	}
	var a, b result
	if err := json.Unmarshal([]byte(on+"}"), &a); err != nil {
		t.Fatalf("%s: %v", on, err)
	}
	if err := json.Unmarshal([]byte(off+"}"), &b); err != nil {
		t.Fatalf("%s: %v", off, err)
	}
	if len(a.Errors) != len(b.Errors)+1 || len(a.Errors) < 2 {
		return on
	}
	i := slices.IndexFunc(a.Errors[1:], func(e [3]int) bool { return e == a.Errors[0] })
	if i < 0 {
		return on
	}
	a.Errors = slices.Delete(a.Errors, i+1, i+2)
	out, err := json.Marshal(a)
	if err != nil {
		t.Fatal(err)
	}
	return strings.TrimSuffix(string(out), "}")
}

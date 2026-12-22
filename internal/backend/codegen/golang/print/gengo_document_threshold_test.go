package print_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/testing/childexec"
	"syntaxir.dev/sxir/internal/testing/codegentest"
)

// thresholdKeyGrammar calls the threshold rule u, which reads the string s, twice at one position in
// each line, under the bindings that the first character of the line selects: "e" binds s in each
// alternative to a string of the same content, "s" binds it once before the alternatives, and "d"
// binds a string under which u fails in the first alternative and the one under which it matches in
// the second. "t" binds the text of the line's head to s, so that a text of distinct heads fills the
// table of interned strings.
const thresholdKeyGrammar = "var s string\nrule main = line* $$\n" +
	"rule line = \"e\" eq / \"s\" same / \"d\" diff / \"t\" table\n" +
	"rule eq = h:head { s := text($h) + \"x\" } u \"!\" / h:head { s := text($h) + \"x\" } u \"\\n\"\n" +
	"rule same = h:head { s := text($h) + \"x\" } (u \"!\" / u \"\\n\")\n" +
	"rule diff = h:head { s := text($h) + \"y\" } u \"!\" / h:head { s := text($h) + \"x\" } u \"\\n\"\n" +
	"rule table = h:word { s := text($h) } \";\" u? \"\\n\"\n" +
	"rule head = \"a\"* #atomic\nrule word = [a-z0-9]* #atomic\n" +
	"rule u = { s == \"aax\" } (\"b\" @error(\"a b\"))*\n"

// The key of a threshold rule in a generated Document holds the values of its string variables: a call
// under a string that equals the one of an entry finds the entry although another assignment bound
// it, a call under a different string is a miss, and the table of interned strings is part of the
// Memory count of the parse and of the next one.
func TestGeneratedDocumentThresholdKeysHoldValues(t *testing.T) {
	t.Parallel()
	runDocumentBudgetFixture(t, thresholdKeyGrammar, fixtureThresholdKeys)
}

// The typed parses of a generated Document key a threshold rule the same way.
func TestGeneratedTypedDocumentThresholdKeysHoldValues(t *testing.T) {
	t.Parallel()
	runDocumentBudgetFixtureWith(t, common.GenOptions{Package: "fixture", Start: "main", Types: true, Document: true},
		thresholdKeyGrammar, fixtureThresholdKeys)
}

// A library whose key of a threshold rule holds the assignments, as the key of any other rule that
// only a Document memoizes does, must fail the test of the keys: it evaluates the rule again under an
// equal string that another assignment bound.
func TestGeneratedDocumentThresholdKeysMutant(t *testing.T) {
	t.Parallel()
	codegentest.NeedsBudgetControls(t)
	if testing.Short() {
		t.Skip("builds and runs a generated parser")
	}
	const byValue = "if r.Threshold {\n\t\t\treturn p.memoInterned(r.varSlots)\n\t\t}\n"
	patched := 0
	lib := codegentest.LibCopyWith(t, func(name, src string) string {
		if name != "lib.go" {
			return src
		}
		patched += strings.Count(src, byValue)
		return strings.Replace(src, byValue, "", 1)
	}, nil)
	if patched != 1 {
		t.Fatalf("lib.go has %d copies of %q, want 1", patched, byValue)
	}
	g, err := parseTest(thresholdKeyGrammar)
	if err != nil {
		t.Fatal(err)
	}
	code, err := codegentest.GenerateCode(t, g, common.GenOptions{Package: "fixture", Start: "main", Document: true})
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	for name, source := range map[string]string{
		"go.mod":         codegentest.GoModAt("fixture", lib),
		"parser.go":      string(code),
		"parser_test.go": strings.ReplaceAll(fixtureThresholdKeys, "*Document", "Document"),
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(source), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	cmd := childexec.Command("go", "test", "-count=1", "-run", "TestThresholdKeysHoldValues", "./...")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GOTOOLCHAIN=local", codegentest.GoFlagsEnv)
	out, err := cmd.CombinedOutput()
	if err == nil {
		t.Fatalf("the library whose keys hold the assignments passes the test of the keys\n%s", out)
	}
	if !strings.Contains(string(out), "evaluations where each alternative binds an equal string") {
		t.Fatalf("the mutant fails otherwise than by its evaluations: %v\n%s", err, out)
	}
}

const fixtureThresholdKeys = `package fixture
import (
  "encoding/json"
  "errors"
  "fmt"
  "strings"
  "testing"
)
const lines, width = 200, 400
func evaluations(t *testing.T, kind string) int {
  text := strings.Repeat(kind + "aab\n", lines)
  want, err := Parse(text)
  if err != nil { t.Fatal(err) }
  d, err := NewDocument(text)
  if err != nil { t.Fatal(err) }
  got, err := d.Parse()
  if err != nil { t.Fatal(err) }
  w, _ := json.Marshal(want)
  g, _ := json.Marshal(got)
  if string(w) != string(g) { t.Errorf("%s: the Document parse returns a different tree than the parse from scratch", kind) }
  return d.Stats().Evaluated
}
func TestThresholdKeysHoldValues(t *testing.T) {
  e, s, d := evaluations(t, "e"), evaluations(t, "s"), evaluations(t, "d")
  if e != s { t.Errorf("%d evaluations where each alternative binds an equal string, %d where one assignment binds it: want the same", e, s) }
  if d != s+lines { t.Errorf("%d evaluations where the alternatives bind different strings, %d where one assignment binds the string: want %d more", d, s, lines) }
}
// least returns the least Memory limit under which the first parse of a Document of text completes,
// or the second one.
func least(t *testing.T, text string, second bool) uint64 {
  ok := func(l uint64) bool {
    d, err := NewDocument(text)
    if err != nil { t.Fatal(err) }
    if second {
      if _, err := d.Parse(); err != nil { t.Fatal(err) }
    }
    _, err = d.Parse(WithLimits(Limits{Memory: l}))
    if err != nil && !errors.Is(err, ErrLimit) { t.Fatal(err) }
    return err == nil
  }
  lo, hi := uint64(1), uint64(1)<<30
  if ok(lo) || !ok(hi) { t.Fatal("range") }
  for hi-lo > 1 {
    if mid := (lo + hi) / 2; ok(mid) { hi = mid } else { lo = mid }
  }
  return hi
}
func TestMemoryCountsInternedStrings(t *testing.T) {
  var distinct, equal strings.Builder
  for i := 0; i < lines; i++ {
    fmt.Fprintf(&distinct, "t%s%04d;\n", strings.Repeat("a", width-4), i)
    fmt.Fprintf(&equal, "t%s;\n", strings.Repeat("a", width))
  }
  for _, second := range []bool{false, true} {
    d, e := least(t, distinct.String(), second), least(t, equal.String(), second)
    t.Logf("second parse %t: %d bytes with distinct strings, %d with one", second, d, e)
    if table := uint64(lines-1) * width; d < e+table {
      t.Errorf("second parse %t: Memory is %d with %d distinct strings of %d bytes and %d with one: want at least %d more", second, d, lines, width, e, table)
    }
  }
}
`

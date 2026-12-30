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

// A generated Document parse under the default limits succeeds whenever a parse of the same text from
// scratch does, whatever edits are pending, and returns what that parse returns.
func TestGeneratedDocumentDefaultLimitsSucceedWhereFreshDoes(t *testing.T) {
	t.Parallel()
	runDocumentBudgetFixture(t, "rule main = line* $$\nrule line = ^ word \" \" word \"\\n\"\nrule word = [a-z]+ #atomic", fixtureLines)
}

// At the boundary, a generated Document parse succeeds with pending edits where a parse from scratch
// succeeds, up to the largest text the default admits; and an explicit limit counts no work that only a
// Document does.
func TestGeneratedDocumentDefaultLimitsAtBoundary(t *testing.T) {
	t.Parallel()
	runDocumentBudgetFixture(t, "rule main = (. &rest)* $$\nrule rest = . #repeat(0, 1000000)", fixtureBoundary)
}

// A runaway grammar stays stopped by the default with edits pending.
func TestGeneratedDocumentRunawayStoppedByDefault(t *testing.T) {
	t.Parallel()
	runDocumentBudgetFixture(t, "rule main = (. &mid)* $$\nrule mid = (. &.*) #repeat(0, 1000000)", fixtureRunaway)
}

// A text of recovered errors that a parse from scratch completes under the default limit is completed by
// a generated Document parse as well: the lists of errors are shared between the results.
func TestGeneratedDocumentRecoveredErrorsWithinFresh(t *testing.T) {
	t.Parallel()
	runDocumentBudgetFixture(t, "rule main = s $$\nrule s = item s \"!\" / item s / item\nrule item = (\"a\" \";\") #recover(skip=[^;]* \";\")", fixtureRecovered)
}

// A memo entry that lags behind 128 pending edits is reused; one that lags behind 129 is a miss.
func TestGeneratedDocumentMemoLagBoundary(t *testing.T) {
	t.Parallel()
	item := strings.TrimSpace(strings.Repeat("item ", 40))
	runDocumentBudgetFixture(t, "rule main = "+item+" $$\nrule item = [a-z]+ \" \" #atomic", fixtureLag)
}

// The typed parse of a Document reuses the same entries: the boundary of the lag is the one of its Node
// parse, and the limit on the input, which each parse checks again on the edited text, ends it with the
// zero view and leaves the Document able to parse.
func TestGeneratedTypedDocumentLagAndInputLimit(t *testing.T) {
	t.Parallel()
	item := strings.TrimSpace(strings.Repeat("item ", 40))
	typed := strings.ReplaceAll(fixtureLag, "d.Parse()", "d.ParseValue()") + fixtureTypedInputLimit
	typed = strings.Replace(typed, `import (`, `import (
  "errors"`, 1)
	runDocumentBudgetFixtureWith(t, common.GenOptions{Package: "fixture", Start: "main", Types: true, Document: true},
		"rule main = "+item+" $$\nrule item = [a-z]+ \" \" #atomic", typed)
}

// A call of a rule that a parse from scratch memoizes pays for the bytes of the strings in its key, and
// comparing keys charges nothing. On a text whose key is long, a generated Document parse counts a
// constant factor of the units of a parse from scratch, however long the text, and under the default
// limits it completes exactly when the parse from scratch does, whether the rule that the key belongs to
// is memoized by a parse from scratch too or only by a Document.
func TestGeneratedDocumentCountsMemoKeyWork(t *testing.T) {
	t.Parallel()
	for name, grammar := range map[string]string{
		"leaf":    "var s string\nrule main = h:head { s := text($h) } \";\" (u \"!\" / u)* $$\nrule head = [a-z]* #atomic\nrule u = { s != \"\" } \"b\"",
		"nonleaf": "var s string\nrule main = h:head { s := text($h) } \";\" (u \"!\" / u)* $$\nrule head = [a-z]* #atomic\nrule u = { s != \"\" } bb\nrule bb = \"b\"",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			runDocumentBudgetFixture(t, grammar, fixtureEnvKey)
		})
	}
}

// The comparisons of a lookup with the entries of its walk count in a generated Document as they do in
// a parse from scratch: a text whose keys differ only at the end of a long string exceeds the default
// limits in a parse from scratch, and so does the first parse of a generated Document.
func TestGeneratedDocumentCountsMemoWalkComparisons(t *testing.T) {
	t.Parallel()
	grammar := "var s string\nvar a string\nvar b string\nvar c string\n" +
		"rule main = h:head { a := text($h) + \"1\"; b := text($h) + \"2\"; c := \"z\" } \";\" " +
		"({ s := a } u \"!\" / { s := c } { s := b } u \"!\" / { s := c } { s := a } u)* $$\n" +
		"rule head = [a-z]* #atomic\nrule u = { s != \"\" } bb\nrule bb = \"b\""
	runDocumentBudgetFixture(t, grammar, fixtureWalk)
}

// The entries that earlier texts left in the chain of a position are not entries of a parse from scratch,
// so the comparisons with them are work of a generated Document that the default limit does not count:
// after edits that rewrite the end of the head, the parse still succeeds where a parse from scratch does.
func TestGeneratedDocumentLeftoverEntriesAreNotCounted(t *testing.T) {
	t.Parallel()
	grammar := "var s string\nvar a string\nvar b string\nvar c string\n" +
		"rule main = h:head { a := text($h) + \"1\"; b := text($h) + \"2\"; c := \"z\" } \";\" " +
		"({ s := a } u \"!\" / { s := c } { s := b } u \"!\" / { s := c } { s := a } u)* $$\n" +
		"rule head = [a-z]* #atomic\nrule u = { s != \"\" } bb\nrule bb = \"b\""
	runDocumentBudgetFixture(t, grammar, fixtureLeftover)
}

// A typed generated Document keeps and moves its memo too: the comparisons with the entries that earlier
// texts left are work of the Document there as well, so the typed parse succeeds after the same edits.
func TestGeneratedTypedDocumentLeftoverEntriesAreNotCounted(t *testing.T) {
	t.Parallel()
	grammar := "var s string\nvar a string\nvar b string\nvar c string\n" +
		"rule main = h:head { a := text($h) + \"1\"; b := text($h) + \"2\"; c := \"z\" } \";\" " +
		"({ s := a } u \"!\" / { s := c } { s := b } u \"!\" / { s := c } { s := a } u)* $$\n" +
		"rule head = [a-z]* #atomic\nrule u = { s != \"\" } bb\nrule bb = \"b\""
	typed := strings.NewReplacer("Parse(head", "ParseValue(head", "d.Parse()", "d.ParseValue()").Replace(fixtureLeftover)
	runDocumentBudgetFixtureWith(t, common.GenOptions{Package: "fixture", Start: "main", Types: true, Document: true}, grammar, typed)
}

// A string that equals the one in the key of an entry but that another assignment bound is a miss for
// a rule that only a generated Document memoizes, and a miss gives the result of a parse from scratch
// for the work that the rule takes.
func TestGeneratedDocumentAssignmentMissIsSound(t *testing.T) {
	t.Parallel()
	runDocumentBudgetFixture(t, "var s string\nrule main = line* $$\n"+
		"rule line = h:head { s := text($h) + \"x\" } u \"!\" / h:head { s := text($h) + \"x\" } u \"\\n\"\n"+
		"rule head = \"a\"* #atomic\nrule u = { s == \"aax\" } \"b\"", fixtureAssignmentMiss)
}

// A typed generated Document parse stores an entry at the first call of a rule, where a typed parse from
// scratch defers the memoization to the second call. The units it counts against the default limit stay
// within those of the parse from scratch: it completes the texts of recovered errors that the parse from
// scratch completes.
func TestGeneratedTypedDocumentCountedWorkWithinFresh(t *testing.T) {
	t.Parallel()
	runDocumentBudgetFixtureWith(t, common.GenOptions{Package: "fixture", Start: "main", Types: true, Document: true},
		"rule main = s $$\nrule s = item s \"!\" / item s / item\nrule item = (\"a\" \";\") #recover(skip=[^;]* \";\")", fixtureTypedRecovered)
}

// runDocumentBudgetFixture generates a Document parser for the grammar and runs the test source
// against it.
func runDocumentBudgetFixture(t *testing.T, grammar, testSource string) {
	t.Helper()
	runDocumentBudgetFixtureWith(t, common.GenOptions{Package: "fixture", Start: "main", Document: true}, grammar, testSource)
}

func runDocumentBudgetFixtureWith(t *testing.T, opts common.GenOptions, grammar, testSource string) {
	t.Helper()
	codegentest.NeedsBudgetControls(t)
	if testing.Short() {
		t.Skip("builds and runs a generated parser")
	}
	g, err := parseTest(grammar)
	if err != nil {
		t.Fatal(err)
	}
	code, err := codegentest.GenerateCode(t, g, opts)
	if err != nil {
		t.Fatal(err)
	}
	if !opts.Types {
		// Without typed values the generated NewDocument returns runtime.Document, an interface.
		testSource = strings.ReplaceAll(testSource, "*Document", "Document")
	}
	dir := t.TempDir()
	for name, source := range map[string]string{
		"go.mod":         codegentest.GoMod("fixture"),
		"parser.go":      string(code),
		"parser_test.go": testSource,
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(source), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	cmd := childexec.Command("go", "test", "-count=1", "-v", "./...")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GOTOOLCHAIN=local", codegentest.GoFlagsEnv)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("generated Document build/test: %v\n%s", err, out)
	} else {
		t.Logf("%s", out)
	}
}

const fixtureLines = `package fixture
import (
  "encoding/json"
  "fmt"
  "errors"
  "runtime"
  "strings"
  "testing"
)
func dump(n Node, err error) string {
  b, _ := json.Marshal(n)
  return string(b) + "/" + fmt.Sprint(err)
}
func TestDefaultLimits(t *testing.T) {
  insertEvery := func(d *Document, count, stride int) {
    for i := 0; i < count; i++ {
      if err := d.Edit(i*stride+1, i*stride+1, "x"); err != nil { t.Fatal(err) }
    }
  }
  scenarios := []struct{ name string; lines int; edit func(d *Document) }{
    {"20000 lines and 6000 edits", 20000, func(d *Document) { insertEvery(d, 6000, 18) }},
    {"one edit", 20000, func(d *Document) { insertEvery(d, 1, 18) }},
    {"many small edits", 3000, func(d *Document) { insertEvery(d, 2999, 6) }},
    {"one huge edit", 20000, func(d *Document) {
      if err := d.Edit(6, len(d.Text())/2, strings.Repeat("zz yy\n", 7000)); err != nil { t.Fatal(err) }
    }},
  }
  for _, unit := range []PositionUnit{Bytes, CodePoints} {
    for _, sc := range scenarios {
      t.Run(fmt.Sprint(unit, "/", sc.name), func(t *testing.T) {
        d, err := NewDocument(strings.Repeat("ab cd\n", sc.lines), WithUnit(unit))
        if err != nil { t.Fatal(err) }
        if _, err := d.Parse(); err != nil { t.Fatalf("first parse: %v", err) }
        sc.edit(d)
        got, err := d.Parse()
        if err != nil { t.Fatalf("document parse of %d bytes: %v", len(d.Text()), err) }
        want, werr := Parse(d.Text(), WithUnit(unit))
        if dump(got, err) != dump(want, werr) { t.Fatal("document result differs from the parse from scratch") }
        t.Logf("%+v", d.Stats())
      })
    }
  }
}

// letterEdits replaces count letters of the text, spread over it, by another letter, and returns the
// objects and bytes that the edits allocate. The edits use no pool, so the counts are exact whenever a
// collection runs: they are the same on every run and under any load, and only the background of the
// runtime can add a few objects.
func letterEdits(t *testing.T, d *Document, count int) (objects, bytes uint64) {
  text := []byte(d.Text())
  var at []int
  for i, c := range text {
    if c >= 'a' && c <= 'z' { at = append(at, i) }
  }
  var before, after runtime.MemStats
  runtime.ReadMemStats(&before)
  for i := 0; i < count; i++ {
    p := at[(i*7919)%len(at)]
    if err := d.Edit(p, p+1, string(rune('a'+(i%25)+1))); err != nil { t.Fatal(err) }
  }
  runtime.ReadMemStats(&after)
  return after.Mallocs - before.Mallocs, after.TotalAlloc - before.TotalAlloc
}

// minimalFresh returns the smallest explicit Compute limit under which a parse of the text succeeds.
func minimalFresh(t *testing.T, text string) uint64 {
  ok := func(l uint64) bool {
    _, err := Parse(text, WithLimits(Limits{Compute: l}))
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

// The units of a Document parse after any number of pending edits are within a factor of those of a
// parse from scratch, all counted (an explicit limit), and the edits themselves, which are not
// charged, allocate what the edit of the text does whatever their number: an edit applies itself
// at once only to the entries at its positions, and a lookup applies the rest.
func TestWorkWithinFactorOfFresh(t *testing.T) {
  const factor = 6
  // The allocations of an edit are the measure of its work that does not depend on the load of the
  // machine: an edit that copied or walked the memo into a new table would allocate in proportion to
  // it. The text of each edit is a new string; the log of the edits grows by doubling.
  perEdit := func(edits int) (*Document, uint64, uint64) {
    d, err := NewDocument(strings.Repeat("ab cd\n", 20000))
    if err != nil { t.Fatal(err) }
    if _, err := d.Parse(); err != nil { t.Fatalf("first parse: %v", err) }
    objects, bytes := letterEdits(t, d, edits)
    t.Logf("%d edits allocated %d objects and %d bytes", edits, objects, bytes)
    return d, objects / uint64(edits), bytes / uint64(edits)
  }
  for _, edits := range []int{128, 6000, 65536} {
    d, objects, bytes := perEdit(edits)
    if text := uint64(len(d.Text())); objects > 2 || bytes > text+text/8 {
      t.Fatalf("%d edits allocated %d objects and %d bytes each, more than the edit of a text of %d bytes: an edit works through the memo",
        edits, objects, bytes, text)
    }
    fresh := minimalFresh(t, d.Text())
    if _, err := d.Parse(WithLimits(Limits{Compute: factor * fresh})); err != nil {
      t.Fatalf("%d pending edits: a document parse needs more than %d times the %d units of a parse from scratch: %v", edits, factor, fresh, err)
    }
  }
}
`

const fixtureBoundary = `package fixture
import (
  "encoding/json"
  "errors"
  "fmt"
  "strings"
  "testing"
)
func dump(n Node, err error) string {
  b, _ := json.Marshal(n)
  return string(b) + "/" + fmt.Sprint(err)
}
func sameLength(t *testing.T, d *Document, count int) {
  for i := 0; i < count; i++ {
    if err := d.Edit(i, i+1, "b"); err != nil { t.Fatal(err) }
  }
}
// largestFresh returns the largest length of a text of "a" that a parse from scratch admits by default.
func largestFresh(t *testing.T) int {
  fits := func(n int) bool {
    _, err := Parse(strings.Repeat("a", n))
    if err != nil && !errors.Is(err, ErrLimit) { t.Fatal(err) }
    return err == nil
  }
  lo, hi := 1, 1<<14
  if !fits(lo) || fits(hi) { t.Fatal("range") }
  for hi-lo > 1 {
    if mid := (lo + hi) / 2; fits(mid) { lo = mid } else { hi = mid }
  }
  return lo
}
func TestBoundary(t *testing.T) {
  n := largestFresh(t)
  t.Logf("largest text a parse from scratch admits: %d", n)
  for _, edits := range []int{0, 1, 50, 129, 1000} {
    t.Run(fmt.Sprint(edits), func(t *testing.T) {
      d, err := NewDocument(strings.Repeat("a", n))
      if err != nil { t.Fatalf("new: %v", err) }
      if _, err := d.Parse(); err != nil { t.Fatalf("first parse: %v", err) }
      sameLength(t, d, edits)
      got, err := d.Parse()
      if err != nil { t.Fatalf("document parse with %d edits: %v", edits, err) }
      want, werr := Parse(d.Text())
      if dump(got, err) != dump(want, werr) { t.Fatal("document result differs from the parse from scratch") }
    })
  }
  if _, err := Parse(strings.Repeat("a", n+1)); !errors.Is(err, ErrLimit) { t.Fatalf("fresh beyond boundary: %v", err) }
}
// minimal returns the smallest explicit compute limit under which run succeeds.
func minimal(t *testing.T, run func(limit uint64) error) uint64 {
  lo, hi := uint64(1), uint64(1)<<30
  if run(lo) == nil || run(hi) != nil { t.Fatal("range") }
  for hi-lo > 1 {
    if mid := (lo + hi) / 2; run(mid) == nil { hi = mid } else { lo = mid }
  }
  return hi
}
// An explicit limit counts no work that only a Document does: the least limit of a Document parse is the
// units of the events the parse counts. After more edits than the memo survives nothing is reused, so it
// is the least limit of a parse from scratch; after few edits the reused results count one call each, so
// it is less. One unit below the least limit stops the parse.
func TestExplicitLimitCountsNoDocumentWork(t *testing.T) {
  text := strings.Repeat("a", 200)
  fresh := minimal(t, func(l uint64) error { _, err := Parse(text, WithLimits(Limits{Compute: l})); return err })
  doc := func(edits int) func(l uint64) error {
    return func(l uint64) error {
      d, err := NewDocument(text)
      if err != nil { return err }
      if _, err := d.Parse(); err != nil { return err }
      sameLength(t, d, edits)
      _, err = d.Parse(WithLimits(Limits{Compute: l}))
      return err
    }
  }
  for _, edits := range []int{150, 200} {
    m := minimal(t, doc(edits))
    t.Logf("%d edits: fresh %d, document %d", edits, fresh, m)
    if m != fresh { t.Fatalf("%d edits: document minimal limit %d differs from the %d units of the parse from scratch", edits, m, fresh) }
    if err := doc(edits)(m - 1); !errors.Is(err, ErrLimit) { t.Fatalf("%d edits, limit %d: %v", edits, m-1, err) }
  }
  // A few edits leave the entries of the memo reusable: the reparse counts less than the parse from scratch,
  // and the work of applying the edits to the entries is no part of it.
  m := minimal(t, doc(1))
  t.Logf("1 edit: fresh %d, document %d", fresh, m)
  if m >= fresh { t.Fatalf("1 edit: document minimal limit %d does not stay below the %d of the parse from scratch", m, fresh) }
  if err := doc(1)(m - 1); !errors.Is(err, ErrLimit) { t.Fatalf("1 edit, limit %d: %v", m-1, err) }
}`

const fixtureRunaway = `package fixture
import (
  "errors"
  "strings"
  "testing"
  "time"
)
func TestRunawayStopped(t *testing.T) {
  for _, pending := range []int{0, 1, 70000} {
    d, err := NewDocument(strings.Repeat("a", 30))
    if err != nil { t.Fatal(err) }
    if _, err := d.Parse(); err != nil { t.Fatalf("first parse: %v", err) }
    for i := 0; i < pending; i++ {
      n := len(d.Text())
      if err := d.Edit(n, n, "a"); err != nil { t.Fatal(err) }
    }
    // A parse that the default does not stop would run for hours: bound the time it may take.
    done := make(chan error, 1)
    go func() { _, err := d.Parse(); done <- err }()
    select {
    case err = <-done:
    case <-time.After(20 * time.Second):
      t.Fatalf("%d pending: the parse of a runaway grammar was not stopped within 20s", pending)
    }
    if pending <= 1 {
      if err != nil { t.Fatalf("%d pending: %v", pending, err) }
      continue
    }
    var le *LimitError
    if !errors.As(err, &le) { t.Fatalf("%d pending: %v", pending, err) }
    // The check of the counter is coarse: the parse stops past the limit, within the overshoot of a check.
    if le.Requested != 0 || le.Used <= le.Limit || le.Used > le.Limit+2*4096 {
      t.Fatalf("stopped at %d units used, %d requested, under a limit of %d", le.Used, le.Requested, le.Limit)
    }
    if want := uint64(max(1<<20, 1024*len(d.Text()))); le.Limit != want {
      t.Fatalf("limit %d, want the default %d", le.Limit, want)
    }
  }
}
`

const fixtureRecovered = `package fixture
import (
  "errors"
  "strings"
  "testing"
)
func TestRecoveredErrorsWithinFresh(t *testing.T) {
  for _, n := range []int{1 << 12, 1 << 14} {
    text := strings.Repeat("b;", n)
    if _, err := Parse(text); errors.Is(err, ErrLimit) { t.Fatalf("n=%d: parse from scratch: %.80v", n, err) }
    d, err := NewDocument(text)
    if err != nil { t.Fatal(err) }
    if _, err := d.Parse(); errors.Is(err, ErrLimit) { t.Errorf("n=%d: Document parse: %.80v", n, err) }
  }
}
`

const fixtureLag = `package fixture
import (
  "strings"
  "testing"
)
func hitsAfter(t *testing.T, count int) int {
  d, err := NewDocument(strings.Repeat("ab ", 40))
  if err != nil { t.Fatal(err) }
  if _, err := d.Parse(); err != nil { t.Fatal(err) }
  for i := 0; i < count; i++ {
    if err := d.Edit(3*39, 3*39+1, string(rune('a'+i%2))); err != nil { t.Fatal(err) }
  }
  if _, err := d.Parse(); err != nil { t.Fatal(err) }
  return d.Stats().Reused
}
func TestMemoLagBoundary(t *testing.T) {
  hits := map[int]int{}
  for _, k := range []int{127, 128, 129, 130} { hits[k] = hitsAfter(t, k) }
  t.Logf("memo hits by pending edits: %v", hits)
  if hits[127] < 30 || hits[128] < 30 { t.Errorf("entries that lag behind 127 and 128 edits are not reused: %v", hits) }
  if hits[129] > 5 || hits[130] > 5 { t.Errorf("entries that lag behind 129 and 130 edits are reused: %v", hits) }
}
`

const fixtureTypedInputLimit = `
func TestTypedDocumentInputLimit(t *testing.T) {
  text := strings.Repeat("ab ", 40)
  limit := WithLimits(Limits{Input: uint64(len(text))})
  d, err := NewDocument(text)
  if err != nil { t.Fatal(err) }
  if v, err := d.ParseValue(limit); err != nil || !v.IsValid() { t.Fatalf("a text as long as the limit: %v %v", v.IsValid(), err) }
  if err := d.Edit(0, 0, "a"); err != nil { t.Fatal(err) }
  v, err := d.ParseValue(limit)
  var le *LimitError
  if !errors.As(err, &le) || le.Kind != LimitInput || le.Limit != uint64(len(text)) || v.IsValid() {
    t.Fatalf("a text one unit longer than the limit: %v %v", v.IsValid(), err)
  }
  if err := d.Edit(0, 1, ""); err != nil { t.Fatal(err) }
  if v, err := d.ParseValue(limit); err != nil || !v.IsValid() { t.Fatalf("after the edit back: %v %v", v.IsValid(), err) }
}
`

const fixtureTypedRecovered = `package fixture
import (
  "errors"
  "strings"
  "testing"
)
func TestTypedDocumentCountedWithinFresh(t *testing.T) {
  for _, n := range []int{1 << 12, 1 << 14} {
    text := strings.Repeat("b;", n)
    if _, err := ParseValue(text); errors.Is(err, ErrLimit) { t.Fatalf("n=%d: typed parse from scratch: %.80v", n, err) }
    d, err := NewDocument(text)
    if err != nil { t.Fatal(err) }
    if _, err := d.ParseValue(); errors.Is(err, ErrLimit) {
      t.Errorf("n=%d: the typed Document parse ends at the limit where a parse from scratch does not: %.80v", n, err)
    }
  }
}
`

const fixtureEnvKey = `package fixture
import (
  "errors"
  "strings"
  "testing"
)
func TestMemoKeyWorkWithinFresh(t *testing.T) {
  least := func(text string, doc bool) uint64 {
    ok := func(l uint64) bool {
      var err error
      if doc {
        d, derr := NewDocument(text)
        if derr != nil { t.Fatal(derr) }
        _, err = d.Parse(WithLimits(Limits{Compute: l}))
      } else {
        _, err = Parse(text, WithLimits(Limits{Compute: l}))
      }
      if err != nil && !errors.Is(err, ErrLimit) { t.Fatal(err) }
      return err == nil
    }
    lo, hi := uint64(1), uint64(1)<<40
    if ok(lo) || !ok(hi) { t.Fatal("range") }
    for hi-lo > 1 {
      if mid := (lo + hi) / 2; ok(mid) { hi = mid } else { lo = mid }
    }
    return hi
  }
  for _, n := range []int{500, 2000, 64000} {
    text := strings.Repeat("a", n) + ";" + strings.Repeat("b", n)
    fresh, doc := least(text, false), least(text, true)
    t.Logf("n=%d: fresh %d units, Document %d units", n, fresh, doc)
    if doc > 3*fresh {
      t.Errorf("n=%d: a Document parse needs %d units, more than 3 times the %d of a parse from scratch", n, doc, fresh)
    }
    // Under the default limits the Document parse completes exactly when the parse from scratch does.
    d, err := NewDocument(text)
    if err != nil { t.Fatal(err) }
    _, derr := d.Parse()
    _, ferr := Parse(text)
    if (derr == nil) != (ferr == nil) { t.Errorf("n=%d: under the default limits the Document parse ends with %.80v, the parse from scratch with %.80v", n, derr, ferr) }
    t.Logf("n=%d: under the default limits the Document parse ends with %v", n, derr)
  }
}
`

const fixtureWalk = `package fixture
import (
  "errors"
  "strings"
  "testing"
)
func TestWalkComparisonsCount(t *testing.T) {
  text := strings.Repeat("a", 16000) + ";" + strings.Repeat("b", 16000)
  if _, err := Parse(text); !errors.Is(err, ErrLimit) { t.Fatalf("parse from scratch: %.80v, want the limit to be exceeded", err) }
  d, err := NewDocument(text)
  if err != nil { t.Fatal(err) }
  if _, err := d.Parse(); !errors.Is(err, ErrLimit) { t.Errorf("Document parse: %.80v, want the limit to be exceeded", err) }
}
`

const fixtureLeftover = `package fixture
import (
  "fmt"
  "strings"
  "testing"
)
func head(n int, tail string) string { return strings.Repeat("a", n-2) + tail + ";" + strings.Repeat("b", n) }
func TestLeftoverEntriesAreNotCounted(t *testing.T) {
  // The longest text whose parse from scratch completes under the default limit: the work of the
  // text is just below the limit, so work counted beyond a parse from scratch's is a limit error.
  lo, hi := 100, 4000
  for hi-lo > 1 {
    mid := (lo + hi) / 2
    if _, err := Parse(head(mid, "aa")); err == nil { lo = mid } else { hi = mid }
  }
  n := lo
  t.Logf("n=%d", n)
  d, err := NewDocument(head(n, "aa"))
  if err != nil { t.Fatal(err) }
  if _, err := d.Parse(); err != nil { t.Fatalf("first Document parse: %.100v", err) }
  for k := 0; k < 12; k++ {
    rep := fmt.Sprintf("%c%c", 'c'+k/6, 'c'+k%6)
    if err := d.Edit(n-2, n, rep); err != nil { t.Fatal(err) }
    if _, err := Parse(head(n, rep)); err != nil { t.Fatalf("edit %d: parse from scratch: %.100v", k, err) }
    if _, err := d.Parse(); err != nil { t.Fatalf("edit %d: Document parse: %.100v", k, err) }
  }
}
`

const fixtureAssignmentMiss = `package fixture
import (
  "encoding/json"
  "errors"
  "strings"
  "testing"
)
func TestAssignmentMissIsSound(t *testing.T) {
  text := strings.Repeat("aab\n", 3000)
  want, err := Parse(text)
  if err != nil { t.Fatal(err) }
  d, err := NewDocument(text)
  if err != nil { t.Fatal(err) }
  got, err := d.Parse()
  if err != nil { t.Fatal(err) }
  w, _ := json.Marshal(want)
  g, _ := json.Marshal(got)
  if string(w) != string(g) { t.Error("the Document parse returns a different tree than the parse from scratch") }
  least := func(doc bool) uint64 {
    ok := func(l uint64) bool {
      var err error
      if doc {
        d, derr := NewDocument(text)
        if derr != nil { t.Fatal(derr) }
        _, err = d.Parse(WithLimits(Limits{Compute: l}))
      } else {
        _, err = Parse(text, WithLimits(Limits{Compute: l}))
      }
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
  fresh, doc := least(false), least(true)
  t.Logf("fresh %d units, Document %d units", fresh, doc)
  if doc > 3*fresh { t.Errorf("a Document parse needs %d units, more than 3 times the %d of a parse from scratch", doc, fresh) }
}
`

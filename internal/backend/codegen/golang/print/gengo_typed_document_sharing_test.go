package print_test

import (
	"os"
	"path/filepath"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/testing/childexec"
	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/internal/testing/viewcheck"
)

// The typed results of a Document are views over its Node results, which share the reused subtrees
// with later results, so every test here generates a typed Document package and checks the
// contract: a view of a result reads that result whatever edits and parses come after it, the views
// of reused values are the same views, and MaterializeValue returns a plain value that shares
// nothing, with the aliases that ParseValue outside a Document has.

// Tail is a second list of the same type as Items. A parse allocates its first list of a type
// with make, and later lists from a slab, whose slices must still have no spare capacity.
const sharingSeqGrammar = `type Item = { Text string }
type Pair = { Items []Item; Head Item; Tail []Item }
rule main Pair = h:item ";" xs:chain => Pair{Items: concat($xs, list($h)), Head: $h, Tail: $xs}
rule chain []Item = (c:chain ";" i:item => concat($c, list($i))) / (i:item => list($i))
rule item Item = t:[a-z]+ #atomic => Item{Text: text($t)}`

const sharingListGrammar = `type Item = { Text string }
rule main []Item = xs:chain => $xs
rule chain []Item = (c:chain ";" i:item => concat($c, list($i))) / (i:item => list($i))
rule item Item = t:[a-z]+ #atomic => Item{Text: text($t)}`

// sharingAnyGrammar has a node[_] field, which publishes a node of a statically unknown value.
const sharingAnyGrammar = `type Holder = { Xs node[_] }
@start
rule main Holder = xs:(x:[a-z] ";")+ => Holder{Xs: $xs}`

// sharingRecoverGrammar recovers from bad items, so a published list and a field hold error values
// that share the memo's error and diagnostic slices, and a left-recursive list is rebuilt on edits.
const sharingRecoverGrammar = `type Token = { Text string }
type Box = { Token Token | error }
type Pair = { Boxes []Box; Head Box }
rule main Pair = h:item xs:chain => Pair{Boxes: concat(list($h), $xs), Head: $h}
rule chain []Box = (c:chain i:item => concat($c, list($i))) / (i:item => list($i))
rule item Box = t:(token #recover(skip=[^;]+ ";")) => Box{Token: $t}
rule token Token = t:("a;" @error(message="want token")) #atomic => Token{Text: text($t)}`

const sharingOperatorsGrammar = `type Atom = { Text string }
type Sum = { L Expr; R Expr }
type Expr ~ Atom | Sum
rule main Expr = #operators {
 operand atom
 operand "(" x:main ")" => $x
 level add { infix left "+" => Sum{L: $lhs, R: $rhs} }
}
rule atom Atom = t:([a-z]) #atomic => Atom{Text: text($t)}`

// sharingPackages generates the typed Document packages used by the sharing tests into dir, with
// the given test files. The tests run in the generated module.
func sharingPackages(t *testing.T, tests map[string]string) {
	t.Helper()
	codegentest.NeedsBudgetControls(t)
	if testing.Short() {
		t.Skip("builds standalone generated parsers")
	}
	dir := t.TempDir()
	write := func(name, text string) {
		t.Helper()
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0644); err != nil {
			t.Fatal(err)
		}
	}
	write("go.mod", codegentest.GoMod("sharedtypeddocument"))
	write("viewcheck/viewcheck.go", viewcheck.Source("viewcheck"))
	for _, pkg := range []struct {
		name, grammar string
		legacy        bool
	}{
		{"seq", sharingSeqGrammar, false},
		{"list", sharingListGrammar, false},
		{"slab", sharingListGrammar, true},
		{"ops", sharingOperatorsGrammar, false},
		{"anyf", sharingAnyGrammar, false},
		{"rec", sharingRecoverGrammar, false},
	} {
		g, err := parseTest(pkg.grammar)
		if err != nil {
			t.Fatal(err)
		}
		codegentest.GeneratePackageIn(t, dir, "sharedtypeddocument", pkg.name, g, common.GenOptions{Start: "main", Types: true, Document: true, NoOpt: codegentest.NoOptIf(pkg.legacy, "typed-output-bootstrap")})
	}
	for name, text := range tests {
		write(name, text)
	}
	cmd := childexec.Command("go", "test", "-count=1", "-v", "./...")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GOTOOLCHAIN=local", codegentest.GoFlagsEnv)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("shared typed Document: %v\n%s", err, out)
	}
	if testing.Verbose() {
		t.Logf("generated module output:\n%s", out)
	}
}

// sharingSeqTest checks the struct-valued result: earlier views unchanged, the views of reused
// values, the alias of Head inside one result, cap of materialized slices, interruption, and random
// edits.
const sharingSeqTest = `package seq

import (
	"errors"
	"math/rand"
	"reflect"
	"strings"
	"testing"
	. "sharedtypeddocument/seq/types"
	"sharedtypeddocument/viewcheck"
)

// build returns the text of the letters joined with ";".
func build(letters []string) string { return strings.Join(letters, ";") }

// edit applies one random valid edit to the Document and to letters, which keeps at least two items.
func edit(t *testing.T, d *Document, letters *[]string, rng *rand.Rand) {
	t.Helper()
	n := len(*letters)
	l := string(rune('a' + rng.Intn(26)))
	switch op := rng.Intn(3); {
	case op == 0 || n <= 2 && op == 2:
		k := rng.Intn(n + 1)
		if k == 0 {
			if err := d.Edit(0, 0, l+";"); err != nil {
				t.Fatal(err)
			}
		} else if err := d.Edit(2*k-1, 2*k-1, ";"+l); err != nil {
			t.Fatal(err)
		}
		*letters = append((*letters)[:k], append([]string{l}, (*letters)[k:]...)...)
	case op == 1:
		i := rng.Intn(n)
		if err := d.Edit(2*i, 2*i+1, l); err != nil {
			t.Fatal(err)
		}
		(*letters)[i] = l
	default:
		i := rng.Intn(n)
		if i == 0 {
			if err := d.Edit(0, 2, ""); err != nil {
				t.Fatal(err)
			}
		} else if err := d.Edit(2*i-1, 2*i+1, ""); err != nil {
			t.Fatal(err)
		}
		*letters = append((*letters)[:i], (*letters)[i+1:]...)
	}
}

// same fails when the view v differs from want, the value of a parse from scratch, or MaterializeValue
// of v differs from want.
func same(t *testing.T, v PairView, want *Pair, what string) {
	t.Helper()
	if err := viewcheck.Check(v, want); err != nil {
		t.Fatalf("%s: %v", what, err)
	}
	if m := MaterializeValue(v); !reflect.DeepEqual(m, want) {
		t.Fatalf("%s: MaterializeValue %#v, want %#v", what, m, want)
	}
}

// checkSlices fails when a materialized slice has spare capacity, which a later append could write.
func checkSlices(t *testing.T, v reflect.Value, name string) {
	t.Helper()
	switch v.Kind() {
	case reflect.Pointer:
		if !v.IsNil() {
			checkSlices(t, v.Elem(), name)
		}
	case reflect.Struct:
		for i := 0; i < v.NumField(); i++ {
			checkSlices(t, v.Field(i), name)
		}
	case reflect.Slice:
		if v.Cap() != v.Len() {
			t.Fatalf("%s: materialized slice has spare capacity: len %d cap %d", name, v.Len(), v.Cap())
		}
		for i := 0; i < v.Len(); i++ {
			checkSlices(t, v.Index(i), name)
		}
	}
}

func TestSharedResultsAreImmutableAndFresh(t *testing.T) {
	rng := rand.New(rand.NewSource(11))
	letters := []string{"a", "b", "c"}
	d, err := NewDocument(build(letters))
	if err != nil {
		t.Fatal(err)
	}
	type kept struct {
		result   PairView
		snapshot *Pair
	}
	var all []kept
	for i := 0; i < 60; i++ {
		got, err := d.ParseValue()
		if err != nil {
			t.Fatal(err)
		}
		want, err := ParseValue(build(letters))
		if err != nil {
			t.Fatal(err)
		}
		same(t, got, want, "step "+build(letters))
		items := got.Items()
		if got.Head().Text() != letters[0] || items.At(items.Len()-1) != got.Head() {
			t.Fatalf("step %d: head and last item are not one value", i)
		}
		m := MaterializeValue(got)
		if m.Items[len(m.Items)-1] != m.Head {
			t.Fatalf("step %d: the materialized head and last item are not one value", i)
		}
		checkSlices(t, reflect.ValueOf(m), "result")
		all = append(all, kept{got, want})
		edit(t, d, &letters, rng)
	}
	// Every view reads its result, whatever edits and parses came after it.
	for _, k := range all {
		same(t, k.result, k.snapshot, "earlier result")
	}
}

func TestSharedPrefixValuesAreTheSameValues(t *testing.T) {
	d, err := NewDocument("a;b;c;d")
	if err != nil {
		t.Fatal(err)
	}
	before, err := d.ParseValue()
	if err != nil {
		t.Fatal(err)
	}
	if err := d.Edit(6, 7, "z"); err != nil { // replace the last item
		t.Fatal(err)
	}
	after, err := d.ParseValue()
	if err != nil {
		t.Fatal(err)
	}
	// Items are the chain b, c, d (then the head a). The unchanged prefix b, c keeps its views.
	bi, ai := before.Items(), after.Items()
	if ai.At(0) != bi.At(0) || ai.At(1) != bi.At(1) {
		t.Fatal("the views of the unchanged prefix differ between results")
	}
	if ai.At(2) == bi.At(2) || ai.At(2).Text() != "z" {
		t.Fatal("edited value was not rebuilt")
	}
	if bi.At(2).Text() != "d" {
		t.Fatal("earlier result changed")
	}
	// MaterializeValue returns a fresh value on each call, with the alias of Head.
	c, c2 := MaterializeValue(after), MaterializeValue(after)
	if c.Head == c2.Head || c.Items[len(c.Items)-1] != c.Head || c.Items[0] == c2.Items[0] {
		t.Fatal("MaterializeValue shares values between calls or lost its alias")
	}
}

// TestMaterializedMutationIsInvisible pins the contract: a caller that mutates a materialized value
// changes no view and no later result.
func TestMaterializedMutationIsInvisible(t *testing.T) {
	d, err := NewDocument("a;b;c")
	if err != nil {
		t.Fatal(err)
	}
	first, err := d.ParseValue()
	if err != nil {
		t.Fatal(err)
	}
	if err := d.Edit(4, 5, "d"); err != nil {
		t.Fatal(err)
	}
	MaterializeValue(first).Items[0].Text = "caller"
	second, err := d.ParseValue()
	if err != nil {
		t.Fatal(err)
	}
	if first.Items().At(0).Text() != "b" || second.Items().At(0).Text() != "b" {
		t.Fatal("mutating a materialized value changed a view")
	}
}

// TestSharedLeftRecursionSnapshotSurvivesEdit: chain is left-recursive and grows its list through
// one iteration per item, each one a seed for the next. A result taken before an edit must still
// equal its snapshot after the edit is parsed, so no iteration writes into a seed that was published.
func TestSharedLeftRecursionSnapshotSurvivesEdit(t *testing.T) {
	d, err := NewDocument("a;b;c;d;e")
	if err != nil {
		t.Fatal(err)
	}
	before, err := d.ParseValue()
	if err != nil {
		t.Fatal(err)
	}
	snapshot := MaterializeValue(before)
	if err := d.Edit(8, 9, "z"); err != nil {
		t.Fatal(err)
	}
	after, err := d.ParseValue()
	if err != nil {
		t.Fatal(err)
	}
	// Literal expectations, not only a comparison with a fresh parse: a bug in the growth would
	// corrupt both parses the same way.
	if got := pairTexts(before); got != "b;c;d;e;a/a" {
		t.Fatalf("result before the edit: %q", got)
	}
	if got := pairTexts(after); got != "b;c;d;z;a/a" {
		t.Fatalf("edited result: %q", got)
	}
	// Literal expectations, not only a comparison with a fresh parse: a bug in the growth would
	// corrupt both parses the same way.
	want, _ := ParseValue("a;b;c;d;z")
	same(t, after, want, "edited result")
	same(t, before, snapshot, "the result taken before the edit")
}

// pairTexts returns the texts of the items of p, then its head, as "items/head".
func pairTexts(p PairView) string {
	var texts []string
	for _, it := range p.Items().All() {
		texts = append(texts, it.Text())
	}
	return strings.Join(texts, ";") + "/" + p.Head().Text()
}

func TestSharedInterruptionDuringPublication(t *testing.T) {
	d, err := NewDocument("a;b;c;d;e;f;g;h")
	if err != nil {
		t.Fatal(err)
	}
	before, err := d.ParseValue()
	if err != nil {
		t.Fatal(err)
	}
	snapshot := MaterializeValue(before)
	if err := d.Edit(14, 15, "z"); err != nil {
		t.Fatal(err)
	}
	interrupted := 0
	for limit := uint64(1); ; limit++ {
		got, err := d.ParseValue(WithLimits(Limits{Compute: limit}))
		if err == nil {
			if !got.IsValid() {
				t.Fatal("successful parse returned the zero view")
			}
			break
		}
		if !errors.Is(err, ErrLimit) {
			t.Fatalf("limit %d: %v", limit, err)
		}
		interrupted++
		if got.IsValid() {
			t.Fatalf("limit %d: interrupted parse returned a value", limit)
		}
		same(t, before, snapshot, "an earlier result after an interrupted parse")
	}
	if interrupted == 0 {
		t.Fatal("no step limit interrupted the parse")
	}
	got, err := d.ParseValue()
	if err != nil {
		t.Fatal(err)
	}
	want, _ := ParseValue("a;b;c;d;e;f;g;z")
	same(t, got, want, "parse after interruptions")
}
`

const sharingListTest = `package list

import (
	"math/rand"
	"reflect"
	"strings"
	"testing"
	. "sharedtypeddocument/list/types"
	"sharedtypeddocument/viewcheck"
)

// same fails when the view v differs from want, the value of a parse from scratch, or MaterializeValue
// of v differs from want.
func same(t *testing.T, v ListView[ItemView], want []*Item, what string) {
	t.Helper()
	if err := viewcheck.Check(v, want); err != nil {
		t.Fatalf("%s: %v", what, err)
	}
	if m := MaterializeValue(v); !reflect.DeepEqual(m, want) {
		t.Fatalf("%s: MaterializeValue %#v, want %#v", what, m, want)
	}
}

// edit applies one random valid edit to the Document and to letters, which keeps at least two items.
func edit(t *testing.T, d *Document, letters *[]string, rng *rand.Rand) {
	t.Helper()
	n := len(*letters)
	l := string(rune('a' + rng.Intn(26)))
	switch op := rng.Intn(3); {
	case op == 0 || n <= 2 && op == 2:
		k := rng.Intn(n + 1)
		if k == 0 {
			if err := d.Edit(0, 0, l+";"); err != nil {
				t.Fatal(err)
			}
		} else if err := d.Edit(2*k-1, 2*k-1, ";"+l); err != nil {
			t.Fatal(err)
		}
		*letters = append((*letters)[:k], append([]string{l}, (*letters)[k:]...)...)
	case op == 1:
		i := rng.Intn(n)
		if err := d.Edit(2*i, 2*i+1, l); err != nil {
			t.Fatal(err)
		}
		(*letters)[i] = l
	default:
		i := rng.Intn(n)
		if i == 0 {
			if err := d.Edit(0, 2, ""); err != nil {
				t.Fatal(err)
			}
		} else if err := d.Edit(2*i-1, 2*i+1, ""); err != nil {
			t.Fatal(err)
		}
		*letters = append((*letters)[:i], (*letters)[i+1:]...)
	}
}

// same fails when the view v differs from want, the value of a parse from scratch, or MaterializeValue
// of v differs from want.
func same(t *testing.T, v PairView, want *Pair, what string) {
	t.Helper()
	if err := viewcheck.Check(v, want); err != nil {
		t.Fatalf("%s: %v", what, err)
	}
	if m := MaterializeValue(v); !reflect.DeepEqual(m, want) {
		t.Fatalf("%s: MaterializeValue %#v, want %#v", what, m, want)
	}
}

// checkSlices fails when a materialized slice has spare capacity, which a later append could write.
func checkSlices(t *testing.T, v reflect.Value, name string) {
	t.Helper()
	switch v.Kind() {
	case reflect.Pointer:
		if !v.IsNil() {
			checkSlices(t, v.Elem(), name)
		}
	case reflect.Struct:
		for i := 0; i < v.NumField(); i++ {
			checkSlices(t, v.Field(i), name)
		}
	case reflect.Slice:
		if v.Cap() != v.Len() {
			t.Fatalf("%s: materialized slice has spare capacity: len %d cap %d", name, v.Len(), v.Cap())
		}
		for i := 0; i < v.Len(); i++ {
			checkSlices(t, v.Index(i), name)
		}
	}
}

// The outer slice of a top-level list result is fresh: appending to one result must not write
// into another, because its capacity equals its length.
func TestSharedOuterSliceIsFresh(t *testing.T) {
	a, err := ParseValue("a;b;c")
	if err != nil {
		t.Fatal(err)
	}
	b, err := ParseValue("a;b;c")
	if err != nil {
		t.Fatal(err)
	}
	if len(a) != 3 || cap(a) != 3 || cap(b) != 3 {
		t.Fatalf("outer slice len %d cap %d, other len %d cap %d", len(a), cap(a), len(b), cap(b))
	}
	a = append(a, &Item{Text: "x"})
	if len(b) != 3 || b[2].Text != "c" {
		t.Fatal("append to one result changed another result")
	}
}

// listTexts returns the texts of the items of a list result, joined with ";".
func listTexts(items ListView[ItemView]) string {
	var texts []string
	for _, it := range items.All() {
		texts = append(texts, it.Text())
	}
	return strings.Join(texts, ";")
}

// TestSharedLeftRecursionSnapshotSurvivesEdit: chain is left-recursive and grows its list through
// one iteration per item, each one a seed for the next. A result taken before an edit must still
// equal its snapshot after the edit is parsed, so no iteration writes into a seed that was published.
func TestSharedLeftRecursionSnapshotSurvivesEdit(t *testing.T) {
	d, err := NewDocument("a;b;c;d;e")
	if err != nil {
		t.Fatal(err)
	}
	before, err := d.ParseValue()
	if err != nil {
		t.Fatal(err)
	}
	snapshot := MaterializeValue(before)
	if err := d.Edit(8, 9, "z"); err != nil {
		t.Fatal(err)
	}
	after, err := d.ParseValue()
	if err != nil {
		t.Fatal(err)
	}
	if got := listTexts(before); got != "a;b;c;d;e" {
		t.Fatalf("result before the edit: %q", got)
	}
	if got := listTexts(after); got != "a;b;c;d;z" {
		t.Fatalf("edited result: %q", got)
	}
	want, _ := ParseValue("a;b;c;d;z")
	same(t, after, want, "edited result")
	same(t, before, snapshot, "the result taken before the edit")
}

func TestSharedListEditsKeepEarlierResults(t *testing.T) {
	rng := rand.New(rand.NewSource(7))
	letters := []string{"a", "b", "c"}
	d, err := NewDocument(strings.Join(letters, ";"))
	if err != nil {
		t.Fatal(err)
	}
	var kept []ListView[ItemView]
	var snapshots [][]*Item
	for i := 0; i < 60; i++ {
		got, err := d.ParseValue()
		if err != nil {
			t.Fatal(err)
		}
		want, err := ParseValue(strings.Join(letters, ";"))
		if err != nil {
			t.Fatal(err)
		}
		same(t, got, want, "edited result "+strings.Join(letters, ";"))
		checkSlices(t, reflect.ValueOf(MaterializeValue(got)), "list result")
		kept = append(kept, got)
		snapshots = append(snapshots, want)
		edit(t, d, &letters, rng)
	}
	for i := range kept {
		same(t, kept[i], snapshots[i], "earlier result")
	}
}
`

const sharingOpsTest = `package ops

import (
	"math/rand"
	"reflect"
	"testing"
	. "sharedtypeddocument/ops/types"
	"sharedtypeddocument/viewcheck"
)

// same fails when the view v differs from want, the value of a parse from scratch, or MaterializeValue
// of v differs from want.
func same(t *testing.T, v ExprView, want Expr, what string) {
	t.Helper()
	if err := viewcheck.Check(v, want); err != nil {
		t.Fatalf("%s: %v", what, err)
	}
	if m := MaterializeValue(v); !reflect.DeepEqual(m, want) {
		t.Fatalf("%s: MaterializeValue %#v, want %#v", what, m, want)
	}
}

// The operators rule builds Sum nodes from fresh values. Replacing one letter at a time must keep
// every earlier result as it was published.
func TestSharedOperatorsKeepEarlierResults(t *testing.T) {
	rng := rand.New(rand.NewSource(3))
	text := []byte("a+(b+c)+d")
	d, err := NewDocument(string(text))
	if err != nil {
		t.Fatal(err)
	}
	var kept []ExprView
	var snapshots []Expr
	for i := 0; i < 80; i++ {
		got, err := d.ParseValue()
		if err != nil {
			t.Fatal(err)
		}
		want, err := ParseValue(string(text))
		if err != nil {
			t.Fatal(err)
		}
		same(t, got, want, "edited result "+string(text))
		kept = append(kept, got)
		snapshots = append(snapshots, want)
		var letters []int
		for j, c := range text {
			if c >= 'a' && c <= 'z' {
				letters = append(letters, j)
			}
		}
		j := letters[rng.Intn(len(letters))]
		c := byte('a' + rng.Intn(26))
		if err := d.Edit(j, j+1, string(c)); err != nil {
			t.Fatal(err)
		}
		text[j] = c
	}
	for i := range kept {
		same(t, kept[i], snapshots[i], "earlier result")
	}
}
`

// TestSharedTypedDocumentContract runs the shared tests of the generated packages. Each test verifies
// the contract: views of results are unchanged by later edits and parses, and materialized values
// and the outer slices are fresh.
func TestSharedTypedDocumentContract(t *testing.T) {
	t.Parallel()
	sharingPackages(t, map[string]string{
		"seq/shared_test.go":  sharingSeqTest,
		"list/shared_test.go": sharingListTest,
		"ops/shared_test.go":  sharingOpsTest,
		"slab/shared_test.go": sharingSlabTest,
		"anyf/shared_test.go": sharingAnyTest,
		"rec/shared_test.go":  sharingRecoverTest,
	})
}

// sharingSlabTest uses the list grammar generated without the first-allocation bootstrap, so that
// the top-level list is carved from a slab like the later lists of a parse.
const sharingSlabTest = `package slab

import (
	"testing"

	. "sharedtypeddocument/slab/types"
)

func TestSharedSlabOuterSliceHasNoSpareCapacity(t *testing.T) {
	got, err := ParseValue("a;b;c;d")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 4 || cap(got) != 4 {
		t.Fatalf("outer slice len %d cap %d, want 4 4", len(got), cap(got))
	}
	// Appending to the result must not write into another result of the same parse.
	other, err := ParseValue("e;f;g;h")
	if err != nil {
		t.Fatal(err)
	}
	got = append(got, &Item{Text: "x"})
	if other[3].Text != "h" || len(got) != 5 {
		t.Fatal("append to a slab-carved result wrote into another result")
	}
}
`

// sharingAnyTest checks a node[_] field holding a list: the view of the earlier result reads that
// result, and its materialized value does not alias the parser's state, after a parse after an edit.
const sharingAnyTest = `package anyf

import (
	"reflect"
	"testing"

	"sharedtypeddocument/viewcheck"
)

func TestSharedAnyFieldIsDetachedFromParserState(t *testing.T) {
	d, err := NewDocument("a;b;")
	if err != nil {
		t.Fatal(err)
	}
	first, err := d.ParseValue()
	if err != nil {
		t.Fatal(err)
	}
	snapshot := MaterializeValue(first)
	if err := d.Edit(2, 3, "z"); err != nil {
		t.Fatal(err)
	}
	second, err := d.ParseValue()
	if err != nil {
		t.Fatal(err)
	}
	want, _ := ParseValue("a;z;")
	if err := viewcheck.Check(second, want); err != nil {
		t.Fatalf("edited result: %v", err)
	}
	if !reflect.DeepEqual(MaterializeValue(second), want) {
		t.Fatal("edited result differs from a fresh parse")
	}
	if err := viewcheck.Check(first, snapshot); err != nil {
		t.Fatalf("a parse after an edit changed an earlier node[_] value: %v", err)
	}
	if !reflect.DeepEqual(MaterializeValue(first), snapshot) {
		t.Fatal("a parse after an edit changed an earlier node[_] value: it aliases parser state")
	}
}
`

// sharingRecoverTest edits a document of valid and recovered items at random, and after every step
// checks the fresh parse, the new result and every earlier result against the snapshot taken when
// it was published.
const sharingRecoverTest = `package rec

import (
	"fmt"
	"math/rand"
	"reflect"
	"strings"
	"testing"

	. "sharedtypeddocument/rec/types"
	"sharedtypeddocument/viewcheck"
)

func recText(pieces []string) string { return strings.Join(pieces, "") }

// countErrors counts the generated error values reachable from v.
func countErrors(v reflect.Value) int {
	switch v.Kind() {
	case reflect.Pointer, reflect.Interface:
		if v.IsNil() {
			return 0
		}
		if v.Kind() == reflect.Pointer && v.Type().Elem().Name() == "Error" {
			return 1
		}
		return countErrors(v.Elem())
	case reflect.Struct:
		n := 0
		for i := 0; i < v.NumField(); i++ {
			n += countErrors(v.Field(i))
		}
		return n
	case reflect.Slice:
		n := 0
		for i := 0; i < v.Len(); i++ {
			n += countErrors(v.Index(i))
		}
		return n
	}
	return 0
}

func TestSharedRecoverErrorValuesKeepEarlierResults(t *testing.T) {
	pieces := []string{"a;", "b;", "a;x;", "cc;"}
	rng := rand.New(rand.NewSource(37))
	d, err := NewDocument(recText(pieces))
	if err != nil {
		t.Fatal(err)
	}
	var kept []PairView
	var snaps []*Pair
	errorValues := 0
	for step := 0; step < 300; step++ {
		// Recovered items are reported as the error, next to the value; both must match a fresh parse.
		got, gerr := d.ParseValue()
		want, werr := ParseValue(recText(pieces))
		if !reflect.DeepEqual(MaterializeValue(got), want) || fmt.Sprint(gerr) != fmt.Sprint(werr) {
			t.Fatalf("step %d: result of %q differs from a fresh parse: %v vs %v", step, recText(pieces), gerr, werr)
		}
		errorValues += countErrors(reflect.ValueOf(want))
		kept = append(kept, got)
		snaps = append(snaps, want)
		for k := range kept {
			if err := viewcheck.Check(kept[k], snaps[k]); err != nil {
				t.Fatalf("step %d: result %d changed after a later parse: %v", step, k, err)
			}
			if !reflect.DeepEqual(MaterializeValue(kept[k]), snaps[k]) {
				t.Fatalf("step %d: result %d changed after a later parse", step, k)
			}
		}
		// Replace a range of whole items with one or two random items, keeping at least one item.
		i := rng.Intn(len(pieces))
		j := i + rng.Intn(len(pieces)-i+1)
		repl := make([]string, 1+rng.Intn(2))
		for k := range repl {
			repl[k] = []string{"a;", "b;", "a;x;", "cc;"}[rng.Intn(4)]
		}
		start := len(recText(pieces[:i]))
		end := start + len(recText(pieces[i:j]))
		if err := d.Edit(start, end, recText(repl)); err != nil {
			t.Fatal(err)
		}
		pieces = append(append(append([]string{}, pieces[:i]...), repl...), pieces[j:]...)
		if len(pieces) > 12 {
			// Keep the document short, so that the earlier results stay cheap to compare.
			cur := recText(pieces)
			pieces = pieces[len(pieces)-8:]
			if err := d.Edit(0, len(cur), recText(pieces)); err != nil {
				t.Fatal(err)
			}
		}
	}
	if errorValues == 0 {
		t.Fatal("no error values were published; the recovery path was not exercised")
	}
}
`

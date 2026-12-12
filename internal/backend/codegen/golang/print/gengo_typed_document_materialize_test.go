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

// TestGeneratedTypedDocumentMaterialize checks MaterializeValue and Materialize on the views of a
// typed Document: they return the value of ParseValue outside a Document with its identities and
// aliases, a fresh value on each call that shares nothing with the Document or the views, and the
// views of types named like the names of the parser package compile next to them.
func TestGeneratedTypedDocumentMaterialize(t *testing.T) {
	t.Parallel()
	codegentest.NeedsBudgetControls(t)
	if testing.Short() {
		t.Skip("builds a standalone generated parser")
	}
	g, err := parseTest(`type Token = { Text string }
type Document = { Text string }
type ParseStats = { Text string }
type Span = { Text string }
type Link = { Label *string; Next *Link }
type Alt ~ Token | Link
type Box = { First Token; Again Token; Items []Token; AgainItems []Token; Optional []*Token; Nested [][]Token; Empty []Token; NilList []Token; Choice Alt; Link *Link }
rule main = x:token => Box{First: $x, Again: $x, Items: []Token{$x, $x}, Optional: []*Token{nil, $x}, Nested: [][]Token{[]Token{$x}}, Choice: $x}
rule token Token = t:("x") #atomic => Token{Text: text($t)}`)
	if err != nil {
		t.Fatal(err)
	}
	// The types are named like the names of the parser package (Document, ParseStats, Span) and live
	// in their own package, so that they compile next to them; their views live in the parser package.
	dir := t.TempDir()
	codegentest.GeneratePackage(t, dir, "doc", g, common.GenOptions{Start: "main", Types: true, Document: true})
	ordinary := codegentest.GeneratePackage(t, dir, "ordinary", g, common.GenOptions{Start: "main", Types: true})
	if strings.Contains(ordinary, "MaterializeValue") || strings.Contains(ordinary, "type BoxView") {
		t.Fatalf("generation without Documents includes views")
	}
	for name, text := range map[string]string{
		"go.mod": codegentest.GoMod("codegentest"),
		"doc/parser_test.go": `package doc
import (
 "codegentest/doc/types"
 "reflect"
 "testing"
 sxirvalue "syntaxir.dev/sxir/pkg/runtime/value"
)
// aliases fails where b lacks the identities that ParseValue gives the action's values.
func aliases(t *testing.T, what string, b *types.Box) {
 t.Helper()
 if b.First!=b.Again || b.Items[0]!=b.First || b.Items[1]!=b.First || b.Optional[0]!=nil || b.Optional[1]!=b.First || b.Nested[0][0]!=b.First || b.Choice.(*types.Token)!=b.First {t.Fatalf("%s: typed identity changed",what)}
 if b.Empty!=nil || b.NilList!=nil || b.Link!=nil {t.Fatalf("%s: absent values changed",what)}
}
func TestMaterializeOwnershipAndAliases(t *testing.T) {
 d,err:=NewDocument("x");if err!=nil {t.Fatal(err)}
 v,err:=d.ParseValue();if err!=nil {t.Fatal(err)}
 want,err:=ParseValue("x");if err!=nil {t.Fatal(err)}
 aliases(t,"ParseValue",want)
 m,m2:=MaterializeValue(v),MaterializeValue(v)
 if !reflect.DeepEqual(m,want) || !reflect.DeepEqual(v.Materialize(),want) {t.Fatalf("MaterializeValue %#v, want %#v",m,want)}
 aliases(t,"MaterializeValue",m)
 if m==m2 || m.First==m2.First {t.Fatal("MaterializeValue returned shared values")}
 // The views of one value are equal, as the plain values are one value.
 if v.First()!=v.Again() || v.Items().At(0)!=v.First() || v.Nested().At(0).At(0)!=v.First() {t.Fatal("the views of one value differ")}
 if c,ok:=v.Choice().Token();!ok || c!=v.First() {t.Fatal("the member view differs from the field's view")}
 if v.Link().IsValid() || v.Empty().IsValid() || v.Optional().At(0).IsValid() {t.Fatal("absent values have valid views")}
 m.First.Text="public"
 if v.First().Text()!="x" || m2.First.Text!="x" || v.First().Materialize().Text!="x" {t.Fatal("mutating a materialized value reached the Document")}
 again,err:=d.ParseValue();if err!=nil {t.Fatal(err)}
 if again.First().Text()!="x" {t.Fatal("mutating a materialized value changed a later result")}
}
func TestViewsOfCollidingNames(t *testing.T) {
 var n sxirvalue.Node
 if NewDocumentView(n).IsValid() || NewParseStatsView(n).IsValid() || NewSpanView(n).IsValid() || NewDocumentView(n).Materialize()!=nil {t.Fatal("the zero Node has a valid view")}
}
`,
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	cmd := childexec.Command("go", "test", "./...")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GOTOOLCHAIN=local", codegentest.GoFlagsEnv)
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("typed Document materialization: %v\n%s", err, output)
	}
}

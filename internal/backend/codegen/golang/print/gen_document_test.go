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

func TestGenerateDocumentNode(t *testing.T) {
	t.Parallel()
	codegentest.NeedsBudgetControls(t)
	g, err := parseTest("rule main = item+ $$\nrule item = \"a\"")
	if err != nil {
		t.Fatal(err)
	}
	code, err := codegentest.GenerateCode(t, g, common.GenOptions{Package: "fixture", Start: "main", Document: true})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(code), "func NewDocument(") || !strings.Contains(string(code), "type Document = sxirruntime.Document") {
		t.Fatal("Document public API missing from requested source")
	}
	ordinary, err := codegentest.GenerateCode(t, g, common.GenOptions{Package: "fixture", Start: "main"})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(ordinary), "func NewDocument(") || strings.Contains(string(ordinary), "type Document = sxirruntime.Document") {
		t.Fatal("ordinary generated source includes the Document API")
	}
	dir := t.TempDir()
	for name, source := range map[string]string{
		"go.mod":          codegentest.GoMod("fixture"),
		"parser.go":       string(code),
		"batch/parser.go": string(ordinary),
		"parser_test.go": `package fixture
import (
	sxirrt "syntaxir.dev/sxir/pkg/runtime/libgo"
	sxirruntime "syntaxir.dev/sxir/pkg/runtime"
	"syntaxir.dev/sxir/pkg/runtime/value/impl"
	sxirvalue "syntaxir.dev/sxir/pkg/runtime/value"
  "context"
  "encoding/json"
  "fmt"
  "testing"
)
func TestGeneratedDocumentAgainstBatch(t *testing.T) {
  for _, unit := range []PositionUnit{CodePoints, Bytes} {
   count := 0
   d, err := NewDocument("aa", func(o *sxirruntime.ParseOptions) { count++; o.Unit = unit })
   if err != nil || count != 1 { t.Fatalf("new document: %v, option count %d", err, count) }
   for _, change := range []struct{ start, end int; text string }{{2, 2, "a"}, {1, 2, "b"}, {1, 2, "a"}} {
    node, err := d.Parse()
    fresh, freshErr := Parse(d.Text(), WithUnit(unit))
    got, _ := json.Marshal(node)
    want, _ := json.Marshal(fresh)
    if string(got) != string(want) || fmt.Sprint(err) != fmt.Sprint(freshErr) {
      t.Fatalf("text %q: document %s / %v; batch %s / %v", d.Text(), got, err, want, freshErr)
    }
    if err := d.Edit(change.start, change.end, change.text); err != nil { t.Fatal(err) }
   }
   if count != 1 { t.Fatalf("constructor option re-evaluated: %d", count) }
  }
}
func TestGeneratedDocumentContract(t *testing.T) {
  d, err := NewDocument("aa")
  if err != nil { t.Fatal(err) }
  first, err := d.Parse()
  if err != nil { t.Fatal(err) }
  clone := first.Clone()
  if clone == first || clone.Elem(0) == first.Elem(0) { t.Fatal("clone retained document nodes") }
  if err := d.Edit(2, 2, "a"); err != nil { t.Fatal(err) }
  second, err := d.Parse()
  if err != nil { t.Fatal(err) }
  if d.Stats().Reused == 0 || d.Stats().Evaluated == 0 { t.Fatalf("no rule accounting: %+v", d.Stats()) }
  if st := d.Stats(); st.MemoHits != st.Reused || st.ResumedElements != 0 { t.Fatalf("reuses are not memo hits: %+v", st) }
  if clone.Elem(0).Len() != 2 || second.Elem(0).Len() != 3 { t.Fatal("clone changed after edit") }
  before := d.Text()
  if err := d.Edit(-1, 0, "x"); err == nil || d.Text() != before { t.Fatal("invalid edit changed document") }
  if _, err := d.Parse(WithUnit(Bytes)); err == nil { t.Fatal("unit change accepted") }
  if _, err := d.Parse(WithLimits(Limits{Depth: Unlimited})); err == nil { t.Fatal("unlimited depth accepted") }
  canceled, cancel := context.WithCancel(context.Background())
  cancel()
  if _, err := NewDocument("aa", WithContext(canceled)); err == nil { t.Fatal("canceled construction accepted") }
  if _, err := d.Parse(WithContext(canceled)); err == nil { t.Fatal("canceled parse accepted") }
  if _, err := d.Parse(); err != nil { t.Fatalf("retry after cancellation: %v", err) }
}
func TestGeneratedDocumentByteBoundary(t *testing.T) {
  d, err := NewDocument("é", WithUnit(Bytes))
  if err != nil { t.Fatal(err) }
  if err := d.Edit(1, 1, "x"); err == nil || d.Text() != "é" { t.Fatal("UTF-8 interior edit accepted") }
  if err := d.Edit(2, 2, ""); err != nil { t.Fatal(err) }
  if d.Text() != "é" { t.Fatal("no-op edit changed text") }
}
func dataNode(d sxirrt.Data) *sxirrt.StoredNode { n := new(sxirrt.StoredNode); *sxirrt.D(n) = d; return n }
func stored(n Node) *sxirrt.StoredNode { p, _ := sxirvalue.StoredOf(n); return p }
func elemAt(n *sxirrt.StoredNode, i int) *sxirrt.StoredNode { x, _ := sxirrt.D(n).Elem(i); return x }
func TestGeneratedDocumentCloneSharing(t *testing.T) {
  n := dataNode(sxirrt.Data{}.WithText("a"))
  list := dataNode(valueimpl.NewData(valueimpl.ListValueKind, 0, 0, 0).WithElems([]*sxirrt.StoredNode{n}))
  parent := dataNode(sxirrt.Data{}.WithFields(valueimpl.Fields{{Name: "value", Value: list}}).WithElems([]*sxirrt.StoredNode{n,n}))
  copy := stored(sxirvalue.NodeOf(parent).Clone())
  if elemAt(copy, 0) != elemAt(copy, 1) || elemAt(copy, 0) == n { t.Fatal("shared children not cloned") }
  value := elemAt(sxirrt.D(copy).FieldAt(0).Value.(*sxirrt.StoredNode), 0)
  if value != elemAt(copy, 0) { t.Fatal("field alias not preserved") }
}
func TestGeneratedDocumentCloneCyclicAndSharedLists(t *testing.T) {
  child := dataNode(sxirrt.Data{}.WithText("original"))
  const backingCapacity = 1 << 16
  nodes := make([]*sxirrt.StoredNode, 1, backingCapacity)
  nodes[0] = child
  list := dataNode(valueimpl.NewData(valueimpl.ListValueKind, 0, 0, 0).WithElems(nodes))
  root := dataNode(sxirrt.Data{}.WithFields(valueimpl.Fields{
    {Name: "first", Value: list}, {Name: "second", Value: list},
  }).WithElems(nodes))
  sxirrt.D(root).SetFields(append(sxirrt.D(root).AppendFields(nil), valueimpl.NodeField{Name: "back", Value: root}))
  copy := stored(sxirvalue.NodeOf(root).Clone())
  first := sxirrt.D(copy).FieldAt(0).Value.(*sxirrt.StoredNode)
  second := sxirrt.D(copy).FieldAt(1).Value.(*sxirrt.StoredNode)
  if first == list || first != second { t.Fatal("shared list value was not copied once") }
  if sxirrt.D(copy).FieldAt(2).Value.(*sxirrt.StoredNode) != copy { t.Fatal("cycle was not preserved") }
  if elemAt(first, 0) != elemAt(copy, 0) || elemAt(copy, 0) == child { t.Fatal("node identity was not preserved") }
  elems1, elems2 := sxirrt.D(first).MaterializeElems(valueimpl.ShiftHeap), sxirrt.D(copy).MaterializeElems(valueimpl.ShiftHeap)
  if cap(elems2) != len(elems2) { t.Fatal("clone retained oversized source capacity") }
  if &elems2[0] == &nodes[0] || &elems1[0] != &elems2[0] { t.Fatal("shared element slice was not copied once") }
  nodes[0] = nil
  if elemAt(first, 0) != elemAt(copy, 0) || elemAt(copy, 0) == nil { t.Fatal("clone retained source slice storage") }
}
`,
	} {
		if err := os.MkdirAll(filepath.Dir(filepath.Join(dir, name)), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, name), []byte(source), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	cmd := childexec.Command("go", "test", "./...")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GOTOOLCHAIN=local", codegentest.GoFlagsEnv)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("generated Document build/test: %v\n%s", err, out)
	}
}

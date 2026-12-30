package print_test

import (
	"os"
	"path/filepath"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/testing/childexec"
	"syntaxir.dev/sxir/internal/testing/codegentest"
)

// TestGeneratedOpenJoinMembers checks the Go type that ParseValue gives each value of a join with node[_]
// (Typed Values of the generated parser specification): the members that the type of the value names keep
// theirs, and every other node is a *TNode[any], a string node and a node of a named type that is no member
// included. The same holds where an action reads the value from a field and puts it into another.
func TestGeneratedOpenJoinMembers(t *testing.T) {
	t.Parallel()
	codegentest.NeedsBudgetControls(t)
	if testing.Short() {
		t.Skip("builds a standalone generated parser")
	}
	g, err := parseTest(`type Item = { S string }
type N = node[string]
type T = node[[]N]
type M = node[string]
type K ~ Item | N | T | node[_] | error
type R = { S K; Named K; List K; Other K; Tup K; Str K; In *(Item | node[_]); Err K; None *K }
type Q = { R R; Str K; Other K; Item K }
rule main Q = r:row $$ => Q{R: $r, Str: $r.Str, Other: $r.Other, Item: $r.S}
rule row R = i:item n:n m:m t:tup l:lst s:"s" e:bad => R{S: $i, Named: $n, Other: $m, Tup: $t, List: $l, Str: $s, In: $s, Err: $e}
rule item Item = "i" => Item{S: "i"}
rule n N = "n"
rule m M = "m"
rule tup = "a" n
rule lst T = "[" ns:n* "]" => T{$ns}
rule bad Item | error = item #recover(skip=[?])`)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	codegentest.GeneratePackage(t, dir, "open", g, common.GenOptions{Start: "main", Types: true})
	for name, text := range map[string]string{
		"go.mod": codegentest.GoMod("codegentest"),
		"open/parser_test.go": `package open
import (
 "fmt"
 "testing"
)
func TestOpenJoin(t *testing.T) {
 q,err:=ParseValue("inman[nn]s?")
 if q==nil {t.Fatal(err)}
 r:=q.R
 for _,c:=range []struct{name string; v any; want string}{
  {"struct member",r.S,"*types.Item"},{"named member",r.Named,"*types.N"},{"named list member",r.List,"*types.T"},
  {"named type that is no member",r.Other,"*types.TNode[interface {}]"},{"tuple",r.Tup,"*types.TNode[interface {}]"},
  {"string",r.Str,"*types.TNode[interface {}]"},{"string in an undeclared join",r.In,"*types.TNode[interface {}]"},
  {"error",r.Err,"*types.Error"},{"absent",r.None,"<nil>"},
  {"read string",q.Str,"*types.TNode[interface {}]"},{"read named",q.Other,"*types.TNode[interface {}]"},{"read struct",q.Item,"*types.Item"},
 } {
  if got:=fmt.Sprintf("%T",c.v);got!=c.want {t.Errorf("%s: %s, want %s",c.name,got,c.want)}
 }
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
		t.Fatalf("open join: %v\n%s", err, output)
	}
}

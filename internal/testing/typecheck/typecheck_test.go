package typecheck

import (
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"os"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/testing/childexec"
)

// childVar marks the run of TestImporterUnderTrimpath inside the test binary that it builds.
const childVar = "SXIR_TYPECHECK_TRIMPATH"

// TestImporterUnderTrimpath type-checks a file that imports the standard library in a test binary built
// with -trimpath, whose go/build holds no GOROOT, whatever flags the run of this test has.
func TestImporterUnderTrimpath(t *testing.T) {
	if os.Getenv(childVar) == "" {
		cmd := childexec.Command("go", "test", "-trimpath", "-count=1", "-v", "-run", "^TestImporterUnderTrimpath$", ".")
		cmd.Env = append(os.Environ(), childVar+"=1")
		out, err := cmd.CombinedOutput()
		if err != nil || !strings.Contains(string(out), "--- PASS: TestImporterUnderTrimpath") {
			t.Fatalf("under -trimpath: %v\n%s", err, out)
		}
		return
	}
	ctx := BuildContext(t)
	if ctx.GOROOT == "" {
		t.Error("BuildContext has no GOROOT")
	}
	if _, err := ctx.Import("fmt", "", 0); err != nil {
		t.Errorf("BuildContext does not find fmt: %v", err)
	}
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, "p.go", `package p
import (
	"fmt"
	"go/token"
)
func f(p token.Pos) string { return fmt.Sprint(p) }
`, 0)
	if err != nil {
		t.Fatal(err)
	}
	conf := types.Config{Importer: Importer(fset)}
	if _, err := conf.Check("p", fset, []*ast.File{f}, nil); err != nil {
		t.Fatal(err)
	}
}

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

func TestGeneratedExpectationRecords(t *testing.T) {
	t.Parallel()
	codegentest.EachMode(t, testGeneratedExpectationRecords)
}

func testGeneratedExpectationRecords(t *testing.T) {
	if testing.Short() {
		t.Skip("builds generated code")
	}
	g, err := parseTest(`type N = node[string]
rule main N = ("é") #atomic`)
	if err != nil {
		t.Fatal(err)
	}
	fixture, err := os.ReadFile("../../../../runtime/state/expectation_records_test.go")
	if err != nil {
		t.Fatal(err)
	}
	// The fixture is also a test of the state package; the generated library exports the names it
	// uses except for the expectation record itself, which the library keeps unexported.
	fixture = []byte(strings.NewReplacer("package state", "package engine", "&Parser{", "&sxirrt.Parser{", "ExpID", "sxirrt.ExpID", "ExpMark", "sxirrt.ExpMark", "MsgBit", "sxirrt.MsgBit",
		"p.ExpBase", "p.expBase", "p.Expect(", "p.Expect(", "p.Exp", "p.exp", "p.Farthest", "p.farthest").Replace(string(fixture)))
	fixture = []byte(strings.Replace(string(fixture), "import (", "import (\n\tsxirrt \"syntaxir.dev/sxir/pkg/runtime/libgo\"", 1))
	for _, mode := range []string{"plain", "direct", "conversion"} {
		t.Run(mode, func(t *testing.T) {
			code, err := codegentest.GenerateCode(t, g, common.GenOptions{Package: "engine", Start: "main", Types: mode != "plain", NoOpt: codegentest.ConvertIf(mode == "conversion")})
			if err != nil {
				t.Fatal(err)
			}
			extra := `
func TestExpectationPoolReuse(t *testing.T) {
 p := &Parser{Expectations: true}
 for id := ExpID(0); id < 160; id++ { p.Expect(0,id) }
 p.release()
 if p.expBits != 0 || len(p.exp) != 0 { t.Fatal("plain release retained record") }
 for _,unit := range []PositionUnit{CodePoints,Bytes} {
  for i:=0;i<3;i++ {
   if _,err:=Parse("!",WithUnit(unit));err==nil { t.Fatal("invalid input accepted") }
   if n,err:=Parse("é",WithUnit(unit));err!=nil || sxirrt.D(n).Text!="é" { t.Fatalf("plain reuse: %v",err) }
  }
 }
}
`
			if mode == "direct" {
				extra += `
func TestTypedExpectationPoolReuse(t *testing.T) {
 p := &TParser{Parser:&Parser{Expectations: true}}
 for id := ExpID(0); id < 160; id++ { p.Expect(0,id|MsgBit) }
 p.recycle()
 if p.expBits != 0 || len(p.exp) != 0 { t.Fatal("typed recycle retained record") }
 for _,unit := range []PositionUnit{CodePoints,Bytes} {
  for i:=0;i<3;i++ {
   if _,err:=ParseValue("!",WithUnit(unit));err==nil { t.Fatal("invalid input accepted") }
   if n,err:=ParseValue("é",WithUnit(unit));err!=nil || n.Value!="é" { t.Fatalf("typed reuse: %v",err) }
  }
 }
}
`
			}
			dir := t.TempDir()
			for name, data := range map[string][]byte{"parser.go": code, "records_test.go": codegentest.ExportNames(append(append([]byte(nil), fixture...), []byte(qualifyFixtureNames.Replace(extra))...)), "go.mod": []byte(codegentest.GoMod("records"))} {
				if err := os.WriteFile(filepath.Join(dir, name), data, 0o644); err != nil {
					t.Fatal(err)
				}
			}
			cmd := childexec.Command("go", "test", "-count=1", "./...")
			cmd.Dir = dir
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("%v\n%s", err, out)
			}
		})
	}
}

// qualifyFixtureNames qualifies the library names that the code of the fixtures above uses.
var qualifyFixtureNames = strings.NewReplacer("TParser", "sxirrt.TParser", "Parser:", "Parser:", "Parser", "sxirrt.Parser", "ExpID", "sxirrt.ExpID", "MsgBit", "sxirrt.MsgBit")

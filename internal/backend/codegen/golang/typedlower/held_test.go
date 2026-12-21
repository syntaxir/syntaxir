package typedlower_test

import (
	"fmt"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/backend/codegen/golang/typedlower"
	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/internal/testing/enginetest"
)

func init() { enginetest.UseEngine() }

// heldGrammars are grammars of the typed parsers, each with the joins that the lowering holds (Representation
// Selection rule 4).
var heldGrammars = []struct {
	name, src string
	held      []string
}{
	{name: "a join read wherever the parse goes on", src: `type F = node[string]
type A = { X F }
type V ~ A | F
type Out = { Vs []V }
@start
rule main Out = f:val vs:(";" v:val)* $$ => Out{Vs: concat(list($f), map($vs, (e) => e.$v))}
rule val V = a / word
rule a A = "(" x:word ")" => A{X: $x}
rule word F = ([a-zé😁]+) #atomic`},
	{name: "a join dropped where the other alternative goes on", src: `type F = node[string]
type A = { X F }
type L ~ A | F
type Fld = { Name L; V F }
type E = { Name F }
type Out ~ Fld | E
@start
rule main Out = o:(field / expr) $$ => $o
rule field Fld = n:label ":" v:word => Fld{Name: $n, V: $v}
rule label L = a / word
rule a A = "(" x:word ")" => A{X: $x}
rule expr E = n:word => E{Name: $n}
rule word F = ([a-zé😁]+) #atomic`, held: []string{"L"}},
	{name: "json", held: nil},
	{name: "csv", held: nil},
	{name: "xml", held: []string{"AttType", "ContentSpec"}},
}

var (
	// heldJoin matches the type of a register of a held join and gives the join.
	heldJoin = regexp.MustCompile(`tjoin\[(\w+)\]`)
	// goFunc matches a function of a generated parser and gives its name.
	goFunc = regexp.MustCompile(`(?ms)^func (\w+)\(.*?^}\n`)
)

// TestHeldJoins checks that the lowering holds the joins of which a function may drop a value on a way that the
// parse goes on from, and no other join: every function that names no held join is the same, byte for byte, as
// in the parser that the lowering gives with no join held, and so is the whole parser that holds none.
func TestHeldJoins(t *testing.T) {
	codegentest.PinOrdinary(t)
	for _, c := range heldGrammars {
		t.Run(c.name, func(t *testing.T) {
			src := c.src
			if src == "" {
				b, err := os.ReadFile("../../../../../testdata/grammars/" + c.name + "/" + c.name + ".sxir")
				if err != nil {
					t.Fatal(err)
				}
				src = string(b)
			}
			g, err := enginetest.Parse(src)
			if err != nil {
				t.Fatal(err)
			}
			gen := func(hold bool, debug common.Debug) string {
				t.Helper()
				defer typedlower.SetHoldJoins(hold)()
				code, err := codegentest.GenerateCode(t, g, common.GenOptions{Package: "p", Types: true, Recognize: true,
					Opt: map[string]int{typedlower.TypedLowering: 1}, Debug: debug})
				if err != nil {
					t.Fatal(err)
				}
				return string(code)
			}
			on, off := gen(true, common.Debug{}), gen(false, common.Debug{})
			var held []string
			for _, m := range heldJoin.FindAllStringSubmatch(on, -1) {
				if m[1] != "J" && m[1] != "K" && !slices.Contains(held, m[1]) {
					held = append(held, m[1])
				}
			}
			slices.Sort(held)
			if !slices.Equal(held, c.held) {
				t.Fatalf("held joins %v, want %v", held, c.held)
			}
			// The lowering starts again for each held join; the statistics, which take each answer of the setting
			// once, count them and change nothing.
			var stats strings.Builder
			if gen(true, common.Debug{Stats: true, Output: &stats}) != on {
				t.Error("the parser generated with statistics differs")
			}
			if want := fmt.Sprintf(" held-joins %d ", len(c.held)); !strings.Contains(stats.String(), want) {
				t.Errorf("the statistics lack %q:\n%s", want, stats.String())
			}
			if len(held) == 0 {
				if on != off {
					t.Fatal("a parser that holds no join differs from the one of the lowering with no join held")
				}
				return
			}
			names := regexp.MustCompile(`\b(` + regexp.QuoteMeta(held[0]) + func() string {
				s := ""
				for _, h := range held[1:] {
					s += "|" + regexp.QuoteMeta(h)
				}
				return s
			}() + `)\b`)
			// Functions are keyed by name and occurrence: the merged file has an init function per file.
			key := func(seen map[string]int, name string) string {
				seen[name]++
				return fmt.Sprint(name, "#", seen[name])
			}
			funcs, seen := map[string]string{}, map[string]int{}
			for _, m := range goFunc.FindAllStringSubmatch(on, -1) {
				funcs[key(seen, m[1])] = m[0]
			}
			same, seen := 0, map[string]int{}
			for _, m := range goFunc.FindAllStringSubmatch(off, -1) {
				k := key(seen, m[1])
				if names.MatchString(m[0]) {
					continue
				}
				if funcs[k] != m[0] {
					t.Errorf("the function %s, which names no held join, differs from the one with no join held", m[1])
				}
				same++
			}
			if same == 0 {
				t.Error("no function names no held join")
			}
		})
	}
}

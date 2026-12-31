package print_test

import (
	"fmt"
	"regexp"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/middleend/flowplan"
	"syntaxir.dev/sxir/internal/runtime/engine"
	"syntaxir.dev/sxir/internal/testing/codegentest"
)

// TestRuleResultChecksAreSelective checks that a result is never checked when it runs: a result
// not statically known to fit the rule's declared type is rejected when the grammar is compiled,
// whether or not the rule has an action, and a cast is the only check, which compiled files and
// generated parsers keep.
func TestRuleResultChecksAreSelective(t *testing.T) {
	t.Parallel()
	codegentest.EachMode(t, testRuleResultChecksAreSelective)
}

func testRuleResultChecksAreSelective(t *testing.T) {
	const decls = `type Int = { Text string }
type S = { F Int }
type O = { X Int }
rule static Int = "s" => Int{Text: "s"}
rule val _ = "v" => Int{Text: "v"}
`
	for _, tc := range []struct{ name, rules, want string }{
		{"an action", "rule main = s:static d:dynamic => S{F: $d}\nrule dynamic Int = v:val => $v\n",
			"rule dynamic produces _, which is not assignable to Int: the type of the value is not known; convert it with a cast, as in value.(Int)"},
		{"no action", "rule main = s:static d:dynamic => S{F: $d}\nrule dynamic Int = val\n",
			"rule dynamic produces _, which is not assignable to Int"},
		{"a node type", "rule main = s:static p:pass => S{F: Int{Text: \"\"}}\nrule pass node[_] = val\n",
			"rule pass produces _, which is not assignable to node[_]"},
		{"an Operators Rule operand", "rule main = s:static o:ops => S{F: Int{Text: \"\"}}\nrule ops Int | O = #operators {\n    operand val\n    operand \"o\" => Int{Text: \"o\"}\n    level { infix left \"+\" => Int{Text: \"+\"} }\n}\n",
			"produces _, which is not assignable to Int | O"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := compileMessage(t, decls+tc.rules); !strings.Contains(got, tc.want) {
				t.Fatalf("got %q; want an error containing %q", got, tc.want)
			}
		})
	}
	src := decls + `rule main = s:static d:dynamic p:pass o:ops => S{F: $d}
rule dynamic Int = v:val => $v.(Int)
rule pass node[_] = v:val => $v.(node[_])
rule ops Int | O = #operators {
    operand v:val => $v.(Int | O)
    operand "o" => Int{Text: "o"}
    level { infix left "+" => Int{Text: "+"} }
}
`
	prog := mustCompile(t, src)
	d := prog.Module().Disassemble()
	if n := strings.Count(d, "check="); n != 0 {
		t.Fatalf("a result is checked when it runs:\n%s", d)
	}
	if casts := fmt.Sprint(actionCasts(d)); casts != `["Int" at=7:32 "node[_]" at=8:33 "Int | O" at=10:25]` {
		t.Fatalf("disassembly has casts %s, want the three casts:\n%s", casts, d)
	}
	data, err := prog.MarshalBinary("main")
	if err != nil {
		t.Fatal(err)
	}
	loaded, _, err := engine.LoadProgram(data)
	if err != nil {
		t.Fatal(err)
	}
	for _, in := range []string{"svvv", "svvo+o", "svvv+o"} {
		want := resultWith(prog, in, engine.ParseOptions{Expectations: true})
		if strings.Contains(want, `"err"`) {
			t.Fatalf("%q: %s", in, want)
		}
		for _, b := range []engine.Backend{engine.Closure, engine.Bytecode} {
			got := resultWith(loaded, in, engine.ParseOptions{Expectations: true, Backend: b})
			if b == engine.Closure {
				if !strings.Contains(got, "closure backend needs the grammar source") {
					t.Fatalf("%q loaded %s: %s, want the closure backend refused", in, b, got)
				}
				continue
			}
			if got != want {
				t.Fatalf("%q loaded %s: %s\nwant %s", in, b, got, want)
			}
		}
	}
	g, err := parseTest(src)
	if err != nil {
		t.Fatal(err)
	}
	// With rule-ends the cast of the operand is in two functions, the action of its line in the table and the
	// function of the line's end, of which a parse runs one.
	for _, v := range []struct {
		name  string
		noOpt []string
		casts int
	}{{"rule-ends", nil, 4}, {"no rule-ends", []string{flowplan.PassRuleEnds}, 3}} {
		code, err := codegentest.GenerateCode(t, g, common.GenOptions{Package: "p", Start: "main", NoOpt: v.noOpt})
		if err != nil {
			t.Fatal(err)
		}
		if n := strings.Count(string(code), "CheckResult("); n != 0 {
			t.Fatalf("%s: generated %d result checks", v.name, n)
		}
		casts := castType.FindAllStringSubmatch(string(code), -1)
		types := map[string]bool{}
		for _, c := range casts {
			types[c[1]] = true
		}
		if len(casts) != v.casts || len(types) != 3 {
			t.Fatalf("%s: generated %d casts to %d types, want %d to 3", v.name, len(casts), len(types), v.casts)
		}
	}
}

// castType matches the start of a generated cast, with the variable of its type.
var castType = regexp.MustCompile(`c\.P\.ActionConforms\((\w+),`)

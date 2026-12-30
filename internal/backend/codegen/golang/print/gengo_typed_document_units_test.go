package print_test

import (
	"fmt"
	"regexp"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/testing/codegentest"
)

// typedDocumentUnitsCases are grammars whose typed calls include plain ones, which leave out the call
// protocol: of a rule off every cycle, of a rule that nests, and of rules with captures and of an
// Operators Rule besides.
func typedDocumentUnitsCases() []codegentest.Case {
	return []codegentest.Case{
		{Name: "plain and captured rules", Src: `type S = { N node[string]; Sep node[string] }
rule main = item* $$
rule item S = n:name s:sep => S{N: $n, Sep: $s}
rule name = [a-z]+ #atomic
rule sep = ";" / ","`,
			Inputs: []string{"ab;cd,", "ab;c", ""}},
		{Name: "nested plain rule", Src: "rule main = R $$\nrule R = \"(\" R \")\" / \"x\"\n",
			Inputs: []string{"x", "(((x)))", "(((x))"}},
		{Name: "nested captured rule", Src: "rule main = R $$\nrule R = \"(\" r:R \")\" / \"x\"\n",
			Inputs: []string{"x", "(((x)))", "(((x))"}},
		{Name: "nested levels", Src: "rule main = E $$\nrule E = #operators {\n    operand \"x\"\n    level { prefix \"-\" }\n}\n",
			Inputs: []string{"x", "---x", "---"}},
	}
}

// plainTypedFunc matches the plain typed function of a rule, which a caller calls without the call protocol.
var plainTypedFunc = regexp.MustCompile(`(?m)^func s\d+\(p `)

// TestGeneratedTypedDocumentUnits checks that ParseValue of a parser generated with a typed Document
// counts the compute units that Parse of the same parser counts. The typed functions of such a parser
// serve only a parse without the Document, whose parses run the functions of Parse.
func TestGeneratedTypedDocumentUnits(t *testing.T) {
	t.Parallel()
	cases := typedDocumentUnitsCases()
	opts := common.GenOptions{Start: "main", Types: true, Document: true}
	dir, goBin := typedUnitsModule(t, cases, opts)
	direct := 0
	var imports, rows strings.Builder
	for i, c := range cases {
		g, err := parseTest(c.Src)
		if err != nil {
			t.Fatalf("%s: %v", c.Name, err)
		}
		code, err := codegentest.GenerateCode(t, g, opts)
		if err != nil {
			t.Fatalf("%s: %v", c.Name, err)
		}
		if plainTypedFunc.MatchString(string(code)) {
			direct++
		}
		fmt.Fprintf(&imports, "\tg%d \"codegentest/g%d\"\n", i, i)
		fmt.Fprintf(&rows, `	{%q, %#v, func(s string) (node, typed uint64) {
		g%[3]d.Parse(s, sxirruntime.WithComputeReport(&node))
		g%[3]d.ParseValue(s, sxirruntime.WithComputeReport(&typed))
		return
	}},
`, c.Name, c.Inputs, i)
	}
	if direct == 0 {
		t.Fatal("no parser has a plain typed function")
	}
	runTypedUnits(t, dir, goBin, `package main

import (
	"fmt"

`+imports.String()+`	sxirruntime "syntaxir.dev/sxir/pkg/runtime"
)

var cases = []struct {
	name   string
	inputs []string
	run    func(s string) (node, typed uint64)
}{
`+rows.String()+`}

func main() {
	for _, c := range cases {
		for i, in := range c.inputs {
			if node, typed := c.run(in); node == 0 || node != typed {
				fmt.Printf("%s input %d: Parse %d, ParseValue %d\n", c.name, i, node, typed)
			}
		}
	}
}
`)
}

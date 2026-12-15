//go:build sxir_long

package print_test

import (
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/testing/childexec"
	"syntaxir.dev/sxir/internal/testing/codegentest"
)

// stackOperatorsSrc is the grammar of the stack test: an Operators Rule of 40 infix operators in 8
// levels, whose operands nest an expression in "(" and "x[", so that each nesting level calls every
// level of the rule.
const stackOperatorsSrc = `type Leaf = node[string]

type Binary = {
    Left  Expr
    Op    node[string]
    Right Expr
}

type Expr ~ Leaf | Binary

@start
rule main Expr = e:expr $$ => $e

rule expr Expr = #operators {
    operand "x[" e:expr "]" => $e
    operand "(" e:expr ")" => $e
    operand ident
    level { infix left "+" / "-" / "*" / "/" / "%" => Binary{Left: $lhs, Op: $op, Right: $rhs} }
    level { infix left "&" / "|" / "^" / "<" / ">" => Binary{Left: $lhs, Op: $op, Right: $rhs} }
    level { infix left "=" / "!" / "~" / ":" / "?" => Binary{Left: $lhs, Op: $op, Right: $rhs} }
    level { infix left "." / "," / ";" / "@" / "#" => Binary{Left: $lhs, Op: $op, Right: $rhs} }
    level { infix left "==" / "!=" / "<=" / ">=" / "&&" => Binary{Left: $lhs, Op: $op, Right: $rhs} }
    level { infix left "||" / "<<" / ">>" / "++" / "--" => Binary{Left: $lhs, Op: $op, Right: $rhs} }
    level { infix left "**" / "//" / "::" / "->" / "=>" => Binary{Left: $lhs, Op: $op, Right: $rhs} }
    level { infix left "+=" / "-=" / "*=" / "/=" / "%=" => Binary{Left: $lhs, Op: $op, Right: $rhs} }
}

rule ident Leaf = [a-z] #atomic
`

// stackMainSrc is the program of the stack test. It sets the goroutine stack limit to 256 MiB, which is
// process-wide, so the parses run in their own process: an overflow of the limit kills it.
const stackMainSrc = `package main

import (
	"fmt"
	"runtime/debug"
	"strings"

	"codegentest/ops"
)

func main() {
	debug.SetMaxStack(256 << 20)
	for _, shape := range []string{"paren", "index"} {
		for _, depth := range []int{49999, 100000} {
			var in string
			if shape == "paren" {
				in = strings.Repeat("(", depth) + "x" + strings.Repeat(")", depth)
			} else {
				in = strings.Repeat("x[", depth) + "x" + strings.Repeat("]", depth)
			}
			_, err := ops.ParseValue(in)
			fmt.Printf("%s %d %v\n", shape, depth, err)
		}
	}
}
`

// TestStackOperatorsNesting checks that the printed Operators Rule of stackOperatorsSrc parses the
// deepest nesting the default limit accepts, 49,999 levels in each shape, within a 256 MiB goroutine
// stack, and that 100,000 levels return the nesting error. The stack need of 49,999 levels is between
// 128 and 256 MiB (measured for the printed Operators functions at 707d1f05a and on the branch); a
// parse that needs more kills the child process, which the test reports with its output.
func TestStackOperatorsNesting(t *testing.T) {
	if strconv.IntSize != 64 {
		t.Skip("the stack test needs a 64-bit platform")
	}
	t.Parallel()
	codegentest.NeedsBudgetControls(t)
	g, err := parseTest(stackOperatorsSrc)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	write := func(name, content string) {
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("go.mod", codegentest.GoModAt("codegentest", codegentest.LibCopy()))
	code, err := codegentest.GenerateCode(t, g, common.GenOptions{Package: "ops", Module: "codegentest/ops", Start: "main", Types: true})
	if err != nil {
		t.Fatal(err)
	}
	write("ops/parser.go", string(code))
	write("main.go", stackMainSrc)
	goBin := filepath.Join(runtime.GOROOT(), "bin", "go")
	bin := filepath.Join(dir, "stack")
	build := childexec.Command(goBin, "build", "-o", bin, ".")
	build.Dir = dir
	build.Env = append(os.Environ(), codegentest.GoFlagsEnv, "GOTOOLCHAIN=local")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("go build: %v\n%s", err, out)
	}
	ctx, cancel := codegentest.ChildContext(t, 0)
	defer cancel()
	out, err := childexec.CommandContext(ctx, bin).CombinedOutput()
	if err != nil {
		t.Fatalf("the parse child process failed: %v\n%s", err, out)
	}
	seen := map[string]bool{}
	for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		fields := strings.SplitN(line, " ", 3)
		if len(fields) != 3 {
			t.Fatalf("unexpected line %q", line)
		}
		key := fields[0] + " " + fields[1]
		switch {
		case fields[1] == "49999" && fields[2] == "<nil>":
		case fields[1] == "100000" && strings.Contains(fields[2], "nesting too deep"):
		default:
			t.Errorf("%s: %s", key, fields[2])
		}
		seen[key] = true
	}
	for _, key := range []string{"paren 49999", "index 49999", "paren 100000", "index 100000"} {
		if !seen[key] {
			t.Errorf("the child printed no line for %s:\n%s", key, out)
		}
	}
}

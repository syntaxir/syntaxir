// Command calculator parses an arithmetic expression with calc.sxir and evaluates it.
//
//	go run ./examples/calculator "1 + 2 * (3 - 4) ^ 2"
package main

import (
	_ "embed"
	"fmt"
	"math"
	"os"
	"strconv"
	"strings"

	"syntaxir.dev/sxir/pkg/compiler"
	"syntaxir.dev/sxir/pkg/grammar"
	"syntaxir.dev/sxir/pkg/runtime"
	"syntaxir.dev/sxir/pkg/runtime/value"
)

//go:embed calc.sxir
var source string

func main() {
	p, err := compiler.Compile(grammar.FromString("calc.sxir", source), compiler.WithStart("main"))
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	v, err := eval(p, strings.Join(os.Args[1:], " "))
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	fmt.Println(v)
}

func eval(p runtime.Parser, src string) (float64, error) {
	n, err := p.Parse(src)
	if err != nil {
		return 0, err
	}
	return evalNode(n)
}

// evalNode evaluates the AST (Number, Binary, Unary) built by the actions of calc.sxir.
func evalNode(n value.Node) (float64, error) {
	switch n.Type() {
	case "Number":
		return strconv.ParseFloat(n.Text(), 64)
	case "Unary":
		x, err := evalNode(n.Field("X"))
		if err != nil {
			return 0, err
		}
		if n.Field("Op").Text() == "-" {
			return -x, nil
		}
		return x, nil
	case "Binary":
		l, err := evalNode(n.Field("Left"))
		if err != nil {
			return 0, err
		}
		r, err := evalNode(n.Field("Right"))
		if err != nil {
			return 0, err
		}
		switch op := n.Field("Op").Text(); op {
		case "+":
			return l + r, nil
		case "-":
			return l - r, nil
		case "*":
			return l * r, nil
		case "/":
			return l / r, nil
		case "%":
			return math.Mod(l, r), nil
		case "^":
			return math.Pow(l, r), nil
		}
	}
	return 0, fmt.Errorf("unexpected node %s", n.Type())
}

package examinedref

import (
	"fmt"
	"strings"

	"syntaxir.dev/sxir/pkg/grammar/ast"
)

// Value returns the value of the rule start on the whole of in, as the reference evaluates it: a tuple
// in parentheses, a list in brackets, a string in quotes, "nil" and "error". It is "" where the rule
// does not match all of in.
func Value(g *ast.Grammar, start, in string) (string, error) {
	ev, r, err := evaluate(g, start, in, Options{})
	if err != nil || !r.matched || r.end != ev.in.n() {
		return "", err
	}
	if len(r.vals) != 1 {
		return "", fmt.Errorf("%d values", len(r.vals))
	}
	return valueText(r.vals[0]), nil
}

func valueText(v value) string {
	all := func(open string, vs []value, end string) string {
		xs := make([]string, len(vs))
		for i, x := range vs {
			xs[i] = valueText(x)
		}
		return open + strings.Join(xs, " ") + end
	}
	switch v := v.(type) {
	case nil:
		return "nil"
	case string:
		return fmt.Sprintf("%q", v)
	case list:
		return all("[", v, "]")
	case tuple:
		return all("(", v, ")")
	case *node:
		switch v.kind {
		case stringNode:
			return fmt.Sprintf("%q", v.str)
		case tupleNode:
			return all("(", v.elems, ")")
		case listNode:
			return all("[", v.elems, "]")
		case errorNode:
			return "error"
		}
	}
	return fmt.Sprint(v)
}

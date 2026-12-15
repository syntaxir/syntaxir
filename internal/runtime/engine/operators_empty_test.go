package engine

import (
	"strings"
	"testing"
	"time"

	"syntaxir.dev/sxir/pkg/runtime"
)

// emptyInfixRule is an Operators Rule whose operand and infix operator part both match the empty
// string, with the associativity and the levels that %s gives.
const emptyInfixRule = `rule e = #operators { operand "x"; operand ""; %s }`

// emptyInfixCases are the grammars of TestOperatorsEmptyInfixTerminates, with the results that
// some inputs must give on every backend. The last grammar parses an expression after the right
// operand of an empty operator: that expression is no right operand, so it applies the operator.
var emptyInfixCases = []struct {
	levels string
	start  string
	want   map[string]string
}{
	{levels: `level { infix right "" }`, want: map[string]string{
		"x":  `(lhs:"x"@e op:"" rhs:""@e)@e`,
		"xx": `(lhs:"x"@e op:"" rhs:(lhs:"x"@e op:"" rhs:""@e)@e)@e`,
	}},
	{levels: `level { infix left "" }`, want: map[string]string{
		"xx": `(lhs:(lhs:"x"@e op:"" rhs:"x"@e)@e op:"" rhs:""@e)@e`,
	}},
	{levels: `level { infix none "" }`, want: map[string]string{
		"xx": `(lhs:"x"@e op:"" rhs:"x"@e)@e`,
	}},
	{levels: `level { infix right "" }; level { infix right "" }`},
	// An operator that the right operand of an infix operator would include ends the expression there:
	// the right operand of "+" applied the empty operator without consuming input, and the level of
	// "+" does not apply it again to the whole expression.
	{levels: `level { infix left "+" }; level { infix left "" }`, want: map[string]string{
		"x+x": `(lhs:"x"@e op:"+" rhs:(lhs:"x"@e op:"" rhs:""@e)@e)@e`,
	}},
	{levels: `level { infix right "" }`, start: `rule s = e "," e` + "\n", want: map[string]string{
		"x,": `((lhs:"x"@e op:"" rhs:""@e)@e "," (lhs:""@e op:"" rhs:""@e)@e)@s`,
	}},
}

// emptyInfixLimits and emptyInfixTimeout bound each parse of TestOperatorsEmptyInfixTerminates far
// below the defaults, so that a parse that does not terminate fails at once instead of holding
// gigabytes until it stops. The parses nest at most a few calls deep and take microseconds, on
// every backend. A parse that nests without end reaches the Depth limit after 64 nested calls
// instead of the default 100,000. A parse that applies an empty operator again and again in one
// level nests nothing, and when it takes the carried outcome each time it charges no compute unit
// either, so no poll checks a Compute or Memory limit, and none could stop it; only the time limit
// does, and one second holds it to about 2 GB.
var emptyInfixLimits = runtime.Limits{Depth: 64}

const emptyInfixTimeout = time.Second

// TestOperatorsEmptyInfixTerminates checks on every backend that an Operators Rule whose operand and
// infix operator part both match the empty string parses within emptyInfixLimits, with the same
// result on every backend: the right operand of an operator applied without consuming input does
// not apply an empty operator again before it consumes input. Each parse also runs within
// emptyInfixTimeout, so that a parse that does not terminate fails the test instead of hanging it.
func TestOperatorsEmptyInfixTerminates(t *testing.T) {
	t.Parallel()
	for _, c := range emptyInfixCases {
		src := "@start\n" + c.start + strings.Replace(emptyInfixRule, "%s", c.levels, 1)
		prog := mustCompile(t, src)
		inputs := []string{"x", "", "xx", "xxx", "x,", ","}
		if _, ok := c.want["x+x"]; ok {
			inputs = append(inputs, "x+x")
		}
		for _, in := range inputs {
			first := ""
			for _, b := range []Backend{Closure, Bytecode, BytecodeIterative} {
				done := make(chan string, 1)
				go func() {
					n, err := prog.ParseWith("", in, ParseOptions{Backend: b, Limits: emptyInfixLimits})
					if err != nil {
						done <- "error: " + err.Error()
						return
					}
					done <- n.String()
				}()
				var got string
				select {
				case got = <-done:
				case <-time.After(emptyInfixTimeout):
					t.Fatalf("%s\non %q with %v: no result within %v", src, in, b, emptyInfixTimeout)
				}
				if first == "" {
					first = got
				}
				want, ok := c.want[in]
				switch {
				case strings.Contains(got, "nesting") || strings.Contains(got, "limit"):
					t.Errorf("%s\non %q with %v: %s", src, in, b, got)
				case ok && got != want:
					t.Errorf("%s\non %q with %v: %s, want %s", src, in, b, got, want)
				case got != first:
					t.Errorf("%s\non %q with %v: %s, but %s on %v", src, in, b, got, first, Closure)
				}
			}
		}
	}
}

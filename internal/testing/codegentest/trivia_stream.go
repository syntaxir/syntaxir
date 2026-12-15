package codegentest

import (
	"strconv"
	"strings"

	"syntaxir.dev/sxir/internal/middleend/corepass"
)

// StreamLimitCase is a stream whose first element counts just under the floor of the default compute
// limit, 2^20, in its actions, and whose later elements each pass a guard whose skip has events to
// count before the guard reads: under the default limit of a stream each read raises the limit with
// the position it demands, so a stream that crosses the position whose default passes the floor ends
// the parse with LimitCompute where the evaluation counts those events before it reads on, and
// completes where a skip counts them only after the read, past the demand that raised the limit.
type StreamLimitCase struct {
	// Name names the case, and Guards the setting that turns its guards off.
	Name, Guards string
	// Grammar is the grammar, whose start rule main is a stream.
	Grammar string
	// Prefix, Repeat and Suffix make the input of a run n (Input).
	Prefix, Repeat, Suffix string
	// Runs are the runs of the inputs: below the limit, and across the position whose default passes
	// the floor.
	Runs []int
	// Crossing is the run of Runs that crosses that position before the units of the skip reach the
	// limit: the parse ends with LimitCompute.
	Crossing int
}

// Input is the input of c with the run n.
func (c StreamLimitCase) Input(n int) string {
	return c.Prefix + strings.Repeat(c.Repeat, n) + c.Suffix
}

// RunsJSON is c.Runs as a JSON array.
func (c StreamLimitCase) RunsJSON() string {
	var parts []string
	for _, n := range c.Runs {
		parts = append(parts, strconv.Itoa(n))
	}
	return "[" + strings.Join(parts, ",") + "]"
}

// burn returns the declarations of the variables and the rule burn, which matches "b" and counts the
// units of actions that build, by doublings of a string of n bytes, a string of 2^k times n bytes, and
// a string of m+1 bytes.
func burn(n, k, m int) string {
	var b strings.Builder
	for i := 1; i <= k; i++ {
		b.WriteString("var a" + strconv.Itoa(i) + " string = \"\"\n")
	}
	b.WriteString("var y string = \"\"\n")
	b.WriteString("var s string = \"" + strings.Repeat("a", n) + "\"\n")
	b.WriteString("var u string = \"" + strings.Repeat("c", m) + "\"\n")
	b.WriteString("var v string = \"c\"\n")
	b.WriteString(`rule burn = "b" { a1 := s + s }`)
	for i := 2; i <= k; i++ {
		b.WriteString(" { a" + strconv.Itoa(i) + " := a" + strconv.Itoa(i-1) + " + a" + strconv.Itoa(i-1) + " }")
	}
	b.WriteString(" { y := u + v }\n")
	return b.String()
}

// StreamLimitCases are the guards whose skips the stream limit tests:
//
//   - "trivia", the guard through trivia: the elements begin with a run of spaces, and the choice of
//     item skips its first alternative where the character after the run is not x. Each read of the
//     run raises the limit, so the run counts its units before each read.
//   - "first character", the guard of a first character with calls on the way: each element is a y,
//     and the choice of item skips its first alternative, whose evaluation calls 40 rules before its
//     first terminal, the x, fails, after the guard reads the y. The 40 units of the calls are counted
//     before the read, which demands the position.
var StreamLimitCases = []StreamLimitCase{
	{
		Name: "trivia", Guards: corepass.PassTriviaGuards,
		Grammar: triviaGrammar,
		Prefix:  "b", Repeat: " ", Suffix: "y",
		Runs: []int{100, 250, 1100, 2000}, Crossing: 1100,
	},
	{
		Name: "first character", Guards: corepass.PassGuards,
		Grammar: burn(480, 10, 23505) + `@start
rule main = ^^ burn xs:item* #stream $$
rule item = (c1 / "y") => 1
` + chain(40),
		Prefix: "b", Repeat: "y",
		Runs: []int{100, 1100}, Crossing: 1100,
	},
}

// chain returns the rules c1 to cn, each of which calls the next before its terminal: c1 calls n rules
// before the first terminal, the x of cn.
func chain(n int) string {
	var b strings.Builder
	for i := 1; i < n; i++ {
		b.WriteString("rule c" + strconv.Itoa(i) + " = c" + strconv.Itoa(i+1) + " \"!\"\n")
	}
	b.WriteString("rule c" + strconv.Itoa(n) + " = \"x\"\n")
	return b.String()
}

// triviaGrammar is the grammar of the case "trivia".
var triviaGrammar = func() string {
	var b strings.Builder
	for _, v := range []string{"a1", "a2", "a3", "a4", "a5", "a6", "a7", "a8", "a9", "y"} {
		b.WriteString("var " + v + " string = \"\"\n")
	}
	b.WriteString("var s string = \"" + strings.Repeat("a", 1024) + "\"\n")
	b.WriteString("var u string = \"" + strings.Repeat("c", 871) + "\"\n")
	b.WriteString(`@start
rule main = ^^ burn xs:item* #stream $$
rule burn = "b" { a1 := s + s } { a2 := a1 + a1 } { a3 := a2 + a2 } { a4 := a3 + a3 } { a5 := a4 + a4 } { a6 := a5 + a5 } { a7 := a6 + a6 } { a8 := a7 + a7 } { a9 := a8 + a8 } { y := u + u }
rule item = (ws "x" / ws "y") => 1
rule ws = [ ]*
`)
	return b.String()
}()

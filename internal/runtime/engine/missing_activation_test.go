package engine

import (
	"errors"
	"math/rand"
	"slices"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/testing/codegentest"
	sxirinput "syntaxir.dev/sxir/pkg/runtime/input"
	"syntaxir.dev/sxir/pkg/runtime/value"
)

// nestedClosers is a grammar of nested constructs whose closing literals insert: lists, calls and
// groups, which nest through rule calls, and, inside a group, an Operators Rule whose operand line
// nests through a call of the rule itself.
const nestedClosers = `rule main = item* $$
rule item = list / call / group / [0-9]
rule list = "[" item* "]" #missing
rule call = [a-z] "(" item* ")" #missing
rule group = "{" e? "}" #missing
rule e = #operators {
    operand "<" e? ">" #missing / item
    level { postfix "!" }
}`

// nestedGen builds well-formed inputs of nestedClosers.
type nestedGen struct {
	r     *rand.Rand
	depth int
}

func (g *nestedGen) items(b *strings.Builder, depth int) {
	for n := g.r.Intn(3); n > 0; n-- {
		g.item(b, depth)
	}
}

func (g *nestedGen) item(b *strings.Builder, depth int) {
	k := g.r.Intn(4)
	if depth >= g.depth {
		k = 3
	}
	switch k {
	case 0:
		b.WriteString("[")
		g.items(b, depth+1)
		b.WriteString("]")
	case 1:
		b.WriteByte(byte('a' + g.r.Intn(26)))
		b.WriteString("(")
		g.items(b, depth+1)
		b.WriteString(")")
	case 2:
		b.WriteString("{")
		if g.r.Intn(3) > 0 {
			g.expr(b, depth+1)
		}
		b.WriteString("}")
	default:
		b.WriteByte(byte('0' + g.r.Intn(10)))
	}
}

func (g *nestedGen) expr(b *strings.Builder, depth int) {
	if depth < g.depth && g.r.Intn(2) == 0 {
		b.WriteString("<")
		if g.r.Intn(3) > 0 {
			g.expr(b, depth+1)
		}
		b.WriteString(">")
	} else {
		g.item(b, depth)
	}
	for n := g.r.Intn(3); n > 0; n-- {
		b.WriteString("!")
	}
}

// unclosed returns the closing literals of the constructs that the prefix of a well-formed input of
// nestedClosers leaves open, innermost first.
func unclosed(prefix string) []string {
	closer := map[byte]string{'[': "]", '(': ")", '{': "}", '<': ">"}
	var open []string
	for i := 0; i < len(prefix); i++ {
		if c, ok := closer[prefix[i]]; ok {
			open = append(open, c)
		} else if strings.IndexByte("])}>", prefix[i]) >= 0 {
			open = open[:len(open)-1]
		}
	}
	slices.Reverse(open)
	return open
}

// TestNestedUnclosedInsertion checks that a parse inserts the closing literal of every construct that
// the input leaves open, also where nested activations of one rule end at the same position: an
// insertion is identified by its site, the start of the activation of its rule and its position, so
// that the site inserts once for each activation (spec/language/pragmas.md#missing). The inputs are
// seeded random prefixes of well-formed inputs, which end where any construct is open, at any depth;
// every backend inserts the same tokens, in both position units.
func TestNestedUnclosedInsertion(t *testing.T) {
	t.Parallel()
	prog := mustCompile(t, nestedClosers)
	g := &nestedGen{r: rand.New(rand.NewSource(1)), depth: 6}
	inputs := []string{"[[1", "[[[", "f(g(h(", "{<<1!", "[f({<", "{<[", "[1[2[3"}
	for len(inputs) < 200 {
		var b strings.Builder
		g.items(&b, 0)
		s := b.String()
		if s == "" {
			continue
		}
		// A prefix that ends in the name of a call leaves no construct to close: the call needs its
		// parenthesis, which does not insert.
		inputs = append(inputs, strings.TrimRight(s[:g.r.Intn(len(s)+1)], "abcdefghijklmnopqrstuvwxyz"))
	}
	for _, in := range inputs {
		want := unclosed(in)
		for _, u := range []sxirinput.PositionUnit{sxirinput.CodePoints, sxirinput.Bytes} {
			var closure string
			for _, b := range append([]Backend{Closure}, vmBackends...) {
				n, err := prog.ParseWith("main", in, ParseOptions{Backend: b, Unit: u, Expectations: true, MissingTokens: 1000})
				got := codegentest.ResultJSON(n, err)
				if b == Closure {
					closure = got
				} else if got != closure {
					t.Errorf("input %q (%v): %v differs from the closure engine\n closure %s\n %v %s", in, u, b, closure, b, got)
					continue
				}
				if !n.IsValid() {
					t.Errorf("input %q (%v) %v: no tree (%v); want insertions of %q", in, u, b, err, want)
					continue
				}
				var recovered value.SyntaxErrors
				if len(want) == 0 {
					if err != nil {
						t.Errorf("input %q (%v) %v: %v; want no insertion", in, u, b, err)
					}
					continue
				}
				// The strict pass's error, at the end of the input, leads the insertions, unless it
				// equals the first of them, which it then stands for (spec/runtime/parsing.md,
				// "Recovery Passes").
				if !errors.As(err, &recovered) || recovered[0].Pos != len(in) {
					t.Errorf("input %q (%v) %v: recovered %v; want the strict error at the end", in, u, b, err)
					continue
				}
				if len(recovered) == len(want)+1 {
					recovered = recovered[1:]
				}
				if len(recovered) != len(want) {
					t.Errorf("input %q (%v) %v: recovered %v; want insertions of %q", in, u, b, err, want)
					continue
				}
				for i, e := range recovered {
					if e.Pos != len(in) || !slices.Contains(e.Expected, `"`+want[i]+`"`) {
						t.Errorf("input %q (%v) %v: insertion %d is %v at %d; want %q at the end", in, u, b, i, e, e.Pos, want[i])
					}
				}
			}
		}
	}
}

// TestLookaheadSeesNoInsertionOfGrowth checks on every backend that a lookahead and the skip of an
// Operators Rule never see an insertion of a growth: a call of a growing inserting leader, made inside
// one of them, does not read a current result that holds an inserted token and grows the leader again
// without insertion (spec/runtime/parsing.md#growths-of-left-recursion). On "a(!" the
// growth of e holds "a(" with an inserted ")" when the lookahead calls e, which finds "a" alone there,
// so e ends before "!" and the parse fails there, at position 2; the skip of w calls e in the same
// way on "a(!x". Each control makes the same call outside a lookahead and a skip, and parses the input
// with one insertion.
func TestLookaheadSeesNoInsertionOfGrowth(t *testing.T) {
	t.Parallel()
	const grow = "rule main = e $$\nrule e = e \"(\" \")\" #missing / "
	for _, c := range []struct {
		name, src, in string
		inserts       int // -1: the parse fails with a syntax error at position 2
	}{
		{"under a lookahead", grow + "&(e \"!\") e \"!\" / \"a\"", "a(!", -1},
		{"without the lookahead", grow + "e \"!\" / \"a\"", "a(!", 1},
		{"in the skip of an Operators Rule", grow + "w / \"a\"\nrule w = #operators {\n    skip e \"!\"\n    operand \"x\"\n}", "a(!x", -1},
		{"without the skip", grow + "w / \"a\"\nrule w = e \"!\" \"x\"", "a(!x", 1},
	} {
		prog := mustCompile(t, c.src)
		for _, b := range append([]Backend{Closure}, vmBackends...) {
			n, err := prog.ParseWith("main", c.in, ParseOptions{Backend: b, Expectations: true, MissingTokens: 8})
			var recovered value.SyntaxErrors
			var failure *value.SyntaxError
			switch {
			case c.inserts < 0:
				if n.IsValid() || !errors.As(err, &failure) || failure.Pos != 2 {
					t.Errorf("%s %v: input %q: valid %v, %v; want a syntax error at position 2", c.name, b, c.in, n.IsValid(), err)
				}
			case !n.IsValid() || !errors.As(err, &recovered) || len(recovered) != c.inserts:
				t.Errorf("%s %v: input %q: %v; want %d insertions", c.name, b, c.in, err, c.inserts)
			}
		}
	}
}

// TestLookaheadReadsGrowthWithoutInsertion checks on every backend that a lookahead and the skip of
// an Operators Rule read the current result of a growing inserting leader that holds no inserted
// token, as they do without insertion (spec/runtime/parsing.md#growths-of-left-recursion). The one
// literal of the grammars that inserts, ")", follows "(", which no parse without insertion consumes
// without ")": so for every input over the alphabet of a grammar, up to a length, a parse with
// insertion returns what a parse without it returns where that one succeeds. A step of a growth may
// put the first insertion into the current result after an earlier step's lookahead read it: on "a!("
// the third step inserts ")", and the lookahead of the fourth step grows the leader again without
// insertion, so "a!(!" fails.
func TestLookaheadReadsGrowthWithoutInsertion(t *testing.T) {
	t.Parallel()
	const grow = "rule main = e $$\nrule e = e \"(\" \")\" #missing / "
	for _, c := range []struct {
		name, src, alphabet string
		accepted            []string // parsed alike with and without insertion
		inserted            string   // parsed with one insertion
		rejected            string
	}{
		{"a lookahead", grow + "&(e \"!\") e \"!\" / \"a\"", "a()!",
			[]string{"a!", "a!!", "a()!", "a!()"}, "a!(", "a!(!"},
		{"the skip of an Operators Rule", grow + "w / \"a\"\nrule w = #operators {\n    skip e \"!\"\n    operand \"x\"\n}", "a()!x",
			[]string{"a!x", "a()!x", "x"}, "a!x(", "a!x(!x"},
	} {
		prog := mustCompile(t, c.src)
		var inputs []string
		for level, n := []string{""}, 0; n <= 7; n++ {
			inputs = append(inputs, level...)
			var next []string
			for _, s := range level {
				for _, r := range c.alphabet {
					next = append(next, s+string(r))
				}
			}
			level = next
		}
		for _, b := range append([]Backend{Closure}, vmBackends...) {
			parse := func(in string, limit int) (value.Node, error) {
				return prog.ParseWith("main", in, ParseOptions{Backend: b, Expectations: true, MissingTokens: limit})
			}
			succeeded := map[string]bool{}
			for _, in := range inputs {
				n, err := parse(in, 0)
				if err != nil {
					continue
				}
				succeeded[in] = true
				want := codegentest.ResultJSON(n, err)
				if got := codegentest.ResultJSON(parse(in, 64)); got != want {
					t.Errorf("%s %v: input %q\n with insertion %s\n without %s", c.name, b, in, got, want)
				}
			}
			for _, in := range c.accepted {
				if !succeeded[in] {
					t.Errorf("%s %v: input %q does not parse without insertion", c.name, b, in)
				}
			}
			var recovered value.SyntaxErrors
			if n, err := parse(c.inserted, 8); !n.IsValid() || !errors.As(err, &recovered) || len(recovered) != 1 {
				t.Errorf("%s %v: input %q: %v; want one insertion", c.name, b, c.inserted, err)
			}
			if n, err := parse(c.rejected, 8); n.IsValid() {
				t.Errorf("%s %v: input %q parsed (%v)", c.name, b, c.rejected, err)
			}
		}
	}
}

// TestLookaheadRegrowsHeldInsertion is a growth of m that takes its result from the growth of l,
// which holds an inserted token that was on the path before the growth of m began: m's result holds
// it too, although no step of m inserted it, so a lookahead on m grows m again, where the token is
// not seen. The negative lookahead then succeeds and the positive one fails. In the last grammar a
// step of m takes the result of l only in an alternative that fails, so the result it adopts holds no
// insertion and the lookahead reads it.
func TestLookaheadRegrowsHeldInsertion(t *testing.T) {
	t.Parallel()
	const l = "rule main = l $$\nrule l = l m \"q\" / \";\" #missing\nrule m = "
	for _, c := range []struct {
		name, src, in string
		accepted      bool // with one insertion
	}{
		{"a negative lookahead", l + "!(m \"z\") m \"z\" / l", "zq", true},
		{"a positive lookahead", l + "&(m \"z\") m \"z\" / l", "zq", false},
		{"a result taken in an abandoned alternative", l + "&(m \"z\") m \"z\" / l \"y\" / \"w\"", "wzq", true},
	} {
		prog := mustCompile(t, c.src)
		for _, b := range append([]Backend{Closure}, vmBackends...) {
			n, err := prog.ParseWith("main", c.in, ParseOptions{Backend: b, Expectations: true, MissingTokens: 16})
			var recovered value.SyntaxErrors
			if c.accepted {
				if !n.IsValid() || !errors.As(err, &recovered) || len(recovered) != 1 {
					t.Errorf("%s %v: input %q: %v; want one insertion", c.name, b, c.in, err)
				}
			} else if n.IsValid() {
				t.Errorf("%s %v: input %q parsed (%v)", c.name, b, c.in, err)
			}
		}
	}
}

// TestInsertionOncePerActivation is the negative control of TestNestedUnclosedInsertion: within one
// activation a site still inserts at most once at a position, and two activations of a rule that begin
// at the same position are one activation for the identity, on every backend. So a growth over an inserted
// seed inserts once, and a second call of a rule at the position where the first inserted inserts nothing.
func TestInsertionOncePerActivation(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name, src, in string
		inserts       int // -1: the parse fails
	}{
		// Each step of the growth runs the body again for the activation of the seed, which inserted.
		{"a growth over an inserted seed", "rule main = e $$\nrule e = e \"x\" / \";\" #missing", "xx", 1},
		// The strict pass accepts "a", so nothing is inserted; after a failure the repetition
		// inserts once.
		{"a repetition", `rule main = "a" (";" #missing)* $$`, "a", 0},
		{"a repetition before a failure", `rule main = "a" (";" #missing)* "!" #missing $$`, "a", 2},
		{"calls that begin at one position", "rule main = x x $$\nrule x = \"]\" #missing", "", -1},
		{"calls that begin at one position, one matching", "rule main = x x $$\nrule x = \"]\" #missing", "]", 1},
		{"calls that begin at different positions", "rule main = x \"a\"? x $$\nrule x = \"b\"? \"]\" #missing", "ab", 2},
		{"calls that begin at different positions and end at one", "rule main = x \"a\"? x $$\nrule x = \"b\"? \"]\" #missing", "b", 2},
	} {
		prog := mustCompile(t, c.src)
		for _, b := range append([]Backend{Closure}, vmBackends...) {
			n, err := prog.ParseWith("main", c.in, ParseOptions{Backend: b, Expectations: true, MissingTokens: 64})
			// The errors of a recovered result lead with the strict pass's error, which hides an
			// insertion error equal to it (spec/runtime/parsing.md, "Strict-First Recovery"), so the
			// insertions are counted in the tree: each is an empty node with the expected token.
			var recovered value.SyntaxErrors
			inserts := strings.Count(codegentest.ResultJSON(n, nil), `,"expected":`)
			switch {
			case c.inserts < 0:
				if n.IsValid() {
					t.Errorf("%s %v: input %q parsed (%v)", c.name, b, c.in, err)
				}
			case c.inserts == 0:
				if !n.IsValid() || err != nil {
					t.Errorf("%s %v: input %q: %v; want no insertion", c.name, b, c.in, err)
				}
			case !n.IsValid() || !errors.As(err, &recovered) || inserts != c.inserts:
				t.Errorf("%s %v: input %q: %v, %d insertions; want %d", c.name, b, c.in, err, inserts, c.inserts)
			}
		}
	}
}

package print_test

import (
	"fmt"
	"math/rand"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/testing/codegentest"
)

// terminalCases are grammars with value-free terminal expressions that lean typed parsers match
// through a TerminalProgram, with inputs that reach their alternatives, guards, options and
// lookaheads, and fail inside them so that syntax errors report their expectations.
func terminalCases() []codegentest.Case {
	cases := []codegentest.Case{
		// A keyword list spelled as a trie of case-insensitive classes, as in the SQL grammar,
		// in a negative lookahead and in a discard, whose failures are reported, and again
		// behind the farthest position; guards that overlap, one of a Unicode literal, and an
		// unguarded alternative after the guarded ones.
		{Name: "terminal keyword trie", Src: `rule main = (stmt ";")* $$
rule stmt = -kw "(" / -kw "[" / !kw id
rule kw = ([aA] ([bB] ([oO] [rR] [tT] / [sS] [oO] [lL] [uU] [tT] [eE]) / [cC] [tT] [iI] [oO] [nN] / [lL] [lL]) / [cC] ([aA] [lL] [lL] ([eE] [dD])? / [hH] [eE] [cC] [kK]) / [dD] [oO] / [a-e] [xX] / [eE] [nN] [dD] / [fF] [oO] [rR] / "é" [tT] / "q"? [zZ] [qQ]) ![a-z_]
rule id = [a-z_]+ #atomic
`, Inputs: []string{"abort(;", "ABSOLUTE(;", "abo;", "all(;allx;", "call(;called(;calle;", "check;", "do(;dox;", "action(;", "a;", "", "x;", "abortx;", "Call(;", "CALLED(;", "ch(;", "abs(;", "abo(;", "ab(;", "abso(;", "cal(;", "calle(;", "ac(;", "chec(;", "d(;", "\xff(;", "a\xffort(;", "abort\xc3;", "ax(;", "ex[;", "end[;", "en[;", "for[;", "fo(;", "ét(;", "ét[;", "é;", "ab[;", "callx[;", "do[;dox;", "zq;", "qzq;", "zq(;", "qzq[;", "z;", "qz(;"}},
		// A terminal expression in the typed body of a left-recursive rule.
		{Name: "terminal in left recursion", Src: `rule main = e $$
rule e = e -([aA] [bB] / [cC] [dD] / [eE] [fF] / [gG] [hH] / [iI] [jJ] / [kK] [lL] / [mM] [nN] / [oO] [pP]) [0-9] / [0-9]
`, Inputs: []string{"1", "1ab2", "1AB2cd3", "1ab", "1a2", "1x2", "", "1op9OP0", "1ab2\xff"}},
		// Literals of several lengths and an empty one, Unicode, options and lookaheads inside
		// the expression, and alternatives that no guard covers (they begin with an option or a
		// lookahead); the first alternative that matches wins even where a later one is longer.
		{Name: "terminal literals and lookaheads", Src: `rule main = (-op / w)* $$
rule op = ("<<=" / "<<" / "<=" / "<" / ">>>=" / ">>>" / ">>=" / ">>" / ">=" / ">" / "=" !"=" / "==" "="? / "é" "日本"? / !"!" "!" "=" / [α-ω] [^a-z]? / ("+" / "-")? "#" / "" "?" "?"?) !"~"
rule w = [a-z ]+ #atomic
`, Inputs: []string{"a<<=b", "<<", "<=<", ">>>=>>>>", "==", "===", "=", "é日本", "éé", "!=", "!", "α", "αa", "ωω", "+#", "#", "-#-", "??", "?", "<~", "~", "", "a b c", "<<~", "日", "\xff", "é\xff", "<\xe6\x97"}},
	}
	// A choice whose dispatch table would have more entries than it can index (1200 guards
	// that admit 127 ASCII characters each) tests its guards in turn.
	var huge strings.Builder
	huge.WriteString("rule main = (!kw [a-z0-9]+ \";\")* $$\nrule kw = ")
	for i := range 1200 {
		if i > 0 {
			huge.WriteString(" / ")
		}
		fmt.Fprintf(&huge, "[^X] \"k%04d\"", i)
	}
	huge.WriteString("\n")
	cases = append(cases, codegentest.Case{Name: "terminal choice without a table", Src: huge.String(), Inputs: []string{"ab;", "ak0001;", "zk1199;", "ak1200;", "Xk0001;", "k0000;", "1k0500x;", "ak;", "", "ab", "\xffk0001;", "ék0002;"}})
	// Random inputs over the characters the grammars mention.
	alphabet := []rune("abcdeklorstuhnfACBOLEX_ ;([é日本<=>!α~+-#?xy")
	rng := rand.New(rand.NewSource(1))
	for i := range cases {
		for range 150 {
			var b strings.Builder
			for range rng.Intn(14) {
				b.WriteRune(alphabet[rng.Intn(len(alphabet))])
			}
			cases[i].Inputs = append(cases[i].Inputs, b.String())
		}
	}
	return cases
}

func TestTerminalProgramGeneration(t *testing.T) {
	t.Parallel()
	// Terminal programs are for parsers without budget controls.
	codegentest.PinOrdinary(t)
	for _, c := range terminalCases() {
		g, err := parseTest(c.Src)
		if err != nil {
			t.Fatal(err)
		}
		code, err := codegentest.GenerateCode(t, g, common.GenOptions{Package: "terminal", Start: "main", Types: true, TypedOnly: true})
		if err != nil {
			t.Fatal(err)
		}
		// The frame body of a left-recursive rule keeps straight-line code.
		if got, want := strings.Contains(string(code), "p.SkipTerminal(terminal"), !strings.Contains(c.Name, "left recursion"); got != want {
			t.Errorf("%s: terminal program %v, want %v", c.Name, got, want)
		}
		reference, err := codegentest.GenerateCode(t, g, common.GenOptions{Package: "terminal", Start: "main", Types: true, TypedOnly: true, NoOpt: []string{"terminals"}})
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(reference), "SkipTerminal") {
			t.Errorf("%s: the reference has a terminal program", c.Name)
		}
		// Documents parse Node values with the straight-line Node bodies, which record the input
		// that each expression examines; only the typed bodies of ParseValue hold programs. Parsers
		// with limit controls run the programs through the form that counts the input they advance
		// over.
		for _, opts := range []common.GenOptions{{}, {Document: true}, {NoLimitControls: true, Document: true}} {
			opts.Package, opts.Module, opts.Start, opts.Types, opts.Lib = "terminal", "example.com/generated", "main", true, common.LibImport
			files, err := codegentest.Generate(t, g, opts)
			if err != nil {
				t.Fatal(err)
			}
			src := string(codegentest.MergeGenerated(files))
			if opts.Document && strings.Contains(nodeBodies(src), "SkipTerminal") || !opts.NoLimitControls && strings.Contains(src, "p.SkipTerminal(") {
				t.Errorf("%s: terminal program that counts nothing with %+v", c.Name, opts)
			}
		}
	}
}

// TestLiteralExpectedTextTerminalProgram checks that the corpus case for the text of literal
// expected items builds a terminal program in a lean typed parser, so that raising the size a
// terminal program needs cannot silently drop what the case covers.
func TestLiteralExpectedTextTerminalProgram(t *testing.T) {
	t.Parallel()
	codegentest.PinOrdinary(t)
	for _, c := range codegentest.GenCorpus(t) {
		if c.Name != "literal expected text" {
			continue
		}
		g, err := parseTest(c.Src)
		if err != nil {
			t.Fatal(err)
		}
		code, err := codegentest.GenerateCode(t, g, common.GenOptions{Package: "terminal", Start: "main", Types: true, TypedOnly: true})
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(code), "p.SkipTerminal(terminal") {
			t.Error("the case builds no terminal program")
		}
		return
	}
	t.Fatal("no corpus case")
}

// TestTerminalProgramDisabledParity compares lean typed parsers that match terminal expressions
// through programs with the same parsers generated without them, and their errors with the
// engine's, in both position units.
func TestTerminalProgramDisabledParity(t *testing.T) {
	t.Parallel()
	codegentest.PinOrdinary(t)
	var cases []codegentest.Case
	for _, c := range terminalCases() {
		// The 1200-guard choice without a table costs most of the build and is covered by
		// TestTerminalProgramGeneration with the programs on; the long tier compares it too.
		if c.Name == "terminal choice without a table" && !codegentest.Long() {
			continue
		}
		cases = append(cases, c)
	}
	codegentest.GeneratedTypesCorpus(t, "go", cases, common.GenOptions{NoOpt: []string{"terminals"}}, 0)
}

// typedBody matches the header of a typed body, of the exact tier or of the fast tier, which also takes the position.
var typedBody = regexp.MustCompile(`\(p \*rt\.TParser(?:\)|, pos int\))`)

// TestTerminalProgramEligibility pins where the generator lowers a terminal expression: only
// value-free ones (not where its text is a value), with a choice and at least minTerminalLeaves
// literals and classes, in lean typed parsers without observability; a program is static data
// prepared once at initialization.
func TestTerminalProgramEligibility(t *testing.T) {
	t.Parallel()
	codegentest.PinOrdinary(t)
	// 16 leaves: eight two-class alternatives.
	choice16 := `([aA] [bB] / [cC] [dD] / [eE] [fF] / [gG] [hH] / [iI] [jJ] / [kK] [lL] / [mM] [nN] / [oO] [pP])`
	choice15 := `([aA] [bB] / [cC] [dD] / [eE] [fF] / [gG] [hH] / [iI] [jJ] / [kK] [lL] / [mM] [nN] / [oO])`
	seq16 := `[aA] [bB] [cC] [dD] [eE] [fF] [gG] [hH] [iI] [jJ] [kK] [lL] [mM] [nN] [oO] [pP]`
	for _, c := range []struct {
		name, src string
		opts      common.GenOptions
		want      bool
	}{
		{"discarded", "rule main = -" + choice16 + " $$\n", common.GenOptions{NoLimitControls: true}, true},
		{"lookahead", "rule main = !" + choice16 + " [a-z]* $$\n", common.GenOptions{NoLimitControls: true}, true},
		{"text is the value", "rule main = " + choice16 + " $$\n", common.GenOptions{NoLimitControls: true}, false},
		{"captured", "rule main = x:" + choice16 + " $$ => $x\n", common.GenOptions{NoLimitControls: true}, false},
		{"too few leaves", "rule main = -" + choice15 + " $$\n", common.GenOptions{NoLimitControls: true}, false},
		{"no choice", "rule main = -(" + seq16 + ") $$\n", common.GenOptions{NoLimitControls: true}, false},
		// The untraced bodies are those of the build without observability; the traced bodies, which
		// record every read, hold none (checked below).
		{"observability", "rule main = -" + choice16 + " $$\n", common.GenOptions{NoLimitControls: true, Observability: true}, true},
		{"budget controls", "rule main = -" + choice16 + " $$\n", common.GenOptions{}, false},
		// Documents parse Node values; only the typed bodies of ParseValue hold programs (checked below).
		{"document", "rule main = -" + choice16 + " $$\n", common.GenOptions{NoLimitControls: true, Document: true}, true},
		{"disabled", "rule main = -" + choice16 + " $$\n", common.GenOptions{NoLimitControls: true, NoOpt: []string{"terminals"}}, false},
		// The typed body of a left-recursive rule is a frame body, which keeps straight-line code.
		{"left recursion", "rule main = e $$\nrule e = e -" + choice16 + " [0-9] / [0-9]\n", common.GenOptions{NoLimitControls: true}, false},
		// Streaming parses run the Node bodies; only the typed bodies of ParseValue hold programs.
		{"stream", "rule main = (-" + choice16 + " w:[0-9]+ \";\")* #stream $$\n", common.GenOptions{NoLimitControls: true, Stream: true}, true},
	} {
		g, err := parseTest(c.src)
		if err != nil {
			t.Fatal(err)
		}
		opts := c.opts
		opts.Package, opts.Module, opts.Start, opts.Types, opts.TypedOnly, opts.Lib = "terminal", "example.com/generated", "main", true, true, common.LibImport
		if opts.Document || opts.Stream {
			opts.TypedOnly = false
		}
		files, err := codegentest.Generate(t, g, opts)
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		code := string(codegentest.MergeGenerated(files))
		if got := strings.Contains(code, "SkipTerminal("); got != c.want {
			t.Errorf("%s: lowered %v, want %v", c.name, got, c.want)
		}
		if (opts.Document || opts.Stream) && nodeBodies(code) == "" {
			t.Errorf("%s: no Node body found", c.name)
		}
		if (opts.Document || opts.Stream) && strings.Contains(nodeBodies(code), "SkipTerminal(") {
			t.Errorf("%s: a Node body holds a terminal program", c.name)
		}
		if c.want && !regexp.MustCompile(`(?m)^var (terminal\d+)Data = \w+\.TerminalProgram\{Code: .*\n^var (terminal\d+) = (terminal\d+)Data\.Prepare\(\)$`).MatchString(code) {
			t.Errorf("%s: the program is not static data prepared at initialization", c.name)
		}
		if opts.Observability {
			plainOpts := opts
			plainOpts.Observability = false
			plain, err := codegentest.Generate(t, g, plainOpts)
			if err != nil {
				t.Fatalf("%s without observability: %v", c.name, err)
			}
			if got, want := strings.Count(code, "SkipTerminal("), strings.Count(string(codegentest.MergeGenerated(plain)), "SkipTerminal("); got != want {
				t.Errorf("%s: %d programs, want the %d of the untraced bodies: a traced body runs a program", c.name, got, want)
			}
		}
		fn := ""
		for i, line := range strings.Split(code, "\n") {
			if strings.HasPrefix(line, "func ") {
				fn = line
			}
			if strings.Contains(line, "SkipTerminal(") && !typedBody.MatchString(fn) {
				t.Errorf("%s:%d: a program outside a typed body: %s", c.name, i+1, fn)
			}
		}
	}
}

// TestDepthChecks pins what the guards of terminal programs rely on when they leave out the
// depth limit of the straight-line guards (p.Depth <= p.MaxDepth): every increment of p.Depth,
// in the library and in generated code, is followed by the check that panics past p.MaxDepth,
// and nothing else raises p.Depth or changes p.MaxDepth during a parse.
func TestDepthChecks(t *testing.T) {
	t.Parallel()
	codegentest.PinOrdinary(t)
	sources := map[string]string{}
	files, err := filepath.Glob("../../../../../pkg/runtime/libgo/*.go")
	if err != nil || len(files) == 0 {
		t.Fatalf("library sources: %v", err)
	}
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		sources[f] = string(b)
	}
	for _, c := range terminalCases() {
		g, err := parseTest(c.Src)
		if err != nil {
			t.Fatal(err)
		}
		for _, opts := range []common.GenOptions{{NoLimitControls: true, TypedOnly: true}, {}} {
			opts.Package, opts.Module, opts.Start, opts.Types, opts.Lib = "terminal", "example.com/generated", "main", true, common.LibImport
			files, err := codegentest.Generate(t, g, opts)
			if err != nil {
				t.Fatal(err)
			}
			sources[fmt.Sprintf("%s %+v", c.Name, !opts.NoLimitControls)] = string(codegentest.MergeGenerated(files))
		}
	}
	other := regexp.MustCompile(`\.Depth\s*(\+=|=[^=])|\.MaxDepth\s*(\+\+|--|\+=|-=|=[^=])`)
	increments := 0
	for name, src := range sources {
		lines := strings.Split(src, "\n")
		for i, line := range lines {
			if strings.Contains(line, "Depth++") {
				increments++
				if strings.TrimSpace(line) != "p.Depth++" || i+2 >= len(lines) || strings.TrimSpace(lines[i+1]) != "if p.Depth > p.MaxDepth {" ||
					!(strings.TrimSpace(lines[i+2]) == "p.TooDeep()" || strings.HasPrefix(strings.TrimSpace(lines[i+2]), "panic(fatal{")) {
					t.Errorf("%s:%d: p.Depth++ without the depth check", name, i+1)
				}
				continue
			}
			if m := other.FindString(line); m != "" && strings.TrimSpace(line) != "p.MaxDepth = o.maxDepth" {
				t.Errorf("%s:%d: %s", name, i+1, strings.TrimSpace(line))
			}
		}
	}
	if increments == 0 {
		t.Errorf("no depth increments found")
	}
}

// nodeBodies returns the functions of the generated source src (imported library) that parse with
// the Node parser: the bodies that Documents and streaming parses run.
func nodeBodies(src string) string {
	var b strings.Builder
	for _, f := range strings.Split(src, "\nfunc ")[1:] {
		if nodeBody.MatchString(f) {
			b.WriteString(f)
		}
	}
	return b.String()
}

// nodeBody matches the start of a function that takes the Node parser as p.
var nodeBody = regexp.MustCompile(`^\w+\(p \*rt\.Parser\b`)

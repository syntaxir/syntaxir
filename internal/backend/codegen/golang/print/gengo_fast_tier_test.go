package print_test

import (
	"bytes"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"unicode/utf8"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/backend/codegen/golang/print"
	"syntaxir.dev/sxir/internal/driver/entry"
	"syntaxir.dev/sxir/internal/runtime/engine"
	"syntaxir.dev/sxir/internal/testing/childexec"
	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/internal/testing/examinedref"
	"syntaxir.dev/sxir/internal/testing/mutanttest"
	"syntaxir.dev/sxir/pkg/grammar/ast"
	"syntaxir.dev/sxir/pkg/runtime"
	"syntaxir.dev/sxir/pkg/sample"
)

// fastTierGrammar has a hot scan site (w, which three alternatives walk from one start, so that the
// third takes the walk's end from its record), a run site (a, a repetition of calls restarted by an
// alternative), memoized calls, a lookahead of a memoized rule, recursion through the memo (n) and a
// plain rule on a cycle of calls (o), so that the units of a parse depend on the records of both
// sites, on the memo and on the lookahead depth, and the nesting count and the checks of the counter
// on the calls. A case-insensitive literal (k), a literal of U+FFFD (u), a multi-byte literal and a
// negated class read the input past ASCII, where invalid bytes are characters of their own.
const fastTierGrammar = `rule main = (a "y" / "q" a / w "!" / w "?" / w "." / &n n / r / k / u / "é" / "~" [^\n] / [xz ])* $$
rule a = x+
rule x = "x"
rule w = [ab]*
rule n = "(" n? ")" / "(" n? "]"
rule r = o / "-"
rule o = "<" r* ">"
rule k = "select"i "!"
rule u = "\uFFFD" ";"
`

// fastTierInputs are the inputs of fastTierGrammar: long walks that the alternatives restart, which
// make the sites hot, nestings that the memo answers on a second alternative, nestings of the plain
// rule, case-insensitive matches, multi-byte and invalid input, and inputs that fail at their start,
// in a run and at their end.
func fastTierInputs() []string {
	in := []string{"", "x", "q", "y", "!", "ab!", "xxy", "qxx", "ab?ab!z x", "()", "(()]", "((()])", "(", "(é)",
		"<>", "<<>>", "<", "x<>(())", "<-<->->", strings.Repeat("<", 40) + strings.Repeat("-", 10) + strings.Repeat(">", 40),
		strings.Repeat("<-", 30) + strings.Repeat(">", 30),
		"SELECT!", "SeLeCt!", "select!", "selec!", "\xff;", "\uFFFD;", "\xef\xbf;", "\xef\xbf\xbd;", "é", "éx", "\xc3", "\xff",
		"ab\xff!", "\xff;é(\xff)", "x\xc3\xa9SELECT!\xff;", "~é", "~\xff", "~é~a~\xc3\xa9", "~\U0001F600x", "~"}
	for _, n := range []int{15, 16, 17, 40, 150} {
		xs, ab := strings.Repeat("x", n), strings.Repeat("ab", n)
		in = append(in, xs+"y", "q"+xs, xs, ab+"!", ab+"?", ab+".", ab+"?"+ab+".", ab, ab+"?"+ab+"!"+xs+"y q"+xs, xs+"q", ab+"x"+ab+"!", ab+"c",
			strings.Repeat("(", n)+strings.Repeat(")", n), strings.Repeat("(", n)+strings.Repeat("]", n), strings.Repeat("(", n)+"]"+strings.Repeat(")", n-1),
			strings.Repeat("<", n)+strings.Repeat(">", n), strings.Repeat("<", n)+strings.Repeat(">", n-1))
	}
	return in
}

// TestFastTierParity checks the fast tier of Recognize (go-fast-tier, design record 092) against the
// exact tier (fixtureFastTier) on a grammar of hot sites, memoized calls, lookaheads and recursion
// through the memo, on the corpus grammars JSON and CSV with their example inputs, on the walks of a
// hot scan site below its minimum (codegentest.ScanBelowMinimum), and under the depth limits of
// codegentest.NestingCases.
func TestFastTierParity(t *testing.T) {
	t.Parallel()
	codegentest.NeedsBudgetControls(t)
	if testing.Short() {
		t.Skip("builds and runs generated parsers")
	}
	cases := []fastTierCase{{name: "sites", src: fastTierGrammar, inputs: fastTierInputs(), fast: true}}
	for _, name := range []string{"json", "csv", "xml"} {
		cases = append(cases, corpusFastTierCase(t, name, true))
	}
	xml := &cases[len(cases)-1]
	xml.inputs = append(xml.inputs, xmlPredicateInputs()...)
	cases = append(cases, scanBelowMinimumCase())
	cases = append(cases, nestingFastTierCases()...)
	if failed := runFastTierFixture(t, cases); len(failed) > 0 {
		t.Fatalf("fast tier fixture: %v failed", failed)
	}
}

// TestFastTierPredicates checks the fast tier of the captures and predicates (design record 098,
// stage F1) against the exact tier on the grammars of codegentest.FastTierCases: a grammar whose
// constructs are all in the subset has a fast tier, and one with a construct outside keeps
// Recognize exact-only and names a construct outside in its code.
func TestFastTierPredicates(t *testing.T) {
	t.Parallel()
	codegentest.NeedsBudgetControls(t)
	if testing.Short() {
		t.Skip("builds and runs generated parsers")
	}
	var cases []fastTierCase
	for _, c := range codegentest.FastTierCases() {
		cases = append(cases, fastTierCase{name: c.Name, src: c.Src, inputs: c.Inputs, fast: len(c.Outside()) == 0, off: c.Outside(), depths: c.Depths})
	}
	if failed := runFastTierFixture(t, cases); len(failed) > 0 {
		t.Fatalf("fast tier fixture: %v failed", failed)
	}
}

// TestFastTierGrowth checks the growth of left-recursion leaders in the fast tier (design record 098,
// stage F2) against the exact tier on the grammars of codegentest.FastGrowthCases, as
// TestFastTierPredicates does. It also checks which inputs Recognize accepts against the reference
// evaluator (examinedref), which reads the grammar through the frontend only: a leader that both
// tiers took for an eligible one wrongly would otherwise agree with itself. The calculator also has
// sampled inputs.
func TestFastTierGrowth(t *testing.T) {
	t.Parallel()
	codegentest.NeedsBudgetControls(t)
	if testing.Short() {
		t.Skip("builds and runs generated parsers")
	}
	if failed := runFastTierFixture(t, growthCases(t, 8, nil)); len(failed) > 0 {
		t.Fatalf("fast tier fixture: %v failed", failed)
	}
}

// growthCases returns the cases of codegentest.FastGrowthCases, checked against the reference
// evaluator. The calculator has samples more inputs, which the sampler draws from its grammar
// (pkg/sample), the same in every run, and each case has the inputs that more, if set, returns for it.
func growthCases(t *testing.T, samples int, more func(codegentest.FastTierCase) []string) []fastTierCase {
	t.Helper()
	var cases []fastTierCase
	for _, c := range codegentest.FastGrowthCases() {
		if c.Src == codegentest.CalcLR {
			g, err := parseTest(c.Src)
			if err != nil {
				t.Fatal(err)
			}
			p, err := entry.CompileParser(g, "main", entry.Options{})
			if err != nil {
				t.Fatal(err)
			}
			drawn, err := sample.Generate(engine.Reference(p), samples, sample.WithSeed(98), sample.WithMaxLen(60))
			if err != nil {
				t.Fatalf("%s: the sampler: %v", c.Name, err)
			}
			c.Inputs = slices.Concat(c.Inputs, drawn)
		}
		inputs := c.Inputs
		if more != nil {
			inputs = slices.Concat(inputs, more(c))
		}
		cases = append(cases, fastTierCase{name: c.Name, src: c.Src, inputs: inputs, fast: len(c.Outside()) == 0, off: c.Outside(), oracle: true, beyond: c.BeyondOracle})
	}
	return cases
}

// TestFastTierCasesMatchEngine checks the exact tier on the grammars of codegentest.FastTierCases
// and codegentest.FastGrowthCases against the engine: the generated parsers' results and compute
// units, those of Recognize included, are the engine's. With TestFastTierPredicates and
// TestFastTierGrowth, which check the fast tier against the exact tier, it compares the fast tier
// with the engine on these grammars.
func TestFastTierCasesMatchEngine(t *testing.T) {
	t.Parallel()
	codegentest.NeedsBudgetControls(t)
	if testing.Short() {
		t.Skip("builds and runs generated parsers")
	}
	goBin := "go"
	var cases []codegentest.Case
	for _, c := range slices.Concat(codegentest.FastTierCases(), codegentest.FastGrowthCases()) {
		cases = append(cases, c.Case)
	}
	for _, m := range codegentest.GeneratedParsersUnitsMismatches(t, goBin, cases, common.GenOptions{}, nil) {
		t.Error(m)
	}
}

// xmlPredicateInputs are the mutants of XML documents that reach its predicates (design record 098):
// end tags with one byte changed, with a letter's case flipped, cut short and extended, with
// non-ASCII names; processing-instruction targets in the eight case variants of xml, and xmlx, xm
// and x; and mixed content as (#PCDATA) and (#PCDATA)*, with and without names.
func xmlPredicateInputs() []string {
	in := []string{"<a><b></b></a>", "<book><title>t</title></book>"}
	for _, end := range []string{"book", "boOk", "Book", "bool", "boo", "books", "bóok", "b"} {
		in = append(in, "<book><title>t</title></"+end+">", "<book><title>t</title></book><x></"+end+">")
	}
	for _, name := range []string{"é", "éa", "aé", strings.Repeat("é", 3000)} {
		in = append(in, "<"+name+"></"+name+">", "<"+name+"></"+name[:len(name)-1]+">", "<"+name+"></"+name+"e>")
	}
	var targets []string
	for i := range 8 {
		t := []byte("xml")
		for j := range 3 {
			if i&(1<<j) != 0 {
				t[j] -= 'a' - 'A'
			}
		}
		targets = append(targets, string(t))
	}
	for _, t := range append(targets, "xmlx", "xm", "x") {
		in = append(in, "<?"+t+" d?><a/>", "<a><?"+t+" d?></a>")
	}
	for _, m := range []string{"(#PCDATA)", "(#PCDATA)*", "(#PCDATA|b)*", "(#PCDATA|b)", "( #PCDATA | b | c )*", "(#PCDATA | b)"} {
		in = append(in, "<!DOCTYPE a [<!ELEMENT a "+m+">]><a/>")
	}
	return in
}

// scanBelowMinimumCase returns the case of codegentest.ScanBelowMinimum: runs of x around the hot
// span, below the minimum of the site, alone and before each of the characters that follow a run.
func scanBelowMinimumCase() fastTierCase {
	c := fastTierCase{name: "scan below its minimum", src: codegentest.ScanBelowMinimum, fast: true}
	for n := 15; n <= 20; n++ {
		run := strings.Repeat("x", n)
		c.inputs = append(c.inputs, run, run+"z", run+"!", run+"yy!", run+"yyz", run+"?")
	}
	return c
}

// nestingFastTierCases returns the cases of codegentest.NestingCases, each with its depth limits and
// the inputs of all of them.
func nestingFastTierCases() []fastTierCase {
	var cases []fastTierCase
	for _, n := range codegentest.NestingCases {
		c := fastTierCase{name: "nesting/" + n.Name, src: n.Src, fast: true, depths: n.Limits}
		for _, limit := range n.Limits {
			for _, in := range n.Inputs(limit) {
				if !slices.Contains(c.inputs, in) {
					c.inputs = append(c.inputs, in)
				}
			}
		}
		cases = append(cases, c)
	}
	return cases
}

// fastTierCase is a grammar of a fast-tier fixture with its inputs. With fast set, the recognizer must
// have a fast tier and accept at least one of the inputs, which would otherwise leave the checks of
// the fast tier void.
type fastTierCase struct {
	name   string
	src    string
	inputs []string
	fast   bool
	// mutant, if set, is the lowering of the fast tier (print.FastLowerings) that the fast
	// recognizer is printed without.
	mutant string
	// off, if set, are the constructs outside the subset of a recognizer without a fast tier, one
	// of which its code names.
	off []string
	// oracle checks for each input whether Recognize accepts it against the reference evaluator, whose
	// match of the rule main must end at the end of the input. The inputs are valid UTF-8.
	oracle bool
	// beyond are the inputs that the reference evaluator cannot evaluate within its bound, with the
	// result that it would report: Recognize and the engine are checked against that instead.
	beyond []codegentest.BeyondOracle
	// skipShare is the share of the inputs that may pass the evaluator's bound without being listed
	// in beyond, as random inputs do; the engine's verdict stands for the evaluator's on them. It is
	// zero where every input is written out.
	skipShare float64
	// depths are the Depth limits under which both parsers also decide each input, accepted or not.
	depths []int
	// noLimits generates the parser without limit controls.
	noLimits bool
}

// corpusFastTierCase returns the case of the corpus grammar name of testdata/grammars, with its
// example inputs and their prefixes of half their length.
func corpusFastTierCase(t *testing.T, name string, fast bool) fastTierCase {
	t.Helper()
	dir := filepath.Join("..", "..", "..", "..", "..", "testdata", "grammars", name)
	src, err := os.ReadFile(filepath.Join(dir, name+".sxir"))
	if err != nil {
		t.Fatal(err)
	}
	files, err := filepath.Glob(filepath.Join(dir, "*.txt"))
	if err != nil {
		t.Fatal(err)
	}
	var inputs []string
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		inputs = append(inputs, string(b), string(b[:len(b)/2]))
	}
	return fastTierCase{name: "grammars/" + name, src: string(src), inputs: inputs, fast: fast}
}

// oracleVerdicts returns, for each input of c whose verdict is known, the input and whether Recognize
// accepts it, as the elements of fixtureOracle's list. The verdict is the reference evaluator's. An
// input of c.beyond has the result written there, which the engine must report too; another input
// that passes the evaluator's bound has the engine's verdict, up to the share c.skipShare. Each
// input that fails is reported, and the others are still checked.
func oracleVerdicts(t *testing.T, c fastTierCase, g *ast.Grammar) string {
	t.Helper()
	var parser runtime.Parser
	engineAccepts := func(in string) bool {
		if parser == nil {
			p, err := entry.CompileParser(g, "main", entry.Options{})
			if err != nil {
				t.Fatal(err)
			}
			parser = engine.Reference(p)
		}
		_, err := parser.Parse(in)
		return err == nil
	}
	// Recognize takes the whole input, and the match of a start rule may end before it.
	whole := func(matched bool, end int, in string) bool { return matched && end == utf8.RuneCountInString(in) }
	beyond := map[string]codegentest.BeyondOracle{}
	for _, b := range c.beyond {
		if !slices.Contains(c.inputs, b.Input) {
			t.Errorf("%s: %q is beyond the reference evaluator but is not an input of the case", c.name, b.Input)
		}
		beyond[b.Input] = b
	}
	var accepted strings.Builder
	evaluated, skipped := 0, 0
	for _, in := range c.inputs {
		var want bool
		if b, ok := beyond[in]; ok {
			want = whole(b.Matched, b.End, in)
			if got := engineAccepts(in); got != want {
				t.Errorf("%s: the engine accepts %q: %t, want %t (%s)", c.name, in, got, want, b.Why)
			}
		} else {
			res, _, err := examinedref.Evaluate(g, "main", in)
			switch {
			case err == nil:
				evaluated++
				want = whole(res.Matched, res.End, in)
			case errors.Is(err, examinedref.ErrBound) && c.skipShare > 0:
				skipped++
				want = engineAccepts(in)
			default:
				t.Errorf("%s: the reference evaluator on %q: %v", c.name, in, err)
				continue
			}
		}
		fmt.Fprintf(&accepted, "\t{%q, %t},\n", in, want)
	}
	if skipped > 0 {
		t.Logf("%s: the reference evaluator passed its bound on %d of %d inputs", c.name, skipped, len(c.inputs))
	}
	if float64(skipped) > c.skipShare*float64(len(c.inputs)) {
		t.Errorf("%s: the reference evaluator passed its bound on %d of %d inputs, more than the share %v", c.name, skipped, len(c.inputs), c.skipShare)
	}
	if evaluated == 0 {
		t.Errorf("%s: the reference evaluator evaluated no input", c.name)
	}
	return accepted.String()
}

// runFastTierFixture generates, for each case, a recognizer with go-fast-tier and one without, and
// runs fixtureFastTier on the inputs of the case. A recognizer that has no fast tier must say why in
// its code, and must then be the exact one. It returns the names of the cases whose checks failed,
// and fails the test if a recognizer does not build.
func runFastTierFixture(t *testing.T, cases []fastTierCase) []string {
	t.Helper()
	return recognizeEntry.run(t, cases, codegentest.LibCopy())
}

// fastTierEntry is an entry point whose fast tier the fixtures check.
type fastTierEntry struct {
	// opts are the options of the parsers of both tiers, without the setting of the fast tier.
	opts common.GenOptions
	// entry matches the entry point of a parser that has the fast tier, with the row of its start rule and the
	// function of the fast tier that runs it, and off begins the comment of one that has none.
	entry *regexp.Regexp
	off   string
	// calls is the file of a fixture that calls the entry point of both parsers: fast and exact parse with each
	// of them and return the error, and values returns the values of the last parse of each. tier is the file that
	// calls the fast tier alone: starts reports whether it starts, and fastOnly runs it.
	calls, tier string
	// mutate leaves a lowering out of the printer (print.SetFastLowering).
	mutate func(name string, on bool) func()
}

// recognizeEntry is Recognize.
var recognizeEntry = fastTierEntry{
	opts:   common.GenOptions{RecognizeOnly: true},
	entry:  regexp.MustCompile(`StartFast\(recRules\[(\d+)\], input, o\); ok \{\n\t*if err, done := (?:rt\.)?FinishFast\(p, (fast\d+)\)`),
	off:    "Recognize has no fast tier: ",
	mutate: print.SetFastLowering,
	calls: `package PKG

import (
	"fixture/EXACT"
	sxirruntime "syntaxir.dev/sxir/pkg/runtime"
)

func fast(in string, opts ...sxirruntime.ParseOption) error  { return Recognize(in, opts...) }
func exact(in string, opts ...sxirruntime.ParseOption) error { return EXACT.Recognize(in, opts...) }
func values() (string, string)                               { return "", "" }
`,
	tier: `package PKG

import (
	sxirruntime "syntaxir.dev/sxir/pkg/runtime"
	"syntaxir.dev/sxir/pkg/runtime/libgo"
)

func starts(in string, opts ...sxirruntime.ParseOption) bool {
	o, err := libgo.ResolveOptions(sxirRecGrammar, opts)
	if err != nil {
		return false
	}
	_, ok := libgo.StartFast(recRules[START], in, o)
	return ok
}

func fastOnly(in string, opts ...sxirruntime.ParseOption) (error, bool) {
	o, err := libgo.ResolveOptions(sxirRecGrammar, opts)
	if err != nil {
		return nil, false
	}
	p, ok := libgo.StartFast(recRules[START], in, o)
	if !ok {
		return nil, false
	}
	return libgo.FinishFast(p, RUN)
}
`,
}

// run is runFastTierFixture for the entry point e, with the library in the module copy lib.
func (e fastTierEntry) run(t *testing.T, cases []fastTierCase, lib string) []string {
	t.Helper()
	dir := e.writeFastTierFixture(t, cases, lib)
	return testFastTierFixture(t, dir, cases, lib)
}

// writeFastTierFixture writes the module of run for the entry point e to a temporary directory and returns
// it.
func (e fastTierEntry) writeFastTierFixture(t *testing.T, cases []fastTierCase, lib string) string {
	t.Helper()
	dir := t.TempDir()
	write := func(name, source string) {
		path := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(source), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for i, c := range cases {
		changed := false // whether the code without the lowering c.mutant differs
		g, err := parseTest(c.src)
		if err != nil {
			t.Fatal(err)
		}
		// The grammars of the fixtures without an @start rule start at main.
		startRule := ""
		if !strings.Contains(c.src, "@start") {
			startRule = "main"
		}
		var inputs strings.Builder
		for _, in := range c.inputs {
			fmt.Fprintf(&inputs, "\t%q,\n", in)
		}
		accepted := ""
		if c.oracle {
			accepted = oracleVerdicts(t, c, g)
		}
		var depths strings.Builder
		for _, d := range c.depths {
			fmt.Fprintf(&depths, "%d, ", d)
		}
		// Each case is generated with limit controls and without them (the ordinary form, whose
		// parses have no control).
		for _, ordinary := range []bool{false, true} {
			// The names of the packages are not those of generated functions (e1 is a rule body's).
			fast, exact := fmt.Sprintf("fastcase%d", i), fmt.Sprintf("exactcase%d", i)
			if ordinary {
				fast, exact = "ord"+fast, "ord"+exact
			}
			start, run := "", ""
			for _, pkg := range []string{fast, exact} {
				restore := func() {}
				if pkg == fast && c.mutant != "" {
					restore = e.mutate(c.mutant, false)
				}
				// GenerateRaw, not GenerateCode: a parser that asks for expectations runs the exact tier only.
				opts := e.opts
				opts.Package, opts.Start, opts.Lib, opts.KeepComments, opts.NoLimitControls = pkg, startRule, common.LibImport, true, ordinary
				// A typed parser imports its types from the package under its own path.
				opts.Module = "fixture/" + pkg
				opts.Opt = maps.Clone(e.opts.Opt)
				if opts.Opt == nil {
					opts.Opt = map[string]int{}
				}
				opts.Opt[print.FastTier] = 0
				if pkg == fast {
					opts.Opt[print.FastTier] = 1
				}
				files, err := codegentest.GenerateRaw(t, g, opts)
				restore()
				if err != nil {
					t.Fatal(err)
				}
				code := codegentest.MergeGenerated(files)
				if pkg == fast && c.mutant != "" {
					whole, err := codegentest.GenerateRaw(t, g, opts)
					if err != nil {
						t.Fatal(err)
					}
					changed = changed || !bytes.Equal(code, codegentest.MergeGenerated(whole))
				}
				switch {
				case pkg == exact && strings.Contains(string(code), "StartFast"):
					t.Fatalf("%s: the parser without go-fast-tier runs the fast tier", c.name)
				case pkg == exact:
				case e.entry.Match(code) && len(c.off) > 0:
					t.Fatalf("%s: the parser with go-fast-tier has a fast tier, though its grammar has the constructs %q", c.name, c.off)
				case e.entry.Match(code):
					m := e.entry.FindSubmatch(code)
					start, run = string(m[1]), string(m[2])
				case c.fast:
					why := regexp.MustCompile(regexp.QuoteMeta(e.off) + `.*`).Find(code)
					t.Fatalf("%s: the parser with go-fast-tier has no fast tier: %q", c.name, why)
				case !strings.Contains(string(code), e.off):
					t.Fatalf("%s: the parser with go-fast-tier has no fast tier and does not say why", c.name)
				case len(c.off) > 0 && !slices.ContainsFunc(c.off, func(o string) bool { return strings.Contains(string(code), e.off+o) }):
					t.Fatalf("%s: the parser with go-fast-tier has no fast tier and names none of %q", c.name, c.off)
				}
				// The files are written as the packages that the generator emits: a grammar may declare a type,
				// such as Node or Span, whose name the parser's package takes from the library.
				for _, f := range files {
					if strings.HasSuffix(f.Path, ".go") {
						write(pkg+"/"+f.Path, string(f.Content))
					}
				}
			}
			fixture := fixtureFastTier
			switch {
			case run == "" && ordinary:
				fixture = fixtureExactOnlyOrdinary
			case run == "":
				fixture = fixtureExactOnly
			case ordinary:
				fixture = fixtureFastTierOrdinary
			}
			fill := strings.NewReplacer("PKG", fast, "EXACT", exact, "START", start, "RUN", run, "ACCEPTS", fmt.Sprint(c.fast), "INPUTS", inputs.String(), "DEPTHS", depths.String())
			write(fast+"/fast_test.go", fill.Replace(fixture))
			write(fast+"/calls_test.go", fill.Replace(e.calls))
			if c.oracle {
				write(fast+"/oracle_test.go", strings.NewReplacer("PKG", fast, "ACCEPTED", accepted).Replace(fixtureOracle))
			}
			if c.mutant != "" {
				write(fast+"/bound_test.go", fill.Replace(fixtureBound))
			}
			if run != "" {
				write(fast+"/tier_test.go", fill.Replace(e.tier))
			}
		}
		if c.mutant != "" && !changed {
			t.Errorf("the code of the case of %s is the same without that lowering", c.mutant)
		}
	}
	write("go.mod", codegentest.GoModAt("fixture", lib))
	return dir
}

// testFastTierFixture runs the module that writeFastTierFixture wrote for cases to dir, and returns
// what runFastTierFixture does.
func testFastTierFixture(t *testing.T, dir string, cases []fastTierCase, lib string) []string {
	t.Helper()
	cmd := childexec.Command("go", "test", "-count=1", "./...")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GOTOOLCHAIN=local", codegentest.GoFlagsEnv)
	out, err := cmd.CombinedOutput()
	if strings.Contains(string(out), "[build failed]") || strings.Contains(string(out), "[setup failed]") {
		t.Fatalf("fast tier fixture does not build: %v\n%s", err, out)
	}
	var failed []string
	for i, c := range cases {
		if regexp.MustCompile(`(?m)^FAIL\tfixture/(?:ord)?fastcase` + fmt.Sprint(i) + `\t`).Match(out) {
			failed = append(failed, c.name)
		}
	}
	if err != nil && len(failed) == 0 {
		t.Fatalf("fast tier fixture: %v\n%s", err, out)
	}
	if len(failed) > 0 && cases[0].mutant == "" && lib == codegentest.LibCopy() {
		t.Logf("%s", out)
	}
	for _, m := range regexp.MustCompile(`(?m)^runaway parse in (?:ord)?fastcase(\d+)`).FindAllSubmatch(out, -1) {
		if i, err := strconv.Atoi(string(m[1])); err == nil && i < len(cases) {
			t.Logf("%s: %s", cases[i].name, m[0])
		}
	}
	return failed
}

// fastTierMutantCases are the cases of codegentest.FastTierCases that show the lowerings of the
// captures and predicates left out, and those of codegentest.FastGrowthCases that show the lowerings
// of a growth; the others are shown by the grammar of sites.
var fastTierMutantCases = map[string]string{
	// Each rule on a cycle of calls in the grammar of sites is memoized, and so has a door, or is printed in
	// its caller. The start rule of this case is neither.
	"poll":       "a start rule that one call calls, of a rule with two calls",
	"restore":    "absorbed false comparison",
	"setFlag":    "absorbed false comparison",
	"frameReset": "nil test in the frames of a repetition",
	"walkCount":  "len of a list node of a hot run site",
	"shorter":    "literal set",
	"positions":  "len of a string node under CodePoints",
	// Under limit controls, the dispatch counts none of the comparisons that the chain counts;
	// without them, it must hold every literal.
	"dispatchUncontrolled": "literal set",
	"dispatchLiterals":     "literal set",
	"decodedText":          "invalid UTF-8 in a compared capture",
	"restoreMark":          "restore at a nested mark",
	"scanEnd":              "len of a list node of a hot scan site",
	"scanThreshold":        "len of a list node of a hot scan site",
	"hitCount":             "len of a list node of a hot scan site",
	"growUnit":             "growth: inline",
	"growPoll":             "growth: inline",
	"leftUnit":             "growth: inline",
	"leftPoll":             "growth: inline",
	"growBase":             "left recursion",
	"growEnd":              "growth: inline",
	"growStore":            "growth: the leader at a later position",
	"failDepth":            "failed calls",
	"emptyUnit":            "empty scans",
	"emptyPoll":            "empty scans",
	"emptyWide":            "empty scans",
	"byteMembers":          "characters read as bytes",
	"inlineUnit":           "rules called once",
	"inlinePoll":           "rules called once",
	"inlineMemo":           "a memoized rule that one reached call calls",
	"stretchPoll":          "stretches of scan loops",
	"stretchSpan":          "stretches of scan loops",
	"stretchWide":          "stretches of scan loops",
	"stretchLate":          "stretches of scan loops",
	"stretchAll":           "stretches of scan loops",
	"stretchSite":          "stretches of scan loops",
	"stretchEnd":           "stretches of scan loops",
	"skipPoll":             "rules called once",
	"skipFirst":            "skipped calls of memoized rules",
	"skipMemo":             "skipped calls of memoized rules",
}

// TestFastTierMutantSample checks that the parity checks detect a lowering left out, for a lowering of
// the calls, one of the captures and one of the growth. TestFastTierMutants, in the long tier, checks
// every lowering.
func TestFastTierMutantSample(t *testing.T) {
	codegentest.NeedsBudgetControls(t)
	if testing.Short() {
		t.Skip("builds and runs generated parsers")
	}
	checkFastTierMutants(t, []string{"units", "setFlag", "growUnit"})
}

// checkFastTierMutants checks that the recognizer of the grammar of sites, or of the case of
// fastTierMutantCases, printed without the lowering fails the checks of fixtureFastTier, for each
// lowering of names. The lowerings are switched for the whole package while a mutant is printed, so the
// caller must not have called t.Parallel: the parsers are generated while no other test runs, and
// checkFastTierMutants calls t.Parallel for their build and run, which take far longer.
func checkFastTierMutants(t *testing.T, names []string) {
	t.Helper()
	byName := map[string]codegentest.FastTierCase{}
	for _, c := range slices.Concat(codegentest.FastTierCases(), codegentest.FastGrowthCases()) {
		byName[c.Name] = c
	}
	var cases []fastTierCase
	for _, name := range names {
		c := fastTierCase{name: name, src: fastTierGrammar, inputs: fastTierInputs(), fast: true, mutant: name}
		if n, ok := fastTierMutantCases[name]; ok {
			f, ok := byName[n]
			if !ok || len(f.Outside()) > 0 {
				t.Fatalf("the case %q of the mutant %s is not a case of the fast tier", n, name)
			}
			c.src, c.inputs = f.Src, f.Inputs
		}
		cases = append(cases, c)
	}
	dir := recognizeEntry.writeFastTierFixture(t, cases, codegentest.LibCopy())
	t.Parallel()
	failed := testFastTierFixture(t, dir, cases, codegentest.LibCopy())
	for _, c := range cases {
		if !slices.Contains(failed, c.name) {
			t.Errorf("the recognizer without the lowering %s passes the parity checks", c.name)
		}
	}
}

// TestFastLookupLookaheadMutant is the proof that the parity checks hold the condition of the library's
// FastLookup, which FastSkip asks too, that an entry stored inside a lookahead answers no call outside one:
// without it, a case of skipped calls fails.
func TestFastLookupLookaheadMutant(t *testing.T) {
	t.Parallel()
	codegentest.NeedsBudgetControls(t)
	mutanttest.SkipUnlessChanged(t, mutanttest.Pipeline...)
	if testing.Short() {
		t.Skip("builds and runs generated parsers")
	}
	const name = "skipped calls inside and outside a lookahead"
	all := codegentest.FastTierCases()
	i := slices.IndexFunc(all, func(c codegentest.FastTierCase) bool { return c.Name == name })
	if i < 0 {
		t.Fatalf("no case %q", name)
	}
	lib := codegentest.LibCopyWith(t, codegentest.LibEditsPatch(t, map[string][][2]string{
		"call_exec.go": {{"if found && (!e.silent() || p.Silent > 0) {", "if found {"}},
	}), nil)
	if failed := recognizeEntry.run(t, []fastTierCase{{name: name, src: all[i].Src, inputs: all[i].Inputs, fast: true}}, lib); len(failed) == 0 {
		t.Error("a lookup that takes an entry of a lookahead outside one passes the parity checks")
	}
}

// TestFastBytes checks which characters the fast tier reads as bytes: every one that is only tested against
// classes with ASCII members, also where the tests of a choice share the read, and no other.
func TestFastBytes(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		src     string
		decodes int
	}{
		{`rule main = [0-9]+ ("." [0-9]+)? ("x" / [a-z] "y" / [+\-] "z") !["] $$`, 0},
		{`rule main = ([a-z] "1" / [a-c] "2" / [d-f] [0-9]) $$`, 0},
		{`rule main = [0-9] [^0-9] [a-z] $$`, 1},
		{`rule main = [0-9] [a-zé]* $$`, 1},
	} {
		g, err := parseTest("@start\n" + c.src)
		if err != nil {
			t.Fatal(err)
		}
		files, err := codegentest.GenerateRaw(t, g, common.GenOptions{Package: "p", RecognizeOnly: true, Lib: common.LibImport, Opt: map[string]int{print.FastTier: 1}})
		if err != nil {
			t.Fatal(err)
		}
		if n := strings.Count(string(codegentest.MergeGenerated(files)), "p.FastPeek("); n != c.decodes {
			t.Errorf("%s: %d reads decode their character, want %d", c.src, n, c.decodes)
		}
	}
}

// TestFastStretches checks which scan loops of the fast tier take runs of characters at once: those of a class with
// many ASCII members, and those of a scan site of a small class, from the hot span on.
func TestFastStretches(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		src             string
		stretches, late int
	}{
		{`rule main = [a-z]* $$`, 1, 0},
		{`rule main = [^"]* "\"" $$`, 1, 0},
		{`rule main = [0-9]* $$`, 1, 1},
		{`rule main = [é-ü]* $$`, 0, 0},
		{`rule main = ([a-z] "x")* $$`, 0, 0},
	} {
		g, err := parseTest("@start\n" + c.src)
		if err != nil {
			t.Fatal(err)
		}
		files, err := codegentest.GenerateRaw(t, g, common.GenOptions{Package: "p", RecognizeOnly: true, Lib: common.LibImport, Opt: map[string]int{print.FastTier: 1}})
		if err != nil {
			t.Fatal(err)
		}
		src := string(codegentest.MergeGenerated(files))
		if n, late := strings.Count(src, "run := src[pos:]"), strings.Count(src, "p.Units <= p.UnitsCheck &&"); n != c.stretches || late != c.late {
			t.Errorf("%s: %d stretches, %d of them late, want %d and %d", c.src, n, late, c.stretches, c.late)
		}
	}
}

// TestFastInlinedCalls checks which rules the fast tier prints in their caller: those that one call calls, but
// not those of the conditions of inlineConditions or a memoized rule. A case of a condition has another number of
// functions without it.
func TestFastInlinedCalls(t *testing.T) {
	// The conditions are switched for the whole package, so this test does not run in parallel with the others.
	count := func(src string) int {
		g, err := parseTest("@start\n" + src)
		if err != nil {
			t.Fatal(err)
		}
		files, err := codegentest.GenerateRaw(t, g, common.GenOptions{Package: "p", RecognizeOnly: true, Lib: common.LibImport, Opt: map[string]int{print.FastTier: 1}})
		if err != nil {
			t.Fatal(err)
		}
		return len(regexp.MustCompile(`(?m)^func fast\d+\(`).FindAllString(string(codegentest.MergeGenerated(files)), -1))
	}
	for _, c := range []struct {
		src       string
		funcs     int
		condition string
		without   int
	}{
		{`rule main = a* $$
rule a = "(" b ")" / "x"
rule b = c? "y"
rule c = [0-9] "z"`, 1, "", 0},
		{`rule main = (a / "-" a)* $$
rule a = "x" b "y"
rule b = "z" / "w"`, 2, "", 0},
		{`rule main = "(" main ")" / "x"`, 1, "", 0},
		{`rule main = "x" n $$
rule n = "(" n ")" / m
rule m = "z"`, 2, "", 0},
		{`rule main = (sign? num ";")* $$
rule sign = "-"?
rule num = [0-9]+`, 1, "", 0},
		{`rule main = a $$
rule a = a "+" "x" / "x"`, 2, "", 0},
		{`rule main = (a ";" / "-" a)* $$
rule a = "x" / "z"`, 2, "only", 1},
		{`rule main = (w / a "!")* "-" a ";" $$
rule w = [ ]*
rule a = "x" b "y"
rule b = "z" / "w"`, 3, "inlineMemo", 2},
		{`rule main = "(" a ")" / "[" a "]" / "x"
rule a = "-" main`, 2, "start", 1},
		{`rule main = a $$
rule a = s / "x"
rule s = a "+" "x"`, 3, "step", 2},
		{`rule main = "x" w "y" $$
rule w = [ ]*`, 2, "scan", 1},
		{`rule main = ([^"\\]+ / escape)* $$
rule escape = "\\" ["n]`, 2, "use", 1},
	} {
		if n := count(c.src); n != c.funcs {
			t.Errorf("%s: %d functions of the fast tier, want %d", c.src, n, c.funcs)
		}
		if c.condition == "" {
			continue
		}
		restore := print.SetFastLowering(c.condition, false)
		n := count(c.src)
		restore()
		if n != c.without {
			t.Errorf("%s: %d functions of the fast tier without the condition %s, want %d", c.src, n, c.condition, c.without)
		}
	}
}

// TestFastSkipSize checks that the code of the fast tier for the skipped calls of a chain of memoized rules
// grows with the length of the chain, not with a power of it. Each rule of the chain calls the next first,
// in alternatives that a guard skips, so the guard of a rule skips the calls of all the rules after it. The
// exact tier passes them to the library as a list, which is in both parsers and so is not counted.
func TestFastSkipSize(t *testing.T) {
	t.Parallel()
	size := func(n int) int {
		var src strings.Builder
		src.WriteString("@start\nrule main = r1* $$\n")
		for i := 1; i < n; i++ {
			fmt.Fprintf(&src, "rule r%d = r%d (r%d \"a\" / \"b\" / r%d \"c\")\n", i, i+1, i+1, i+1)
		}
		fmt.Fprintf(&src, "rule r%d = \"x\" \"y\"\n", n)
		g, err := parseTest(src.String())
		if err != nil {
			t.Fatal(err)
		}
		bytes := func(fast int) int {
			files, err := codegentest.GenerateRaw(t, g, common.GenOptions{Package: "p", RecognizeOnly: true, Lib: common.LibImport, Opt: map[string]int{print.FastTier: fast}})
			if err != nil {
				t.Fatal(err)
			}
			code := string(codegentest.MergeGenerated(files))
			if fast != 0 && !strings.Contains(code, "p.FastSkip(") {
				t.Fatalf("the fast tier of a chain of %d rules skips no memoized call", n)
			}
			return len(code)
		}
		return bytes(1) - bytes(0)
	}
	s20, s40, s80 := size(20), size(40), size(80)
	t.Logf("the fast tier of chains of 20, 40 and 80 rules: %d, %d and %d bytes", s20, s40, s80)
	// The step from 40 to 80 rules is twice that from 20 to 40 if the size is linear, four times if it is
	// quadratic and eight times if it is cubic. Longer numbers in names add a little.
	if a, b := s40-s20, s80-s40; float64(b) > 2.3*float64(a) {
		t.Errorf("20 more rules add %d bytes, and 40 more after them %d: more than linear growth", a, b)
	}
}

// fixtureBound ends the checks of a mutant whose parse does not end: a lowering left out can take the position
// back in a repetition, which then adds values without end. The heap of the checks of these small inputs is far
// below the bound, so a mutant that passes it fails its package, as one with a wrong result does.
const fixtureBound = `package PKG

import (
	"fmt"
	"os"
	"runtime"
	"testing"
	"time"
)

func TestMain(m *testing.M) {
	go func() {
		var s runtime.MemStats
		for range time.Tick(20 * time.Millisecond) {
			if runtime.ReadMemStats(&s); s.HeapAlloc > 1<<30 {
				fmt.Println("\nrunaway parse in PKG: the heap passed 1 GiB")
				os.Exit(1)
			}
		}
	}()
	os.Exit(m.Run())
}
`

// fixtureFastTier checks an entry point with a fast tier (fastTierEntry), here Recognize, against the exact one,
// on each input in both position units:
//   - ParseValue returns the value of the exact tier, with its ranges;
//   - Recognize returns the error of the exact tier, reports its compute units and leaves its memo
//     (SetMemoReport), less the diagnostics of the entries (memo);
//   - without a compute limit, a report or a context, where the parse has no limit control,
//     Recognize returns the error of the exact tier and leaves its memo, and the fast tier itself
//     completes the inputs that the exact tier accepts and only those;
//   - the fast tier itself (StartFast, FinishFast) completes every input that the exact tier accepts,
//     and bails out on every input that it rejects;
//   - on a rejected input of eu units, both tiers return the same error under the Compute limits
//     eu and eu-1;
//   - on an accepted input of eu units, under every Compute limit up to eu (eu and eu-1 only past
//     4096 units), both tiers return the same error, with the same Used where the limit stops the
//     parse, and the fast tier itself reports it: the checks of the fast tier, those of the host's
//     memo doors and walks of sites included, fall where the exact tier's do, with the same count;
//   - on an accepted input, under the Depth limit of its deepest nesting and one less, both tiers
//     return the same error, and the fast tier itself reports it: the nesting count of the fast tier
//     is the exact tier's, through calls that the memo answers;
//   - a finite Memory limit selects the exact tier, and both parsers decide it alike;
//   - under each Depth limit of the case, both parsers return the same error and units, and the fast
//     tier itself completes an accepted input, reports the error of an interrupted one and bails out
//     on any other.
const fixtureFastTier = `package PKG

import (
	"errors"
	"fmt"
	"regexp"
	"testing"

	sxirruntime "syntaxir.dev/sxir/pkg/runtime"
	sxirinput "syntaxir.dev/sxir/pkg/runtime/input"
	"syntaxir.dev/sxir/pkg/runtime/libgo"
)

var inputs = []string{
INPUTS}

var depths = []uint64{DEPTHS}

func same(a, b error) bool { return fmt.Sprint(a) == fmt.Sprint(b) }

// diagnostics are the farthest failure and the expectations of a memo entry, which the fast tier
// does not record (it builds no expectation records) and which only the error of a failed parse
// reads, which the exact tier builds when it parses again.
var diagnostics = regexp.MustCompile(" far \\d+ expected \\[[^\\]]*\\]")

// memo returns a memo report without the diagnostics of its entries.
func memo(report string) string { return diagnostics.ReplaceAllString(report, "") }

func TestFastTier(t *testing.T) {
	completed, limited := 0, 0
	for _, in := range inputs {
		for _, unit := range []sxirinput.PositionUnit{sxirinput.CodePoints, sxirinput.Bytes} {
			u := sxirruntime.WithUnit(unit)
			var fu, eu uint64
			var fm, em string
			libgo.SetMemoReport(&fm)
			ferr := fast(in, u, sxirruntime.WithComputeReport(&fu))
			libgo.SetMemoReport(&em)
			eerr := exact(in, u, sxirruntime.WithComputeReport(&eu))
			libgo.SetMemoReport(nil)
			if !same(ferr, eerr) || fu != eu {
				t.Errorf("%q %v: fast %v (%d units), exact %v (%d units)", in, unit, ferr, fu, eerr, eu)
			}
			if fv, ev := values(); fv != ev {
				t.Errorf("%q %v: the value of the fast tier\n%s\nthe value of the exact tier\n%s", in, unit, fv, ev)
			}
			if memo(fm) != memo(em) {
				t.Errorf("%q %v: the memo of the fast tier\n%s\nthe memo of the exact tier\n%s", in, unit, fm, em)
			}
			for _, depth := range depths {
				l := sxirruntime.WithLimits(sxirruntime.Limits{Depth: depth})
				var fu, eu uint64
				ferr := fast(in, u, l, sxirruntime.WithComputeReport(&fu))
				eerr := exact(in, u, l, sxirruntime.WithComputeReport(&eu))
				if !same(ferr, eerr) || fu != eu {
					t.Errorf("%q %v, depth limit %d: fast %v (%d units), exact %v (%d units)", in, unit, depth, ferr, fu, eerr, eu)
				}
				interrupted := errors.Is(eerr, sxirruntime.ErrLimit)
				if interrupted {
					limited++
				}
				err, done := fastOnly(in, u, l)
				if done != (eerr == nil || interrupted) || done && !same(err, eerr) {
					t.Errorf("%q %v, depth limit %d: the fast tier reported %v, done %v, for %v of the exact tier", in, unit, depth, err, done, eerr)
				}
			}
			// No compute limit, report or context: the parse has no limit control, and a literal set
			// is tested at once.
			unlimited := sxirruntime.WithLimits(sxirruntime.Limits{Compute: sxirruntime.Unlimited})
			fm, em = "", ""
			libgo.SetMemoReport(&fm)
			ferrU := fast(in, u, unlimited)
			libgo.SetMemoReport(&em)
			eerrU := exact(in, u, unlimited)
			libgo.SetMemoReport(nil)
			if !same(ferrU, eerrU) || !same(eerrU, eerr) || memo(fm) != memo(em) {
				t.Errorf("%q %v, no limit control: fast %v, exact %v, with controls %v\nthe memo of the fast tier\n%s\nthe memo of the exact tier\n%s", in, unit, ferrU, eerrU, eerr, fm, em)
			}
			if fv, ev := values(); fv != ev {
				t.Errorf("%q %v, no limit control: the value of the fast tier\n%s\nthe value of the exact tier\n%s", in, unit, fv, ev)
			}
			if err, done := fastOnly(in, u, unlimited); eerr == nil != (done && err == nil) {
				t.Errorf("%q %v, no limit control: the fast tier reported %v, done %v, for %v of the exact tier", in, unit, err, done, eerr)
			}
			err, done := fastOnly(in, u)
			switch {
			case eerr == nil && (!done || err != nil):
				t.Errorf("%q %v: the fast tier did not complete an accepted input: %v, done %v", in, unit, err, done)
			case eerr != nil && done:
				t.Errorf("%q %v: the fast tier completed a rejected input: %v", in, unit, err)
			}
			if eerr != nil && eu > 0 {
				// A rejected input: the fast tier bails out, and both parsers decide the compute limit
				// at its units and one below them alike.
				for _, limit := range []uint64{eu, eu - 1} {
					l := sxirruntime.WithLimits(sxirruntime.Limits{Compute: limit})
					if ferr, eerr := fast(in, u, l), exact(in, u, l); !same(ferr, eerr) {
						t.Errorf("%q %v, compute limit %d of %d units: fast %v, exact %v", in, unit, limit, eu, ferr, eerr)
					}
				}
			}
			if eerr != nil || eu == 0 {
				continue
			}
			completed++
			limits := []uint64{eu, eu - 1}
			if eu <= 4096 {
				limits = limits[:0]
				for l := uint64(1); l <= eu; l++ {
					limits = append(limits, l)
				}
			}
			for _, limit := range limits {
				l := sxirruntime.WithLimits(sxirruntime.Limits{Compute: limit})
				ferr, eerr := fast(in, u, l), exact(in, u, l)
				if !same(ferr, eerr) || (limit < eu) != errors.Is(ferr, sxirruntime.ErrLimit) {
					t.Errorf("%q %v, compute limit %d of %d units: fast %v, exact %v", in, unit, limit, eu, ferr, eerr)
				}
				if err, done := fastOnly(in, u, l); !done || !same(err, eerr) {
					t.Errorf("%q %v, compute limit %d of %d units: the fast tier reported %v, done %v", in, unit, limit, eu, err, done)
				}
			}
			// The deepest nesting: the least Depth limit that the exact tier accepts the input under
			// (a zero limit selects the default).
			peak := uint64(1)
			for exact(in, u, sxirruntime.WithLimits(sxirruntime.Limits{Depth: peak})) != nil {
				peak++
			}
			for _, depth := range []uint64{peak, peak - 1} {
				if depth == 0 {
					continue
				}
				l := sxirruntime.WithLimits(sxirruntime.Limits{Depth: depth})
				ferr, eerr := fast(in, u, l), exact(in, u, l)
				if !same(ferr, eerr) || (depth < peak) != errors.Is(ferr, sxirruntime.ErrLimit) {
					t.Errorf("%q %v, depth limit %d of %d: fast %v, exact %v", in, unit, depth, peak, ferr, eerr)
				}
				if err, done := fastOnly(in, u, l); !done || !same(err, eerr) {
					t.Errorf("%q %v, depth limit %d of %d: the fast tier reported %v, done %v", in, unit, depth, peak, err, done)
				}
			}
			for _, memory := range []uint64{1, 1 << 30} {
				l := sxirruntime.WithLimits(sxirruntime.Limits{Memory: memory})
				if starts(in, u, l) {
					t.Errorf("%q %v: the fast tier ran under the Memory limit %d", in, unit, memory)
				}
				if ferr, eerr := fast(in, u, l), exact(in, u, l); !same(ferr, eerr) {
					t.Errorf("%q %v, Memory limit %d: fast %v, exact %v", in, unit, memory, ferr, eerr)
				}
			}
		}
	}
	if ACCEPTS && completed == 0 {
		t.Fatal("no input was accepted: the checks of the fast tier are void")
	}
	if len(depths) > 0 && limited == 0 {
		t.Fatal("no input reaches a depth limit: its checks are void")
	}
}
`

// fixtureFastTierOrdinary checks a recognizer with a fast tier generated without limit controls
// against the exact one, on each input in both position units: Recognize returns the error of the
// exact tier, and the fast tier itself completes the inputs that the exact tier accepts and only
// those. Under each Depth limit of the case, it checks what fixtureFastTier checks but the units.
const fixtureFastTierOrdinary = `package PKG

import (
	"errors"
	"fmt"
	"testing"

	sxirruntime "syntaxir.dev/sxir/pkg/runtime"
	sxirinput "syntaxir.dev/sxir/pkg/runtime/input"
)

var inputs = []string{
INPUTS}

var depths = []uint64{DEPTHS}

func TestFastTierOrdinary(t *testing.T) {
	completed, limited := 0, 0
	for _, in := range inputs {
		for _, unit := range []sxirinput.PositionUnit{sxirinput.CodePoints, sxirinput.Bytes} {
			u := sxirruntime.WithUnit(unit)
			ferr, eerr := fast(in, u), exact(in, u)
			if fmt.Sprint(ferr) != fmt.Sprint(eerr) {
				t.Errorf("%q %v: fast %v, exact %v", in, unit, ferr, eerr)
			}
			if fv, ev := values(); fv != ev {
				t.Errorf("%q %v: the value of the fast tier\n%s\nthe value of the exact tier\n%s", in, unit, fv, ev)
			}
			err, done := fastOnly(in, u)
			if eerr == nil != (done && err == nil) {
				t.Errorf("%q %v: the fast tier reported %v, done %v, for %v of the exact tier", in, unit, err, done, eerr)
			}
			if eerr == nil {
				completed++
			}
			for _, depth := range depths {
				l := sxirruntime.WithLimits(sxirruntime.Limits{Depth: depth})
				ferr, eerr := fast(in, u, l), exact(in, u, l)
				if fmt.Sprint(ferr) != fmt.Sprint(eerr) {
					t.Errorf("%q %v, depth limit %d: fast %v, exact %v", in, unit, depth, ferr, eerr)
				}
				interrupted := errors.Is(eerr, sxirruntime.ErrLimit)
				if interrupted {
					limited++
				}
				err, done := fastOnly(in, u, l)
				if done != (eerr == nil || interrupted) || done && fmt.Sprint(err) != fmt.Sprint(eerr) {
					t.Errorf("%q %v, depth limit %d: the fast tier reported %v, done %v, for %v of the exact tier", in, unit, depth, err, done, eerr)
				}
			}
		}
	}
	if ACCEPTS && completed == 0 {
		t.Fatal("no input was accepted: the checks of the fast tier are void")
	}
	if len(depths) > 0 && limited == 0 {
		t.Fatal("no input reaches a depth limit: its checks are void")
	}
}
`

// fixtureOracle checks which inputs of the fixture beside it Recognize accepts against the outcomes of
// the reference evaluator.
const fixtureOracle = `package PKG

import "testing"

var accepted = []struct {
	in   string
	want bool
}{
ACCEPTED}

func TestOracle(t *testing.T) {
	for _, a := range accepted {
		if err := Recognize(a.in); (err == nil) != a.want {
			t.Errorf("%q: Recognize returned %v, and the whole input matches: %t", a.in, err, a.want)
		}
	}
}
`

// fixtureExactOnly checks a recognizer printed with go-fast-tier that has no fast tier: Recognize
// returns what the exact recognizer returns.
const fixtureExactOnly = `package PKG

import (
	"fmt"
	"testing"

	sxirruntime "syntaxir.dev/sxir/pkg/runtime"
)

var inputs = []string{
INPUTS}

func TestExactOnly(t *testing.T) {
	for _, in := range inputs {
		var fu, eu uint64
		ferr := fast(in, sxirruntime.WithComputeReport(&fu))
		eerr := exact(in, sxirruntime.WithComputeReport(&eu))
		if fmt.Sprint(ferr) != fmt.Sprint(eerr) || fu != eu {
			t.Errorf("%q: %v (%d units), exact %v (%d units)", in, ferr, fu, eerr, eu)
		}
		if fv, ev := values(); fv != ev {
			t.Errorf("%q: the value %s, exact %s", in, fv, ev)
		}
	}
}
`

// fixtureExactOnlyOrdinary is fixtureExactOnly for recognizers generated without limit controls,
// which report no compute units.
const fixtureExactOnlyOrdinary = `package PKG

import (
	"fmt"
	"testing"

)

var inputs = []string{
INPUTS}

func TestExactOnly(t *testing.T) {
	for _, in := range inputs {
		if ferr, eerr := fast(in), exact(in); fmt.Sprint(ferr) != fmt.Sprint(eerr) {
			t.Errorf("%q: %v, exact %v", in, ferr, eerr)
		}
		if fv, ev := values(); fv != ev {
			t.Errorf("%q: the value %s, exact %s", in, fv, ev)
		}
	}
}
`

package print_test

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/backend/codegen/golang/print"
	"syntaxir.dev/sxir/internal/testing/childexec"
	"syntaxir.dev/sxir/internal/testing/codegentest"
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
// through the memo, and on the corpus grammars JSON and CSV with their example inputs.
func TestFastTierParity(t *testing.T) {
	t.Parallel()
	codegentest.NeedsBudgetControls(t)
	if testing.Short() {
		t.Skip("builds and runs generated parsers")
	}
	cases := []fastTierCase{{name: "sites", src: fastTierGrammar, inputs: fastTierInputs(), fast: true}}
	for _, name := range []string{"json", "csv"} {
		cases = append(cases, corpusFastTierCase(t, name, true))
	}
	if failed := runFastTierFixture(t, cases); len(failed) > 0 {
		t.Fatalf("fast tier fixture: %v failed", failed)
	}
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

// runFastTierFixture generates, for each case, a recognizer with go-fast-tier and one without, and
// runs fixtureFastTier on the inputs of the case. A recognizer that has no fast tier must say why in
// its code, and must then be the exact one. It returns the names of the cases whose checks failed,
// and fails the test if a recognizer does not build.
func runFastTierFixture(t *testing.T, cases []fastTierCase) []string {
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
	entry := regexp.MustCompile(`StartFast\(recRules\[(\d+)\], input, opts\); ok \{\n\t*if err, done := (?:rt\.)?FinishFast\(p, (fast\d+)\)`)
	for i, c := range cases {
		g, err := parseTest(c.src)
		if err != nil {
			t.Fatal(err)
		}
		// The names of the packages are not those of generated functions (e1 is a rule body's).
		fast, exact := fmt.Sprintf("fastcase%d", i), fmt.Sprintf("exactcase%d", i)
		// The grammars of the fixtures without an @start rule start at main.
		startRule := ""
		if !strings.Contains(c.src, "@start") {
			startRule = "main"
		}
		start, run := "", ""
		for pkg, opt := range map[string]map[string]int{fast: {print.FastTier: 1}, exact: nil} {
			restore := func() {}
			if pkg == fast && c.mutant != "" {
				restore = print.SetFastLowering(c.mutant, false)
			}
			// GenerateRaw, not GenerateCode: a parser that asks for expectations runs the exact tier only.
			files, err := codegentest.GenerateRaw(t, g, common.GenOptions{Package: pkg, Start: startRule, RecognizeOnly: true, Lib: common.LibImport, KeepComments: true, Opt: opt})
			restore()
			if err != nil {
				t.Fatal(err)
			}
			code := codegentest.MergeGenerated(files)
			switch {
			case pkg == exact && strings.Contains(string(code), "StartFast"):
				t.Fatalf("%s: the parser without go-fast-tier runs the fast tier", c.name)
			case pkg == exact:
			case entry.Match(code):
				m := entry.FindSubmatch(code)
				start, run = string(m[1]), string(m[2])
			case c.fast:
				t.Fatalf("%s: the parser with go-fast-tier has no fast tier", c.name)
			case !strings.Contains(string(code), "Recognize has no fast tier: "):
				t.Fatalf("%s: the parser with go-fast-tier has no fast tier and does not say why", c.name)
			}
			write(pkg+"/parser.go", string(code))
		}
		var inputs strings.Builder
		for _, in := range c.inputs {
			fmt.Fprintf(&inputs, "\t%q,\n", in)
		}
		fixture := fixtureFastTier
		if run == "" {
			fixture = fixtureExactOnly
		}
		write(fast+"/fast_test.go", strings.NewReplacer("PKG", fast, "EXACT", exact, "START", start, "RUN", run, "ACCEPTS", fmt.Sprint(c.fast), "INPUTS", inputs.String()).Replace(fixture))
	}
	write("go.mod", codegentest.GoMod("fixture"))
	cmd := childexec.Command("go", "test", "-count=1", "./...")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GOTOOLCHAIN=local", codegentest.GoFlagsEnv)
	out, err := cmd.CombinedOutput()
	if strings.Contains(string(out), "[build failed]") || strings.Contains(string(out), "[setup failed]") {
		t.Fatalf("fast tier fixture does not build: %v\n%s", err, out)
	}
	var failed []string
	for i, c := range cases {
		if regexp.MustCompile(`(?m)^FAIL\tfixture/fastcase` + fmt.Sprint(i) + `\t`).Match(out) {
			failed = append(failed, c.name)
		}
	}
	if err != nil && len(failed) == 0 {
		t.Fatalf("fast tier fixture: %v\n%s", err, out)
	}
	if len(failed) > 0 && cases[0].mutant == "" {
		t.Logf("%s", out)
	}
	return failed
}

// TestFastTierMutants checks that TestFastTierParity detects each lowering of the fast tier's
// printer left out (print.FastLowerings): the recognizer of the grammar of sites printed without
// it fails the checks of fixtureFastTier.
func TestFastTierMutants(t *testing.T) {
	// The lowerings are switched for the whole package while a mutant is printed, so this test does
	// not run in parallel with the others, which run after it.
	codegentest.NeedsBudgetControls(t)
	if testing.Short() {
		t.Skip("builds and runs generated parsers")
	}
	var cases []fastTierCase
	for _, name := range print.FastLowerings() {
		cases = append(cases, fastTierCase{name: name, src: fastTierGrammar, inputs: fastTierInputs(), fast: true, mutant: name})
	}
	failed := runFastTierFixture(t, cases)
	for _, c := range cases {
		if !slices.Contains(failed, c.name) {
			t.Errorf("the recognizer without the lowering %s passes the parity checks", c.name)
		}
	}
}

// fixtureFastTier checks a recognizer with a fast tier against the exact one, on each input in both
// position units:
//   - Recognize returns the error of the exact tier and reports its compute units;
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
//   - a finite Memory limit selects the exact tier, and both parsers decide it alike.
const fixtureFastTier = `package PKG

import (
	"errors"
	"fmt"
	"testing"

	"fixture/EXACT"
	sxirruntime "syntaxir.dev/sxir/pkg/runtime"
	sxirinput "syntaxir.dev/sxir/pkg/runtime/input"
	"syntaxir.dev/sxir/pkg/runtime/libgo"
)

var inputs = []string{
INPUTS}

// fastOnly runs the fast tier alone.
func fastOnly(in string, opts ...sxirruntime.ParseOption) (error, bool) {
	p, ok := libgo.StartFast(recRules[START], in, opts)
	if !ok {
		return nil, false
	}
	return libgo.FinishFast(p, RUN)
}

func same(a, b error) bool { return fmt.Sprint(a) == fmt.Sprint(b) }

func TestFastTier(t *testing.T) {
	completed := 0
	for _, in := range inputs {
		for _, unit := range []sxirinput.PositionUnit{sxirinput.CodePoints, sxirinput.Bytes} {
			u := sxirruntime.WithUnit(unit)
			var fu, eu uint64
			ferr := Recognize(in, u, sxirruntime.WithComputeReport(&fu))
			eerr := EXACT.Recognize(in, u, sxirruntime.WithComputeReport(&eu))
			if !same(ferr, eerr) || fu != eu {
				t.Errorf("%q %v: fast %v (%d units), exact %v (%d units)", in, unit, ferr, fu, eerr, eu)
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
					if ferr, eerr := Recognize(in, u, l), EXACT.Recognize(in, u, l); !same(ferr, eerr) {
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
				ferr, eerr := Recognize(in, u, l), EXACT.Recognize(in, u, l)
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
			for EXACT.Recognize(in, u, sxirruntime.WithLimits(sxirruntime.Limits{Depth: peak})) != nil {
				peak++
			}
			for _, depth := range []uint64{peak, peak - 1} {
				if depth == 0 {
					continue
				}
				l := sxirruntime.WithLimits(sxirruntime.Limits{Depth: depth})
				ferr, eerr := Recognize(in, u, l), EXACT.Recognize(in, u, l)
				if !same(ferr, eerr) || (depth < peak) != errors.Is(ferr, sxirruntime.ErrLimit) {
					t.Errorf("%q %v, depth limit %d of %d: fast %v, exact %v", in, unit, depth, peak, ferr, eerr)
				}
				if err, done := fastOnly(in, u, l); !done || !same(err, eerr) {
					t.Errorf("%q %v, depth limit %d of %d: the fast tier reported %v, done %v", in, unit, depth, peak, err, done)
				}
			}
			for _, memory := range []uint64{1, 1 << 30} {
				l := sxirruntime.WithLimits(sxirruntime.Limits{Memory: memory})
				if _, ok := libgo.StartFast(recRules[START], in, []sxirruntime.ParseOption{u, l}); ok {
					t.Errorf("%q %v: the fast tier ran under the Memory limit %d", in, unit, memory)
				}
				if ferr, eerr := Recognize(in, u, l), EXACT.Recognize(in, u, l); !same(ferr, eerr) {
					t.Errorf("%q %v, Memory limit %d: fast %v, exact %v", in, unit, memory, ferr, eerr)
				}
			}
		}
	}
	if ACCEPTS && completed == 0 {
		t.Fatal("no input was accepted: the checks of the fast tier are void")
	}
}
`

// fixtureExactOnly checks a recognizer printed with go-fast-tier that has no fast tier: Recognize
// returns what the exact recognizer returns.
const fixtureExactOnly = `package PKG

import (
	"fmt"
	"testing"

	"fixture/EXACT"
	sxirruntime "syntaxir.dev/sxir/pkg/runtime"
)

var inputs = []string{
INPUTS}

func TestExactOnly(t *testing.T) {
	for _, in := range inputs {
		var fu, eu uint64
		ferr := Recognize(in, sxirruntime.WithComputeReport(&fu))
		eerr := EXACT.Recognize(in, sxirruntime.WithComputeReport(&eu))
		if fmt.Sprint(ferr) != fmt.Sprint(eerr) || fu != eu {
			t.Errorf("%q: %v (%d units), exact %v (%d units)", in, ferr, fu, eerr, eu)
		}
	}
}
`

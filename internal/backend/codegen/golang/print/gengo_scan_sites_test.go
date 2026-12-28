package print_test

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/testing/childexec"
	"syntaxir.dev/sxir/internal/testing/codegentest"
)

// TestScanSitesGeneratedMatchEngine checks that generated parsers, whose repetitions of one
// character record and reuse their walks at scan sites, give the engine's results on the scan-site
// grammars: values and syntax errors with their expectations, from the Node and typed entry points.
func TestScanSitesGeneratedMatchEngine(t *testing.T) {
	t.Parallel()
	codegentest.EachMode(t, testScanSitesGeneratedMatchEngine)
}

func testScanSitesGeneratedMatchEngine(t *testing.T) {
	goBin := skipRunsGoBin(t)
	cases := codegentest.ScanSiteCases(40)
	codegentest.GeneratedParsersCorpus(t, goBin, cases, common.GenOptions{})
	codegentest.GeneratedTypesCorpus(t, goBin, cases, common.GenOptions{})
}

// TestScanSitesGeneratedStream checks a generated stream whose elements restart walks of scan
// sites over input long enough for the stream to drop records at its commits.
func TestScanSitesGeneratedStream(t *testing.T) {
	t.Parallel()
	codegentest.EachMode(t, testScanSitesGeneratedStream)
}

func testScanSitesGeneratedStream(t *testing.T) {
	goBin := skipRunsGoBin(t)
	unit := strings.Repeat("a", 40) + "?" + strings.Repeat("b", 20) + "!" + strings.Repeat(" ", 30) + "w"
	cases := []codegentest.Case{{Name: "scan sites", Src: `rule main = (r "!" / r "?" / s "w" / [ab ])* #stream $$
rule r = [ab]*
rule s = xs:[ ]+ => text($xs)`, Inputs: []string{strings.Repeat(unit, 50), strings.Repeat(unit, 50) + "c"}}}
	testGeneratedStreams(t, goBin, cases, common.GenOptions{})
}

// scanSiteMutations are the changes of the embedded library for the negative controls: walks that
// never take a record, lists of walks that took a record that start one element late, and walks that keep one record, at
// their start, in place of the records of their crossings. In "reads are units" each character that
// the library reads counts a unit, to measure the reads of a parse, and in "guards read on" the
// guards through trivia take no record as well.
var scanSiteMutations = map[string][][2]string{
	"never reuse": {{
		"	if rec, ok := p.strideTable(site)[off]; ok {\n",
		"	if rec, ok := p.strideTable(site)[off]; ok && off < 0 {\n",
	}},
	"late list": {{
		"p.skipMut(scanElemIndex)",
		"!p.skipMut(scanElemIndex)",
	}},
	"start records": {{
		"p.skipMut(scanStartRecords)",
		"!p.skipMut(scanStartRecords)",
	}},
	"reads are units": readsAreUnits,
	"guards read on": append([][2]string{{
		"	if rec, ok := p.strideTable(site)[p.Pos]; ok {\n",
		"	if rec, ok := p.strideTable(site)[p.Pos]; ok && site < 0 {\n",
	}}, readsAreUnits...),
}

var readsAreUnits = [][2]string{
	{"func (p *Parser) Peek() (rune, int, bool) {\n", "func (p *Parser) Peek() (rune, int, bool) {\n\tp.Units++\n"},
	{"func (p *Parser) PeekOrdinary() (rune, int, bool) {\n", "func (p *Parser) PeekOrdinary() (rune, int, bool) {\n\tp.Units++\n"},
}

// scanSiteSpends builds the parsers of the sources with the embedded library changed by mutation
// (none if "") and returns, for each source, the least budget of the parse of each of its inputs
// and the results of the parses.
func scanSiteSpends(t *testing.T, goBin string, sources []string, inputs [][]string, mutation string) (spends [][]uint64, results []string) {
	t.Helper()
	dir := t.TempDir()
	write := func(name string, content []byte) {
		path := filepath.Join(dir, filepath.FromSlash(name))
		os.MkdirAll(filepath.Dir(path), 0o755)
		if err := os.WriteFile(path, content, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("go.mod", []byte(codegentest.GoMod("scanlin")))
	var imports, entries strings.Builder
	mutated := mutation == ""
	for i, src := range sources {
		g, err := parseTest(src)
		if err != nil {
			t.Fatalf("%s: %v", src, err)
		}
		pkg := fmt.Sprintf("g%d", i)
		files, err := codegentest.Generate(t, g, common.GenOptions{Module: "scanlin/" + pkg, Package: pkg, Start: "main", Lib: common.LibEmbed})
		if err != nil {
			t.Fatalf("%s: %v", src, err)
		}
		for _, f := range files {
			content := string(f.Content)
			if strings.Contains(f.Path, "libgo/") && mutation != "" {
				// The library of a parser holds only what the parser uses, so a mutation of the lists of
				// walks applies only to the parsers whose walks build values.
				for _, r := range scanSiteMutations[mutation] {
					mutated = mutated || strings.Contains(content, r[0])
					content = strings.ReplaceAll(content, r[0], r[1])
				}
			}
			write(pkg+"/"+f.Path, []byte(content))
		}
		fmt.Fprintf(&imports, "\t%q\n", "scanlin/"+pkg)
		fmt.Fprintf(&entries, `	{%#v, func(s string, budget uint64) (bool, string) {
		n, err := %[2]s.Parse(s, %[2]s.WithLimits(%[2]s.Limits{Compute: budget}))
		j, _ := json.Marshal(n)
		return errors.Is(err, %[2]s.ErrLimit), string(j) + " " + fmt.Sprint(err)
	}},
`, inputs[i], pkg)
	}
	if !mutated {
		t.Fatalf("mutation %s: its text is in the library of no parser", mutation)
	}
	write("main.go", []byte(`package main

import (
	"encoding/json"
	"errors"
	"fmt"

`+imports.String()+`)

var entries = []struct {
	inputs []string
	parse  func(string, uint64) (bool, string)
}{
`+entries.String()+`}

func main() {
	for _, e := range entries {
		for _, s := range e.inputs {
			lo, hi := uint64(1), uint64(1)
			for {
				if limited, _ := e.parse(s, hi); !limited {
					break
				}
				lo, hi = hi+1, hi*2
			}
			for lo < hi {
				mid := (lo + hi) / 2
				if limited, _ := e.parse(s, mid); limited {
					lo = mid + 1
				} else {
					hi = mid
				}
			}
			_, r := e.parse(s, 1<<40)
			fmt.Printf("%d %q\n", lo, r)
		}
	}
}
`))
	cmd := childexec.Command(goBin, "run", ".")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), codegentest.GoFlagsEnv, "GOTOOLCHAIN=local")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	lines := strings.Split(strings.TrimSuffix(string(out), "\n"), "\n")
	for _, in := range inputs {
		var row []uint64
		for range in {
			if len(lines) == 0 {
				t.Fatalf("missing output lines:\n%s", out)
			}
			spend, result, ok := strings.Cut(lines[0], " ")
			v, err := strconv.ParseUint(spend, 10, 64)
			if !ok || err != nil {
				t.Fatalf("malformed line %q", lines[0])
			}
			row = append(row, v)
			results = append(results, result)
			lines = lines[1:]
		}
		spends = append(spends, row)
	}
	return spends, results
}

// TestScanSitesGeneratedLinear checks that grammars which restart a walk of a scan site at one
// position once for each level of a nest, by a rule called at the same position and by the calling
// rule itself, spend a budget linear in the input in generated parsers, that walks that never take
// a record make them quadratic and give the same results, and that lists of walks that took
// a record change the results when they start one element late.
func TestScanSitesGeneratedLinear(t *testing.T) {
	t.Parallel()
	codegentest.EachMode(t, testScanSitesGeneratedLinear)
}

func testScanSitesGeneratedLinear(t *testing.T) {
	goBin := skipRunsGoBin(t)
	codegentest.NeedsBudgetControls(t)
	sources := []string{
		"rule main = e \" \" ws $$\nrule e = \"(\" e? (ws \")\")?\nrule ws = [ ]*",
		"rule main = e \" \" ws $$\nrule e = \"(\" e? (ws \")\")?\nrule ws = [ ]* #atomic",
		"rule main = e $$\nrule e = \"(\" (e ws \"x\" / e) / \".\"\nrule ws = c:[ ]*",
	}
	sizes := []int{200, 400, 800}
	var inputs [][]string
	for i := range sources {
		var row []string
		for _, n := range sizes {
			if i == 2 {
				row = append(row, strings.Repeat("(", n)+"."+strings.Repeat(" ", n))
			} else {
				row = append(row, strings.Repeat("(", n)+strings.Repeat(" ", n))
			}
		}
		inputs = append(inputs, row)
	}
	slopes := func(row []uint64) (lo, hi float64) {
		lo, hi = math.Inf(1), math.Inf(-1)
		for i := 1; i < len(row); i++ {
			s := math.Log2(float64(row[i]) / float64(row[i-1]))
			lo, hi = min(lo, s), max(hi, s)
		}
		return lo, hi
	}
	spends, results := scanSiteSpends(t, goBin, sources, inputs, "")
	t.Logf("spends at %v: %v", sizes, spends)
	for i, row := range spends {
		if _, hi := slopes(row); hi > 1.2 {
			t.Errorf("%q: spends %v grow faster than linearly", sources[i], row)
		}
	}
	spends, plain := scanSiteSpends(t, goBin, sources, inputs, "never reuse")
	t.Logf("spends of walks that never reuse: %v", spends)
	for i, row := range spends {
		if lo, _ := slopes(row); lo < 1.7 {
			t.Errorf("%q, walks that never reuse: spends %v are not quadratic", sources[i], row)
		}
	}
	for i := range results {
		if results[i] != plain[i] {
			t.Errorf("input %d: records change the result\n got  %s\n want %s", i, results[i], plain[i])
		}
	}
	_, shifted := scanSiteSpends(t, goBin, sources, inputs, "late list")
	differ := false
	for i := range results {
		differ = differ || results[i] != shifted[i]
	}
	if !differ {
		t.Errorf("lists that start one element late change no result")
	}
}

// TestStrideRecordsGeneratedLinear checks that the controls whose walks of a scan site start at
// each position of one run, in rising order, inside a lookahead and in falling order with and
// without values, spend a budget linear in the input in generated parsers, and that walks that
// keep one record, at their start, make them quadratic and give the same results.
func TestStrideRecordsGeneratedLinear(t *testing.T) {
	t.Parallel()
	codegentest.EachMode(t, testStrideRecordsGeneratedLinear)
}

func testStrideRecordsGeneratedLinear(t *testing.T) {
	goBin := skipRunsGoBin(t)
	codegentest.NeedsBudgetControls(t)
	sources := []string{
		"rule main = (a / \"a\")* $$\nrule a = [a]* \"c\"\n",
		"rule main = (\"a\" !rest)* \"a\"* $$\nrule rest = [a]* \"c\"\n",
		"rule main = r / [a]* $$\nrule r = \"a\" r \"b\" / w \"c\"\nrule w = [a]*\n",
		"rule main = x:r / [a]* $$\nrule r = \"a\" y:r \"b\" / x:w \"c\"\nrule w = xs:[a]*\n",
	}
	sizes := []int{200, 400, 800}
	var inputs [][]string
	for range sources {
		var row []string
		for _, n := range sizes {
			row = append(row, strings.Repeat("a", n))
		}
		inputs = append(inputs, row)
	}
	slopes := func(row []uint64) (lo, hi float64) {
		lo, hi = math.Inf(1), math.Inf(-1)
		for i := 1; i < len(row); i++ {
			s := math.Log2(float64(row[i]) / float64(row[i-1]))
			lo, hi = min(lo, s), max(hi, s)
		}
		return lo, hi
	}
	spends, results := scanSiteSpends(t, goBin, sources, inputs, "")
	t.Logf("spends at %v: %v", sizes, spends)
	for i, row := range spends {
		if _, hi := slopes(row); hi > 1.2 {
			t.Errorf("%q: spends %v grow faster than linearly", sources[i], row)
		}
	}
	spends, plain := scanSiteSpends(t, goBin, sources, inputs, "start records")
	t.Logf("spends of walks that keep a record at their start: %v", spends)
	for i, row := range spends {
		if lo, _ := slopes(row); lo < 1.7 {
			t.Errorf("%q, walks that keep a record at their start: spends %v are not quadratic", sources[i], row)
		}
	}
	for i := range results {
		if results[i] != plain[i] {
			t.Errorf("input %d: stride records change the result\n got  %s\n want %s", i, results[i], plain[i])
		}
	}
}

// TestTriviaGuardReadsGeneratedLinear checks that the characters that generated parsers read are linear
// in the input where a guard through trivia is evaluated over one long run again and again: the
// guard takes the stride record that the scan's walk after it takes. Guards that take no record read
// a number of characters quadratic in the input, with the same results.
func TestTriviaGuardReadsGeneratedLinear(t *testing.T) {
	t.Parallel()
	goBin := skipRunsGoBin(t)
	codegentest.NeedsBudgetControls(t)
	var sources []string
	var inputs [][]string
	for _, c := range codegentest.TriviaGuardWorkCases {
		sources = append(sources, c.Src)
		inputs = append(inputs, []string{c.Input(400), c.Input(800), c.Input(1600)})
	}
	growth := func(row []uint64) float64 { return float64(row[2]) / float64(row[1]) }
	spends, results := scanSiteSpends(t, goBin, sources, inputs, "reads are units")
	t.Logf("units and reads: %v", spends)
	for i, row := range spends {
		if growth(row) > 2.4 {
			t.Errorf("%q: the units and reads %v grow faster than linearly", sources[i], row)
		}
	}
	spends, plain := scanSiteSpends(t, goBin, sources, inputs, "guards read on")
	t.Logf("units and reads of guards that take no record: %v", spends)
	for i, row := range spends {
		if growth(row) < 3 {
			t.Errorf("%q, guards that take no record: the units and reads %v are not quadratic", sources[i], row)
		}
	}
	for i := range results {
		if results[i] != plain[i] {
			t.Errorf("input %d: the records that guards take change the result\n got  %s\n want %s", i, results[i], plain[i])
		}
	}
}

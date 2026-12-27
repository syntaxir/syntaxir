package print_test

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/backend/codegen/golang/print"
	"syntaxir.dev/sxir/internal/testing/childexec"
	"syntaxir.dev/sxir/internal/testing/codegentest"
)

// directReadsStretch is the head of the ASCII stretch of a scan loop (scan_stretch.go), which the
// printer writes in place of the library's read when the direct-reads setting is on.
const directReadsStretch = "for uint(p.Pos) < uint(len(p.Src)) && p.Src[p.Pos] < 0x80 {"

// directReadsStop is the stop test inside the stretch: the character read in place, then the break.
// The negative control drops it.
var directReadsStop = regexp.MustCompile(`(?m)(ok = rune\(p\.Src\[p\.Pos\]\), 1, true\n\s*)if [^\n]*\{\n\s*break\n\s*\}\n`)

// directReadsNarrow is the stop test of the stretch with its control characters left out: the second
// negative control, which the inputs with a control character before their quote must kill.
var directReadsNarrow = regexp.MustCompile(`(ok = rune\(p\.Src\[p\.Pos\]\), 1, true\n\s*)if ch == 34 \|\| ch == 92 \|\| ch >= 0 && ch <= 31 \{`)

// directReadsCases is a string run shaped as the JSON grammar's: a loop of a class run and escapes,
// whose class run is a scan loop that prints the ASCII stretch. The inputs are an ASCII run that ends
// inside the input, a run that stops at a quote, a non-ASCII character and an invalid byte before the
// quote, a stop character first, and the empty input.
var directReadsCases = []codegentest.Case{
	{Name: "scan stretch of a string run", Src: `type String = node[string]
@start
rule main String = s:chars $$ => $s
rule chars String = (([^"\\\u{0}-\u{1f}]+ / escape)*) #atomic
rule escape = "\\" (["\\/bfnrt] / "u" hex hex hex hex)
rule hex = [0-9a-fA-F]
`, Inputs: []string{"abcdef", "ab\"", "é\"", "a\xff\"", "\"x", "ab", "", "a\\n\"", "a\x01\""}},
}

// directReadsRun is a decision of the setting in the decisions of a bisection limit.
var directReadsRun = regexp.MustCompile(`opt-bisect: (\d+) run print-go/direct-reads `)

// directReadsGoBin is the go command that builds the generated parsers.
func directReadsGoBin() string { return filepath.Join(runtime.GOROOT(), "bin", "go") }

// generateDirectReads generates the first case of directReadsCases with the options opts under the
// bisection limit (nil for none), and returns the printed source and the decisions of the limit.
func generateDirectReads(t *testing.T, limit *int, opts common.GenOptions) (string, string) {
	t.Helper()
	g, err := parseTest(directReadsCases[0].Src)
	if err != nil {
		t.Fatal(err)
	}
	var dec strings.Builder
	opts.Start, opts.Types, opts.SourceInfo = "main", true, true
	opts.Package, opts.Module = "on", "example.com/on"
	opts.Debug = common.Debug{OptBisectLimit: limit, Output: &dec}
	code, err := codegentest.GenerateCode(t, g, opts)
	if err != nil {
		t.Fatal(err)
	}
	return string(code), dec.String()
}

// TestDirectReadsScanStretchPrinted checks that the stretch is a site of the direct-reads setting: it
// is printed with the setting on and not with it off, and one bisection site prints it. The limit
// before that site prints no stretch, and the limit of the site does.
func TestDirectReadsScanStretchPrinted(t *testing.T) {
	t.Parallel()
	codegentest.PinOrdinary(t)
	on, _ := generateDirectReads(t, nil, common.GenOptions{})
	if !strings.Contains(on, directReadsStretch) {
		t.Fatal("the setting on prints no ASCII stretch")
	}
	off, _ := generateDirectReads(t, nil, common.GenOptions{NoOpt: []string{print.DirectReads}})
	if strings.Contains(off, directReadsStretch) {
		t.Fatal("the setting off prints an ASCII stretch")
	}
	all := 1 << 30
	_, decisions := generateDirectReads(t, &all, common.GenOptions{})
	// The decisions are numbered over all the passes, so the last site of the setting is the largest
	// number among its runs, and the limit of that number runs every site of the setting.
	total := 0
	for _, m := range directReadsRun.FindAllStringSubmatch(decisions, -1) {
		n, _ := strconv.Atoi(m[1])
		total = max(total, n)
	}
	if total == 0 {
		t.Fatalf("no site of the setting is decided:\n%.500s", decisions)
	}
	// The sites run in order under a limit, so the stretch is printed from its site on, and a
	// binary search finds the first limit that prints it.
	printed := func(n int) bool {
		code, _ := generateDirectReads(t, &n, common.GenOptions{})
		return strings.Contains(code, directReadsStretch)
	}
	if !printed(total) {
		t.Fatal("the limit of every site prints no ASCII stretch")
	}
	lo, hi := 0, total // printed(lo) is false and printed(hi) is true
	for hi-lo > 1 {
		mid := (lo + hi) / 2
		if printed(mid) {
			hi = mid
		} else {
			lo = mid
		}
	}
	site := hi
	if printed(site-1) || !printed(site) {
		t.Fatalf("the stretch is not one site: printed at %d and not at %d", site, site-1)
	}
	_, one := generateDirectReads(t, &site, common.GenOptions{})
	if !strings.Contains(one, fmt.Sprintf("opt-bisect: %d run print-go/direct-reads ", site)) {
		t.Fatalf("site %d is not a run of the setting:\n%.500s", site, one)
	}
}

// TestDirectReadsScanStretchParity checks that a parser printed with the direct-reads setting on, whose
// scan loop takes the ASCII stretch, parses the inputs as the engine does: the match, the tree and the
// error with its position.
func TestDirectReadsScanStretchParity(t *testing.T) {
	t.Parallel()
	codegentest.PinOrdinary(t)
	codegentest.GeneratedTypesCorpus(t, directReadsGoBin(), directReadsCases, common.GenOptions{}, 0)
}

// directReadsRuns are the calls of the stretch of a scan loop that counts logical units: at a scan
// site, whose walk stops at the hot span, and elsewhere.
var directReadsRuns = []string{"p.SiteRun(&", "p.ClassRun(&"}

// TestDirectReadsCountedStretchPrinted checks that the scan loops of a parser with limit controls take
// their stretch from the library, as sites of the direct-reads setting: a loop at a scan site stops at
// the hot span, a loop that is no site does not, and with the setting off neither calls it.
func TestDirectReadsCountedStretchPrinted(t *testing.T) {
	t.Parallel()
	codegentest.NeedsBudgetControls(t)
	on, _ := generateDirectReads(t, nil, common.GenOptions{})
	off, _ := generateDirectReads(t, nil, common.GenOptions{NoOpt: []string{print.DirectReads}})
	for _, c := range []struct {
		name, code string
		want       [2]bool
	}{
		{"the setting on", on, [2]bool{true, false}},
		{"the setting off", off, [2]bool{false, false}},
	} {
		for i, call := range directReadsRuns {
			if got := strings.Contains(c.code, call); got != c.want[i] {
				t.Errorf("%s: the parser calls %s: %v, want %v", c.name, call, got, c.want[i])
			}
		}
	}
}

// TestDirectReadsDisabledParity checks the same inputs for a parser printed with the direct-reads
// setting off, whose scan loop reads each character with the library's read and prints no stretch.
func TestDirectReadsDisabledParity(t *testing.T) {
	t.Parallel()
	codegentest.PinOrdinary(t)
	off := common.GenOptions{NoOpt: []string{print.DirectReads}}
	codegentest.GeneratedTypesCorpusTyped(t, directReadsGoBin(), directReadsCases, off, off, 0)
}

// TestDirectReadsStopMutantKilled is the negative control of the parity test: a stretch whose stop
// test is dropped, or narrowed to the quote and the backslash, must disagree with the engine on the
// inputs, so the comparison must report it.
func TestDirectReadsStopMutantKilled(t *testing.T) {
	t.Parallel()
	codegentest.PinOrdinary(t)
	for _, m := range []struct {
		name string
		re   *regexp.Regexp
		repl string
	}{
		{"drops the break", directReadsStop, "$1"},
		{"narrows the stop test", directReadsNarrow, "${1}if ch == 34 || ch == 92 {"},
	} {
		replaced := 0
		mutate := func(src []byte) []byte {
			replaced += len(m.re.FindAll(src, -1))
			return m.re.ReplaceAll(src, []byte(m.repl))
		}
		mismatches := codegentest.GeneratedTypesMismatches(t, directReadsGoBin(), directReadsCases, common.GenOptions{}, mutate, 0)
		if replaced == 0 {
			t.Fatalf("%s: the mutant found no stop test inside a stretch", m.name)
		}
		t.Logf("%s: %d mismatches, first: %.300s", m.name, len(mismatches), strings.Join(mismatches, "\n"))
		if len(mismatches) == 0 {
			t.Errorf("%s: the comparison does not catch the stretch", m.name)
		}
	}
}

// TestDirectReadsReaderInputs checks the inputs of the parity test through the reader entry points, the
// forms whose input is not a string: the parser reads one byte at a time, and its ParseValueReader must
// return the value and the error that ParseValue returns for the same input. Such a parser has no
// stretch to read in place, since its input is not in the source string.
func TestDirectReadsReaderInputs(t *testing.T) {
	t.Parallel()
	codegentest.PinOrdinary(t)
	g, err := parseTest(directReadsCases[0].Src)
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
	code, err := codegentest.GenerateCode(t, g, common.GenOptions{Package: "rd", Module: "codegentest/rd", Start: "main", Types: true})
	if err != nil {
		t.Fatal(err)
	}
	write("rd/parser.go", string(code))
	var inputs strings.Builder
	for _, in := range directReadsCases[0].Inputs {
		fmt.Fprintf(&inputs, "\t%q,\n", in)
	}
	write("main.go", `package main

import (
	"fmt"
	"strings"
	"testing/iotest"

	"codegentest/rd"
)

var inputs = []string{
`+inputs.String()+`}

func main() {
	for _, in := range inputs {
		want, werr := rd.ParseValue(in)
		got, gerr := rd.ParseValueReader(strings.NewReader(in))
		chunked, cerr := rd.ParseValueReader(iotest.OneByteReader(strings.NewReader(in)))
		same := fmt.Sprint(want) == fmt.Sprint(got) && fmt.Sprint(werr) == fmt.Sprint(gerr) &&
			fmt.Sprint(want) == fmt.Sprint(chunked) && fmt.Sprint(werr) == fmt.Sprint(cerr)
		fmt.Printf("%q %t %v %v\n", in, same, werr, cerr)
	}
}
`)
	goBin := filepath.Join(runtime.GOROOT(), "bin", "go")
	bin := filepath.Join(dir, "reader")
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
		t.Fatalf("the reader child process failed: %v\n%s", err, out)
	}
	lines := strings.Split(strings.TrimSpace(string(out)), "\n")
	if len(lines) != len(directReadsCases[0].Inputs) {
		t.Fatalf("the child printed %d lines for %d inputs:\n%s", len(lines), len(directReadsCases[0].Inputs), out)
	}
	for _, line := range lines {
		if !strings.Contains(line, " true ") {
			t.Errorf("the reader entry points differ from ParseValue: %s", line)
		}
	}
}

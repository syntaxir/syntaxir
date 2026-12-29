package print_test

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/testing/childexec"
	"syntaxir.dev/sxir/internal/testing/codegentest"
)

// sequencePeak is a case of TestGeneratedStacksCountOneCallAsMany: a grammar whose start rule drops the
// values of the calls of a rule that follow one another, the text of one call, and the working stacks that
// one call takes into use.
type sequencePeak struct {
	name, grammar, unit string
	typed               bool
	noOpt               []string
	stacks              []string
}

const (
	sequenceLines     = "@start\nrule main = (-u)* !.\nrule u = e \";\"\nrule e = #operators {\n  operand n\n  level { postfix \".\" f:[a-z] => $lhs }\n}\nrule n = d:[0-9] => $d\n"
	sequenceOperators = "@start\nrule main = (-u)* !.\nrule u = e \";\"\nrule e = #operators {\n  operand n\n  level { infix left \"+\" => $lhs }\n}\nrule n = d:[0-9]+ => $d\n"
	sequenceRecursion = "@start\nrule main = (-u)* !.\nrule u = e \";\"\nrule e = e \"+\" n / f\nrule f = e \"-\" n / n\nrule n = [0-9]\n"
	sequenceRecovery  = "@start\nrule main = (-u)* !.\nrule u = (r \"?\") \";\" / \"a\" \"x\" \";\"\nrule r = (\"a\" \"b\") #recover(skip=[^;]*)\n"
	// The rules of the frame cases are left recursive, so that typed generated Go keeps their captures in
	// frames: ten slots, no slots and a frame of their own, and the frames of a repetition.
	sequenceWide  = "@start\nrule main = (-row)* !.\nrule row = row \"!\" / \"(\" a:\"a\"? b:\"b\"? c:\"c\"? d:\"d\"? e:\"e\"? f:\"f\"? g:\"g\"? h:\"h\"? n:row? \")\"\n"
	sequenceEmpty = "@start\nrule main = (-item)* !.\nrule item = item \"!\" / \"(\" item? \")\"\n"
	sequenceLoop  = "@start\nrule main = (-group)* !.\nrule group = group \"!\" / \"[\" (a:\"x\" b:group?)* \"]\"\n"
)

var sequencePeaks = []sequencePeak{
	{name: "node trail", grammar: sequenceOperators, unit: "1+1+1;", stacks: []string{"trail"}},
	{name: "node expectations and growths", grammar: sequenceRecursion, unit: "1+1-1;", stacks: []string{"exp", "gamma"}},
	{name: "node recovered", grammar: sequenceRecovery, unit: "ax;", stacks: []string{"recovered"}},
	{name: "typed trail, saved and line frames", grammar: sequenceLines, unit: "1.a.b;", typed: true, stacks: []string{"trail", "saved", "frames"}},
	{name: "typed expectations and growths", grammar: sequenceRecursion, unit: "1+1-1;", typed: true, stacks: []string{"exp", "gamma"}},
	{name: "typed recovered", grammar: sequenceRecovery, unit: "ax;", typed: true, stacks: []string{"recovered"}},
	{name: "typed wide frames", grammar: sequenceWide, unit: "(abcdefgh)", typed: true, stacks: []string{"frames"}},
	{name: "typed fresh frames of no slots", grammar: sequenceEmpty, unit: "()", typed: true, noOpt: []string{"empty-scopes"}, stacks: []string{"frames"}},
	{name: "typed repetition frames", grammar: sequenceLoop, unit: "[x]", typed: true, stacks: []string{"frames"}},
}

// sequenceStacks are the stacks that the edited library prints, in order.
var sequenceStacks = []string{"trail", "saved", "exp", "gamma", "recovered", "frames"}

// The edits that make the library print the peaks of a parse as it gives its parser up.
var (
	sequenceNodeNote  = [2]string{"func (p *Parser) release() {\n", "func (p *Parser) release() {\n\tprintln(\"peaks\", p.peaks.trail, p.peaks.saved, p.peaks.exp, p.peaks.gamma, p.peaks.recovered, 0)\n"}
	sequenceTypedNote = [2]string{"func (p *TParser) recycle() {\n", "func (p *TParser) recycle() {\n\tprintln(\"peaks\", p.tpeaks.trail, p.tpeaks.saved, p.peaks.exp, p.peaks.gamma, p.peaks.recovered, p.cframes.bytes())\n"}
)

// The negative controls: a library that cuts its stacks without a record, and one whose typed parser does
// not give the capture frames back.
var (
	sequenceNoRecord = [2]string{"\t*peak = max(*peak, len(s))\n\treturn s[:n]", "\treturn s[:n]"}
	sequenceNoRewind = [2]string{"\ta.used = m\n", ""}
)

// TestGeneratedStacksCountOneCallAsMany checks that generated Go, with nodes and with typed values, counts
// each working stack that a call takes into use the same after one call as after twenty that follow one
// another (spec/runtime/parsing.md#memory-limit). Two libraries that break the rule fail it: one that cuts
// its stacks without recording their length, and one whose typed parser keeps the frames of its calls.
func TestGeneratedStacksCountOneCallAsMany(t *testing.T) {
	t.Parallel()
	codegentest.NeedsBudgetControls(t)
	if testing.Short() {
		t.Skip("builds generated parsers")
	}
	for _, c := range sequencePeaks {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			if got := sequenceProblem(t, c, c.stacks, nil); got != "" {
				t.Error(got)
			}
			for _, name := range c.stacks {
				control := &sequenceNoRecord
				if name == "frames" {
					control = &sequenceNoRewind
				}
				got := sequenceProblem(t, c, []string{name}, control)
				if got == "" {
					t.Errorf("the control of %s passes", name)
				}
				t.Log(got)
			}
		})
	}
}

// sequenceProblem builds the parser of the case c with its library changed by edit, parses one call and
// twenty, and returns what the peaks of the stacks break of what TestGeneratedStacksCountOneCallAsMany
// states, or "".
func sequenceProblem(t *testing.T, c sequencePeak, stacks []string, edit *[2]string) string {
	t.Helper()
	g, err := parseTest(c.grammar)
	if err != nil {
		t.Fatal(err)
	}
	files, err := codegentest.Generate(t, g, common.GenOptions{Package: "peak", Module: "stackpeak/peak", Start: "main", Lib: common.LibEmbed, Types: c.typed, NoOpt: c.noOpt})
	if err != nil {
		t.Fatal(err)
	}
	edits := [][2]string{sequenceNodeNote}
	entry := "Parse"
	if c.typed {
		edits, entry = [][2]string{sequenceTypedNote}, "ParseValue"
	}
	if edit != nil {
		edits = append(edits, *edit)
	}
	dir := t.TempDir()
	write := func(name string, data []byte) {
		path := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, data, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("go.mod", []byte(codegentest.GoMod("stackpeak")))
	write("main.go", []byte(fmt.Sprintf(sequenceMain, entry, c.unit)))
	edited := make([]int, len(edits))
	for _, f := range files {
		code := string(f.Content)
		for i, e := range edits {
			edited[i] += strings.Count(code, e[0])
			code = strings.ReplaceAll(code, e[0], e[1])
		}
		write("peak/"+f.Path, []byte(code))
	}
	for i, n := range edited {
		if n != 1 {
			t.Fatalf("the generated files have %d copies of %q, want one", n, edits[i][0])
		}
	}
	build := childexec.Command("go", "build", "-o", "probe", ".")
	build.Dir = dir
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	var peaks [2][]string
	for i, calls := range []int{1, 20} {
		cmd := childexec.Command(filepath.Join(dir, "probe"), strconv.Itoa(calls))
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("%v\n%s", err, out)
		}
		f := strings.Fields(string(out))
		if len(f) != 1+len(sequenceStacks) || f[0] != "peaks" {
			t.Fatalf("output %q", out)
		}
		peaks[i] = f[1:]
	}
	for i, name := range sequenceStacks {
		for _, want := range stacks {
			if name == want && (peaks[0][i] == "0" || peaks[0][i] != peaks[1][i]) {
				return fmt.Sprintf("%s: one call counts %s, twenty count %s", name, peaks[0][i], peaks[1][i])
			}
		}
	}
	return ""
}

// sequenceMain is the program of TestGeneratedStacksCountOneCallAsMany, formatted with the entry point and
// the text of one call: it parses as many calls as its argument says, under no memory limit.
const sequenceMain = `package main

import (
	"os"
	"strconv"
	"strings"

	"stackpeak/peak"
)

func main() {
	n, err := strconv.Atoi(os.Args[1])
	if err != nil {
		panic(err)
	}
	if _, err := peak.%s(strings.Repeat(%q, n)); err != nil {
		panic(err)
	}
}
`

// The negative control of TestGeneratedPooledParserCountsAsNew: a library whose pooled parser keeps the
// peaks of the parse before it.
var pooledPeaksKept = [][2]string{
	{"*p = Parser{idx: idx,", "*p = Parser{peaks: p.peaks, idx: idx,"},
	{"\tp.peaks = stackPeaks{}\n", ""},
}

// TestGeneratedPooledParserCountsAsNew checks that a pooled parser that a large parse under no memory
// limit has used counts a small parse as a new parser does: the smallest Memory under which the small
// parse succeeds is the same before and after. A library that keeps the peaks of the parse before fails it.
func TestGeneratedPooledParserCountsAsNew(t *testing.T) {
	t.Parallel()
	codegentest.NeedsBudgetControls(t)
	if testing.Short() {
		t.Skip("builds a generated parser")
	}
	g, err := parseTest(codegentest.StackPeakGrammar)
	if err != nil {
		t.Fatal(err)
	}
	files, err := codegentest.Generate(t, g, common.GenOptions{Package: "peak", Module: "stackpeak/peak", Start: "main", Lib: common.LibEmbed})
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		name  string
		edits [][2]string
	}{{"library", nil}, {"peaks kept", pooledPeaksKept}} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			write := func(name string, data []byte) {
				path := filepath.Join(dir, filepath.FromSlash(name))
				if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(path, data, 0o644); err != nil {
					t.Fatal(err)
				}
			}
			write("go.mod", []byte(codegentest.GoMod("stackpeak")))
			write("main.go", []byte(fmt.Sprintf(pooledPeakMain, codegentest.StackPeakInputs()[1], codegentest.StackPeakInputs()[0])))
			edited := make([]int, len(c.edits))
			for _, f := range files {
				code := string(f.Content)
				for i, e := range c.edits {
					edited[i] += strings.Count(code, e[0])
					code = strings.ReplaceAll(code, e[0], e[1])
				}
				write("peak/"+f.Path, []byte(code))
			}
			for i, n := range edited {
				if n != 1 {
					t.Fatalf("the generated files have %d copies of %q, want one", n, c.edits[i][0])
				}
			}
			cmd := childexec.Command("go", "run", ".")
			cmd.Dir = dir
			out, err := cmd.CombinedOutput()
			if err != nil {
				t.Fatalf("%v\n%s", err, out)
			}
			f := strings.Fields(string(out))
			if len(f) != 2 {
				t.Fatalf("output %q", out)
			}
			if same := f[0] == f[1]; same != (c.edits == nil) {
				t.Fatalf("a new parser needs %s bytes, a used one %s (the same without the control, another with it)", f[0], f[1])
			}
		})
	}
}

// pooledPeakMain is the program of TestGeneratedPooledParserCountsAsNew, formatted with a small input and
// a larger one: it prints the smallest Memory under which the small one parses, before and after a parse of
// the larger one under no limit, which leaves its parser in the pool.
const pooledPeakMain = `package main

import (
	"fmt"
	"runtime"
	"runtime/debug"

	"stackpeak/peak"
)

const small, large = %q, %q

// minMemory returns the smallest Memory under which the parse of the small input succeeds after before has
// run, by bisection.
func minMemory(before func()) uint64 {
	lo, hi := uint64(0), uint64(1<<40)
	for hi-lo > 1 {
		mid := lo + (hi-lo)/2
		before()
		if _, err := peak.Parse(small, peak.WithLimits(peak.Limits{Compute: peak.Unlimited, Memory: mid})); err == nil {
			hi = mid
		} else {
			lo = mid
		}
	}
	return hi
}

func main() {
	// One processor and no collection keep the parser that a parse releases in the pool.
	runtime.GOMAXPROCS(1)
	debug.SetGCPercent(-1)
	fresh := minMemory(func() {})
	used := minMemory(func() {
		if _, err := peak.Parse(large); err != nil {
			panic(err)
		}
	})
	fmt.Println(fresh, used)
}
`

package print_test

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/middleend/flowplan"
	"syntaxir.dev/sxir/internal/testing/childexec"
	"syntaxir.dev/sxir/internal/testing/codegentest"
)

// sequencePeak is a case of TestGeneratedStacksCountOneCallAsMany: a case of the table that the backends
// share (codegentest.StackSequenceCase) for one of the two forms of generated Go.
type sequencePeak struct {
	codegentest.StackSequenceCase
	typed bool
	noOpt []string
	// Same are calls, of the grammar of the shallow side, that hold what one call of that side does.
	Same []string
}

// The grammars of the cases of the capture frames of typed generated Go. Their rules are left recursive,
// so that typed generated Go keeps their captures in frames: ten slots, no slots and a frame of their own,
// the lines of an Operators Rule, and the frames of a repetition.
const (
	sequenceWide  = "@start\nrule main = (-row)* !.\nrule row = row \"!\" / \"(\" a:\"a\"? b:\"b\"? c:\"c\"? d:\"d\"? e:\"e\"? f:\"f\"? g:\"g\"? h:\"h\"? n:row? \")\"\n"
	sequenceEmpty = "@start\nrule main = (-item)* !.\nrule item = item \"!\" / \"(\" item? \")\"\n"
	sequenceLines = "@start\nrule main = (-u)* !.\nrule u = e \";\"\nrule e = #operators {\n  operand n\n  level { postfix \".\" f:[a-z] => $lhs }\n}\nrule n = d:[0-9] => $d\n"
	sequenceLoop  = "@start\nrule main = (-group)* !.\nrule group = group \"!\" / \"[\" (a:\"x\" b:group?)* \"]\"\n"
)

// sequenceCaptureFrames names the capture frames of typed generated Go among the stacks of a case.
const sequenceCaptureFrames = "captureFrames"

// The sizes of a capture frame of typed generated Go, without its slots, and of each slot.
const frameHeader, frameSlot = 24, 16

// sequencePeaks returns the cases: the shared table in both forms of generated Go, and those of the
// capture frames, where the call of the deeper side holds frames of more slots or more frames.
func sequencePeaks() []sequencePeak {
	var out []sequencePeak
	for _, c := range codegentest.StackSequenceCases() {
		// The end of a rule in generated code, with nodes and with typed values, returns the outermost struct
		// of an action without holding it on the stack. The library's end of a rule, which a parser with
		// nodes has without rule-ends, holds it, as the engine does.
		if slices.Contains(c.Stacks, "created") {
			library := c
			library.Name += ", ended by the library"
			out = append(out, sequencePeak{StackSequenceCase: library, noOpt: []string{flowplan.PassRuleEnds}})
			c.ShallowPeaks, c.DeepPeaks = map[string]int{"created": 2}, map[string]int{"created": 4}
		}
		out = append(out, sequencePeak{StackSequenceCase: c}, sequencePeak{StackSequenceCase: c, typed: true})
	}
	// frames is a case of count frames of slots slots at once, and of deeperCount of them in the deeper call.
	frames := func(name, grammar, unit, deeper string, slots, count, deeperCount int, noOpt ...string) sequencePeak {
		size := frameHeader + slots*frameSlot
		return sequencePeak{StackSequenceCase: codegentest.StackSequenceCase{Name: name, Stacks: []string{sequenceCaptureFrames},
			ShallowPeaks: map[string]int{sequenceCaptureFrames: count * size}, DeepPeaks: map[string]int{sequenceCaptureFrames: deeperCount * size},
			Shallow: codegentest.StackSide{Grammar: grammar, Unit: unit}, Deep: codegentest.StackSide{Grammar: grammar, Unit: deeper}}, typed: true, noOpt: noOpt}
	}
	// The elements of a repetition reuse one frame.
	repetition := frames("repetition frames", sequenceLoop, "[x]", "[x[x[x]]]", 2, 1, 3)
	repetition.Same = []string{"[xxxxxxxxxxxxxxxxxxxx]"}
	for _, c := range codegentest.StackSameCases() {
		out = append(out, sequencePeak{StackSequenceCase: c})
		// An infix operator without captures pushes no trail in typed generated Go.
		if c.Name != "trail" {
			out = append(out, sequencePeak{StackSequenceCase: c, typed: true})
		}
	}
	return append(out,
		// A line of an Operators Rule takes a frame of one slot when the parse tries it, and holds it until the
		// rule ends. The parse passes over the operators that cannot match at the next character, so the ";"
		// after the last operator takes none: the frames are those of the postfix operators in the text, two here.
		sequencePeak{StackSequenceCase: codegentest.StackSequenceCase{Name: "trail, saved and line frames", Stacks: []string{"trail", "saved", sequenceCaptureFrames},
			ShallowPeaks: map[string]int{"trail": 1, "saved": 1, sequenceCaptureFrames: 2 * (frameHeader + frameSlot)},
			Shallow:      codegentest.StackSide{Grammar: sequenceLines, Unit: "1.a.b;"}}, typed: true},
		// A frame of the nine captures for each parenthesis, and one for the rule that the last looks for
		// inside it.
		frames("wide frames", sequenceWide, "(abcdefgh)", "(abcdefgh(abcdefgh))", 9, 2, 3),
		frames("fresh frames of no slots", sequenceEmpty, "()", "((()))", 0, 2, 4, "empty-scopes"),
		// And one, and three in the deeper call.
		frames("line frames", sequenceLines, "1.a;", "1.a.b.c;", 1, 1, 3),
		repetition)
}

// sequenceStacks are the stacks that the edited library prints, in order.
var sequenceStacks = []string{"trail", "saved", "created", "recovered", "exp", "gamma", "frames", "deps", "looks", "obsGuard", "ctxs", "path", sequenceCaptureFrames}

// The edits that make the library print the peaks of a parse as it gives its parser up: at a place that
// the build that pools no parsers (sxir_reference_scratch_pools) runs too.
var (
	sequenceNodeNote = [2]string{"func (p *Parser) release() {\n", "func (p *Parser) release() {\n\tk := p.peaks\n" +
		"\tprintln(\"peaks\", k.trail, k.saved, k.created, k.recovered, k.exp, k.gamma, k.frames, k.deps, k.looks, k.obsGuard, k.ctxs, k.path, 0)\n"}
	sequenceTypedNote = [2]string{"\tdefer func() {\n\t\tif !scratchPools {\n", "\tdefer func() {\n\t\tk, t := p.peaks, p.tpeaks\n" +
		"\t\tprintln(\"peaks\", t.trail, t.saved, t.created, k.recovered, k.exp, k.gamma, k.frames, k.deps, k.looks, k.obsGuard, k.ctxs, k.path, p.cframes.bytes())\n\t\tif !scratchPools {\n"}
)

// The negative controls: a library that cuts its stacks without a record, and one whose typed parser does
// not give the capture frames back, neither the frame taken last at once nor the frames of a call as it ends.
var (
	sequenceNoRecord = [][2]string{{"\t*peak = max(*peak, len(s))\n\treturn s[:n]", "\treturn s[:n]"}}
	sequenceNoRewind = [][2]string{{"\ta.used = m\n", ""},
		{"func (p *TParser) FreeFrame(f *TCaptureFrame) { p.cframes.free(f) }", "func (p *TParser) FreeFrame(f *TCaptureFrame) {}"}}
)

// TestGeneratedStacksCountOneCallAsMany checks that generated Go, with nodes and with typed values, holds
// each working stack at the most it holds at once (spec/runtime/parsing.md#memory-limit): twenty calls that
// follow one another hold what one does, one call holds what its grammar gives, and so does a deeper one. A library that cuts
// its stacks without a record fails it for every stack that a case lists, and one whose typed parser does
// not give the capture frames back fails it for those.
func TestGeneratedStacksCountOneCallAsMany(t *testing.T) {
	t.Parallel()
	codegentest.NeedsBudgetControls(t)
	if testing.Short() {
		t.Skip("builds generated parsers")
	}
	// The cases give the peaks of parses that ask for no expectations, as those of the engine are: with
	// them a record also holds what the calls before it left expected at its position.
	codegentest.OmitExpectations(t)
	for _, c := range sequencePeaks() {
		name := "node " + c.Name
		if c.typed {
			name = "typed " + c.Name
		}
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			for _, p := range sequenceProblems(t, c, nil) {
				t.Error(p)
			}
			// Each control fails for the stacks that it is about.
			recorded := slices.DeleteFunc(slices.Clone(c.Stacks), func(s string) bool { return s == sequenceCaptureFrames })
			for _, control := range []struct {
				edits  [][2]string
				stacks []string
			}{{sequenceNoRecord, recorded}, {sequenceNoRewind, c.Stacks[len(recorded):]}} {
				if len(control.stacks) == 0 {
					continue
				}
				only := c
				only.Stacks = control.stacks
				if got := sequenceProblems(t, only, control.edits); len(got) != len(control.stacks) {
					t.Errorf("the control fails for %q, want each of %q", got, control.stacks)
				}
			}
		})
	}
}

// sequenceProblems returns, for each stack of the case c that does not hold what
// TestGeneratedStacksCountOneCallAsMany states with the library changed by change, what it holds.
func sequenceProblems(t *testing.T, c sequencePeak, change [][2]string) []string {
	t.Helper()
	// peaks builds the parser of side and returns the peaks of the parse of each number of calls.
	peaks := func(side codegentest.StackSide, calls ...int) []map[string]int {
		g, err := parseTest(side.Grammar)
		if err != nil {
			t.Fatal(err)
		}
		files, err := codegentest.Generate(t, g, common.GenOptions{Package: "peak", Module: "stackpeak/peak", Start: "main", Lib: common.LibEmbed, Types: c.typed, NoOpt: c.noOpt})
		if err != nil {
			t.Fatal(err)
		}
		edits := [][2]string{sequenceNodeNote}
		entry, options := "Parse", ""
		if c.typed {
			edits, entry = [][2]string{sequenceTypedNote}, "ParseValue"
		}
		edits = append(edits, change...)
		if c.MissingTokens {
			options = ", peak.WithMissingTokens(100)"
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
		// The errors of inserted tokens come with the result.
		check := "panic(err)"
		if c.MissingTokens {
			check = "_ = err"
		}
		write("main.go", []byte(fmt.Sprintf(sequenceMain, entry, side.Unit, options, check)))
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
		var all []map[string]int
		for _, n := range calls {
			out, err := childexec.Command(filepath.Join(dir, "probe"), strconv.Itoa(n)).CombinedOutput()
			if err != nil {
				t.Fatalf("%v\n%s", err, out)
			}
			f := strings.Fields(string(out))
			if len(f) != 1+len(sequenceStacks) || f[0] != "peaks" {
				t.Fatalf("output %q", out)
			}
			m := map[string]int{}
			for i, name := range sequenceStacks {
				if m[name], err = strconv.Atoi(f[1+i]); err != nil {
					t.Fatalf("output %q", out)
				}
			}
			all = append(all, m)
		}
		return all
	}
	shallow := peaks(c.Shallow, 1, 20)
	for _, unit := range c.Same {
		shallow = append(shallow, peaks(codegentest.StackSide{Grammar: c.Shallow.Grammar, Unit: unit}, 1)...)
	}
	var more map[string]int
	if c.Deep.Grammar != "" {
		more = peaks(c.Deep, 1)[0]
	}
	var problems []string
	for _, s := range c.Stacks {
		want, deeper := c.ShallowPeaks[s], c.DeepPeaks[s]
		wrong := want == 0 || more != nil && (deeper <= want || more[s] != deeper)
		var held []int
		for _, p := range shallow {
			wrong = wrong || p[s] != want
			held = append(held, p[s])
		}
		if wrong {
			problems = append(problems, fmt.Sprintf("%s holds %d after one call, after twenty and after the others, and %d after a deeper one, want %d and %d", s, held, more[s], want, deeper))
		}
	}
	return problems
}

// sequenceMain is the program of TestGeneratedStacksCountOneCallAsMany, formatted with the entry point, the
// text of one call, the options and the statement for an error: it parses as many calls as its argument
// says, under no memory limit.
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
	if _, err := peak.%s(strings.Repeat(%q, n)%s); err != nil {
		%s
	}
}
`

// The negative control of TestGeneratedPooledParserCountsAsNew: a library whose pooled parser keeps the
// peaks of the parse before it.
var pooledPeaksKept = [][2]string{
	{"\t*p = Parser{}\n", "\tpeaks := p.peaks\n\t*p = Parser{}\n\tp.peaks = peaks\n"},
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

// TestGeneratedStreamStacksDoNotDependOnChunks is the engine's TestStreamStacksDoNotDependOnChunks for a
// generated Go stream: it holds the same of each working stack however its input is cut into chunks.
func TestGeneratedStreamStacksDoNotDependOnChunks(t *testing.T) {
	t.Parallel()
	codegentest.NeedsBudgetControls(t)
	if testing.Short() {
		t.Skip("builds a generated parser")
	}
	g, err := parseTest(codegentest.StackStreamGrammar)
	if err != nil {
		t.Fatal(err)
	}
	files, err := codegentest.Generate(t, g, common.GenOptions{Package: "peak", Module: "stackpeak/peak", Start: "main", Lib: common.LibEmbed, Stream: true})
	if err != nil {
		t.Fatal(err)
	}
	// The stream prints what it holds as it returns.
	const units = "\tdefer p.reportUnits()\n"
	edited := 0
	for i, f := range files {
		if f.Path == "internal/libgo/stream.go" {
			edited = strings.Count(string(f.Content), units)
			files[i].Content = []byte(strings.Replace(string(f.Content), units, units+streamNote, 1))
		}
	}
	if edited != 1 {
		t.Fatalf("the generated stream has %d copies of %q, want one", edited, units)
	}
	dir := t.TempDir()
	codegentest.WriteGenerated(t, filepath.Join(dir, "peak"), "", files)
	if err := os.Remove(filepath.Join(dir, "peak", "go.mod")); err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	for name, text := range map[string]string{"go.mod": codegentest.GoMod("stackpeak"), "main.go": fmt.Sprintf(streamChunksMain, codegentest.StackStreamChunks)} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	cmd := childexec.Command("go", "run", ".")
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	lines := strings.Split(strings.TrimSpace(string(out)), "\n")
	if len(lines) != len(codegentest.StackStreamChunks) || !strings.HasPrefix(lines[0], "peaks ") || strings.HasPrefix(lines[0], "peaks 0 ") {
		t.Fatalf("output %q", out)
	}
	for i, got := range lines {
		if got != lines[0] {
			t.Errorf("chunks of %d bytes hold %q, chunks of %d hold %q", codegentest.StackStreamChunks[i], got, codegentest.StackStreamChunks[0], lines[0])
		}
	}
}

// streamNote prints the peaks of the stacks of a stream, growths first.
const streamNote = "\tdefer func() {\n\t\tk := p.peaks\n\t\tprintln(\"peaks\", k.gamma, k.trail, k.saved, k.created, k.recovered, k.exp, k.frames, k.deps, k.looks, k.obsGuard, k.ctxs, k.path)\n\t}()\n"

// streamChunksMain is the program of TestGeneratedStreamStacksDoNotDependOnChunks, formatted with the
// sizes of the chunks: it parses the stream of each under a memory limit that none reaches.
const streamChunksMain = `package main

import (
	"io"
	"strings"

	"stackpeak/peak"
	sxirvalue "syntaxir.dev/sxir/pkg/runtime/value"
)

// chunkReader yields the text s in reads of n bytes, or all of it at once if n is 0.
type chunkReader struct {
	s string
	n int
}

func (r *chunkReader) Read(b []byte) (int, error) {
	if r.s == "" {
		return 0, io.EOF
	}
	n := len(r.s)
	if r.n != 0 {
		n = min(n, r.n)
	}
	n = copy(b, r.s[:n])
	r.s = r.s[n:]
	return n, nil
}

func main() {
	input := strings.Repeat("1+1+1;", 300)
	for _, n := range %#v {
		err := peak.ParseStream(&chunkReader{input, n}, func(sxirvalue.Node) error { return nil }, peak.WithLimits(peak.Limits{Compute: peak.Unlimited, Memory: 1 << 30}))
		if err != nil {
			panic(err)
		}
	}
}
`

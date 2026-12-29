package print_test

import (
	"bytes"
	"context"
	"encoding/gob"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/frontend/check"
	"syntaxir.dev/sxir/internal/runtime/engine"
	"syntaxir.dev/sxir/internal/runtime/limits"
	"syntaxir.dev/sxir/internal/testing/childexec"
	"syntaxir.dev/sxir/internal/testing/codegentest"
	sxirruntime "syntaxir.dev/sxir/pkg/runtime"
	"syntaxir.dev/sxir/pkg/runtime/input"
	"syntaxir.dev/sxir/pkg/runtime/value"
)

// readerGrammar is a grammar of reader runs, whose parser parses streams if stream is set.
type readerGrammar struct {
	src    string
	stream bool
}

// readerLimitGrammars are the grammars of the runs: texts and positions of characters of every
// width; records whose first costs more than the default budget of its input up to its end; a
// character after "a"; a stream of characters; and a literal whose last character a read cuts.
var readerLimitGrammars = []readerGrammar{
	{src: codegentest.ReaderTextCase().Src},
	{src: `rule main = ^^ header items:record* $$
rule header = "#records\n"
rule record = ^ ([a-z] &mid)* "\n"
rule mid = ([a-z] &([a-z] #repeat(0, 1000000))) #repeat(0, 1000000)`},
	{src: `rule main = "a" .`},
	{src: "rule main = items:item* #stream $$\nrule item = .", stream: true},
	{src: `rule main = &"a" "a日" $$`},
}

// TestGeneratedReaderLimits checks the limits and errors of the reader entry points of generated Go
// parsers against those of the engine, which TestReaderLimits, TestReaderDefaultBudget,
// TestReaderErrors and TestReaderCountsCodePoints of the engine check: explicit compute and Input
// limits for every shape of reader; the default budget of a reader of chunks, which follows the
// furthest position it demands; read errors, a source shorter than its size, a negative size, a
// source whose UTF-8 is longer than the longest input and a canceled count; Input on the code points
// of a source with a size whose bytes pass it; a read error that cuts a character, which ends a
// reader parse and a stream with the error; and an Input limit at a literal whose last character the
// reads cut, which converts the offset inside an incomplete character.
func TestGeneratedReaderLimits(t *testing.T) {
	t.Parallel()
	if testing.Short() {
		t.Skip("builds generated code")
	}
	goBin := "go"
	progs := make([]*engine.Program, len(readerLimitGrammars))
	for i, g := range readerLimitGrammars {
		progs[i] = mustCompile(t, g.src, check.Options{})
	}
	all := readerLimitRuns(t, progs[0], progs[1])
	codegentest.EachMode(t, func(t *testing.T) {
		// A parser generated without limit controls takes no compute limit, context or compute
		// report: in that form, the runs that pass none of them run without units.
		runs := all
		if codegentest.FixtureForm(t) == "1" {
			runs = nil
			for _, v := range all {
				if (v.Compute == 0 || v.Compute == sxirruntime.Unlimited) && !v.Canceled {
					v.Ordinary = true
					runs = append(runs, v)
				}
			}
		}
		checkGeneratedReaderRuns(t, goBin, progs, runs)
	})
}

// checkGeneratedReaderRuns checks the results of the runs of the generated parsers against those of
// the engine.
func checkGeneratedReaderRuns(t *testing.T, goBin string, progs []*engine.Program, runs []readerRun) {
	want := make([]string, len(runs))
	for k, v := range runs {
		want[k] = engineReaderRun(progs[v.Grammar], v)
	}
	got := generatedReaderRuns(t, goBin, readerLimitGrammars, common.GenOptions{}, runs)
	if len(got) != len(runs) {
		t.Fatalf("got %d results, want %d:\n%s", len(got), len(runs), strings.Join(got, "\n"))
	}
	for k, v := range runs {
		if !sameReaderResult(got[k], want[k], uint64(len(v.Input))+uint64(max(v.Size, 0))) {
			t.Errorf("%v\n generated %s\n engine    %s", v, got[k], want[k])
		}
		if w := readerRunExpected(v); w != "" && !strings.HasPrefix(got[k], w) {
			t.Errorf("%v: generated %s, want %s", v, got[k], w)
		}
	}
	for k, v := range runs {
		if w := readerRunExpected(v); w != "" && !strings.HasPrefix(want[k], w) {
			t.Errorf("%v: engine %s, want %s", v, want[k], w)
		}
	}
}

// computeStop matches the compute limit error of a run that the limit interrupted.
var computeStop = regexp.MustCompile(`compute limit exceeded: limit (\d+), used (\d+), `)

// computeOvershoot is K + B of the grammars of the runs: the most units that a parse counts after
// its counter first passes a compute limit, before a check stops it.
const computeOvershoot = 4096 + 4096

// sameReaderResult reports whether the generated result of a run, got, agrees with the engine's,
// want. A parse that completes reports the same units, and a parse that a compute limit interrupts
// reports the same decision and limit (spec/runtime/parsing.md, Checks and Interruptions). The
// units it used when it stopped depend on where the backend checks its counter, so each backend is
// held only to the bound of the spec: above the limit, and at most K + B above the counter when it
// first passed the limit, which is at most the limit plus the largest event, maxEvent.
func sameReaderResult(got, want string, maxEvent uint64) bool {
	g, w := computeStop.FindStringSubmatchIndex(got), computeStop.FindStringSubmatchIndex(want)
	if g == nil || w == nil {
		return got == want
	}
	inBound := func(s string, at []int) bool {
		num := func(i int) uint64 {
			n, _ := strconv.ParseUint(s[at[2*i]:at[2*i+1]], 10, 64)
			return n
		}
		limit, used := num(1), num(2)
		return limit < used && used <= limit+maxEvent+computeOvershoot
	}
	return got[:g[4]]+got[g[5]:] == want[:w[4]]+want[w[5]:] && inBound(got, g) && inBound(want, w)
}

// readerRunExpected returns the start of the result that a run must give whatever both backends
// agree on, or "": a read error that cuts a character ends the parse with it, and the literal whose
// last character the reads cut stays within the Input limit of its two characters. A read error after the
// records comes after the default budget of the input before it.
func readerRunExpected(v readerRun) string {
	switch v.Grammar {
	case 1:
		if v.Fail && (v.Ordinary || strings.HasPrefix(v.Input, "#records\nk")) {
			return "err boom"
		} else if v.Fail {
			return "err parse compute limit exceeded: limit 1048576, "
		}
	case 2:
		return "err boom"
	case 3:
		return "err boom elements "
	case 4:
		return "err <nil>"
	}
	return ""
}

// readerLimitRuns returns the runs of the test: text is the program of the grammar of texts, records
// that of the records.
func readerLimitRuns(t *testing.T, text, records *engine.Program) []readerRun {
	var runs []readerRun
	shapes := func(v readerRun) []readerRun {
		in := v.Input
		var out []readerRun
		for _, sh := range []readerRun{{FromString: true}, {}, {OneByte: true}, {Half: true}, {Chunks: chunks(in, 3)}, {At: true, Size: int64(len(in))}} {
			w := v
			w.FromString, w.OneByte, w.Half, w.Chunks, w.At, w.Size = sh.FromString, sh.OneByte, sh.Half, sh.Chunks, sh.At, sh.Size
			out = append(out, w)
		}
		return out
	}
	in := "é,日本\n𝄞x,y,abc,é,\x80d"
	for _, bytes := range []bool{false, true} {
		o := engine.ParseOptions{Unit: input.CodePoints, Limits: sxirruntime.Limits{Compute: sxirruntime.Unlimited}}
		n := uint64(len([]rune(in)))
		if bytes {
			o.Unit, n = input.Bytes, uint64(len(in))
		}
		var units uint64
		o.ComputeReport = &units
		if _, err := text.ParseWith("main", in, o); err != nil {
			t.Fatal(err)
		}
		base := readerRun{Input: in, Bytes: bytes}
		for _, c := range []uint64{1, units / 2, units - 1, units} {
			v := base
			v.Compute = c
			runs = append(runs, shapes(v)...)
		}
		for _, l := range []uint64{1, n / 2, n - 1, n} {
			v := base
			v.Input_ = l
			runs = append(runs, shapes(v)...)
		}
		// Read errors, sizes and the longest input.
		runs = append(runs,
			readerRun{Input: "a,bc,d", Bytes: bytes, Chunks: []string{"a,b", "c,d"}, Fail: true},
			readerRun{Input: "a,bc,d", Bytes: bytes, At: true, Size: 6, FailAt: 4},
			readerRun{Input: "a,bc,d", Bytes: bytes, At: true, Size: 7},
			readerRun{Input: "a,bc,d", Bytes: bytes, At: true, Size: 2000},
			readerRun{Input: "a,bc,d", Bytes: bytes, At: true, Size: -1},
			readerRun{Bytes: bytes, At: true, Size: int64(limits.MaxInput) + 1, FailAt: 1},
		)
		big := strings.Repeat("é,", 1000)
		runs = append(runs, readerRun{Input: big, Bytes: bytes, At: true, Size: int64(len(big)), Canceled: true})
		// The default budget of a reader of chunks follows the furthest position it demands.
		head := "#records\n" + strings.Repeat("a", 300) + "\n"
		o.ComputeReport = &units
		if _, err := records.ParseWith("main", head, o); err != nil {
			t.Fatal(err)
		}
		if units <= limits.DefaultBudget(uint64(len(head))) {
			t.Fatalf("the first record costs %d units, within the default budget of its input", units)
		}
		recs := head + strings.Repeat("k\n", int(units/1024))
		runs = append(runs, shapes(readerRun{Grammar: 1, Input: recs, Bytes: bytes})...)
		// A read error after the first record, whose parse is past the default budget, and after a record
		// as long that comes late enough for the budget to have risen above its units.
		late := "#records\n" + strings.Repeat("k\n", int(units/1024)) + head[len("#records\n"):]
		runs = append(runs,
			readerRun{Grammar: 1, Input: head, Bytes: bytes, Chunks: chunks(head, 100), Fail: true},
			readerRun{Grammar: 1, Input: late, Bytes: bytes, Chunks: chunks(late, 100), Fail: true},
		)
		// A read error that cuts a character.
		for _, ch := range [][]string{{"a\xe6"}, {"a", "\xe6"}, {"a\xe6\x97"}} {
			for _, withData := range []bool{false, true} {
				runs = append(runs,
					readerRun{Grammar: 2, Input: strings.Join(ch, ""), Bytes: bytes, Chunks: ch, Fail: true, WithData: withData},
					readerRun{Grammar: 3, Input: strings.Join(ch, ""), Bytes: bytes, Chunks: ch, Fail: true, WithData: withData, Stream: true},
				)
			}
		}
	}
	// Input on the code points of a source with a size, across the blocks of the count.
	cps := strings.Repeat("a日𝄞é\x80,", (64<<10)/5)
	n := uint64(len([]rune(cps)))
	for _, l := range []uint64{n - 1, n} {
		runs = append(runs, readerRun{Input: cps, At: true, Size: int64(len(cps)), Input_: l})
	}
	// The lookahead loads "a" and the first two bytes of "日"; the literal then converts its last
	// offset, inside the incomplete character.
	for _, l := range []uint64{2, 3} {
		runs = append(runs, readerRun{Grammar: 4, Input: "a日", Chunks: []string{"a\xe6\x97", "\xa5"}, Input_: l})
	}
	return runs
}

// chunks splits s into pieces of n bytes.
func chunks(s string, n int) []string {
	var out []string
	for len(s) > n {
		out = append(out, s[:n])
		s = s[n:]
	}
	return append(out, s)
}

// engineReaderRun runs v on the engine.
func engineReaderRun(prog *engine.Program, v readerRun) string {
	var units uint64
	o := engine.ParseOptions{Expectations: true, Unit: input.CodePoints, ComputeReport: &units,
		Limits: sxirruntime.Limits{Input: v.Input_, Compute: v.Compute}}
	if v.Ordinary {
		// A parser without limit controls counts no compute units and has no compute limit.
		o.ComputeReport, o.Limits.Compute = nil, sxirruntime.Unlimited
	}
	if v.Bytes {
		o.Unit = input.Bytes
	}
	if v.Canceled {
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		o.Context = ctx
	}
	var err error
	elements := 0
	switch {
	case v.Stream:
		err = prog.ParseStreamWith("main", readerOf(v), func(value.Node) error { elements++; return nil }, o)
	case v.At:
		_, err = prog.ParseReaderAtWith("main", runReaderAt{v.Input, v.FailAt}, v.Size, o)
	case v.FromString:
		_, err = prog.ParseWith("main", v.Input, o)
	default:
		_, err = prog.ParseReaderWith("main", readerOf(v), o)
	}
	return renderRun(v, err, units, elements)
}

// generatedReaderRuns generates the parsers of the grammars with the options opts, whose start rule is
// main, runs the runs with their reader entry points and returns a line of result for each run.
func generatedReaderRuns(t *testing.T, goBin string, grammars []readerGrammar, opts common.GenOptions, runs []readerRun) []string {
	dir := t.TempDir()
	write := func(name, content string) {
		path := filepath.Join(dir, name)
		os.MkdirAll(filepath.Dir(path), 0o755)
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("go.mod", codegentest.GoMod("codegentest"))
	var imports, parsers strings.Builder
	for i, g := range grammars {
		ast, err := parseTest(g.src)
		if err != nil {
			t.Fatal(err)
		}
		o := opts
		o.Start, o.Stream = "main", g.stream
		codegentest.GeneratePackage(t, dir, fmt.Sprintf("g%d", i), ast, o)
		fmt.Fprintf(&imports, "\tg%d \"codegentest/g%d\"\n", i, i)
		stream := `return nil, 0, fmt.Errorf("no stream")`
		if g.stream {
			stream = fmt.Sprintf(`n := 0
			err := g%d.ParseStream(r, func(g%[1]d.Node) error { n++; return nil }, opts...)
			return nil, n, err`, i)
		}
		fmt.Fprintf(&parsers, `	{
		func(s string, opts ...sxirruntime.ParseOption) (any, error) { return g%[1]d.Parse(s, opts...) },
		func(r io.Reader, opts ...sxirruntime.ParseOption) (any, error) { return g%[1]d.ParseReader(r, opts...) },
		func(r io.ReaderAt, size int64, opts ...sxirruntime.ParseOption) (any, error) { return g%[1]d.ParseReaderAt(r, size, opts...) },
		func(r io.Reader, opts ...sxirruntime.ParseOption) (any, int, error) {
			%[2]s
		},
		g%[1]d.Bytes, g%[1]d.CodePoints,
	},
`, i, stream)
	}
	write("main.go", `package main

import (
	"context"
	"encoding/gob"
	"fmt"
	"io"
	"os"

	sxirruntime "syntaxir.dev/sxir/pkg/runtime"
	"syntaxir.dev/sxir/pkg/runtime/input"
`+imports.String()+`)

type parser struct {
	str      func(string, ...sxirruntime.ParseOption) (any, error)
	reader   func(io.Reader, ...sxirruntime.ParseOption) (any, error)
	readerAt func(io.ReaderAt, int64, ...sxirruntime.ParseOption) (any, error)
	stream   func(io.Reader, ...sxirruntime.ParseOption) (any, int, error)
	bytes    input.PositionUnit
	points   input.PositionUnit
}

var parsers = []parser{
`+parsers.String()+`}

func main() {
	var runs []readerRun
	f, err := os.Open(os.Args[1])
	if err != nil {
		panic(err)
	}
	if err := gob.NewDecoder(f).Decode(&runs); err != nil {
		panic(err)
	}
	for _, v := range runs {
		p := parsers[v.Grammar]
		var units uint64
		u := p.points
		if v.Bytes {
			u = p.bytes
		}
		opts := []sxirruntime.ParseOption{sxirruntime.WithUnit(u), sxirruntime.WithLimits(sxirruntime.Limits{Input: v.Input_})}
		if !v.Ordinary {
			opts = append(opts, sxirruntime.WithComputeReport(&units), sxirruntime.WithLimits(sxirruntime.Limits{Compute: v.Compute}))
		}
		if v.Canceled {
			ctx, cancel := context.WithCancel(context.Background())
			cancel()
			opts = append(opts, sxirruntime.WithContext(ctx))
		}
		var err error
		elements := 0
		switch {
		case v.Stream:
			_, elements, err = p.stream(readerOf(v), opts...)
		case v.At:
			_, err = p.readerAt(runReaderAt{v.Input, v.FailAt}, v.Size, opts...)
		case v.FromString:
			_, err = p.str(v.Input, opts...)
		default:
			_, err = p.reader(readerOf(v), opts...)
		}
		fmt.Println(renderRun(v, err, units, elements))
	}
}
`)
	// The runs go to the program in gob, which keeps the bytes of every string: JSON would replace
	// the invalid UTF-8 of the inputs with U+FFFD.
	var data bytes.Buffer
	if err := gob.NewEncoder(&data).Encode(runs); err != nil {
		t.Fatal(err)
	}
	write("runs.gob", data.String())
	shared, err := os.ReadFile("gengo_reader_run_test.go")
	if err != nil {
		t.Fatal(err)
	}
	write("run.go", strings.Replace(string(shared), "package print_test", "package main", 1))
	cmd := childexec.Command(goBin, "run", codegentest.CorpusGCFlags, ".", "runs.gob")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), codegentest.GoFlagsEnv, "GOTOOLCHAIN=local")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("go run: %v\n%s", err, out)
	}
	return strings.Split(strings.TrimSuffix(string(out), "\n"), "\n")
}

// TestSameReaderResult checks the comparison of the results of runs: exact but for the units used at
// a compute limit, which must pass the limit by at most the largest event and the overshoot, on each
// backend alone.
func TestSameReaderResult(t *testing.T) {
	t.Parallel()
	const stop = "err parse compute limit exceeded: limit 34, used %d, requested 0"
	const event = 10
	for _, tc := range []struct {
		got, want string
		same      bool
	}{
		{"err <nil> units 68", "err <nil> units 68", true},
		{"err <nil> units 69", "err <nil> units 68", false},
		{fmt.Sprintf(stop, 37), fmt.Sprintf(stop, 35), true},
		{fmt.Sprintf(stop, 35), fmt.Sprintf(stop, 37), true},
		{fmt.Sprintf(stop, 34+event+computeOvershoot), fmt.Sprintf(stop, 35), true},
		{fmt.Sprintf(stop, 35+event+computeOvershoot), fmt.Sprintf(stop, 35), false},
		{fmt.Sprintf(stop, 35), fmt.Sprintf(stop, 35+event+computeOvershoot), false},
		{fmt.Sprintf(stop, 34), fmt.Sprintf(stop, 35), false},
		{fmt.Sprintf(stop, 35), fmt.Sprintf(stop, 34), false},
		{"err parse compute limit exceeded: limit 33, used 37, requested 0", fmt.Sprintf(stop, 35), false},
		{fmt.Sprintf(stop, 37), "err <nil> units 68", false},
		{"err <nil> units 68", fmt.Sprintf(stop, 37), false},
	} {
		if got := sameReaderResult(tc.got, tc.want, event); got != tc.same {
			t.Errorf("sameReaderResult(%q, %q) = %v, want %v", tc.got, tc.want, got, tc.same)
		}
	}
}

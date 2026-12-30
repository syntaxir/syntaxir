package print_test

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/runtime/engine"
	"syntaxir.dev/sxir/internal/testing/childexec"
	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/internal/testing/compiletest"
	"syntaxir.dev/sxir/internal/testing/enginetest"
	sxirruntime "syntaxir.dev/sxir/pkg/runtime"
)

// The tests of the passes of a generated Go Document with recovery enabled
// (spec/runtime/documents.md#recovery): a parse runs the strict pass on the strict memo and, after its
// syntax failure, the recovery pass on the recovery memo, which reads the strict memo for the
// pass-independent rules. Every parse, of nodes and of typed values, returns what a parse from scratch
// of its text returns, and a node parse counts the compute units of the engine's Document along the
// same edits. The reuse of each memo, the statistics of each pass, the stops of either pass, the
// missing-token limit and the memory limit are checked on a grammar of lines, and each check must
// catch the mutants of the library's Documents.

// docPassCase is a grammar with recovery, its start rule and the texts that a Document of it is edited
// through, in order, each parsed twice.
type docPassCase struct {
	name, grammar, start string
	texts                []string
}

// docLinesGrammar parses lines of words, each of which recovers to the end of its line, after an
// optional mark. word is pass-independent; line, which can recover, is not. The mark moves the start of
// the repetition of lines.
const docLinesGrammar = "rule main = \"#\"? line* $$\nrule line = word #recover(skip=[^\\n]* \"\\n\")\nrule word = [a-z]+ \"\\n\""

// docMissingLinesGrammar inserts the semicolon that a line lacks.
const docMissingLinesGrammar = "rule main = line* $$\nrule line = [a-z]+ \";\" #missing \"\\n\""

// docGrowthGrammar has two leaders at one position, s and r: each step of s grows r again, whose steps
// hold the value of big or that of alias, which is the same value. Both reach a #recover, so the
// recovery pass evaluates them, and reads big and alias from the strict memo.
const docGrowthGrammar = `rule main = head s $$
rule head = ("a"* ":") #recover(skip=[^:]* ":")
rule s = r "!" / s "q" u? / alias
rule r = r ("q" / "r") / s "t" / s / big
rule u = "!" #recover(skip="?")
rule alias = big
rule big = item+
rule item = [a-z] ","`

// docGrowthTail follows the head of a text of docGrowthGrammar.
var docGrowthTail = ":" + strings.Repeat("b,", 100) + strings.Repeat("q", 8)

var (
	docLinesValid  = strings.Repeat("ab\n", 1000)
	docLinesBroken = docLinesValid[:1500] + "1" + docLinesValid[1501:]
	docMissingText = strings.Repeat("ab;\n", 1000)
)

// docPassCases are the reproductions of R1, the invalid texts between valid ones of R3, and the
// grammars of lines whose reuse is checked (docLinesChecks).
var docPassCases = []docPassCase{
	{"leaders", "rule a = s \"x\" / a \"w\" / \"a\"\n@start\nrule s = &\"(\" \"(\" #missing s / a", "s", []string{"axw", "ax", "a", "(ax", "axw"}},
	{"skip leaders", "rule a = s \"x\" / a \"w\" / \"a\"\n@start\nrule s = \"(\" #recover(skip=s \"z\") / a", "s", []string{"axw", "ax", "a", "axw"}},
	{"lookahead", `rule s = !("a" #recover(skip="b")) "b" $$`, "s", []string{"b", "a", "b"}},
	{"ordered choice", `rule main = ("x" ";" #missing / "x" "y") $$`, "main", []string{"xy", "x;", "x", "xy"}},
	{"recover takes over", `rule main = (("a" ";") #recover(skip=[^;]* ";") / "b" "c" ";") $$`, "main", []string{"bc;", "a;", "ab;", "bc;"}},
	{"both fail", `rule main = ("a" ";") #recover(skip="b"+) "!" $$`, "main", []string{"a;!", "bb?", "ac", "a;!"}},
	{"inserts", `rule main = "x" ";" #missing "y" $$`, "main", []string{"xy", "x", "xz", "x;y", "xy"}},
	{"recovers", "rule main = item* $$\nrule item = (word \";\") #recover(skip=[^;]* \";\")\nrule word = [a-z]+", "main", []string{"a;b;a;", "a;1;a;", "a;b;a;", "x", "a;1;a;"}},
	{"lookahead recovers", `rule main = &("a" #recover(skip="b")) "b" $$`, "main", []string{"b", "ab"}},
	{"limit", `rule main = ("x" ";" #missing)* "y" $$`, "main", []string{"x;y", "xxxxxxxxxxy", "x;y"}},
	{"duplicates", twoDuplicatesGrammar, "main", []string{"abcc", "ab!", "abcc"}},
	{"twins", "rule main = &a &c (a / c) $$\nrule a = \"x\" #recover(skip=a \"y\")\nrule c = \"c\" \"d\"", "main", []string{"cd", "xy", "x", "cdd", "xyy", "cd"}},
	// The grammars of docLinesChecks, by index: docLines and docMissing.
	{"lines", docLinesGrammar, "main", []string{docLinesBroken, docLinesValid, docLinesValid[:1500] + "2" + docLinesValid[1501:], docLinesValid}},
	{"missing lines", docMissingLinesGrammar, "main", []string{docMissingText + strings.Repeat("ab\n", 10), docMissingText + strings.Repeat("ab;\n", 10)}},
	// Reads of the strict memo in a growth: after an edit that shifts them, two of its entries at one
	// position hold one list of more nodes than the comparison of growing results visits, and after one
	// that does not.
	{"shifted growth", docGrowthGrammar, "main", []string{"aa" + docGrowthTail, "a1a" + docGrowthTail}},
	{"growth", docGrowthGrammar, "main", []string{"aaa" + docGrowthTail, "a1a" + docGrowthTail}},
	// The strict memo holds results of body under strings that earlier parses bound.
	{"assignments", `var t string = ""
rule main = line* $$
rule line = (n:name { t := text($n) } "=" body ";") #recover(skip=[^;]* ";")
rule name = [a-z]
rule body = w:[a-z] { text($w) == t }`, "main", []string{"b=b;", "a=b;", "b=b;", "a=b;c=c;", "a=a;c=b;"}},
}

const (
	docLines   = 12
	docMissing = 13
)

// docStartInserts are the cases whose start rule has a #missing site: the recovery memo keeps no result
// of the rule, so each recovery pass evaluates its top call.
var docStartInserts = map[string]bool{"leaders": true, "ordered choice": true, "inserts": true}

// docPassParse is what the generated program reports of a parse: whether it differs from a parse from
// scratch, its compute units, the statistics of its passes and the live entries of each memo after it.
type docPassParse struct {
	Diff                     string `json:",omitempty"`
	Units                    uint64
	Stats                    sxirruntime.ParseStats
	StrictLive, RecoveryLive int
}

// docPassReport is what the generated program reports of a case in one mode: the parses, and for the
// grammars of lines the outcomes of their particular checks.
type docPassReport struct {
	Parses []docPassParse
	// Interrupted holds the live entries of both memos after a parse that a compute limit stops in its
	// recovery pass (docLines).
	Interrupted *int `json:",omitempty"`
	// Released reports that some memory limit below what the Document retains releases the recovery
	// memo alone: the strict pass of a valid text reuses its memo, and the recovery memo is gone
	// (docLines).
	Released *bool `json:",omitempty"`
	// MemoryStops counts the memory limits, over a scan, that stop the recovery pass after an edit
	// inside a recovered line (docLines).
	MemoryStops *int `json:",omitempty"`
	// StrictReads describes the first parse whose strict pass counts something else than the parse of a
	// Document with recovery off after the same edits (docLines), if there is one.
	StrictReads string `json:",omitempty"`
	// Failure describes a parse of the checks of docLines that did not end as they require, which ends
	// them.
	Failure string `json:",omitempty"`
	// Drops describes the checks of the drops of the memos that failed (docDrops).
	Drops []string `json:",omitempty"`
}

// docPassModes are the modes of the Documents: node parses, node parses of a strict-only Document,
// and typed parses.
var docPassModes = []string{"node", "strict", "typed"}

// generatedDocumentPassReports generates the parser of each case, with Documents and types, against
// the library in lib, and returns the reports of the cases in docPassModes, by case and mode.
func generatedDocumentPassReports(t *testing.T, goBin, lib string) [][]docPassReport {
	t.Helper()
	dir := t.TempDir()
	write := func(name, content string) {
		path := filepath.Join(dir, name)
		os.MkdirAll(filepath.Dir(path), 0o755)
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("go.mod", codegentest.GoModAt("docpasses", lib))
	var imports, runs strings.Builder
	type edit struct {
		Start, End int
		Text       string
	}
	var edits [][]edit
	for i, c := range docPassCases {
		g, err := compiletest.Parse(c.grammar)
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		pkg := fmt.Sprintf("g%d", i)
		code, err := codegentest.GenerateCode(t, g, common.GenOptions{Package: pkg, Start: c.start, Document: true, Types: true, Observability: true})
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		write(pkg+"/parser.go", string(code))
		fmt.Fprintf(&imports, "\t%s \"docpasses/%s\"\n", pkg, pkg)
		var es []edit
		text := c.texts[0]
		for _, next := range c.texts[1:] {
			start, end, repl := codegentest.MinimalEdit(text, next, false)
			es = append(es, edit{start, end, repl})
			text = next
		}
		edits = append(edits, es)
		fmt.Fprintf(&runs, `	func(mode string, first string, edits []edit) (rep report) {
		opts := []sxirruntime.ParseOption{sxirruntime.WithMissingTokens(8), sxirruntime.WithExpectations()}
		if mode == "strict" {
			opts = append(opts, %[1]s.WithoutRecovery())
		}
		newDoc := func(text string, more ...sxirruntime.ParseOption) *%[1]s.Document {
			d, err := %[1]s.NewDocument(text, append(append([]sxirruntime.ParseOption(nil), opts...), more...)...)
			if err != nil {
				panic(err)
			}
			return d
		}
		parse := func(d *%[1]s.Document, more ...sxirruntime.ParseOption) (string, error) {
			o := append(append([]sxirruntime.ParseOption(nil), opts...), more...)
			if mode == "typed" {
				v, err := d.ParseValue(o...)
				return show(v, err), err
			}
			n, err := d.Parse(o...)
			return show(n, err), err
		}
		scratch := func(text string) string {
			if mode == "typed" {
				return show(%[1]s.ParseValue(text, opts...))
			}
			return show(%[1]s.Parse(text, opts...))
		}
		d := newDoc(first)
		check := func() {
			var units uint64
			got, _ := parse(d, sxirruntime.WithComputeReport(&units))
			p := parseReport{Units: units, Stats: d.Stats()}
			if want := scratch(d.Text()); got != want {
				p.Diff = fmt.Sprintf("text %%q: document %%s; from scratch %%s", d.Text(), got, want)
			}
			cs := d.CacheStats()
			p.StrictLive, p.RecoveryLive = cs.Strict.LiveMemoEntries, cs.Recovery.LiveMemoEntries
			rep.Parses = append(rep.Parses, p)
		}
		check()
		check()
		for _, e := range edits {
			if err := d.Edit(e.Start, e.End, e.Text); err != nil {
				panic(err)
			}
			check()
			check()
		}
		if %[2]d == %[3]d && mode != "strict" {
			parseStats := func(d *%[1]s.Document, more ...sxirruntime.ParseOption) (error, sxirruntime.ParseStats, sxirruntime.CacheStats) {
				_, err := parse(d, more...)
				return err, d.Stats(), d.CacheStats()
			}
			linesChecks(&rep, newDoc, parseStats, scratch)
			strictReads(&rep, newDoc(linesValid), newDoc(linesValid, %[1]s.WithoutRecovery()), parseStats)
			dropChecks(&rep, newDoc, parse, scratch)
		}
		return rep
	},
`, pkg, i, docLines)
	}
	write("main.go", `package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"

	sxirruntime "syntaxir.dev/sxir/pkg/runtime"
	sxirvalue "syntaxir.dev/sxir/pkg/runtime/value"
`+imports.String()+`)

type edit struct {
	Start, End int
	Text       string
}

type parseReport struct {
	Diff                     string `+"`json:\",omitempty\"`"+`
	Units                    uint64
	Stats                    sxirruntime.ParseStats
	StrictLive, RecoveryLive int
}

type report struct {
	Parses      []parseReport
	Interrupted *int  `+"`json:\",omitempty\"`"+`
	Released    *bool `+"`json:\",omitempty\"`"+`
	MemoryStops *int  `+"`json:\",omitempty\"`"+`
	StrictReads string `+"`json:\",omitempty\"`"+`
	Drops       []string `+"`json:\",omitempty\"`"+`
	Failure     string `+"`json:\",omitempty\"`"+`
}

func show(n any, err error) string {
	data, _ := json.Marshal(n)
	return fmt.Sprintf("%s %v", data, err)
}

func isLimit(err error, kind sxirruntime.LimitKind) bool {
	var e *sxirruntime.LimitError
	return errors.As(err, &e) && e.Kind == kind
}

func isRecovered(err error) bool {
	var errs sxirvalue.SyntaxErrors
	return errors.As(err, &errs)
}

const linesValid, linesAt = `+fmt.Sprintf("%q, %d", strings.Repeat("ab\n", 300), 450)+`

// linesChecks runs the checks of the grammar of lines on Documents that newDoc makes: an interruption
// of the recovery pass, the release of the recovery memo under a memory limit, and a scan of memory
// limits over the recovery pass after an edit inside a recovered line.
func linesChecks[D any](rep *report, newDoc func(string, ...sxirruntime.ParseOption) D, parse func(D, ...sxirruntime.ParseOption) (error, sxirruntime.ParseStats, sxirruntime.CacheStats), scratch func(string) string) {
	broken := linesValid[:linesAt] + "1" + linesValid[linesAt+1:]
	edit := func(d D, text string) {
		if err := any(d).(interface{ Edit(int, int, string) error }).Edit(linesAt, linesAt+1, text); err != nil {
			panic(err)
		}
	}
	// A compute limit of 1 stops the recovery pass after an edit inside a recovered line: the strict
	// pass reuses its root result.
	d := newDoc(broken)
	if err, _, _ := parse(d); !isRecovered(err) {
		rep.Failure = fmt.Sprint("first parse: ", err)
		return
	}
	edit(d, "2")
	err, _, cs := parse(d, sxirruntime.WithLimits(sxirruntime.Limits{Compute: 1}))
	if !isLimit(err, sxirruntime.LimitCompute) {
		rep.Failure = fmt.Sprint("interrupted parse: ", err)
		return
	}
	live := cs.LiveMemoEntries
	rep.Interrupted = &live
	// Some memory limit below what the Document retains releases the recovery memo alone: after an edit
	// to valid text the strict pass completes and reuses its memo, and the recovery memo is gone. The scan
	// starts below the estimate by more than the kept stacks of repetition values, which the estimate
	// holds and the memory count does not (spec/runtime/parsing.md#memory-limit): room for twice the
	// lines in each of the two. So each limit makes the parse release at its start.
	// The Document parses the valid text first, so that its strict memo has every line.
	full := func() D {
		d := newDoc(linesValid)
		parse(d)
		edit(d, "1")
		return d
	}
	released := false
	d = full()
	_, _, cs = parse(d)
	const stacks = 2 * 2 * 8 * uint64(len(linesValid)/3)
	for limit := cs.EstimatedBytes - stacks; limit > cs.EstimatedBytes/8 && !released; limit -= cs.EstimatedBytes / 64 {
		d := full()
		parse(d)
		edit(d, "a")
		err, s, cs := parse(d, sxirruntime.WithLimits(sxirruntime.Limits{Memory: limit}))
		released = err == nil && s.Strict.Evaluated < 100 && cs.Strict.LiveMemoEntries > 0 && cs.Recovery.LiveMemoEntries == 0
	}
	rep.Released = &released
	// The recovery pass after an edit inside a recovered line counts both memos under a memory limit.
	stops := 0
	for limit := cs.EstimatedBytes / 4; limit < 4*cs.EstimatedBytes; limit += cs.EstimatedBytes / 32 {
		d := newDoc(broken)
		parse(d)
		edit(d, "2")
		if err, _, _ := parse(d, sxirruntime.WithLimits(sxirruntime.Limits{Memory: limit})); isLimit(err, sxirruntime.LimitMemory) {
			stops++
		}
	}
	rep.MemoryStops = &stops
}

// strictReads edits two Documents of the valid lines alike, on with recovery enabled and off with
// recovery off, and compares the strict pass of each parse of on with the parse of off. The 61st edit
// makes the last line invalid, and the recovery pass then reads the strict entries of word on the
// lines before it, 61 edits behind. After 100 more edits of that line, a mark before the first line and
// another edit of the last one come before one parse, so no run resumes, which a run does across one
// edit only (spec/runtime/documents.md), and the strict pass looks up every line: its entries of word are more
// than 162 edits behind, past the limit of 128, unless the read of the recovery pass applied its edits to
// them.
func strictReads[D interface{ Edit(int, int, string) error }](rep *report, on, off D, parse func(D, ...sxirruntime.ParseOption) (error, sxirruntime.ParseStats, sxirruntime.CacheStats)) {
	const firstBad, last = 61, 162
	for i := 0; i <= last; i++ {
		at, end, text := len(linesValid)-3, len(linesValid)-2, []string{"a", "c"}[i%2]
		switch {
		case i == last:
			at, end, text = 0, 0, "#"
		case i >= firstBad:
			text = []string{"1", "2"}[i%2]
		}
		if i > 0 {
			for _, d := range []D{on, off} {
				if err := d.Edit(at, end, text); err != nil {
					panic(err)
				}
				if i == last {
					if err := d.Edit(len(linesValid)-2, len(linesValid)-1, "a"); err != nil {
						panic(err)
					}
				}
			}
		}
		_, s, _ := parse(on)
		_, o, _ := parse(off)
		if i == firstBad && s.Recovery.MemoHits < 299 {
			rep.Failure = fmt.Sprintf("the recovery pass after edit %d does not read the strict entries of word: %+v", i, s)
			return
		}
		if i == last && o.Strict.Evaluated < 600 {
			rep.Failure = fmt.Sprintf("the strict pass after edit %d finds entries that lag behind: %+v", i, o)
			return
		}
		if s.Strict != o.Strict {
			rep.StrictReads = fmt.Sprintf("the strict pass after edit %d counted %+v, and with recovery off %+v", i, s.Strict, o.Strict)
			return
		}
	}
}

// dropChecks checks what goes with the memos of a Document (spec/runtime/documents.md#recovery). The
// memory limit that needs the room before a parse drops the recovery memo alone: the strict memo and
// the edit log stay, so that the strict pass moves its entries by the edits since and reuses them,
// where the edits make the text valid and move the lines after them. No limit makes the parse of that
// text return a syntax error. Whatever empties the strict memo, ResetHistory or a compute limit that
// stops the strict pass, drops the recovery memo with it. After each, the Document returns what a parse
// from scratch returns.
func dropChecks[D interface {
	Edit(int, int, string) error
	Text() string
	Stats() sxirruntime.ParseStats
	CacheStats() sxirruntime.CacheStats
	ResetHistory()
}](rep *report, newDoc func(string, ...sxirruntime.ParseOption) D, parse func(D, ...sxirruntime.ParseOption) (string, error), scratch func(string) string) {
	fail := func(format string, args ...any) { rep.Drops = append(rep.Drops, fmt.Sprintf(format, args...)) }
	edit := func(d D, start, end int, text string) {
		if err := d.Edit(start, end, text); err != nil {
			panic(err)
		}
	}
	start := func(at int) D {
		// The strict memo has every line: the valid text is parsed first.
		d := newDoc(linesValid)
		if _, err := parse(d); err != nil {
			panic(err)
		}
		edit(d, at, at+1, "1")
		if _, err := parse(d); !isRecovered(err) {
			fail("the parse of the broken text: %v", err)
		}
		return d
	}
	// attempt parses and turns a panic of a library that keeps wrong records into an error.
	var got string
	attempt := func(d D, opts ...sxirruntime.ParseOption) (err error) {
		defer func() {
			if x := recover(); x != nil {
				got, err = "", fmt.Errorf("panic: %v", x)
			}
		}()
		got, err = parse(d, opts...)
		return err
	}
	checked := func(what string, d D, opts ...sxirruntime.ParseOption) {
		if attempt(d, opts...); got != scratch(d.Text()) {
			fail("%s: the Document returns another result than a parse from scratch", what)
		}
	}

	// After two edits no run resumes, and the strict pass looks up every line. The second edit moves the
	// last quarter of them: a typed parse copies the values that it reads moved, and the copies of all lines
	// would take more memory than the recovery memo leaves. After one edit near the end the strict pass
	// resumes the lines before it, so that the parse takes less memory than the recovery memo: some limit
	// drops that memo before the parse takes the edit log, by which the lines after the edit still move.
	const moved, late = len(linesValid) / 4 * 3, len(linesValid) - 30
	for _, c := range []struct {
		what  string
		ready func() D
	}{
		{"two edits", func() D {
			d := start(linesAt)
			edit(d, linesAt, linesAt+1, "a")
			edit(d, moved, moved, "abc\n")
			return d
		}},
		{"one edit near the end", func() D {
			d := start(late)
			edit(d, late, late+1, "abc")
			return d
		}},
	} {
		alone := 0
		top := c.ready().CacheStats().EstimatedBytes
		for i := uint64(32); i < 128; i++ {
			d, limit := c.ready(), top*i/64
			if d.CacheStats().Recovery.LiveMemoEntries == 0 {
				fail("%s: no recovery memo to drop", c.what)
				break
			}
			if err := attempt(d, sxirruntime.WithLimits(sxirruntime.Limits{Memory: limit})); err != nil {
				if !isLimit(err, sxirruntime.LimitMemory) {
					fail("%s, memory limit %d: the parse of the valid text: %v", c.what, limit, err)
					break
				}
				continue // the limit stops the parse
			}
			if d.CacheStats().Recovery.LiveMemoEntries != 0 || d.Stats().Strict.Evaluated >= 100 {
				continue // the limit dropped nothing or both
			}
			alone++
			checked(fmt.Sprintf("%s, memory limit %d", c.what, limit), c.ready(), sxirruntime.WithLimits(sxirruntime.Limits{Memory: limit}))
		}
		if alone == 0 {
			fail("%s: no memory limit dropped the recovery memo alone", c.what)
		}
	}

	for _, c := range []struct {
		what string
		drop func(d D)
	}{
		{"ResetHistory", func(d D) { d.ResetHistory() }},
		{"a stopped strict pass", func(d D) {
			edit(d, 0, 0, "abc\n")
			if _, err := parse(d, sxirruntime.WithLimits(sxirruntime.Limits{Compute: 1})); !isLimit(err, sxirruntime.LimitCompute) {
				fail("the strict pass under a compute limit of 1: %v", err)
			}
		}},
	} {
		d := start(linesAt)
		c.drop(d)
		if cs := d.CacheStats(); cs.Strict.LiveMemoEntries != 0 || cs.Recovery.LiveMemoEntries != 0 {
			fail("%s left the memos %+v", c.what, cs)
		}
		edit(d, 0, 0, "abcd\n")
		checked(c.what, d)
	}
}

var runs = []func(string, string, []edit) report{
`+runs.String()+`}

func main() {
	var in struct {
		Firsts []string
		Edits  [][]edit
		Modes  []string
	}
	data, err := os.ReadFile(os.Args[1])
	if err != nil {
		panic(err)
	}
	if err := json.Unmarshal(data, &in); err != nil {
		panic(err)
	}
	for i, run := range runs {
		for _, m := range in.Modes {
			b, _ := json.Marshal(run(m, in.Firsts[i], in.Edits[i]))
			fmt.Println(string(b))
		}
	}
}
`)
	var firsts []string
	for _, c := range docPassCases {
		firsts = append(firsts, c.texts[0])
	}
	data, _ := json.Marshal(map[string]any{"Firsts": firsts, "Edits": edits, "Modes": docPassModes})
	write("inputs.json", string(data))
	cmd := childexec.Command(goBin, "run", ".", "inputs.json")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), codegentest.GoFlagsEnv, "GOTOOLCHAIN=local")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("go run: %v\n%s", err, out)
	}
	lines := strings.Split(strings.TrimSuffix(string(out), "\n"), "\n")
	if len(lines) != len(docPassCases)*len(docPassModes) {
		t.Fatalf("got %d reports, want %d\n%s", len(lines), len(docPassCases)*len(docPassModes), out)
	}
	reports := make([][]docPassReport, len(docPassCases))
	for k, line := range lines {
		var r docPassReport
		if err := json.Unmarshal([]byte(line), &r); err != nil {
			t.Fatalf("%s: %v", line, err)
		}
		reports[k/len(docPassModes)] = append(reports[k/len(docPassModes)], r)
	}
	return reports
}

// engineDocumentPassUnits returns the compute units of the parses of an engine Document of c, parse
// for parse as the generated program runs them.
func engineDocumentPassUnits(t *testing.T, c docPassCase) []uint64 {
	t.Helper()
	prog := enginetest.CompileBare(t, c.grammar)
	opts := []sxirruntime.ParseOption{sxirruntime.WithMissingTokens(8), sxirruntime.WithExpectations()}
	var o engine.ParseOptions
	engine.Apply(&o, opts)
	d, err := prog.NewDocumentWith(c.start, c.texts[0], o)
	if err != nil {
		t.Fatal(err)
	}
	var out []uint64
	parse := func() {
		var units uint64
		po := o
		engine.Apply(&po, []sxirruntime.ParseOption{sxirruntime.WithComputeReport(&units)})
		d.ParseWith(po)
		out = append(out, units)
	}
	parse()
	parse()
	text := c.texts[0]
	for _, next := range c.texts[1:] {
		start, end, repl := codegentest.MinimalEdit(text, next, false)
		if err := d.Edit(start, end, repl); err != nil {
			t.Fatal(err)
		}
		text = next
		parse()
		parse()
	}
	return out
}

// docPassFindings returns the findings of the reports: the parses that differ from a parse from
// scratch, the node units that differ from the engine Document's (want, by case), and the checks of
// the statistics and memos that fail.
func docPassFindings(reports [][]docPassReport, want [][]uint64) []string {
	var out []string
	for i, c := range docPassCases {
		for m, mode := range docPassModes {
			r := reports[i][m]
			fail := func(format string, args ...any) {
				out = append(out, fmt.Sprintf("%s %s: ", c.name, mode)+fmt.Sprintf(format, args...))
			}
			var units []uint64
			for k, p := range r.Parses {
				units = append(units, p.Units)
				if p.Diff != "" {
					fail("parse %d: %s", k, p.Diff)
				}
				s := p.Stats
				if s.Evaluated != s.Strict.Evaluated+s.Recovery.Evaluated || s.Reused != s.Strict.Reused+s.Recovery.Reused || s.MemoHits != s.Strict.MemoHits+s.Recovery.MemoHits || s.ResumedElements != s.Strict.ResumedElements+s.Recovery.ResumedElements {
					fail("parse %d: the totals are not the sums of the passes: %+v", k, s)
				}
				if mode == "strict" && (s.Recovery != sxirruntime.PassStats{} || p.RecoveryLive != 0) {
					fail("parse %d: a strict-only Document ran a recovery pass or kept a recovery memo: %+v", k, p)
				}
				// The second parse of each text reuses the root result of the strict pass, and that of
				// the recovery pass unless the missing-token limit stopped the recovery pass. A recovery
				// pass of a start rule with a #missing site evaluates its top call alone.
				if k%2 == 1 && (s.Strict.Evaluated != 0 || s.Strict.Reused == 0) {
					fail("parse %d without an edit: the strict pass evaluated %+v", k, s.Strict)
				}
				if top := docStartInserts[c.name]; k%2 == 1 && c.name != "limit" && i != docMissing && (!top && s.Recovery.Evaluated != 0 || top && s.Recovery.Evaluated > 1) {
					fail("parse %d without an edit: the recovery pass evaluated %+v", k, s.Recovery)
				}
			}
			if mode == "node" && fmt.Sprint(units) != fmt.Sprint(want[i]) {
				fail("compute units\n generated %v\n engine    %v", units, want[i])
			}
			if mode == "strict" {
				continue
			}
			switch i {
			case docLines:
				if r.Failure != "" {
					fail("%s", r.Failure)
				}
				if r.StrictReads != "" {
					fail("%s", r.StrictReads)
				}
				p := r.Parses
				// The strict pass of the first text stops at its broken line 500, after the words of
				// the lines before it and of that line, which the recovery pass reads.
				if p[0].Stats.Recovery.Evaluated == 0 || p[0].Stats.Recovery.MemoHits < 501 {
					fail("the first invalid parse did not read word from the strict memo: %+v", p[0].Stats)
				}
				// The edit to valid text: the strict pass resumes the lines before the edit and
				// evaluates those from it on, which no strict pass has parsed.
				if s := p[2].Stats; s.Strict.ResumedElements < 500 || s.Strict.Evaluated > 2*500+20 || s.Recovery != (sxirruntime.PassStats{}) {
					fail("parse 2 after an edit did not resume the strict lines before it: %+v", s)
				}
				// Invalid and valid again: the strict memo has every line, and each parse after an
				// edit is local.
				for _, k := range []int{4, 6} {
					if s := p[k].Stats; s.Strict.Evaluated > 20 || s.Recovery.Evaluated > 20 || (k != 4) && s.Recovery != (sxirruntime.PassStats{}) {
						fail("parse %d after an edit is not local: %+v", k, s)
					}
				}
				if p[0].StrictLive == 0 || p[0].RecoveryLive == 0 {
					fail("the memos after the first invalid parse: %+v", p[0])
				}
				if r.Interrupted == nil || *r.Interrupted != 0 {
					fail("a parse interrupted in its recovery pass kept memo entries: %v", r.Interrupted)
				}
				for _, f := range r.Drops {
					fail("%s", f)
				}
				if r.Released == nil || !*r.Released {
					fail("no memory limit released the recovery memo alone")
				}
			case docMissing:
				// The missing-token limit stops the recovery pass of the first text, which drops the
				// recovery memo alone: the edit to valid text reuses the strict memo.
				p := r.Parses
				if p[0].StrictLive == 0 || p[0].RecoveryLive != 0 {
					fail("the memos after the limit stop: %+v", p[0])
				}
				if p[2].Stats.Strict.Evaluated > 200 {
					fail("the parse after the limit stop did not reuse the strict memo: %+v", p[2].Stats)
				}
			}
		}
	}
	return out
}

// docPassMutants are the mutants of the library's Documents that the checks must catch: the recovery
// pass of a node parse runs on the strict memo, an edit applies to the strict memo only, the recovery
// pass of a node or a typed parse does not read the strict memo, the statistics of both passes are
// those of the last, a recovery pass counts its assignments of string variables from the start again,
// the missing-token limit drops both memos of a node or a typed parse, an
// interruption keeps the recovery memo, the strict memo goes without the recovery memo, the recovery memo
// takes the edit log with it, a Document over its memory limit releases both memos, and the
// recovery pass of a node or a typed parse applies the edits to the strict entries that it reads. A
// read that gives a value of its own changes no count here: TestStrictReadMutants of the library has it.
var docPassMutants = []struct{ name, file, old, new string }{
	{"one memo", "document.go", "\t\tmemo, runs, runGen, kids = &r.memo, &r.runs, &r.runGen, &r.kids\n", "\t\t_ = r\n"},
	{"edit strict only", "document.go", "\t\t\tr.memo.splice(d.edits)\n", ""},
	{"node share none", "document.go", "\t\tp.strictMemo = &d.memo\n", ""},
	{"assignments counted again", "document.go", "\t\tp.strictMemo = &d.memo\n", "\t\tp.strictMemo = &d.memo\n\t\td.assignments = 0\n"},
	{"typed share none", "typed_document.go", "\t\tp.strictTyped, _ = d.typedMemo.(*typedDocumentState)\n", ""},
	{"stats last", "document.go", "\t\td.passStats[pass] = d.stats\n", "\t\td.passStats[0] = d.stats\n\t\t_ = pass\n"},
	{"node limit drops both", "document.go", "\t\t\t\t\td.dropRecoveryNodeMemo()\n", "\t\t\t\t\td.dropMemo()\n"},
	{"typed limit drops both", "typed_document.go", "\t\t\td.recovery.typedMemo = nil\n\t\t\tp.stopped = false\n", "\t\t\td.typedMemo, d.recovery.typedMemo = nil, nil\n\t\t\tp.stopped = false\n"},
	{"interruption keeps recovery", "document.go", "\td.dropRecoveryNodeMemo()\n\td.dropUnusedEdits()\n", "\td.dropUnusedEdits()\n"},
	{"strict memo goes alone", "document.go", "\td.memo, d.runs, d.kids = memoTable{}, nil, nil\n\td.dropRecoveryNodeMemo()\n", "\td.memo, d.runs, d.kids = memoTable{}, nil, nil\n"},
	{"recovery memo takes the edits", "document.go", "\t\t*d.recovery = documentRecovery{}\n", "\t\t*d.recovery = documentRecovery{}\n\t\td.edits = nil\n"},
	{"release both", "document.go", "\tif d.recovery != nil && d.retainedBytes() > o.control.limits.Memory {\n\t\td.dropRecoveryMemo()\n", "\tif d.recovery != nil && d.retainedBytes() > o.control.limits.Memory {\n\t\td.resetHistory()\n"},
	{"node strict read writes", "budget.go", "\t\t\t\tif c, ok := p.strictAdvanced(s); ok {\n", "\t\t\t\tif c, ok := s, s.vgen() == p.gen || p.advanceEntry(s.withExt(&p.strictMemo.sides), p.edits); ok {\n"},
	{"typed strict read writes", "typed.go", "\t\t\t\tif c, ok := p.strictAdvanced(s); ok {\n", "\t\t\t\tif c, ok := s, s.vgen() == p.gen || p.advanceEntry(s.withExt(&p.memoSides), p.edits); ok {\n"},
}

// TestGeneratedDocumentRecoveryPasses checks the passes of generated Go Documents with recovery
// enabled against parses from scratch and the engine's Document, in node and typed parses and in a
// strict-only Document; with each mutant of the library's Documents, some check must fail. A recovery
// pass that leaves the strict memo out of its memory count must stop under fewer memory limits.
func TestGeneratedDocumentRecoveryPasses(t *testing.T) {
	t.Parallel()
	codegentest.NeedsBudgetControls(t)
	if testing.Short() {
		t.Skip("builds generated code")
	}
	goBin := "go"
	var want [][]uint64
	for _, c := range docPassCases {
		want = append(want, engineDocumentPassUnits(t, c))
	}
	reports := generatedDocumentPassReports(t, goBin, codegentest.LibCopy())
	for _, f := range docPassFindings(reports, want) {
		t.Error(f)
	}
	mutate := func(file, old, new string) string {
		return codegentest.LibCopyWith(t, func(name, src string) string {
			if name != file {
				return src
			}
			if !strings.Contains(src, old) {
				t.Fatalf("%s does not contain %q", name, old)
			}
			return strings.Replace(src, old, new, 1)
		}, nil)
	}
	for _, mut := range docPassMutants {
		if len(docPassFindings(generatedDocumentPassReports(t, goBin, mutate(mut.file, mut.old, mut.new)), want)) == 0 {
			t.Errorf("mutant %q not caught", mut.name)
		}
	}
	own := generatedDocumentPassReports(t, goBin, mutate("budget_memory.go", "\t\tif p.strictMemo != nil {\n", "\t\tif false {\n"))
	for m, mode := range docPassModes {
		if mode != "node" {
			continue
		}
		got, mutant := reports[docLines][m].MemoryStops, own[docLines][m].MemoryStops
		if got == nil || mutant == nil || *mutant >= *got {
			t.Errorf("the mutant that leaves the strict memo out of the memory count is not caught: stops %v, mutant %v", got, mutant)
		}
	}
}

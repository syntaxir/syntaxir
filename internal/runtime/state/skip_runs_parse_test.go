package state_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"math/rand"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/driver/entry"
	"syntaxir.dev/sxir/internal/frontend/check"
	"syntaxir.dev/sxir/internal/runtime/engine"
	"syntaxir.dev/sxir/internal/runtime/state"
	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/internal/testing/enginetest"
	"syntaxir.dev/sxir/pkg/runtime"
	"syntaxir.dev/sxir/pkg/runtime/value"
)

// skipRunGrammars are the grammars with skip-run sites that the tests parse.
var skipRunGrammars = codegentest.SkipRunGrammars

// skipDump is the JSON of the value with the error message, and the expectations and messages of every syntax error, which the message
// of an error leaves out when it has messages.
func skipDump(t *testing.T, n value.Node, err error) string {
	t.Helper()
	data, jerr := json.Marshal(n)
	if jerr != nil {
		t.Fatal(jerr)
	}
	s := string(data)
	if err != nil {
		s += " error: " + err.Error()
	}
	var errs []*value.SyntaxError
	var list value.SyntaxErrors
	var one *value.SyntaxError
	switch {
	case errors.As(err, &list):
		errs = list
	case errors.As(err, &one):
		errs = []*value.SyntaxError{one}
	}
	for _, e := range errs {
		s += fmt.Sprintf(" [%d %q %q]", e.Pos, e.Expected, e.Messages)
	}
	return s
}

// skipRunMismatches parses every input with records and without them on the backend, with the
// test-only settings tune, and returns the descriptions of the parses that differ.
func skipRunMismatches(t *testing.T, prog *engine.Program, inputs []string, b engine.Backend, tune state.Tuning) []string {
	t.Helper()
	var diffs []string
	for _, in := range inputs {
		for _, exp := range []bool{true, false} {
			diffs = append(diffs, skipRunMismatch(t, prog, in, engine.ParseOptions{Backend: b, Expectations: exp, Tune: tune})...)
		}
	}
	return diffs
}

// skipRunMismatch parses in with o, and with o and records off, and returns the description of
// the difference, if any.
func skipRunMismatch(t *testing.T, prog *engine.Program, in string, o engine.ParseOptions) []string {
	t.Helper()
	var diffs []string
	{
		off := o
		off.Tune.SkipOff = true
		n, err := prog.ParseWith("main", in, off)
		want := skipDump(t, n, err)
		n, err = prog.ParseWith("main", in, o)
		if got := skipDump(t, n, err); got != want {
			diffs = append(diffs, "input "+strings.ReplaceAll(in, "\n", `\n`)+"\n got  "+got+"\n want "+want)
		}
	}
	return diffs
}

// TestSkipRunsMatchParsesWithoutRecords checks that the records of skip runs change no result:
// values, recovered errors and syntax errors, on every backend.
func TestSkipRunsMatchParsesWithoutRecords(t *testing.T) {
	rng := rand.New(rand.NewSource(75))
	for _, g := range skipRunGrammars {
		prog := enginetest.MustCompile(t, g.Src)
		inputs := codegentest.SkipRunInputs(g.Alphabet, 300, rng)
		for _, b := range []engine.Backend{engine.Closure, engine.Bytecode, engine.BytecodeIterative} {
			if diffs := skipRunMismatches(t, prog, inputs, b, state.Tuning{}); len(diffs) > 0 {
				t.Errorf("%s, %s: %d parses differ, first:\n%s", g.Name, b, len(diffs), diffs[0])
			}
		}
	}
	for _, c := range codegentest.GenCorpus(t) {
		if !strings.Contains(c.Src, "#recover") {
			continue
		}
		g, err := enginetest.Parse(c.Src)
		if err != nil {
			t.Fatalf("corpus %s: %v", c.Name, err)
		}
		prog, err := entry.Compile(g, entry.Options{Compile: check.Options{SourceInfo: true}})
		if err != nil {
			t.Fatalf("corpus %s: %v", c.Name, err)
		}
		for _, b := range []engine.Backend{engine.Closure, engine.Bytecode, engine.BytecodeIterative} {
			if diffs := skipRunMismatches(t, prog, c.Inputs, b, state.Tuning{}); len(diffs) > 0 {
				t.Errorf("corpus %s, %s: %d parses differ, first:\n%s", c.Name, b, len(diffs), diffs[0])
			}
		}
	}
}

// TestSkipRunsNegativeControls checks that the comparisons detect a record that leaves out its end
// or its expectations, and records stored when their iteration ends instead of when the walk does.
// Records are reused from the third walk over a position on, which the nested family reaches at
// once.
func TestSkipRunsNegativeControls(t *testing.T) {
	var prog *engine.Program
	for _, g := range skipRunGrammars {
		if g.Name == "nested recovery" {
			prog = enginetest.MustCompile(t, g.Src)
		}
	}
	for _, tc := range []struct {
		mutation int
		input    string
	}{
		{state.SkipKeepPos, "((((a"},
		{state.SkipNoExpected, "((((a"},
		{state.SkipEarlyStore, "((((((a("},
	} {
		for _, b := range []engine.Backend{engine.Closure, engine.Bytecode, engine.BytecodeIterative} {
			if diffs := skipRunMismatches(t, prog, []string{tc.input}, b, state.Tuning{SkipMut: tc.mutation}); len(diffs) == 0 {
				t.Errorf("mutation %d, %s: no difference on %q", tc.mutation, b, tc.input)
			}
		}
	}
}

// TestSkipRunsBudgetAbort checks that a parse stopped by the budget in the middle of a walk leaves
// no partial records behind: at every budget, a parse either fails with the compute limit or gives
// the result of the unlimited parse, and an unlimited parse after each stopped one does too. The
// nested family stops in recording walks at most budgets.
func TestSkipRunsBudgetAbort(t *testing.T) {
	if !state.BudgetControlsEnabled {
		t.Skip("budget controls are unavailable in the reference build")
	}
	var prog *engine.Program
	for _, g := range skipRunGrammars {
		if g.Name == "nested recovery" {
			prog = enginetest.MustCompile(t, g.Src)
		}
	}
	in := strings.Repeat("(", 30) + "a" + strings.Repeat(")", 5)
	for _, b := range []engine.Backend{engine.Closure, engine.Bytecode, engine.BytecodeIterative} {
		n, err := prog.ParseWith("main", in, engine.ParseOptions{Backend: b, Expectations: true})
		want := skipDump(t, n, err)
		stopped := 0
		for budget := uint64(1); ; budget++ {
			o := engine.ParseOptions{Backend: b, Expectations: true, Limits: runtime.Limits{Compute: budget}}
			n, err := prog.ParseWith("main", in, o)
			if errors.Is(err, runtime.ErrLimit) {
				stopped++
				n, err := prog.ParseWith("main", in, engine.ParseOptions{Backend: b, Expectations: true})
				if got := skipDump(t, n, err); got != want {
					t.Fatalf("%s: after a parse stopped at budget %d:\n got  %s\n want %s", b, budget, got, want)
				}
				continue
			}
			if got := skipDump(t, n, err); got != want {
				t.Fatalf("%s: budget %d:\n got  %s\n want %s", b, budget, got, want)
			}
			break
		}
		if stopped < 100 {
			t.Fatalf("%s: only %d budgets stop the parse", b, stopped)
		}
	}
}

// TestSkipRunsDocument checks that Documents, which reuse results by the input range they examined,
// give the results of fresh parses with skip-run records, and that edits detect records that leave
// out the end of their examined range (random edits) or its start (skipRunLineStart). Only a
// recovery pass runs the skips, so the start rule of each grammar begins with a recovery, which every
// text of the Document needs, and ends with the rest of the text, so that the recovery pass succeeds
// and its tree shows what each line gave.
func TestSkipRunsDocument(t *testing.T) {
	var progs []*engine.Program
	var alphabets []string
	for _, g := range skipRunGrammars {
		if g.Name == "line starts in the element" || g.Name == "look-ahead past the end" {
			src := strings.Replace(g.Src, "rule main = ln* $$", "rule main = lead ln* rest $$", 1)
			if src == g.Src {
				t.Fatalf("%s: the start rule is not the one that the test changes", g.Name)
			}
			src += "\nrule lead = \"#\" #recover(skip=\"~\")\nrule rest = .* #atomic"
			progs, alphabets = append(progs, enginetest.MustCompile(t, src)), append(alphabets, g.Alphabet)
		}
	}
	lineStart := enginetest.MustCompile(t, skipRunLineStart)
	for _, mutation := range []int{0, state.SkipNoExamined, state.SkipNoFrom} {
		for _, b := range []engine.Backend{engine.Closure, engine.Bytecode, engine.BytecodeIterative} {
			detected := false
			for i, prog := range progs {
				diff := skipRunDocumentDiff(t, prog, alphabets[i], b, mutation)
				if mutation == 0 && diff != "" {
					t.Errorf("%s: %s", b, diff)
				}
				detected = detected || diff != ""
			}
			switch mutation {
			case 0:
				if diff := skipRunLineStartDiff(t, lineStart, b, mutation); diff != "" {
					t.Errorf("%s: %s", b, diff)
				}
			case state.SkipNoFrom:
				if skipRunLineStartDiff(t, lineStart, b, mutation) == "" {
					t.Errorf("mutation %d, %s: the edit of the line start made no difference", mutation, b)
				}
			case state.SkipNoExamined:
				if !detected {
					t.Errorf("mutation %d, %s: no random edit made a difference", mutation, b)
				}
			}
		}
	}
}

// skipRunLineStart is a grammar whose rule x, called after a "\n" or a "=", skips an "a" before a
// "z" only at the start of a line. In "~11=az!" the calls of x after each "1" walk up to the "a", where
// the second of them makes a record, so that the call after the "=" takes its walk from it. The
// examined range of the record starts at the "=", and its walk ends where it began, so that call
// fails. It succeeds when an edit makes the "=" a "\n", and only the start of the range tells it. The
// call must fail before the edit: a Document drops every result with recovered errors after an edit,
// whatever it examined.
const skipRunLineStart = `
rule main = lead ln* rest $$
rule lead = "#" #recover(skip="~")
rule rest = .* #atomic
rule ln = "1" x "2" / [=\n] x "!" / [1az!=\n]
rule x = "b" #recover(skip=(^ "a" / [1=\n] / "a" !"z")* "z"?)
`

// skipRunLineStartDiff parses a Document of skipRunLineStart, whose program is prog, whose records are
// broken by mutation (none if 0), before and after the edit of the line start, and returns the first
// difference from a fresh parse without records, or "".
func skipRunLineStartDiff(t *testing.T, prog *engine.Program, b engine.Backend, mutation int) string {
	t.Helper()
	o := engine.ParseOptions{Backend: b, Expectations: true, Tune: state.Tuning{SkipMut: mutation}}
	doc, err := prog.NewDocumentWith("main", "~11=az!", o)
	if err != nil {
		t.Fatal(err)
	}
	if diff := skipRunFreshDiff(t, prog, doc, b); diff != "" {
		return diff
	}
	if err := doc.Edit(3, 4, "\n"); err != nil {
		t.Fatal(err)
	}
	return skipRunFreshDiff(t, prog, doc, b)
}

// skipRunDocument is what skipRunFreshDiff needs of a Document.
type skipRunDocument interface {
	Parse() (value.Node, error)
	Text() string
}

// skipRunFreshDiff parses doc and returns the difference from a fresh parse of its text without
// records, or "".
func skipRunFreshDiff(t *testing.T, prog *engine.Program, doc skipRunDocument, b engine.Backend) string {
	t.Helper()
	n, err := doc.Parse()
	got := skipDump(t, n, err)
	n, err = prog.ParseWith("main", doc.Text(), engine.ParseOptions{Backend: b, Expectations: true, Tune: state.Tuning{SkipOff: true}})
	if want := skipDump(t, n, err); got != want {
		return "edit " + strings.ReplaceAll(doc.Text(), "\n", `\n`) + "\n got  " + got + "\n want " + want
	}
	return ""
}

// skipRunDocumentDiff edits a Document whose records are broken by mutation (none if 0) at random,
// after the "~" that its text begins with, and returns the first difference between its parse and a
// fresh parse without records, or "".
// Under a mutation, a Document that reuses a stale result can also run past the end of its input;
// the panic counts as a difference.
func skipRunDocumentDiff(t *testing.T, prog *engine.Program, alphabet string, b engine.Backend, mutation int) (diff string) {
	t.Helper()
	if mutation != 0 {
		defer func() {
			if e := recover(); e != nil {
				diff = fmt.Sprint("panic: ", e)
			}
		}()
	}
	rng := rand.New(rand.NewSource(7))
	o := engine.ParseOptions{Backend: b, Expectations: true, Tune: state.Tuning{SkipMut: mutation}}
	doc, err := prog.NewDocumentWith("main", "~!a?ad\n?baz\n!aa?ac\n", o)
	if err != nil {
		t.Fatal(err)
	}
	doc.Parse()
	for i := 0; i < 3000; i++ {
		cur := []rune(doc.Text())
		start := 1 + rng.Intn(len(cur))
		end := start + rng.Intn(min(3, len(cur)-start)+1)
		ins := ""
		for k := rng.Intn(3); k > 0; k-- {
			ins += string(alphabet[rng.Intn(len(alphabet))])
		}
		if len(cur)-(end-start)+len(ins) > 40 {
			ins = ""
		}
		if err := doc.Edit(start, end, ins); err != nil {
			t.Fatal(err)
		}
		if diff := skipRunFreshDiff(t, prog, doc, b); diff != "" {
			return diff
		}
	}
	return ""
}

// TestSkipRunsStream checks that a stream, which drops the records before each commit it prunes
// at, streams the elements and errors of a parse without records.
func TestSkipRunsStream(t *testing.T) {
	// The walks before an "e" fail and those before a "d" recover.
	prog := enginetest.MustCompile(t, `rule main = (x / [ace])* #stream $$
rule x = ("b" #recover(skip=[ac]+)) "d"`)
	input := strings.Repeat(strings.Repeat("a", 40)+"c"+strings.Repeat("a", 9)+"e"+strings.Repeat("a", 20)+"d", 50)
	run := func(off bool, b engine.Backend) string {
		var out strings.Builder
		err := prog.ParseStreamWith("main", strings.NewReader(input), func(n value.Node) error {
			out.WriteString(skipDump(t, n, nil) + "\n")
			return nil
		}, engine.ParseOptions{Backend: b, Expectations: true, Tune: state.Tuning{SkipOff: off}})
		return out.String() + skipDump(t, value.Node{}, err)
	}
	for _, b := range []engine.Backend{engine.Closure, engine.Bytecode, engine.BytecodeIterative} {
		if got, want := run(false, b), run(true, b); got != want {
			t.Errorf("%s: the streams differ", b)
		}
	}
}

// TestSkipRunsWideMinimum checks a skip-run site whose minimum is beyond 32 bits, through the
// bytecode and its file: the Flow body holds the minimum as a constant of the full integer range.
// wideMinimum matches the start of skip-run site 1 followed by the constant 4294967296, the
// minimum that the walk compares the visits with.
var wideMinimum = regexp.MustCompile(`RUNBEGIN +site=1 [^\n]*\n(?:[^\n]*\n){0,4}[^\n]*CONST +r\d+ = 4294967296\n`)

func TestSkipRunsWideMinimum(t *testing.T) {
	if strconv.IntSize < 64 {
		t.Skip("bounds exceed a 32-bit implementation's source integer range")
	}
	prog := enginetest.MustCompile(t, `rule main = (x / [ab])* $$
rule x = ("c" #recover(skip=[a] #repeat(4294967296,) / [b]+)) "d"`)
	if dis := prog.Module().Disassemble(); !wideMinimum.MatchString(dis) || !strings.Contains(dis, "RUNBEGIN   site=2 ") {
		t.Fatalf("no skip-run site 1 with the minimum 4294967296, or no site 2:\n%s", dis)
	}
	for _, mode := range enginetest.ValueModes {
		saved := enginetest.SaveLoad(t, prog, "main", mode)
		for _, b := range []engine.Backend{engine.Bytecode, engine.BytecodeIterative} {
			for _, in := range []string{"aabbd", "bbbab", "abd"} {
				if diffs := skipRunMismatch(t, saved, in, enginetest.ServedBy(mode, engine.ParseOptions{Backend: b, Expectations: true})); len(diffs) > 0 {
					t.Errorf("%s %s: %s", mode, b, diffs[0])
				}
			}
		}
	}
}

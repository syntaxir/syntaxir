package print_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/testing/childexec"
	"syntaxir.dev/sxir/internal/testing/codegentest"
)

// The tests of what the strict pass of a generated Go parse releases under a memory limit
// (spec/runtime/parsing.md#memory-limit): the recovery memo of a Document, and the checkpoint of a
// start rule with a #stream repetition. In both the strict pass stops only where the parse with
// recovery off stops.

// releaseStreamGrammar has a start rule with a #stream repetition behind items that a resume replays.
const releaseStreamGrammar = `@start
rule main = h:("h" / "g") "(" w:(xs:item* #stream) ")" $$
rule item = "a" ";" #missing / "a" "x" / "b" ";" #missing`

// releaseLinesGrammar parses lines of words, each of which recovers to the end of its line.
const releaseLinesGrammar = "rule main = line* $$\nrule line = word #recover(skip=[^\\n]* \"\\n\")\nrule word = [a-z]+ \"\\n\""

// releaseMutants are the mutants of the library that the checks must catch: a strict pass that keeps
// the checkpoint above the limit, one that does not count it, one of a string parse that fails without
// the checkpoint and starts the recovery pass at the beginning, one that keeps the recovery memo above
// the limit, Documents whose passes share a value stack and count its storage, and a release that counts the whole history
// again, without the run record that the pass took out of it and still holds. Where wants is not empty,
// a finding must begin with each of its strings.
var releaseMutants = []struct {
	name, file, old, new string
	wants                []string
}{
	{"checkpoint kept", "stream_checkpoint.go", "\tif ck := p.ckpt.ck; p.ckpt.mode != checkpointRecord || ck == nil || ck.count == 0 {\n\t\treturn false\n", "\tif limit > 0 {\n\t\treturn false\n", nil},
	{"checkpoint uncounted", "stream_checkpoint.go", "\t\treturn p.bytesOf(ck)\n\t}\n\treturn p.ckpt.kept\n", "\t\treturn 0\n\t}\n\treturn p.ckpt.kept\n", nil},
	{"release forgotten", "lib.go", "\tp.stopReleased()\n", "\n", nil},
	{"recovery memo kept", "document.go", "\tif c == nil || c.limits.Memory == 0 || !d.recovers {\n", "\tif c == nil || c.limits.Memory != 0 {\n", nil},
	{"one value stack", "document.go", "= &r.memo, &r.runs, &r.runGen, &r.kids\n", "= &r.memo, &r.runs, &r.runGen, &d.kids\n", nil},
	{"history counted again", "document.go", "\t\tc.retained -= min(c.retained, added)\n\t\td.dropRecoveryMemo()\n", "\t\t_ = added\n\t\td.dropRecoveryMemo()\n\t\tc.retained = d.retainedBesides(false)\n",
		[]string{"strict count, typed false", "strict count, typed true"}},
}

// TestGeneratedRecoveryRelease checks the releases of the strict pass of a generated parse in every form
// of a parse (releaseFindings), and that some check catches each mutant of the library.
func TestGeneratedRecoveryRelease(t *testing.T) {
	t.Parallel()
	codegentest.NeedsBudgetControls(t)
	if testing.Short() {
		t.Skip("builds generated code")
	}
	goBin := "go"
	for _, f := range releaseFindings(t, goBin, codegentest.LibCopy()) {
		t.Error(f)
	}
	for _, m := range releaseMutants {
		edits := map[string][2]string{m.file: {m.old, m.new}}
		if m.name == "one value stack" {
			// The passes may share the storage of a stack that counts at the most it holds. The mutant counts
			// the storage too, which is what the values that one pass gathered would cost the other.
			edits["budget_memory.go"] = [2]string{"\tn := (notePeak(&k.kids, p.KidStack) + ", "\tn := (uint64(cap(p.KidStack)) + "}
		}
		found := releaseFindings(t, goBin, libWith(t, m.name, edits))
		if len(found) == 0 {
			t.Errorf("mutant %q not caught", m.name)
		}
		for _, want := range m.wants {
			if !slices.ContainsFunc(found, func(f string) bool { return strings.HasPrefix(f, want) }) {
				t.Errorf("mutant %q: no finding begins with %q: %.500q", m.name, want, found)
			}
		}
	}
}

// releaseFindings generates the parsers of the grammars above against the library copy lib and returns
// what is wrong with their parses under memory limits, as the generated program describes the checks.
func releaseFindings(t *testing.T, goBin, lib string) []string {
	t.Helper()
	dir := t.TempDir()
	write := func(name, content string) {
		path := filepath.Join(dir, name)
		os.MkdirAll(filepath.Dir(path), 0o755)
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("go.mod", codegentest.GoModAt("releases", lib))
	for pkg, grammar := range map[string]string{"s": releaseStreamGrammar, "l": releaseLinesGrammar} {
		g, err := parseTest(grammar)
		if err != nil {
			t.Fatal(err)
		}
		code, err := codegentest.GenerateCode(t, g, common.GenOptions{Package: pkg, Start: "main", Types: true, Document: true, Stream: pkg == "s"})
		if err != nil {
			t.Fatal(err)
		}
		write(pkg+"/parser.go", string(code))
	}
	write("main.go", `package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	sxirruntime "syntaxir.dev/sxir/pkg/runtime"
	sxirvalue "syntaxir.dev/sxir/pkg/runtime/value"

	"releases/l"
	"releases/s"
)

type option = sxirruntime.ParseOption

var findings = []string{}

func fail(format string, args ...any) { findings = append(findings, fmt.Sprintf(format, args...)) }

func check(err error) {
	if err != nil {
		panic(err)
	}
}

func memory(limit uint64) option { return sxirruntime.WithLimits(sxirruntime.Limits{Memory: limit}) }

func memoryStop(err error) *sxirruntime.LimitError {
	var le *sxirruntime.LimitError
	if errors.As(err, &le) && le.Kind == sxirruntime.LimitMemory {
		return le
	}
	return nil
}

// least returns the least memory limit at which ends reports true, as every larger one does.
func least(ends func(limit uint64) bool) uint64 {
	lo, hi := uint64(1), uint64(1)<<30
	for lo < hi {
		if mid := lo + (hi-lo)/2; ends(mid) {
			hi = mid
		} else {
			lo = mid + 1
		}
	}
	return lo
}

// forms are the forms of a parse of the grammar with a #stream repetition.
var forms = []struct {
	name  string
	parse func(input string, opts ...option) error
}{
	{"Parse", func(input string, opts ...option) error { _, err := s.Parse(input, opts...); return err }},
	{"ParseReader", func(input string, opts ...option) error {
		_, err := s.ParseReader(strings.NewReader(input), opts...)
		return err
	}},
	{"ParseStream", func(input string, opts ...option) error {
		return s.ParseStream(strings.NewReader(input), func(s.Node) error { return nil }, opts...)
	}},
	{"ParseValue", func(input string, opts ...option) error { _, err := s.ParseValue(input, opts...); return err }},
	{"Document.Parse", func(input string, opts ...option) error {
		d, err := s.NewDocument(input, opts...)
		check(err)
		_, err = d.Parse()
		return err
	}},
	{"Document.ParseValue", func(input string, opts ...option) error {
		d, err := s.NewDocument(input, opts...)
		check(err)
		_, err = d.ParseValue()
		return err
	}},
}

// checkpoints checks each form at the least limit at which the parse with recovery off ends, which
// only the checkpoint passes: a valid input still parses, and an input whose strict pass fails returns
// the memory stop of the recovery pass, whose Used is the count with the checkpoint and whose Requested
// is its rise since a check within the limit. Under a larger limit the parse recovers. Its elements after
// the failure are no "ax", which no recovery pass matches: the choice of item takes the alternative that
// inserts (spec/language/pragmas.md#missing).
func checkpoints() {
	elements := strings.Repeat("ax", 3000)
	valid, invalid := "h("+elements+")", "h("+elements+"bbb)"
	for _, f := range forms {
		parse := func(input string, limit uint64, opt option) error { return f.parse(input, opt, memory(limit)) }
		off := func(input string) uint64 {
			return least(func(limit uint64) bool { return memoryStop(parse(input, limit, s.WithoutRecovery())) == nil })
		}
		missing := sxirruntime.WithMissingTokens(8)
		limit := off(valid)
		if err := parse(valid, limit, missing); err != nil {
			fail("%s: the valid input at the limit %d of recovery off: %v", f.name, limit, err)
		}
		limit = off(invalid)
		err := parse(invalid, limit, missing)
		if e := memoryStop(err); e == nil {
			fail("%s: the invalid input at the limit %d of recovery off: %.200v", f.name, limit, err)
		} else if e.Limit != limit || e.Used <= limit || e.Requested == 0 || e.Requested > e.Used || e.Used-e.Requested > limit {
			fail("%s: the memory stop at the limit %d: %+v", f.name, limit, *e)
		}
		both := least(func(limit uint64) bool { return memoryStop(parse(invalid, limit, missing)) == nil })
		var errs sxirvalue.SyntaxErrors
		if err := parse(invalid, both, missing); !errors.As(err, &errs) || both <= limit {
			fail("%s: the invalid input at the limit %d, over %d of recovery off: %.200v", f.name, both, limit, err)
		}
	}
}

// document returns a Document of text, parsed once, then edited by edit, and its parse of the kind
// typed.
func document(text string, typed bool, edit func(d *l.Document), opts ...option) (*l.Document, func(opts ...option) error) {
	d, err := l.NewDocument(text, opts...)
	check(err)
	parse := func(opts ...option) error {
		if typed {
			_, err := d.ParseValue(opts...)
			return err
		}
		_, err := d.Parse(opts...)
		return err
	}
	if parse() == nil {
		panic("the invalid text parsed")
	}
	edit(d)
	return d, parse
}

// recoveryMemo checks that the strict pass of a Document releases the recovery memo before it reports a
// memory stop: under the least limit at which a Document with recovery off parses a valid text, whose
// strict memo and the recovery memo pass the limit together, one with recovery on parses it too, and
// recovers in the next parse, with the strict pass's error and the one that line recovered, which differs
// from it as it does not expect the end of the input.
func recoveryMemo(typed bool) {
	valid := strings.Repeat("ab\n", 300)
	broken := valid[:450] + "1" + valid[451:]
	edit := func(d *l.Document) {
		check(d.Edit(450, 451, "a"))
		check(d.Edit(900, 900, valid))
	}
	limit := least(func(limit uint64) bool {
		_, parse := document(broken, typed, edit, l.WithoutRecovery())
		return parse(memory(limit)) == nil
	})
	d, parse := document(broken, typed, edit)
	before := d.CacheStats()
	if before.EstimatedBytes > limit || before.Recovery.LiveMemoEntries == 0 {
		fail("typed %v: the caches before the parse, %+v, pass the limit %d or hold no recovery memo", typed, before, limit)
	}
	if err := parse(memory(limit)); err != nil {
		fail("typed %v: the valid text under the limit %d of recovery off: %v", typed, limit, err)
	}
	if cs := d.CacheStats(); cs.Recovery.LiveMemoEntries != 0 || cs.Strict.LiveMemoEntries == 0 {
		fail("typed %v: the caches after the release: %+v", typed, cs)
	}
	check(d.Edit(450, 451, "1"))
	var errs sxirvalue.SyntaxErrors
	if err := parse(); !errors.As(err, &errs) || len(errs) != 2 {
		fail("typed %v: the invalid text after the release: %v", typed, err)
	}
}

// strictCount checks that a strict pass which releases the recovery memo counts its own caches as a
// Document with recovery off does, also after it took the record of the run of lines that it resumes:
// from the size of the strict caches to the least limit at which the valid text parses, the two
// Documents stop at the same check with the same count, or both parse the text. The text before has the
// given number of lines, of 300. With all of them the recovery memo is as large as the strict one, and a
// parse under these limits releases it at its start; with a few of them the parse takes more memory than
// the recovery memo, and a check in the strict pass releases it.
func strictCount(typed bool, lines int) {
	valid := strings.Repeat("ab\n", 300)
	first, at := valid[:3*lines], 3*lines-3
	// run parses the valid text under the limit after a parse of the broken one, and returns the error,
	// the counts of the strict pass and the units, and the bytes retained before the parse. A parse of the
	// first text without the error comes before both, as the public forms of the values that a parse
	// returns stay with the values: the broken text returns them with recovery on alone.
	run := func(limit uint64, opts ...option) (err error, strict sxirruntime.PassStats, units, retained uint64) {
		d, err := l.NewDocument(first, opts...)
		check(err)
		parse := func(opts ...option) error {
			if typed {
				_, err := d.ParseValue(opts...)
				return err
			}
			_, err := d.Parse(opts...)
			return err
		}
		check(parse())
		check(d.Edit(at, at+1, "1"))
		if parse() == nil {
			panic("the invalid text parsed")
		}
		check(d.Edit(at, len(first), valid[at:]))
		retained = d.CacheStats().EstimatedBytes
		err = parse(memory(limit), sxirruntime.WithComputeReport(&units))
		return err, d.Stats().Strict, units, retained
	}
	enough := least(func(limit uint64) bool { err, _, _, _ := run(limit, l.WithoutRecovery()); return err == nil })
	_, _, _, low := run(enough, l.WithoutRecovery())
	if low >= enough {
		fail("strict count, typed %v, %d lines: the strict caches of %d bytes leave no limit below %d to test", typed, lines, low, enough)
		return
	}
	running := 0 // the stops after the pass counted units
	for i := uint64(0); i <= 48; i++ {
		limit := low + (enough-low)*i/48
		want, counts, wantUnits, _ := run(limit, l.WithoutRecovery())
		got, strict, units, _ := run(limit)
		if fmt.Sprint(got) != fmt.Sprint(want) || strict != counts || units != wantUnits {
			fail("strict count, typed %v, %d lines, limit %d: got %v, strict pass %+v, %d units; with recovery off %v, %+v, %d", typed, lines, limit, got, strict, units, want, counts, wantUnits)
		}
		if want != nil && wantUnits > 0 {
			running++
		}
	}
	if running == 0 {
		fail("strict count, typed %v, %d lines: no parse stopped while it ran", typed, lines)
	}
}

// valueStack checks that the strict pass of a Document does not count the stack of repetition values
// that a recovery pass grew: the first text is long and fails on its first line, so only the recovery
// pass gathers its lines, and the text after the edit is short and valid. Under the least limit at which
// a Document with recovery off parses it and keeps its history, one with recovery on does too.
func valueStack() {
	broken := "1\n" + strings.Repeat("ab\n", 5000)
	kept := func(limit uint64, opts ...option) (bool, error) {
		d, parse := document(broken, false, func(d *l.Document) { check(d.Edit(0, len(broken), "ab\n")) }, opts...)
		err := parse(memory(limit))
		cs := d.CacheStats()
		// The log of the edits goes with the history.
		return cs.EstimatedBytes > cs.Strict.EstimatedBytes+cs.Recovery.EstimatedBytes, err
	}
	limit := least(func(limit uint64) bool {
		ok, err := kept(limit, l.WithoutRecovery())
		return ok && err == nil
	})
	if ok, err := kept(limit); !ok || err != nil {
		fail("under the limit %d of recovery off: history kept %v, error %v", limit, ok, err)
	}
}

func main() {
	checkpoints()
	recoveryMemo(false)
	recoveryMemo(true)
	for _, lines := range []int{300, 20} {
		strictCount(false, lines)
		strictCount(true, lines)
	}
	valueStack()
	out, err := json.Marshal(findings)
	check(err)
	fmt.Println(string(out))
}
`)
	cmd := childexec.Command(goBin, "run", ".")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), codegentest.GoFlagsEnv, "GOTOOLCHAIN=local")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("go run: %v\n%s", err, out)
	}
	var findings []string
	if err := json.Unmarshal([]byte(strings.TrimSpace(string(out))), &findings); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	return findings
}

package recoverystrict_test

import (
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"unicode/utf8"

	"syntaxir.dev/sxir/internal/runtime/engine"
	"syntaxir.dev/sxir/internal/runtime/state"
	"syntaxir.dev/sxir/internal/testing/recoverystrict"
	"syntaxir.dev/sxir/pkg/runtime"
	"syntaxir.dev/sxir/pkg/runtime/value"
)

// backends are the backends of the engine. The goldens come from the closure backend.
var backends = []engine.Backend{engine.Closure, engine.Bytecode, engine.BytecodeIterative}

// mode is a way to parse the inputs of the recovered differential: with insertion or without it, and
// with expectations recorded or not.
type mode struct {
	insertion, expectations bool
}

var modes = []mode{{false, true}, {true, true}, {false, false}, {true, false}}

func (m mode) String() string {
	return fmt.Sprintf("insertion %t, expectations %t", m.insertion, m.expectations)
}

func (m mode) options() []engine.ParseOption {
	var opts []engine.ParseOption
	if m.insertion {
		opts = append(opts, engine.WithMissingTokens(recoverystrict.MissingTokens))
	}
	if m.expectations {
		opts = append(opts, engine.WithExpectations())
	}
	return opts
}

// golden returns the strict error of r and the outcome of the parse that recovers from its start, in
// the mode m.
func (m mode) golden(r recoverystrict.RecoveredRecord) (*value.SyntaxError, *recoverystrict.Outcome) {
	old := r.Recovery
	if m.insertion && r.Insertion != nil {
		old = r.Insertion
	}
	if m.expectations {
		return r.Strict, old
	}
	return recoverystrict.Unlisted(r.Strict), old.Unrecorded()
}

// recoveredCounts counts what the goldens reach.
type recoveredCounts struct {
	classes map[recoverystrict.Class]int
	invalid int // recovered parses of invalid UTF-8

	// Recovered errors at the position of the strict error, in parses with expectations: dropped
	// ones, equal to it by their expected items or by their messages while the items differ, and kept
	// ones, with other items or other messages.
	droppedItems, droppedMessages, keptItems, keptMessages int
}

func (c *recoveredCounts) add(d recoveredCounts) {
	for k, n := range d.classes {
		c.classes[k] += n
	}
	c.invalid += d.invalid
	c.droppedItems += d.droppedItems
	c.droppedMessages += d.droppedMessages
	c.keptItems += d.keptItems
	c.keptMessages += d.keptMessages
}

// count adds a parse whose recovery pass ends as old, on an input with the strict error strict.
func (c *recoveredCounts) count(strict *value.SyntaxError, old *recoverystrict.Outcome, valid bool) {
	c.classes[old.Class]++
	if old.Class != recoverystrict.Recovered {
		return
	}
	if !valid {
		c.invalid++
	}
	dropped := false
	for _, e := range old.Errors {
		labelled := len(e.Messages)+len(strict.Messages) > 0
		switch {
		case e.Pos != strict.Pos:
		case sameError(e, strict):
			if !dropped && !labelled {
				c.droppedItems++
			}
			if !dropped && labelled && !slices.Equal(e.Expected, strict.Expected) {
				c.droppedMessages++
			}
			dropped = true
		case labelled:
			c.keptMessages++
		default:
			c.keptItems++
		}
	}
}

// recoveredGoldens returns the recovered goldens of g and its parser.
func recoveredGoldens(t *testing.T, g recoverystrict.Grammar) ([]recoverystrict.RecoveredRecord, *engine.Parser) {
	t.Helper()
	path := g.RecoveredPath("testdata")
	header, recs, err := readLines[recoverystrict.RecoveredRecord](path)
	if err != nil {
		t.Fatalf("%v: run hack/recovery-strict-goldens.sh", err)
	}
	checkEngine(t, path, header)
	p, err := g.Compile(root, false)
	if err != nil {
		t.Fatal(err)
	}
	return recs, p
}

// enabled returns whether recovery is enabled for the parses of g in the mode m.
func enabled(t *testing.T, g recoverystrict.Grammar) func(m mode) bool {
	t.Helper()
	recovery, insertion, err := g.Enabled(root)
	if err != nil {
		t.Fatal(err)
	}
	return func(m mode) bool { return m.insertion && insertion || !m.insertion && recovery }
}

// TestRecovered checks the recovered differential: on every input that the strict pass rejects, the
// parse with recovery enabled returns what the engine before strict-first recovery returned, apart
// from what strict-first recovery changes by its rules (spec/runtime/parsing.md, "Strict-First
// Recovery"). The golden line of each input names the class of its outcome, and the test applies the
// rule of that class exactly (wantRecovered), to the whole errors in the modes with expectations, on
// every backend. It skips no input but Grammar.Resumed. Without the entries that the strict pass hands
// over, the units are exact too; with them, as in every parse outside tests, the units are at most
// those. Every class that changes a result must occur, and every way in which a recovered error at the
// position of the strict error is dropped or kept.
func TestRecovered(t *testing.T) {
	gs, err := recoverystrict.Grammars(root)
	if err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	total := recoveredCounts{classes: map[recoverystrict.Class]int{}}
	t.Run("grammars", func(t *testing.T) {
		for _, g := range gs {
			t.Run(g.Name, func(t *testing.T) {
				t.Parallel()
				counts := checkRecovered(t, g)
				mu.Lock()
				defer mu.Unlock()
				total.add(counts)
			})
		}
	})
	for _, c := range []recoverystrict.Class{recoverystrict.Recovered, recoverystrict.Silent, recoverystrict.Failed, recoverystrict.MissingLimit} {
		if total.classes[c] == 0 {
			t.Errorf("no input of the goldens is of the class %q", c)
		}
	}
	for what, n := range map[string]int{
		"recovers with invalid UTF-8": total.invalid,
		"recovers the strict error":   total.droppedItems,
		"recovers an error with the messages of the strict error and other expected items": total.droppedMessages,
		"recovers an error with other expected items at the position of the strict error":  total.keptItems,
		"recovers an error with other messages than the strict error at its position":      total.keptMessages,
	} {
		if n == 0 {
			t.Errorf("no input of the goldens %s", what)
		}
	}
	t.Logf("%+v", total)
}

// checkRecovered checks the recovered goldens of g and returns what they reach.
func checkRecovered(t *testing.T, g recoverystrict.Grammar) recoveredCounts {
	counts := recoveredCounts{classes: map[recoverystrict.Class]int{}}
	recs, p := recoveredGoldens(t, g)
	recovers := enabled(t, g)
	recovering, resumed := 0, 0
	for _, r := range recs {
		if r.Recovery.Class == recoverystrict.Recovered || r.Insertion != nil && r.Insertion.Class == recoverystrict.Recovered {
			recovering++
		}
		for _, m := range modes {
			strict, old := m.golden(r)
			_, strictUnits, err := recoverystrict.ParseNode(p, r.Input(), append(m.options(), engine.Use(runtime.WithoutRecovery()))...)
			if e, ok := err.(*value.SyntaxError); !ok || !equalError(e, strict) {
				t.Errorf("%v, input %q: the parse with recovery off returns %v, want %v", m, r.Input(), err, strict)
				continue
			}
			w := wantRecovered(strict, old, strictUnits, recovers(m))
			if m.insertion && slices.Contains(g.Resumed, r.Input()) {
				resumed++ // TestRecoveredStreamResume
				continue
			}
			if recovers(m) {
				counts.count(strict, old, r.Base64 == nil)
			}
			// The units with and without the entries of the strict pass, on the first backend.
			var first [2]uint64
			for _, b := range backends {
				for i, share := range []int{state.ShareOff, 0} {
					passes := 0
					tuned := p.OnBackend(b).WithTuning(state.Tuning{ShareMut: share, PassEnd: func(*state.Parser, error) { passes++ }})
					n, units, err := recoverystrict.ParseNode(tuned, r.Input(), m.options()...)
					name := fmt.Sprintf("%v, %v, shared entries %t, input %q (%s)", b, m, share == 0, r.Input(), old.Class)
					if diff := w.diff(r.Input(), n, err); diff != "" {
						t.Errorf("%s: %s", name, diff)
					}
					if want := map[bool]int{false: 1, true: 2}[recovers(m)]; passes != want {
						t.Errorf("%s: %d passes, want %d", name, passes, want)
					}
					// A #stream start rule spends no units again on the elements before its last commit
					// point, and a recovery pass none on what it takes from the strict pass.
					if atMost := g.Stream || share == 0; units > w.units || !atMost && units != w.units {
						t.Errorf("%s: %d units, want %d (at most: %t)", name, units, w.units, atMost)
					}
					if b == backends[0] {
						first[i] = units
					} else if units != first[i] {
						t.Errorf("%s: %d units, on %v %d", name, units, backends[0], first[i])
					}
				}
			}
		}
	}
	if recovering < g.Recovers {
		t.Errorf("the goldens hold %d inputs that recover, want at least %d", recovering, g.Recovers)
	}
	if want := 2 * len(g.Resumed); resumed != want {
		t.Errorf("the goldens hold %d parses that a resume changes, want %d", resumed, want)
	}
	return counts
}

// TestRecoveredDocuments checks that a Document edited into the inputs of the goldens, valid and
// rejected ones by turns, returns for each what the parse from scratch returns by the goldens. It
// leaves out invalid UTF-8, in place of which a Document holds U+FFFD: its text is another input then.
func TestRecoveredDocuments(t *testing.T) {
	gs, err := recoverystrict.Grammars(root)
	if err != nil {
		t.Fatal(err)
	}
	for _, g := range gs {
		t.Run(g.Name, func(t *testing.T) {
			t.Parallel()
			recs, p := recoveredGoldens(t, g)
			recovers := enabled(t, g)
			_, all, err := readLines[recoverystrict.Record](g.GoldenPath("testdata"))
			if err != nil {
				t.Fatal(err)
			}
			valid := slices.DeleteFunc(all, func(r recoverystrict.Record) bool { return r.Rejected || !utf8.ValidString(r.Input()) })
			recs = slices.DeleteFunc(recs, func(r recoverystrict.RecoveredRecord) bool { return !utf8.ValidString(r.Input()) })
			for _, b := range backends {
				for _, m := range modes {
					doc, err := p.OnBackend(b).NewDocument("", m.options()...)
					if err != nil {
						t.Fatal(err)
					}
					for i, r := range recs {
						if len(valid) > 0 {
							v := valid[i%len(valid)]
							edit(t, doc, v.Input())
							n, err := doc.Parse()
							if got := recoverystrict.Brief(recoverystrict.ResultText(v.Input(), n, err)); got != v.Result {
								t.Errorf("%v, %v, valid input %q:\ngot  %s\nwant %s", b, m, v.Input(), got, v.Result)
							}
						}
						if m.insertion && slices.Contains(g.Resumed, r.Input()) {
							continue
						}
						edit(t, doc, r.Input())
						n, err := doc.Parse()
						strict, old := m.golden(r)
						if diff := wantRecovered(strict, old, 0, recovers(m)).diff(r.Input(), n, err); diff != "" {
							t.Errorf("%v, %v, input %q (%s): %s", b, m, r.Input(), old.Class, diff)
						}
					}
				}
			}
		})
	}
}

// edit makes the text of doc text, with one edit of the characters between the common start and the
// common end of the two.
func edit(t *testing.T, doc *engine.Document, text string) {
	t.Helper()
	from, to := []rune(doc.Text()), []rune(text)
	start, end := 0, 0
	for start < min(len(from), len(to)) && from[start] == to[start] {
		start++
	}
	for end < min(len(from), len(to))-start && from[len(from)-1-end] == to[len(to)-1-end] {
		end++
	}
	if err := doc.Edit(start, len(from)-end, string(to[start:len(to)-end])); err != nil {
		t.Fatal(err)
	}
	if doc.Text() != text {
		t.Fatalf("the edit gives the text %q, want %q", doc.Text(), text)
	}
}

// TestRecoveredStreamResume checks the result that strict-first recovery changes on purpose for a
// #stream start rule, on the input "aba" of the grammar stream-resume. The strict pass matches the
// element "ab" and fails after the second "a". The recovery pass keeps the element and inserts the
// ";" at the end, while a parse that recovers from its start inserts one after the first "a" and
// fails at the "b".
func TestRecoveredStreamResume(t *testing.T) {
	gs, err := recoverystrict.Grammars(root)
	if err != nil {
		t.Fatal(err)
	}
	i := slices.IndexFunc(gs, func(g recoverystrict.Grammar) bool { return g.Name == "stream-resume" })
	recs, p := recoveredGoldens(t, gs[i])
	j := slices.IndexFunc(recs, func(r recoverystrict.RecoveredRecord) bool { return r.Input() == "aba" })
	if j < 0 {
		t.Fatal(`the goldens have no input "aba"`)
	}
	m := mode{insertion: true, expectations: true}
	strict, old := m.golden(recs[j])
	if old.Class != recoverystrict.Failed {
		t.Errorf("the parse that recovers from its start ends as %q, want %q", old.Class, recoverystrict.Failed)
	}
	inserted := &value.SyntaxError{Pos: 3, Line: 1, Col: 4, Expected: []string{`";"`}}
	for _, b := range backends {
		n, _, err := recoverystrict.ParseNode(p.OnBackend(b), "aba", m.options()...)
		errs, ok := err.(value.SyntaxErrors)
		if !ok || !slices.EqualFunc(errs, []*value.SyntaxError{strict, inserted}, equalError) {
			t.Errorf("%v: got the errors %v, want %v and %v", b, err, strict, inserted)
		}
		if text := recoverystrict.ResultText("aba", n, nil); !strings.Contains(text, `"value":"b"`) || !strings.Contains(text, `"error"`) {
			t.Errorf("%v: the value %s has not both the element \"ab\" and the inserted \";\"", b, text)
		}
	}
}

// want is a result that a parse must return: the node of old, if it returns one, with errs, or else
// the text of another error. listed says that the errors are a value.SyntaxErrors, which says that the parse
// recovered, and not one *value.SyntaxError.
type want struct {
	old    *recoverystrict.Outcome // nil without a node
	errs   []*value.SyntaxError
	listed bool
	other  string
	units  uint64
}

// wantRecovered returns the result of the parse on an input whose strict pass fails with the error
// strict after strictUnits, where a parse that recovers from its start ends with old, by the rules of
// the spec, "Strict-First Recovery". recovers says whether recovery is enabled for the parse.
func wantRecovered(strict *value.SyntaxError, old *recoverystrict.Outcome, strictUnits uint64, recovers bool) want {
	if !recovers {
		// The parse has one pass, which must be the parse of the engine before.
		w := want{errs: old.Errors, listed: old.Class == recoverystrict.Recovered, other: old.Error, units: old.Units}
		if w.listed || old.Class == recoverystrict.Silent {
			w.old = old
		}
		return w
	}
	alone := want{errs: []*value.SyntaxError{strict}, units: strictUnits + old.Units}
	switch old.Class {
	case recoverystrict.Recovered:
		// The strict error leads, and the first recovered error equal to it is left out after it.
		rest := slices.Clone(old.Errors)
		if i := slices.IndexFunc(rest, func(e *value.SyntaxError) bool { return sameError(e, strict) }); i >= 0 {
			rest = slices.Delete(rest, i, i+1)
		}
		return want{old: old, errs: append(alone.errs, rest...), listed: true, units: alone.units}
	case recoverystrict.Silent:
		// The list of errors is never empty, also when every recovery was made inside a lookahead.
		return want{old: old, errs: alone.errs, listed: true, units: alone.units}
	case recoverystrict.Failed:
		// The recovery pass builds no final error of its own and counts none, an event of one unit.
		alone.units--
		return alone
	case recoverystrict.MissingLimit:
		// The missing-token limit bounds the recovery and not the parse.
		return alone
	}
	return want{other: old.Error, units: alone.units}
}

// diff describes how the result n and err of a parse of input differs from w, units aside, or
// returns "".
func (w want) diff(input string, n value.Node, err error) string {
	got, node := want{}, ""
	switch e := err.(type) {
	case nil:
	case value.SyntaxErrors:
		got.errs, got.listed = e, true
	case *value.SyntaxError:
		got.errs = []*value.SyntaxError{e}
	default:
		got.other = err.Error()
	}
	if n.IsValid() || err == nil || got.listed {
		node = recoverystrict.ResultText(input, n, nil)
	}
	same := node == ""
	wantNode := ""
	if w.old != nil {
		same, wantNode = w.old.HasNode(node), w.old.NodeText()
	}
	if same && slices.EqualFunc(got.errs, w.errs, equalError) && got.listed == w.listed && got.other == w.other {
		return ""
	}
	return fmt.Sprintf("\ngot  %s %s\nwant %s %s", node, got.errors(), wantNode, w.errors())
}

// errors describes the errors of w.
func (w want) errors() string {
	var b strings.Builder
	fmt.Fprintf(&b, "%s list %t", w.other, w.listed)
	for _, e := range w.errs {
		fmt.Fprintf(&b, " %+v", *e)
	}
	return b.String()
}

// equalError reports whether a and b agree in every field.
func equalError(a, b *value.SyntaxError) bool {
	return a.Pos == b.Pos && a.Line == b.Line && a.Col == b.Col && slices.Equal(a.Expected, b.Expected) && slices.Equal(a.Messages, b.Messages)
}

// sameError reports whether a recovered error is equal to the strict error by the spec: the same
// position and the same messages, or, when neither has a message, the same expected entries.
func sameError(a, b *value.SyntaxError) bool {
	if len(a.Messages) > 0 || len(b.Messages) > 0 {
		return a.Pos == b.Pos && slices.Equal(a.Messages, b.Messages)
	}
	return a.Pos == b.Pos && slices.Equal(a.Expected, b.Expected)
}

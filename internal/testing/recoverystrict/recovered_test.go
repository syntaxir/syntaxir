package recoverystrict_test

import (
	"fmt"
	"slices"
	"testing"

	"syntaxir.dev/sxir/internal/runtime/engine"
	"syntaxir.dev/sxir/internal/runtime/state"
	"syntaxir.dev/sxir/internal/testing/recoverystrict"
	"syntaxir.dev/sxir/pkg/runtime"
	"syntaxir.dev/sxir/pkg/runtime/value"
)

// TestRecovered checks the recovered differential: on every input that the strict pass rejects, the
// parse with recovery enabled returns what the engine before strict-first recovery returned, apart
// from what strict-first recovery changes by its rules (spec/runtime/parsing.md, "Strict-First
// Recovery"). The golden line of each input names the class of its outcome, and the test applies the
// rule of that class exactly (wantRecovered), units included, so it skips no input. Every class that
// changes a result must occur.
func TestRecovered(t *testing.T) {
	gs, err := recoverystrict.Grammars(root)
	if err != nil {
		t.Fatal(err)
	}
	classes := map[recoverystrict.Class]int{}
	dropped, invalid := 0, 0
	for _, g := range gs {
		t.Run(g.Name, func(t *testing.T) {
			path := g.RecoveredPath("testdata")
			header, recs, err := readLines[recoverystrict.RecoveredRecord](path)
			if err != nil {
				t.Fatalf("%v: run hack/recovery-strict-goldens.sh", err)
			}
			if header.Engine == "" {
				t.Fatalf("%s has no header with the revision of its engine", path)
			}
			p, err := g.Compile(root, false)
			if err != nil {
				t.Fatal(err)
			}
			for _, r := range recs {
				_, strictUnits, err := recoverystrict.ParseNode(p, r.Input(), engine.Use(runtime.WithoutRecovery()))
				if e, ok := err.(*value.SyntaxError); !ok || !equalError(e, r.Strict) {
					t.Errorf("input %q: the parse with recovery off returns %v, want %v", r.Input(), err, r.Strict)
					continue
				}
				insertion := r.Insertion
				if insertion == nil {
					insertion = r.Recovery
				}
				for _, m := range []struct {
					name string
					old  *recoverystrict.Outcome
					opts []engine.ParseOption
				}{
					{"recovery", r.Recovery, nil},
					{"insertion", insertion, []engine.ParseOption{engine.WithMissingTokens(recoverystrict.MissingTokens)}},
				} {
					passes := 0
					// Without shared answers the units of the recovery pass are those of a parse that recovers
					// from its start.
					tuned := p.WithTuning(state.Tuning{ShareMut: state.ShareOff, PassEnd: func(*state.Parser, error) { passes++ }})
					n, units, err := recoverystrict.ParseNode(tuned, r.Input(), m.opts...)
					want := wantRecovered(r.Strict, m.old, strictUnits, passes)
					if diff := want.diff(r.Input(), n, err, units); diff != "" {
						t.Errorf("%s, input %q (%s, %d passes): %s", m.name, r.Input(), m.old.Class, passes, diff)
					}
					if passes > 1 {
						classes[m.old.Class]++
						if m.old.Class == recoverystrict.Recovered && r.Base64 != nil {
							invalid++
						}
						if m.old.Class == recoverystrict.Recovered && len(want.errs) == len(m.old.Errors) {
							dropped++
						}
					}
				}
			}
		})
	}
	for _, c := range []recoverystrict.Class{recoverystrict.Recovered, recoverystrict.Silent, recoverystrict.Failed, recoverystrict.MissingLimit} {
		if classes[c] == 0 {
			t.Errorf("no input of the goldens is of the class %q", c)
		}
	}
	if dropped == 0 {
		t.Error("no input of the goldens recovers an error equal to its strict error")
	}
	if invalid == 0 {
		t.Error("no input of the goldens with invalid UTF-8 recovers")
	}
	t.Logf("%v, %d with a recovered error equal to the strict error", classes, dropped)
}

// want is a result that a parse must return: node, as recoverystrict.ResultText renders it, if
// it returns one, with errs, or else the text of another error.
type want struct {
	node  string
	errs  []*value.SyntaxError
	other string
	units uint64
}

// wantRecovered returns the result of the parse with recovery enabled on an input whose strict pass
// fails with the error strict after strictUnits, where a parse that recovers from its start ends
// with old, by the rules of the spec, "Strict-First Recovery".
func wantRecovered(strict *value.SyntaxError, old *recoverystrict.Outcome, strictUnits uint64, passes int) want {
	alone := want{errs: []*value.SyntaxError{strict}, units: strictUnits + old.Units}
	if passes == 1 {
		// Recovery is not enabled for the grammar and the options, so the parse has one pass, which
		// must be the parse of the engine before.
		return want{node: old.NodeText(), errs: old.Errors, other: old.Error, units: old.Units}
	}
	switch old.Class {
	case recoverystrict.Recovered:
		// The strict error leads, and the first recovered error equal to it is left out after it.
		rest := slices.Clone(old.Errors)
		if i := slices.IndexFunc(rest, func(e *value.SyntaxError) bool { return sameError(e, strict) }); i >= 0 {
			rest = slices.Delete(rest, i, i+1)
		}
		return want{node: old.NodeText(), errs: append(alone.errs, rest...), units: alone.units}
	case recoverystrict.Silent:
		// The list of errors is never empty, also when every recovery was made inside a lookahead.
		return want{node: old.NodeText(), errs: alone.errs, units: alone.units}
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

// diff describes how the result n and err of a parse of input that spent the units differs from w, or
// returns "".
func (w want) diff(input string, n value.Node, err error, units uint64) string {
	got := want{units: units}
	if n.IsValid() {
		got.node = recoverystrict.ResultText(input, n, nil)
	}
	switch e := err.(type) {
	case nil:
	case value.SyntaxErrors:
		got.errs = e
	case *value.SyntaxError:
		got.errs = []*value.SyntaxError{e}
	default:
		got.other = err.Error()
	}
	if got.node == w.node && slices.EqualFunc(got.errs, w.errs, equalError) && got.other == w.other && got.units == w.units {
		return ""
	}
	return fmt.Sprintf("\ngot  %v\nwant %v", got, w)
}

func (w want) String() string {
	return fmt.Sprintf("%s %q %s (%d units)", w.node, value.SyntaxErrors(w.errs), w.other, w.units)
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

package state

import (
	"reflect"
	"slices"
	"testing"

	"syntaxir.dev/sxir/pkg/runtime/value"
)

// TestReportRecoveredOfLists delivers each recovered error to a stream's callback once, in order:
// the errors of a list in the record, and those of a list that took the place of entries already
// delivered (compactDiagnosed), of which only the rest are new.
func TestReportRecoveredOfLists(t *testing.T) {
	var got []int
	p := &Parser{Diagnostic: func(e *value.SyntaxError) error {
		got = append(got, e.Pos)
		return nil
	}}
	push := func(pos ...int) {
		for _, n := range pos {
			p.PushRecovered(&value.SyntaxError{Pos: n})
		}
	}
	report := func(want ...int) {
		t.Helper()
		got = got[:0]
		if err := p.ReportRecovered(); err != nil || !slices.Equal(got, want) {
			t.Fatalf("delivered %v (err %v), want %v", got, err, want)
		}
	}
	push(1, 2)
	p.RecSince(0) // a call's list of the errors before the first report
	push(3)
	report(1, 2, 3)
	push(4, 5)
	report(4, 5)
	// A call that began before every report ends: its list holds the five errors delivered.
	l := p.RecSince(0)
	if l.Len() != 5 || len(p.Recovered) != 1 {
		t.Fatalf("list of %d errors, record of %d entries", l.Len(), len(p.Recovered))
	}
	report()
	push(6)
	report(6)
	// A list over a partly delivered list and new errors.
	push(7)
	p.RecSince(0)
	report(7)
	// Two lists that a call shares, the second recorded again (rec.add).
	push(8, 9)
	k := p.RecSince(len(p.Recovered) - 2)
	p.RecAdd(k)
	report(8, 9, 8, 9)
	if want := []int{1, 2, 3, 4, 5, 6, 7, 8, 9, 8, 9}; !slices.Equal(errPositions(p.RecoveredErrors()), want) {
		t.Fatalf("recovered %v, want %v", errPositions(p.RecoveredErrors()), want)
	}
}

func errPositions(errs []*value.SyntaxError) []int {
	var out []int
	for _, e := range errs {
		out = append(out, e.Pos)
	}
	return out
}

// TestStrictErrorLeavesFirstEqual checks which recovered errors a recovery pass leaves out as a
// repetition of the strict pass's error, in the list of the parse and in the reports of a stream
// alike: the first one at the position of the strict error with its reported content, and no other.
// The reported content is the messages of @error when either error has some, whatever expected items
// they hide, and the expected items otherwise.
func TestStrictErrorLeavesFirstEqual(t *testing.T) {
	plain := value.SyntaxError{Pos: 3, Expected: []string{`"a"`}}
	labeled := value.SyntaxError{Pos: 3, Expected: []string{`"a"`}, Messages: []string{"m"}}
	for _, tc := range []struct {
		name    string
		strict  value.SyntaxError
		errs    []value.SyntaxError
		left    int // the index of the error left out, -1 for none
		inLists bool
	}{
		{"none equal", plain, []value.SyntaxError{{Pos: 4, Expected: plain.Expected}, {Pos: 3, Expected: []string{`"b"`}}}, -1, false},
		{"first equal", plain, []value.SyntaxError{{Pos: 1}, plain, plain}, 1, false},
		{"first equal in a list", plain, []value.SyntaxError{{Pos: 1}, plain, plain}, 1, true},
		{"same message, other hidden items", labeled, []value.SyntaxError{{Pos: 3, Expected: []string{`"b"`}, Messages: []string{"m"}}, labeled}, 0, false},
		{"other message", labeled, []value.SyntaxError{{Pos: 3, Expected: labeled.Expected, Messages: []string{"n"}}}, -1, false},
		{"message only on the recovered error", plain, []value.SyntaxError{labeled}, -1, false},
		{"message only on the strict error", labeled, []value.SyntaxError{plain}, -1, false},
	} {
		var got []*value.SyntaxError
		p := &Parser{Diagnostic: func(e *value.SyntaxError) error {
			got = append(got, e)
			return nil
		}}
		p.StrictError = &tc.strict
		var want []*value.SyntaxError
		for i := range tc.errs {
			p.PushRecovered(&tc.errs[i])
			if i != tc.left {
				want = append(want, &tc.errs[i])
			}
		}
		if tc.inLists {
			p.RecSince(0)
		}
		same := func(a, b *value.SyntaxError) bool { return reflect.DeepEqual(a, b) }
		if list := p.RecoveredErrors(); !slices.EqualFunc(list, want, same) {
			t.Errorf("%s: the list is %v, want %v", tc.name, list, want)
		}
		if err := p.ReportRecovered(); err != nil || !slices.EqualFunc(got, want, same) {
			t.Errorf("%s: the reports are %v (err %v), want %v", tc.name, got, err, want)
		}
	}
}

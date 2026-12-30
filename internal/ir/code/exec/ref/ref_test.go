package ref

import (
	"errors"
	"testing"

	"syntaxir.dev/sxir/internal/ir/code"
	"syntaxir.dev/sxir/internal/ir/code/action"
	"syntaxir.dev/sxir/internal/ir/code/exec"
)

// The model is the executable contract; these tests pin the behaviors its contract text states.

var parseState = machine()

func call(m *Model, name string, args ...any) []any {
	return m.Call(parseState.Op(name), args)
}

// store stores a result under the key k, its draft filled by fill, if any, and returns the entry that a
// lookup finds then.
func store(t *testing.T, m *Model, k []any, ok bool, end int64, silent bool, fill ...func(d any)) any {
	t.Helper()
	d := call(m, "memo.draft", k[1], ok, end, silent, nil, nil)[0]
	for _, f := range fill {
		f(d)
	}
	call(m, "memo.store", append(append([]any{}, k...), d, false)...)
	if m.Allows(parseState.Op("memo.store"), append(append([]any{}, k...), d, false)) {
		t.Fatal("a stored draft may be stored again")
	}
	r := call(m, "memo.lookup", k...)
	if !r[1].(bool) {
		t.Fatal("no lookup finds a stored entry")
	}
	return r[0]
}

func TestMemoModel(t *testing.T) {
	m := New(Config{})
	k := []any{int64(1), int64(5), int64(0), int64(7)}
	if r := call(m, "memo.lookup", k...); r[1].(bool) {
		t.Fatal("empty memo found an entry")
	}
	e := store(t, m, k, true, 9, false)
	if r := call(m, "memo.lookup", k...); r[0] != e || !r[1].(bool) {
		t.Fatal("lookup after store")
	}
	other := []any{int64(1), int64(5), int64(0), int64(8)}
	if r := call(m, "memo.lookup", other...); r[1].(bool) {
		t.Fatal("other values found the entry")
	}
	e2 := store(t, m, other, false, 5, true)
	if r := call(m, "memo.lookup", other...); r[0] != e2 || call(m, "memo.ok", e2)[0].(bool) || !call(m, "memo.silent", e2)[0].(bool) {
		t.Fatal("lookup under other values")
	}
	if r := call(m, "memo.lookup", k...); r[0] != e {
		t.Fatal("a store under other values replaced the entry")
	}
	// The lookup and the store charge nothing for the entries at the position: the call pays for its
	// key (budget.chargeKey).
	if got := lookupBound(m, k); got != 0 {
		t.Fatalf("bound of a lookup at 5 beside two entries = %d, want 0", got)
	}
	// A store under the key of e replaces it: e is dead, and an implementation may reuse it.
	if m.Dead(e) {
		t.Fatal("a live entry is dead")
	}
	e3 := store(t, m, k, false, 5, false)
	if !m.Dead(e) || m.Dead(e3) || m.Allows(parseState.Op("memo.ok"), []any{e}) {
		t.Fatal("the replaced entry is not dead")
	}
	if got := lookupBound(m, k); got != 0 {
		t.Fatalf("bound of a lookup at 5 after a replacement = %d, want 0", got)
	}
}

// lookupBound returns the bound of the cost of memo.lookup with args in the state of m.
func lookupBound(m *Model, args []any) int64 {
	op := parseState.Op("memo.lookup")
	n := int64(op.Cost.Const)
	for _, term := range op.Cost.Terms {
		n += int64(term.Coef) * m.Quantity(term.Quantity, op, args)
	}
	return n
}

func TestSeenModel(t *testing.T) {
	m := New(Config{Rules: 2})
	if !call(m, "seen.first", int64(0), int64(3))[0].(bool) || call(m, "seen.first", int64(0), int64(3))[0].(bool) {
		t.Fatal("first and repeated call")
	}
	// One repeat in two calls exceeds 2/16: the rule is eager and records nothing more.
	if call(m, "seen.first", int64(0), int64(4))[0].(bool) {
		t.Fatal("eager rule deferred a call")
	}
	if !call(m, "seen.first", int64(1), int64(4))[0].(bool) {
		t.Fatal("rules share counts")
	}
}

func TestBudgetAndDepthModels(t *testing.T) {
	m := New(Config{Limit: 5, MaxDepth: 1})
	call(m, "budget.charge", uint64(5))
	func() {
		defer func() {
			if x := recover(); !errors.As(asErr(x), new(code.Interrupt)) {
				t.Fatalf("charge beyond the limit: %v", x)
			}
		}()
		call(m, "budget.charge", uint64(1))
	}()
	if call(m, "budget.used")[0] != uint64(5) {
		t.Fatal("an interrupted charge changed the units used")
	}
	call(m, "depth.enter")
	func() {
		defer func() {
			if _, ok := recover().(code.Interrupt); !ok {
				t.Fatal("depth beyond the limit did not interrupt")
			}
		}()
		call(m, "depth.enter")
	}()
}

func asErr(x any) error {
	err, _ := x.(error)
	return err
}

// TestEmptyExaminedRecord checks that a record of an empty examined input at the entry's position,
// at position 0 too, is a record: an edit after it keeps the entry where it is.
func TestEmptyExaminedRecord(t *testing.T) {
	m := New(Config{})
	k := []any{int64(1), int64(0), int64(0), int64(7)}
	store(t, m, k, true, 0, false, func(d any) {
		args := []any{d, false, int64(0)}
		if !m.Allows(parseState.Op("memo.examine"), args) {
			t.Fatal("an empty examined input at the entry's position is not allowed")
		}
		call(m, "memo.examine", args...)
	})
	call(m, "memo.splice", int64(2), int64(3), int64(1))
	if r := call(m, "memo.lookup", k...); !r[1].(bool) {
		t.Error("an edit after the empty examined input removed the entry")
	}
}

// machine returns the declarations of the abstract machine: the Exec dialect and the Action dialect.
func machine() *code.Module {
	m := exec.Parser()
	action.Declare(m)
	return m
}

package libgo

import (
	"context"
	"math"
	"strings"
	"testing"
	"unsafe"

	sxirruntime "syntaxir.dev/sxir/pkg/runtime"
	sxirinput "syntaxir.dev/sxir/pkg/runtime/input"
	sxirinstrument "syntaxir.dev/sxir/pkg/runtime/instrument"
)

func TestDefaultBudget(t *testing.T) {
	for _, tc := range []struct{ n, want uint64 }{
		{0, 1 << 20},
		{1024, 1 << 20},
		{1025, 1025 * 1024},
		{math.MaxUint64, math.MaxUint64 - 1},
	} {
		if got := defaultBudget(tc.n); got != tc.want {
			t.Errorf("defaultBudget(%d) = %d, want %d", tc.n, got, tc.want)
		}
	}
	if got := inputUnits(strings.Repeat("é", 2000), sxirinput.CodePoints); got != 2000 {
		t.Errorf("code points: %d", got)
	}
	if got := inputUnits(strings.Repeat("é", 2000), sxirinput.Bytes); got != 4000 {
		t.Errorf("bytes: %d", got)
	}
}

// A zero budget resolves per unit of input when the parser has controls; Unlimited leaves no limit, and
// a stream starts at the floor and follows what the parser demands. The counter of the parse holds the
// compute limit; a parse has a control when it has a limit control (a compute or memory limit, a
// compute report or a context that can be cancelled), as in the TypeScript library.
func TestPrepareOptionsDefault(t *testing.T) {
	o := prepareOptions(parseOptions{controls: true}, 5000, false)
	// The default compute limit is a limit control: the parse has a control, which counts no memory.
	if o.unitsLimit != 5000*1024 || o.control == nil || o.control.limits.Memory != 0 {
		t.Fatalf("default: limit %d, control %+v", o.unitsLimit, o.control)
	}
	o = prepareOptions(parseOptions{controls: true, limits: sxirruntime.Limits{Compute: sxirruntime.Unlimited}}, 5000, false)
	if o.unitsLimit != 0 || o.control != nil {
		t.Fatalf("Unlimited: limit %d, control %+v", o.unitsLimit, o.control)
	}
	var used sxirruntime.ComputeReport
	o = prepareOptions(parseOptions{controls: true, limits: sxirruntime.Limits{Compute: sxirruntime.Unlimited}, computeOut: &used}, 5000, false)
	if o.control == nil {
		t.Fatalf("Unlimited with a compute report: no control")
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	o = prepareOptions(parseOptions{controls: true, limits: sxirruntime.Limits{Compute: sxirruntime.Unlimited}, context: ctx}, 5000, false)
	if o.control == nil {
		t.Fatalf("Unlimited with a context: no control")
	}
	o = prepareOptions(parseOptions{limits: sxirruntime.Limits{Compute: sxirruntime.Unlimited}}, 5000, false)
	if o.unitsLimit != 0 || o.control != nil {
		t.Fatalf("Unlimited without controls: limit %d, control %+v", o.unitsLimit, o.control)
	}
	o = prepareOptions(parseOptions{}, 5000, false)
	if o.unitsLimit != 0 || o.control != nil {
		t.Fatalf("a parser without controls got a default: limit %d, control %+v", o.unitsLimit, o.control)
	}
	o = prepareOptions(parseOptions{controls: true, limits: sxirruntime.Limits{Compute: 9}}, 5000, false)
	if o.unitsLimit != 9 || o.control == nil || o.control.limits.Memory != 0 {
		t.Fatalf("explicit: limit %d, control %+v", o.unitsLimit, o.control)
	}
	o = prepareOptions(parseOptions{controls: true, limits: sxirruntime.Limits{Memory: 7}}, 5000, false)
	if o.control == nil || o.control.limits.Memory != 7 {
		t.Fatalf("memory: %+v", o.control)
	}
	o = prepareOptions(parseOptions{controls: true}, 0, true)
	if o.unitsLimit != 1<<20 || !o.unitsAdaptive {
		t.Fatalf("stream: limit %d, adaptive %t", o.unitsLimit, o.unitsAdaptive)
	}
	p := &Parser{}
	p.startUnits(o)
	p.unitsDemand(3 << 20)
	if p.units.limit != 3<<30 {
		t.Fatalf("grown: %d", p.units.limit)
	}
}

// TestDefaultLimitOfEachPass checks the compute limit that a recovery pass continues with: under the
// default, the default of the input past the units of the strict pass, which a demand and the count of
// a lazily counted input keep past those units; under an explicit limit, the same limit, and none under
// Unlimited.
func TestDefaultLimitOfEachPass(t *testing.T) {
	next := func(o parseOptions, demand int) *Parser {
		p := &Parser{}
		p.startUnits(o)
		p.unitsDemand(demand)
		p.Units = 1000
		q := &Parser{}
		q.continueUnits(p.endPassUnits())
		return q
	}
	limits := func(compute uint64) parseOptions {
		return parseOptions{controls: true, limits: sxirruntime.Limits{Compute: compute}}
	}
	if q := next(prepareOptions(limits(0), 5000, false), 0); q.Units != 1000 || q.units.limit != 1000+5000*1024 || q.UnitsCheck != q.units.limit {
		t.Errorf("default: units %d, limit %d, check %d", q.Units, q.units.limit, q.UnitsCheck)
	}
	if q := next(prepareOptions(limits(7000), 5000, false), 0); q.Units != 1000 || q.units.limit != 7000 {
		t.Errorf("explicit: units %d, limit %d", q.Units, q.units.limit)
	}
	if q := next(prepareOptions(limits(sxirruntime.Unlimited), 5000, false), 0); q.units.limit != 0 {
		t.Errorf("Unlimited: limit %d", q.units.limit)
	}
	q := next(prepareOptions(limits(0), 0, true), 3<<10)
	if q.units.limit != 1000+(3<<20) {
		t.Errorf("stream: limit %d", q.units.limit)
	}
	q.unitsDemand(4 << 10)
	if q.units.limit != 1000+(4<<20) {
		t.Errorf("stream after a demand: limit %d", q.units.limit)
	}
	text := strings.Repeat("é", 10_000)
	o := prepareText(parseOptions{controls: true, unit: sxirinput.CodePoints}, text)
	if !o.lazyCount.pending() {
		t.Fatal("the text is counted")
	}
	q = next(o, 0)
	q.Units = q.units.limit + 1
	q.unitsExceeded()
	if q.units.limit != 1000+10_000*1024 {
		t.Errorf("lazy count: limit %d", q.units.limit)
	}
}

// TestStartOfPassReportsUnits checks the compute report of a parse that the memory check at the start
// of a pass stops: the units of the strict pass when the recovery pass stops there, as what it keeps of
// the strict pass passes the limit, and none when the first pass does.
func TestStartOfPassReportsUnits(t *testing.T) {
	g := NewGrammar(100)
	r := &Rule{Name: "main", g: g}
	g.SetRules([]*Rule{r}, 0)
	for _, tc := range []struct {
		kind passKind
		prev uint64
	}{{passStrict, 0}, {passRecovery, 1000}} {
		report := sxirruntime.ComputeReport{Units: math.MaxUint64}
		o := prepareText(parseOptions{controls: true, limits: sxirruntime.Limits{Memory: 1 << 20}, computeOut: &report}, "a")
		strict := &Parser{}
		strict.startUnits(o)
		strict.Units = tc.prev
		var prev *passUnits
		if tc.kind == passRecovery {
			prev = strict.endPassUnits()
		}
		o.control.shared = 2 << 20
		p := &Parser{}
		e := limitPanic(t, func() {
			defer p.reportUnits()
			p.startParse(r, "a", nil, o, tc.kind, prev)
		})
		if e == nil || e.Kind != sxirruntime.LimitMemory {
			t.Errorf("pass %d: stop %+v, want one by the memory limit", tc.kind, e)
		}
		pass := sxirinstrument.PassStrict
		if tc.kind == passRecovery {
			pass = sxirinstrument.PassRecovery
		}
		if e != nil && e.Pass != pass {
			t.Errorf("pass %d: the stop names %v, want %v", tc.kind, e.Pass, pass)
		}
		// All units so far are the strict pass's: the recovery pass stops before it counts one.
		if report != (sxirruntime.ComputeReport{Units: tc.prev, StrictUnits: tc.prev}) {
			t.Errorf("pass %d: report %+v, want %d units of the strict pass", tc.kind, report, tc.prev)
		}
	}
}

// prepareText rejects a text longer than the Input limit before any work, counting code points only when
// the byte length passes the limit; zero and Unlimited select the longest input and need no control.
func TestPrepareTextInput(t *testing.T) {
	text := strings.Repeat("é", 10) // 10 code points, 20 bytes
	over := func(o parseOptions) (le *sxirruntime.LimitError) {
		defer func() {
			if x := recover(); x != nil {
				f, ok := x.(fatal)
				if !ok {
					panic(x)
				}
				le, _ = f.err.(*sxirruntime.LimitError)
			}
		}()
		prepareText(o, text)
		return nil
	}
	for _, tc := range []struct {
		unit sxirinput.PositionUnit
		max  uint64
		want uint64 // the length reported, or zero when the text is accepted
	}{
		{sxirinput.CodePoints, 0, 0}, {sxirinput.CodePoints, sxirruntime.Unlimited, 0}, {sxirinput.CodePoints, 10, 0}, {sxirinput.CodePoints, 9, 10}, {sxirinput.CodePoints, 20, 0},
		{sxirinput.Bytes, 20, 0}, {sxirinput.Bytes, 19, 20}, {sxirinput.Bytes, 10, 20},
	} {
		le := over(parseOptions{unit: tc.unit, limits: sxirruntime.Limits{Input: tc.max}, controls: true})
		if tc.want == 0 {
			if le != nil {
				t.Errorf("unit %d, max %d: %v", tc.unit, tc.max, le)
			}
			continue
		}
		if le == nil || le.Kind != sxirruntime.LimitInput || le.Limit != tc.max || le.Requested != tc.want || le.Used != 0 {
			t.Errorf("unit %d, max %d: %+v, want length %d", tc.unit, tc.max, le, tc.want)
		}
	}
	// Input makes no control of its own: with the budget unlimited the batch check is the whole of it.
	o := prepareText(parseOptions{controls: true, limits: sxirruntime.Limits{Compute: sxirruntime.Unlimited, Input: 100}}, text)
	if o.control != nil {
		t.Fatal("a finite Input made a control")
	}
	// A stream keeps the resolved bound for the parser.
	o = prepareOptions(parseOptions{controls: true, limits: sxirruntime.Limits{Input: 100}}, 0, true)
	if o.maxInput != 100 {
		t.Errorf("stream bound %d", o.maxInput)
	}
	o = prepareOptions(parseOptions{controls: true, limits: sxirruntime.Limits{Input: sxirruntime.Unlimited}}, 0, true)
	if o.maxInput != maxInputUnits {
		t.Errorf("Unlimited stream bound %d", o.maxInput)
	}
	// Only a finite Compute needs a control: Input and Depth are checked without one.
	if !limitsDisabled(sxirruntime.Limits{}) || !limitsDisabled(sxirruntime.Limits{Compute: sxirruntime.Unlimited, Input: sxirruntime.Unlimited}) || !limitsDisabled(sxirruntime.Limits{Input: 1, Depth: 1}) || limitsDisabled(sxirruntime.Limits{Compute: 1}) {
		t.Error("disabled")
	}
}

// limitPanic runs f and returns the LimitError it panics with, nil if it returns.
func limitPanic(t *testing.T, f func()) (e *sxirruntime.LimitError) {
	t.Helper()
	defer func() {
		if x := recover(); x != nil {
			fe, ok := x.(fatal)
			if !ok {
				panic(x)
			}
			if e, ok = fe.err.(*sxirruntime.LimitError); !ok {
				t.Fatalf("panic with %v", fe.err)
			}
		}
	}()
	f()
	return nil
}

// The lazy count of the input under the default budget gives the decision and the LimitError of the
// eager count, at the checks of the parse and at its end, for units that straddle the budget of the
// lower bound and of the exact count, and counts the input at most once.
func TestLazyInputCount(t *testing.T) {
	inputs := []string{
		strings.Repeat("a", 1024), strings.Repeat("é", 512), strings.Repeat("a", 1025),
		strings.Repeat("é", 2000), strings.Repeat("日", 1500) + "a", strings.Repeat("𝄞", 700),
		strings.Repeat("a\xff", 900), strings.Repeat("ab", 3000),
	}
	for _, s := range inputs {
		for _, unit := range []sxirinput.PositionUnit{sxirinput.CodePoints, sxirinput.Bytes} {
			eager := prepareText(parseOptions{controls: true, unit: unit, eagerCount: true}, s)
			lazy := prepareText(parseOptions{controls: true, unit: unit}, s)
			exact := eager.unitsLimit
			if want := defaultBudget(inputUnits(s, unit)); exact != want {
				t.Fatalf("%q unit %v: eager budget %d, want %d", s[:8], unit, exact, want)
			}
			// A budget below the exact one is pending; one that is not may be, until the count
			// tells.
			if lazy.unitsLimit > exact || lazy.unitsLimit < exact && !lazy.lazyCount.pending() {
				t.Fatalf("%q unit %v: lazy budget %d (pending %t), exact %d", s[:8], unit, lazy.unitsLimit, lazy.lazyCount.pending(), exact)
			}
			bound := lazy.unitsLimit
			for _, used := range []uint64{bound - 1, bound, bound + 1, exact - 1, exact, exact + 1, exact + 1000} {
				for _, end := range []bool{false, true} {
					run := func(o parseOptions) (*sxirruntime.LimitError, *Parser) {
						p := &Parser{}
						p.startUnits(o)
						return limitPanic(t, func() {
							p.Units = used
							if end {
								p.endUnits(false)
							} else if p.Units > p.UnitsCheck {
								p.PollUnits()
							}
						}), p
					}
					want, _ := run(eager)
					got, p := run(lazy)
					if (got == nil) != (want == nil) || got != nil && *got != *want {
						t.Fatalf("%q unit %v used %d end %t: lazy %v, eager %v", s[:8], unit, used, end, got, want)
					}
					if used > bound && p.units.lazy.pending() {
						t.Fatalf("%q unit %v used %d: the count is still pending past the bound", s[:8], unit, used)
					}
					if used <= bound && p.units.lazy != lazy.lazyCount {
						t.Fatalf("%q unit %v used %d: counted within the bound", s[:8], unit, used)
					}
				}
			}
		}
	}
	// An explicit compute limit and a parser without controls need no count.
	s := strings.Repeat("é", 2000)
	if o := prepareText(parseOptions{controls: true, unit: sxirinput.CodePoints, limits: sxirruntime.Limits{Compute: 5}}, s); o.lazyCount.pending() {
		t.Fatal("an explicit compute limit left a count pending")
	}
	if o := prepareText(parseOptions{unit: sxirinput.CodePoints}, s); o.lazyCount.pending() || o.unitsLimit != 0 {
		t.Fatal("a parser without controls got a budget")
	}
}

// An input in code points whose UTF-8 is longer than the longest input of any parse fails before
// any work with LimitInput, Limit 2^31−1 and Requested its length in bytes, and the error names the
// encoding; in Bytes the encoding is the unit, and the error is the Input limit's.
func TestInputEncodingLimit(t *testing.T) {
	// prepareText reads only the length of a text this long, so the text need not be backed.
	buf := []byte("é")
	long := unsafe.String(&buf[0], maxInputUnits+1)
	for _, unit := range []sxirinput.PositionUnit{sxirinput.CodePoints, sxirinput.Bytes} {
		e := limitPanic(t, func() { prepareText(parseOptions{controls: true, unit: unit}, long) })
		if e == nil || e.Kind != sxirruntime.LimitInput || e.Limit != maxInputUnits || e.Requested != maxInputUnits+1 {
			t.Fatalf("unit %v: %+v", unit, e)
		}
		wantEncoding := ""
		if unit == sxirinput.CodePoints {
			wantEncoding = "UTF-8"
		}
		if e.Encoding != wantEncoding {
			t.Fatalf("unit %v: encoding %q", unit, e.Encoding)
		}
		if unit == sxirinput.CodePoints && !strings.Contains(e.Error(), "length 2147483648 in UTF-8") {
			t.Fatalf("message %q does not name the encoding", e.Error())
		}
	}
}

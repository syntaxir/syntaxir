package instrument

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
	"time"

	"syntaxir.dev/sxir/pkg/runtime/input"
)

// Profile accumulates the cost of each rule over the parses it is given to. Its zero value is
// ready to use. It is not safe for concurrent use; parses that run one within another on the same
// goroutine (from a trace function) are accounted separately. It keeps no input, nodes or history
// of a parse after the parse returns, only the emptied buffers of its recorder for the next parse
// to reuse. Snapshot reads it.
type Profile struct {
	// profileTable holds the counts of every call, and passes those of the calls of each pass
	// apart, indexed by Pass.
	profileTable
	passes [PassRecovery + 1]profileTable
	// spare holds the emptied buffers of the last closed recorder, so that the next parse
	// reuses their capacity; they hold no data of a parse.
	spare recorderBuffers
}

// profileTable is a set of counts of a Profile: the totals and a row per rule, in the order of their
// first call, with the index of each row by rule name.
type profileTable struct {
	totals ProfileSnapshot
	rows   []*RuleProfile
	index  map[string]int
}

// recorderBuffers are the buffers of a ProfileRecorder, which grow with the parse.
type recorderBuffers struct {
	stack []profileFrame
	seen  map[profileKey]int32
	open  []int32
	// seenPeak is the most entries seen has held, over every parse that used it: its capacity.
	seenPeak int
}

// A closed recorder's seen map is kept for the next parse unless it once held more than
// spareSeenRatio times the entries of the parse that closes it, and more than spareSeenFloor.
// Clearing a map costs its capacity, so a small parse after a large one would pay for the large
// one's capacity at every close; dropping the map keeps that cost within a multiple of the parse's
// own work, and the profile does not hold memory that its parses no longer need.
const (
	spareSeenRatio = 4
	spareSeenFloor = 256
)

// ProfileSnapshot is a copy of the counts of a Profile, with Rules sorted by rule name. Entered
// counts calls that began; the other counts and the times cover only the calls that completed
// (reported their exit). Positions are in the position unit of each parse, not normalized.
type ProfileSnapshot struct {
	// Parses is the number of parses profiled: the calls of the start rule in their strict passes.
	Parses int `json:"parses"`
	// Entered, Calls, Evals, MemoHits and Skipped total the rules' counts.
	Entered  int `json:"entered"`
	Calls    int `json:"calls"`
	Evals    int `json:"evals"`
	MemoHits int `json:"memoHits"`
	Skipped  int `json:"skipped"`
	// ReusedElements totals the repetition elements reused by completed start rule calls. The
	// rows of nested rules include this work too, so they are not added to it.
	ReusedElements int `json:"reusedElements"`
	// Examined totals, over the completed start rule calls, the input they examined.
	Examined int `json:"examined"`
	// Time totals the time of the completed start rule calls (in nanoseconds in JSON).
	Time time.Duration `json:"time"`
	// Rules holds the rules called or skipped, sorted by name.
	Rules []RuleProfile `json:"rules"`
	// Passes holds the counts above apart for each pass of the parses (Pass), indexed by Pass: the
	// calls of the strict passes, then those of the recovery passes. The counts of the passes add up
	// to the totals and rows above, except Repeats and MaxEvals, which each pass counts on its own,
	// so that the totals have the larger MaxEvals of the two. The Parses of a pass counts the parses
	// that ran it. The snapshots of the passes have no Passes of their own.
	Passes []PassProfile `json:"passes,omitempty"`
}

// PassProfile is the part of a ProfileSnapshot that the calls of one pass made.
type PassProfile struct {
	Pass Pass `json:"pass"`
	ProfileSnapshot
}

// RuleProfile is the cost of one rule.
type RuleProfile struct {
	Rule string `json:"rule"`
	// Entered is the number of calls that began, Calls the number that completed. Each completed
	// call either evaluated the rule body or took the result from the memo (MemoHits); it matched
	// (Matched) or failed (Failed).
	Entered  int `json:"entered"`
	Calls    int `json:"calls"`
	MemoHits int `json:"memoHits"`
	Matched  int `json:"matched"`
	Failed   int `json:"failed"`
	// Evals is the number of body evaluations: one per call not answered by the memo, and one more
	// for each step a left-recursive match grows.
	Evals int `json:"evals"`
	// ReusedElements counts repetition elements reused during the calls, nested calls included.
	// A nested call can report the same reuse as its caller, so rows are not to be summed.
	ReusedElements int `json:"reusedElements"`
	// Consumed totals the input matched by the calls that matched.
	Consumed int `json:"consumed"`
	// Skipped counts the calls the parser skipped (they are not entered), by reason in SkipReasons.
	Skipped     int               `json:"skipped"`
	SkipReasons []SkipReasonCount `json:"skipReasons"`
	// Examined totals the input the calls examined, from the position of each call. Wasted totals
	// the same for the calls that evaluated the body and failed: the work that led to nothing. Both
	// are inclusive: a call counts what the calls it made examined. LongestFail is the most input
	// a single such failed call examined, at LongestFailAt.
	Examined      int      `json:"examined"`
	Wasted        int      `json:"wasted"`
	LongestFail   int      `json:"longestFail"`
	LongestFailAt CallSite `json:"longestFailAt"`
	// Repeats is the number of calls that evaluated the body at a position and binding level where
	// an earlier call of the same pass of the parse had evaluated it already: the recovery pass
	// evaluating a rule where the strict pass did is no repeat. MaxEvals is the most evaluating
	// calls at one position and level, first reached at MaxEvalsAt.
	Repeats    int      `json:"repeats"`
	MaxEvals   int      `json:"maxEvals"`
	MaxEvalsAt CallSite `json:"maxEvalsAt"`
	// Time is the time spent in the calls, nested calls included; a call within a call of the same
	// rule counts once. SelfTime excludes the time of nested calls. Neither includes the trace
	// functions of the parse; both include the cost of measuring, so they are meaningful relative to
	// each other. JSON gives them in nanoseconds.
	Time     time.Duration `json:"time"`
	SelfTime time.Duration `json:"selfTime"`
}

// SkipReasonCount counts the calls of a rule skipped for one reason.
type SkipReasonCount struct {
	Reason SkipReason `json:"reason"`
	Count  int        `json:"count"`
}

// Snapshot returns a copy of the counts, which later parses do not change.
func (pr *Profile) Snapshot() ProfileSnapshot {
	var t profileTable
	var passes [PassRecovery + 1]profileTable
	if pr != nil {
		t, passes = pr.profileTable, pr.passes
	}
	s := t.snapshot()
	s.Passes = make([]PassProfile, len(passes))
	for i := range passes {
		s.Passes[i] = PassProfile{Pass: Pass(i), ProfileSnapshot: passes[i].snapshot()}
	}
	return s
}

// snapshot returns a copy of the counts of t, without Passes.
func (t *profileTable) snapshot() ProfileSnapshot {
	s := t.totals
	s.Rules = make([]RuleProfile, len(t.rows))
	for i, r := range t.rows {
		s.Rules[i] = *r
		s.Rules[i].SkipReasons = slices.Clone(r.SkipReasons)
		if s.Rules[i].SkipReasons == nil {
			s.Rules[i].SkipReasons = []SkipReasonCount{}
		}
		slices.SortFunc(s.Rules[i].SkipReasons, func(a, b SkipReasonCount) int { return cmp.Compare(a.Reason, b.Reason) })
	}
	slices.SortFunc(s.Rules, func(a, b RuleProfile) int { return cmp.Compare(a.Rule, b.Rule) })
	s.Passes = nil
	return s
}

// Hotspot returns the rule that the profile ranks first by repeated evaluations: the rule with the
// highest MaxEvals, the most evaluating calls at one position and level, with at least one
// repeated evaluation (MaxEvals above 1). A tie goes to the rule with the higher Repeats, and then
// to the first rule in name order. It returns the empty string if no rule evaluated twice at one
// position and level, and for a nil profile.
func (pr *Profile) Hotspot() string {
	if pr == nil {
		return ""
	}
	var best *RuleProfile
	for _, r := range pr.rows {
		if r.MaxEvals < 2 {
			continue
		}
		switch {
		case best == nil, r.MaxEvals > best.MaxEvals,
			r.MaxEvals == best.MaxEvals && r.Repeats > best.Repeats,
			r.MaxEvals == best.MaxEvals && r.Repeats == best.Repeats && r.Rule < best.Rule:
			best = r
		}
	}
	if best == nil {
		return ""
	}
	return best.Rule
}

// Hotspot returns the Hotspot of the profile that the recorder adds to, as of the events recorded
// so far. It is the empty string for a nil recorder.
func (r *ProfileRecorder) Hotspot() string {
	if r == nil {
		return ""
	}
	return r.pr.Hotspot()
}

// row returns the index of the row of the rule name, adding it if needed.
func (t *profileTable) row(name string) int {
	if i, ok := t.index[name]; ok {
		return i
	}
	if t.index == nil {
		t.index = map[string]int{}
	}
	t.index[name] = len(t.rows)
	t.rows = append(t.rows, &RuleProfile{Rule: name})
	return len(t.rows) - 1
}

// pass returns the table of the counts of the pass p. A value that names no pass counts as the
// recovery pass, the last one.
func (pr *Profile) pass(p Pass) *profileTable {
	return &pr.passes[min(p, PassRecovery)]
}

// ProfileRecorder adds the events of one parse to a Profile. Parsers make one per parse
// (Profile.Recorder), pass it every event of the parse in order (Record), and close it when the
// parse returns (Close).
type ProfileRecorder struct {
	pr *Profile
	// stack holds the calls in progress; seen counts the evaluating calls per rule, position and
	// level, which in a stream parse the parser bounds by discarding the positions it no longer
	// holds (Discard); open counts per row the calls in progress (for Time).
	recorderBuffers
	parsePeak int // the most entries seen has held in this parse
	// pass is the pass of the calls being recorded: the calls of a pass make no repeat of those of
	// another, so seen starts empty in each pass.
	pass Pass
	// excluded is the time excluded from the calls so far (the trace functions), and paused the
	// time the parse was paused for one.
	excluded time.Duration
	paused   time.Time
}

type profileFrame struct {
	// row is the row of the call in the totals of the profile and prow in those of its pass.
	row, prow int
	pass      Pass
	start     time.Time
	excluded  time.Duration // excluded at start
	child     time.Duration
}

type profileKey struct {
	row, level int32
	pos        int
}

// Recorder returns a recorder of one parse into pr, or nil if pr is nil. The methods of a nil
// recorder do nothing. The recorder reuses the capacity of the buffers of the last recorder of pr
// that was closed, unless a recorder still open (an enclosing parse) took them.
func (pr *Profile) Recorder() *ProfileRecorder {
	if pr == nil {
		return nil
	}
	r := &ProfileRecorder{pr: pr, recorderBuffers: pr.spare}
	pr.spare = recorderBuffers{}
	return r
}

// Record adds the event e. A parser calls it before the trace functions of the parse handle e,
// and Resume after they have, so that their time is not counted. Record reads the clock once:
// the time of an event is when Record is called.
func (r *ProfileRecorder) Record(e TraceEvent) {
	if r == nil {
		return
	}
	now := time.Now()
	pr := r.pr
	if e.Kind != TraceExit && e.Pass != r.pass && len(r.stack) == 0 {
		// A pass starts: the evaluations of the strict pass are no earlier evaluations of the
		// recovery pass.
		r.pass = e.Pass
		clear(r.seen)
	}
	switch e.Kind {
	case TraceEnter:
		pt := pr.pass(e.Pass)
		if len(r.stack) == 0 {
			// Each parse runs its strict pass once, and the call of the start rule appears once in
			// each pass: the recovery pass is no parse of its own.
			if e.Pass == PassStrict {
				pr.totals.Parses++
			}
			pt.totals.Parses++
		}
		i, j := pr.row(e.Rule), pt.row(e.Rule)
		for len(r.open) <= i {
			r.open = append(r.open, 0)
		}
		r.open[i]++
		pr.rows[i].Entered++
		pt.rows[j].Entered++
		pr.totals.Entered++
		pt.totals.Entered++
		r.stack = append(r.stack, profileFrame{row: i, prow: j, pass: e.Pass, start: now, excluded: r.excluded})
	case TraceExit:
		r.exit(e, now)
	case TraceSkipped:
		r.skipped(e)
	}
	r.paused = now
}

func (r *ProfileRecorder) skipped(e TraceEvent) {
	pr := r.pr
	for _, t := range [...]*profileTable{&pr.profileTable, pr.pass(e.Pass)} {
		row := t.rows[t.row(e.Rule)]
		row.Skipped++
		t.totals.Skipped++
		row.addSkip(e.SkipReason)
	}
}

// addSkip counts a call skipped for the reason reason.
func (row *RuleProfile) addSkip(reason SkipReason) {
	for i := range row.SkipReasons {
		if row.SkipReasons[i].Reason == reason {
			row.SkipReasons[i].Count++
			return
		}
	}
	row.SkipReasons = append(row.SkipReasons, SkipReasonCount{Reason: reason, Count: 1})
}

// Resume tells r that the trace functions have handled the last event recorded: the time from
// that Record to Resume is not counted. A parser that ran no trace function for the event need
// not call it; the time of recording then counts as the cost of measuring.
func (r *ProfileRecorder) Resume() {
	if r != nil && !r.paused.IsZero() {
		r.excluded += time.Since(r.paused)
		r.paused = time.Time{}
	}
}

func (r *ProfileRecorder) exit(e TraceEvent, now time.Time) {
	if len(r.stack) == 0 {
		return
	}
	pr := r.pr
	c := r.stack[len(r.stack)-1]
	r.stack = r.stack[:len(r.stack)-1]
	d := now.Sub(c.start) - (r.excluded - c.excluded)
	r.open[c.row]--
	examined := max(e.Examined-e.Pos, 0)
	root := len(r.stack) == 0
	if !root {
		r.stack[len(r.stack)-1].child += d
	}
	// The evaluations of the call at its position and level so far in its pass, this one included.
	var n int32
	if !e.Memo && e.Evals > 0 {
		if r.seen == nil {
			r.seen = map[profileKey]int32{}
		}
		k := profileKey{row: int32(c.row), level: int32(e.Level), pos: e.Pos}
		n = r.seen[k] + 1
		r.seen[k] = n
		if n == 1 && len(r.seen) > r.parsePeak {
			r.parsePeak = len(r.seen)
			r.seenPeak = max(r.seenPeak, r.parsePeak)
		}
	}
	// A call of a rule within a call of the same rule counts its time once: the passes do not
	// interleave, so the calls in progress of the rule are those of the pass of the call.
	outer := r.open[c.row] == 0
	pt := pr.pass(c.pass)
	site := lazySite{e: &e}
	pr.totals.add(pr.rows[c.row], e, c, d, examined, root, outer, n, &site)
	pt.totals.add(pt.rows[c.prow], e, c, d, examined, root, outer, n, &site)
}

// lazySite is the call site of the exit e, which it reads from the parser on first use only.
type lazySite struct {
	e    *TraceEvent
	site CallSite
	read bool
}

func (l *lazySite) get() CallSite {
	if !l.read {
		l.site, l.read = callSite(*l.e), true
	}
	return l.site
}

// add counts in t, whose row of the rule is row, the exit e of the call c, which took the time d,
// examined the input examined and is the n-th evaluating call at its position and level in its pass
// (0 for one that did not evaluate), at site. root reports the call of the start rule, and outer a call that no
// call of the same rule encloses.
func (t *ProfileSnapshot) add(row *RuleProfile, e TraceEvent, c profileFrame, d time.Duration, examined int, root, outer bool, n int32, site *lazySite) {
	row.SelfTime += d - c.child
	if outer {
		row.Time += d
	}
	if root {
		t.Time += d
		t.Examined += examined
		t.ReusedElements += e.ReusedElements
	}
	row.Calls++
	t.Calls++
	row.Evals += e.Evals
	t.Evals += e.Evals
	row.ReusedElements += e.ReusedElements
	row.Examined += examined
	if e.Memo {
		row.MemoHits++
		t.MemoHits++
	}
	if e.Matched {
		row.Matched++
		row.Consumed += e.End - e.Pos
	} else {
		row.Failed++
		if !e.Memo {
			row.Wasted += examined
			if examined > row.LongestFail {
				row.LongestFail = examined
				row.LongestFailAt = site.get()
			}
		}
	}
	if n > 1 {
		row.Repeats++
	}
	if int(n) > row.MaxEvals {
		row.MaxEvals = int(n)
		row.MaxEvalsAt = site.get()
	}
}

func callSite(e TraceEvent) CallSite {
	line, col := e.LineCol(e.Pos)
	return CallSite{Location: input.Location{Pos: e.Pos, Line: line, Col: col}, Level: e.Level}
}

// Discard tells r that the parse no longer holds the input before pos (a stream discarded it), so
// that no rule is evaluated there again. A stream parser calls it as it discards input, which keeps
// the evaluation counts of a long stream bounded.
func (r *ProfileRecorder) Discard(pos int) {
	if r == nil {
		return
	}
	for k := range r.seen {
		if k.pos < pos {
			delete(r.seen, k)
		}
	}
}

// Close ends the recording of the parse. Calls that began and did not complete stay counted in
// Entered only. Close empties the buffers of r and gives their capacity back to the profile, for
// the next recorder; r must not be used after it.
func (r *ProfileRecorder) Close() {
	if r == nil {
		return
	}
	if pr := r.pr; pr != nil && pr.spare.stack == nil && pr.spare.seen == nil && pr.spare.open == nil {
		seen := r.seen
		peak := r.seenPeak
		if peak > spareSeenFloor && peak > spareSeenRatio*r.parsePeak {
			seen, peak = nil, 0
		}
		clear(seen)
		pr.spare = recorderBuffers{stack: r.stack[:0], seen: seen, open: r.open[:0], seenPeak: peak}
	}
	*r = ProfileRecorder{}
}

// Thresholds of Hints
const (
	// hintLongFail is the input a failed call must have examined to count as deep backtracking.
	hintLongFail = 16
	// hintRules is the most rules a hint names.
	hintRules = 3
)

// Hints returns observations about the profile that point at where a grammar does more work than
// it needs to, most important first. They are heuristics: each names what to look at, not what is
// wrong.
func (s ProfileSnapshot) Hints() []string {
	var hints []string
	list := func(rs []*RuleProfile, item func(*RuleProfile) string) string {
		parts := make([]string, len(rs))
		for i, r := range rs {
			parts[i] = item(r)
		}
		return strings.Join(parts, ", ")
	}
	if s.Time > 0 {
		if top := s.top(func(r *RuleProfile) int64 { return int64(r.SelfTime) }, hintRules); len(top) > 0 {
			hints = append(hints, fmt.Sprintf("Most time is spent in %s, not counting the rules they call.",
				list(top, func(r *RuleProfile) string {
					return fmt.Sprintf("%s (%.0f%%)", r.Rule, percent(int64(r.SelfTime), int64(s.Time)))
				})))
		}
	}
	timeHints := len(hints)
	if top := s.top(func(r *RuleProfile) int64 {
		if r.MaxEvals <= 2 {
			return 0
		}
		return int64(r.Repeats)
	}, hintRules); len(top) > 0 {
		hints = append(hints, fmt.Sprintf("Evaluated again where they had been evaluated before: %s. "+
			"A memoized rule is usually evaluated at most twice at a position; a rule that is not is evaluated "+
			"whenever its caller is retried there. Look for choices whose alternatives begin with the same "+
			"calls, and factor the common part out.",
			list(top, func(r *RuleProfile) string {
				return fmt.Sprintf("%s (%d of %d evaluations, up to %d times at %s)", r.Rule, r.Repeats, r.Evals, r.MaxEvals, r.MaxEvalsAt.Location)
			})))
	}
	if top := s.top(func(r *RuleProfile) int64 {
		if r.LongestFail < hintLongFail {
			return 0
		}
		return int64(r.LongestFail)
	}, hintRules); len(top) > 0 {
		hints = append(hints, fmt.Sprintf("Failed after examining much input: %s. "+
			"A call that fails late throws its work away, and what is tried next often matches the same input "+
			"again. Check whether an alternative shares a long prefix with a later one, and whether a cut (#cut) "+
			"after the part that identifies an alternative can stop the parser from trying the others.",
			list(top, func(r *RuleProfile) string {
				return fmt.Sprintf("%s (%d positions from %s)", r.Rule, r.LongestFail, r.LongestFailAt.Location)
			})))
	}
	if top := s.top(func(r *RuleProfile) int64 {
		if s.Examined == 0 || r.Wasted < s.Examined {
			return 0
		}
		return int64(r.Wasted)
	}, hintRules); len(top) > 0 {
		hints = append(hints, fmt.Sprintf("Failed calls examined more input in all than the parse did (%d positions): %s. "+
			"The rule is tried at many positions where it cannot match, or fails late; nested failures count in their "+
			"callers too, so look at the innermost of these first.",
			s.Examined, list(top, func(r *RuleProfile) string {
				return fmt.Sprintf("%s (%d positions in %d failed calls)", r.Rule, r.Wasted, r.Failed)
			})))
	}
	if len(hints) == timeHints && s.Calls > 0 {
		hints = append(hints, "Nothing else stands out: no rule is evaluated more than twice at a position, and no failed call examines much input.")
	}
	return hints
}

// top returns up to n rules with the highest positive key, highest first.
func (s ProfileSnapshot) top(key func(*RuleProfile) int64, n int) []*RuleProfile {
	var rs []*RuleProfile
	for i := range s.Rules {
		if r := &s.Rules[i]; key(r) > 0 {
			rs = append(rs, r)
		}
	}
	slices.SortStableFunc(rs, func(a, b *RuleProfile) int { return cmp.Compare(key(b), key(a)) })
	return rs[:min(n, len(rs))]
}

func percent(a, b int64) float64 {
	if b == 0 {
		return 0
	}
	return 100 * float64(a) / float64(b)
}

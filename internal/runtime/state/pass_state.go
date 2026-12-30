package state

import (
	"fmt"
	"slices"
	"strings"
)

// PassState describes what the pass that ended on p leaves for its own later calls: the entries of its
// memo, those that anchors hold included, its record of first calls, and the state and the records of
// its repetitions. Two passes with the same description evaluate and store the same at every later
// call. It is for the tests that compare the recovery pass that takes strict entries with the one that
// reads none (Tuning.PassEnd).
func (p *Parser) PassState() string {
	var b strings.Builder
	var lines []string
	flush := func(title string) {
		slices.Sort(lines)
		fmt.Fprintf(&b, "%s\n%s\n", title, strings.Join(lines, "\n"))
		lines = lines[:0]
	}
	p.eachStrictEntry(func(pos int, e *MemoEntry) {
		lines = append(lines, fmt.Sprintf("at %d rule %d min %d key %q: ok %t end %d examined %d..%d far %d %v lookahead %t positional %t recovered %d",
			pos, e.Rule, e.Min, fmt.Sprint(e.EnvKey()...), e.Ok, e.End, e.From, e.Examined, e.Far, e.Exps(), e.silent, e.Positional, e.Recs().len()))
	})
	flush("memo")
	f := &p.Memo.firstCalls
	for r, c := range f.calls {
		lines = append(lines, fmt.Sprintf("rule %d: %d calls, %d repeated, eager %t", r, c.calls, c.repeats, c.eager))
	}
	for w, bits := range f.seen {
		if bits != 0 {
			lines = append(lines, fmt.Sprintf("seen %d: %x", w, bits))
		}
	}
	for r, dir := range f.pages {
		for at, page := range dir.pages {
			if page != nil {
				lines = append(lines, fmt.Sprintf("seen of rule %d in page %d: %x", r, at, *page))
			}
		}
	}
	flush("first calls")
	for i, c := range p.runCold {
		if c != (runCold{}) {
			lines = append(lines, fmt.Sprintf("site %d: walked to %d, hot %t", i, c.end, c.hot))
		}
	}
	for i, s := range p.skipTables {
		if s == nil {
			continue
		}
		lines = append(lines, fmt.Sprintf("table %d: base %d floor %d marks %x", i, s.base, s.floor, s.marks))
		record := func(k skipKey, r skipRecord) {
			lines = append(lines, fmt.Sprintf("table %d at %d: end %d far %d %v examined %d..%d state %d list %t", i, k.pos, r.end, r.far, r.exp, r.from, r.examined, r.state, r.list))
		}
		for k, r := range s.recs {
			record(k, r)
		}
		for k, rs := range s.more {
			for _, r := range rs {
				record(k, r)
			}
		}
	}
	flush("repetitions")
	return b.String()
}

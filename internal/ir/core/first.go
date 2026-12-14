package core

import (
	"slices"
	"unicode/utf8"
)

// First sets and failures (design record 095).
//
// The first set of an expression and its outcome where the next character is not in the set (or no
// character remains) are defined in spec/runtime/parsing.md, Evaluations of Rules. The outcome is
// a fixed sequence of events at the position, the same for every character outside the set: the
// calls it enters and the expectations its terminals record. Where the outcome is a failure the
// node has a First (Attrs.First), which a guard may skip the alternative on (Alt.Guard), making the
// events of its Fail.

// Fail is a failure that consumes no input at the position: the events of the evaluation, in order.
type Fail struct {
	// Steps are the events: an expectation recorded (Rule < 0, Frame nil, Exp), a capture frame taken
	// (Frame) or a call entered (Rule >= 0), whose body fails with Body, the failure of the rule's body,
	// shared by every call of the rule.
	Steps []FailStep
	// Exps are the expectations recorded at the position, the calls' included, without duplicates,
	// in the order they are first recorded.
	Exps []ExpID
	// Calls is the number of calls entered, the calls' own included. A failure with more than
	// maxCalls has no First.
	Calls int
	// Depth is the peak number of nested calls of recursive rules (Policy.Rec) on the way: the calls
	// that count toward the nesting limit and the levels of the call stack (record 094).
	Depth int
	// Memo reports that a call on the way is of a rule that ordinary parses memoize (Policy.Memo
	// and not Policy.Transient); DocMemo, of a rule that Documents memoize (Policy.Memo).
	Memo, DocMemo bool
	// Decodes reports that a terminal of the failure decodes the character at the position (a
	// class, `.`, a scan, or a literal beginning with U+FFFD); a parse over code points decodes for
	// every terminal. Lits are the first characters of the literals that compare bytes, sorted
	// without duplicates (folded for a case-insensitive literal): each compares the bytes of its first
	// character up to the first that differs (MatchChar). The input that the failure examines, the
	// decoded character where Decodes and otherwise the furthest of those bytes, is what a Document
	// stores as the examined range of a skipped call (record 095).
	Decodes bool
	Lits    []rune
	// Frames reports that the failure takes a capture frame: the element frame of a repetition on the
	// way (a Frame step) or the frame of the body of a rule called on the way (Rule.Scope, FreshFrame).
	// A skip makes the frame requests in order, so that the frame storage and the memory count are the
	// evaluation's.
	Frames bool
}

// FailStep is an event of a Fail: an expectation recorded (Rule < 0, Frame nil), a capture frame
// taken (Frame) or a call of Rule.
type FailStep struct {
	Exp   ExpID
	Rule  int
	Body  *Fail
	Frame *FrameTake
}

// FrameTake is a capture frame taken by a repetition element with a scope of its own: its slots, and
// whether a frame of no slots is a frame of its own (FreshFrame) rather than the shared empty frame,
// which is no take. A frame is given back with the frames of the call that took it.
type FrameTake struct {
	Slots int
	Fresh bool
}

// maxCalls bounds Fail.Calls: the calls of a failure can grow exponentially with the rules (each of
// `r_i <- r_{i+1}? r_{i+1}` doubles them), and a failure past the bound has no First rather than a
// count that overflows. The counts saturate at maxCalls+1, which no sum of two of them overflows.
const maxCalls = 1 << 30

// takes reports whether a scope of n slots with fresh frames takes a frame of its own.
func takes(n int, fresh bool) bool { return n > 0 || fresh }

// IsChain reports whether f is the failure of one terminal reached through calls: each level is
// one call, and the innermost one expectation. A guard of such a failure is a first terminal.
func (f *Fail) IsChain() bool {
	for f != nil {
		if len(f.Steps) != 1 {
			return false
		}
		if f.Steps[0].Rule < 0 {
			return f.Steps[0].Frame == nil
		}
		f = f.Steps[0].Body
	}
	return false
}

// ChainCalls returns the rules that a chain (IsChain) calls, outermost first.
func (f *Fail) ChainCalls() []int {
	var calls []int
	for f != nil && len(f.Steps) == 1 && f.Steps[0].Rule >= 0 {
		calls = append(calls, f.Steps[0].Rule)
		f = f.Steps[0].Body
	}
	return calls
}

// sameFail reports whether two failures have the same events, the bodies of their calls compared
// as deeply. The bodies of the calls of one rule are shared, so each pair is compared once.
func sameFail(x, y *Fail) bool {
	return failsEqual(x, y, map[[2]*Fail]bool{})
}

func failsEqual(x, y *Fail, seen map[[2]*Fail]bool) bool {
	if x == nil || y == nil {
		return x == y
	}
	if x == y || seen[[2]*Fail{x, y}] {
		return true
	}
	seen[[2]*Fail{x, y}] = true
	if x.Calls != y.Calls || x.Depth != y.Depth || x.Memo != y.Memo || x.DocMemo != y.DocMemo ||
		x.Decodes != y.Decodes || !slices.Equal(x.Lits, y.Lits) || x.Frames != y.Frames ||
		!slices.Equal(x.Exps, y.Exps) || len(x.Steps) != len(y.Steps) {
		return false
	}
	for i, s := range x.Steps {
		t := y.Steps[i]
		if s.Rule != t.Rule || s.Exp != t.Exp || (s.Frame == nil) != (t.Frame == nil) ||
			s.Frame != nil && *s.Frame != *t.Frame || !failsEqual(s.Body, t.Body, seen) {
			return false
		}
	}
	return true
}

// outcome is the outcome of a node where the next character is not in its set: defined (ok) or not,
// a failure (fails) or a success without consuming input, with the events of it.
type outcome struct {
	ok, fails bool
	set       []Range
	// one is the set when it is that of one terminal (a literal or a class), which a guard tests as
	// that terminal; nil when the set is a union of several or empty.
	one   *First
	chain bool
	steps []FailStep
	exps  []ExpID
	calls int
	depth int
	memo  bool
	doc   bool
	// decodes, lits and frames are those of Fail.
	decodes bool
	lits    []rune
	frames  bool
	// stores reports that the outcome takes storage that a failure does not give back: an expression
	// on the way that succeeds and builds a value (Attrs.Want) or writes a capture. A failure that
	// stores has no First, so that a skip takes no storage (record 095).
	stores bool
}

var undefined = &outcome{}

// none is the outcome of an expression that succeeds without consuming input and records nothing.
var none = &outcome{ok: true}

// first returns the First of the outcome o, or nil when o is not a failure.
func (o *outcome) first() *First {
	if !o.ok || !o.fails || o.stores || o.calls > maxCalls {
		return nil
	}
	f := &First{}
	if o.one != nil {
		f.Lit, f.Rune, f.Fold, f.Class = o.one.Lit, o.one.Rune, o.one.Fold, o.one.Class
	} else {
		f.Class = &Class{Ranges: o.set}
	}
	f.Fail = o.failOf()
	f.Exp = o.exps[0]
	f.Depth = o.depth
	f.Chain = o.chain && f.Fail.IsChain()
	return f
}

// then returns the outcome of x followed by y, where x succeeds: the events of both in turn.
func then(x, y *outcome) *outcome {
	if !x.ok || !y.ok {
		return undefined
	}
	if len(x.steps) == 0 && len(x.exps) == 0 && len(x.set) == 0 && !x.stores {
		return y
	}
	o := &outcome{ok: true, fails: y.fails, chain: false}
	o.set = unionRanges(x.set, y.set)
	o.one = sameOne(x, y)
	o.steps = append(slices.Clip(x.steps), y.steps...)
	o.exps = mergeExps(x.exps, y.exps)
	o.calls = min(x.calls+y.calls, maxCalls+1)
	o.depth = max(x.depth, y.depth)
	o.memo, o.doc = x.memo || y.memo, x.doc || y.doc
	o.decodes = x.decodes || y.decodes
	o.lits = mergeLits(x.lits, y.lits)
	o.frames = x.frames || y.frames
	o.stores = x.stores || y.stores
	return o
}

// sameOne returns the one terminal of the union of the sets of x and y, if both are that terminal
// or one is empty.
func sameOne(x, y *outcome) *First {
	switch {
	case len(x.set) == 0:
		return y.one
	case len(y.set) == 0:
		return x.one
	case x.one != nil && y.one != nil && *x.one == *y.one:
		return x.one
	}
	return nil
}

func mergeExps(x, y []ExpID) []ExpID {
	out := slices.Clip(x)
	for _, e := range y {
		if !slices.Contains(out, e) {
			out = append(out, e)
		}
	}
	return out
}

// mergeLits returns the union of two sorted sets of first characters.
func mergeLits(x, y []rune) []rune {
	if len(x) == 0 {
		return y
	}
	if len(y) == 0 {
		return x
	}
	out := append(slices.Clip(x), y...)
	slices.Sort(out)
	return slices.Compact(out)
}

// terminalOutcome is the outcome of a terminal whose set is one, recording exp. The terminal
// decodes the character unless it is a literal whose first character is not U+FFFD.
func terminalOutcome(one *First, set []Range, exp ExpID) *outcome {
	o := &outcome{ok: true, fails: true, set: set, one: one, chain: true,
		steps: []FailStep{{Exp: exp, Rule: -1}}, exps: []ExpID{exp}}
	if one != nil && one.Lit && one.Rune != utf8.RuneError {
		o.lits = []rune{one.Rune}
	} else {
		o.decodes = true
	}
	return o
}

// outcomeOf returns the outcome of n, computing the outcomes of the rules it calls (ruleOutcome).
func (a *analyzer) outcomeOf(n Node) *outcome {
	if o, ok := a.outs[n]; ok {
		return o
	}
	o := a.outcome(n)
	a.outs[n] = o
	return o
}

func (a *analyzer) outcome(n Node) *outcome {
	switch n := n.(type) {
	case *Lit:
		if n.Text == "" {
			return succeeds(n.Attrs().Want)
		}
		r, _ := utf8.DecodeRuneInString(n.Text)
		if n.Fold && ('A' <= r && r <= 'Z' || 'a' <= r && r <= 'z') {
			lo := r | 0x20
			up := lo - ('a' - 'A')
			return terminalOutcome(&First{Lit: true, Fold: true, Rune: lo}, []Range{{up, up}, {lo, lo}}, n.Exp)
		}
		return terminalOutcome(&First{Lit: true, Rune: r}, []Range{{r, r}}, n.Exp)
	case *ClassNode:
		return terminalOutcome(&First{Class: n.Class}, classRanges(n.Class), n.Class.Exp)
	case *ClassRun:
		if len(n.Classes) == 0 {
			return undefined
		}
		c := n.Classes[0]
		return terminalOutcome(&First{Class: c}, classRanges(c), c.Exp)
	case *Any:
		o := terminalOutcome(nil, []Range{{0, utf8.MaxRune}}, ExpAny)
		o.chain = false
		return o
	case *Scan:
		if n.Site != 0 {
			return undefined
		}
		if n.Max == 0 {
			return none
		}
		var o *outcome
		if n.Class == nil {
			o = terminalOutcome(nil, []Range{{0, utf8.MaxRune}}, ExpAny)
		} else {
			o = terminalOutcome(&First{Class: n.Class}, classRanges(n.Class), n.Class.Exp)
		}
		o.chain = false
		if n.Min == 0 {
			p := *o
			p.fails = false
			return &p
		}
		return o
	case *Seq:
		acc := none
		for i, it := range n.Items {
			x := a.outcomeOf(it)
			if !x.ok {
				return undefined
			}
			acc = then(acc, x)
			if acc.fails {
				if i > 0 && n.Attrs().Want && !acc.stores {
					// The sequence takes the storage of its elements once its first item succeeds.
					c := *acc
					c.stores = true
					acc = &c
				}
				// Only a first item that fails keeps its chain: a failure after items that succeed is
				// no first terminal.
				if chain := x.chain && i == 0; chain != acc.chain {
					c := *acc
					c.chain = chain
					acc = &c
				}
				return acc
			}
		}
		if n.Attrs().Want && len(n.Items) > 0 && !acc.stores {
			c := *acc
			c.stores = true
			acc = &c
		}
		return acc
	case *Choice:
		acc := &outcome{ok: true, fails: true}
		for i, alt := range n.Alts {
			x := a.outcomeOf(alt.Body)
			if !x.ok {
				return undefined
			}
			if i == 0 {
				acc = x
			} else {
				acc = then(&outcome{ok: true, set: acc.set, one: acc.one, steps: acc.steps, exps: acc.exps,
					calls: acc.calls, depth: acc.depth, memo: acc.memo, doc: acc.doc, decodes: acc.decodes,
					lits: acc.lits, frames: acc.frames, stores: acc.stores}, x)
				acc.chain = false
			}
			if !acc.fails {
				return acc
			}
		}
		if len(n.Alts) == 0 {
			return undefined
		}
		if acc.chain {
			c := *acc
			c.chain = false
			acc = &c
		}
		return acc
	case *Opt:
		x := a.outcomeOf(n.Body)
		if !x.ok || !x.fails {
			return undefined
		}
		p := *x
		p.fails, p.chain = false, false
		return &p
	case *Repeat:
		if n.Site != 0 || n.Run != 0 || n.ScanSite != 0 {
			return undefined
		}
		if n.Max == 0 {
			return succeeds(n.Attrs().Want)
		}
		x := a.outcomeOf(n.Body)
		if !x.ok || !x.fails {
			return undefined
		}
		p := *x
		p.chain = false
		p.fails = n.Min > 0
		p.stores = x.stores || !p.fails && n.Attrs().Want
		if n.Scope != nil && takes(len(n.Scope), n.FreshFrame) {
			// The first element takes its frame before its body fails.
			ft := &FrameTake{Slots: len(n.Scope), Fresh: n.FreshFrame}
			p.steps = append([]FailStep{{Rule: -1, Frame: ft}}, x.steps...)
			p.frames = true
		}
		return &p
	case *Capture:
		// A capture of a success writes its slot.
		return storing(a.outcomeOf(n.Body), true)
	case *Text:
		return storing(a.outcomeOf(n.Body), n.Attrs().Want)
	case *Drop:
		return a.outcomeOf(n.Body)
	case *Terminal:
		return storing(a.outcomeOf(n.Body), n.Attrs().Want)
	case *Call:
		if n.Level != 0 {
			return undefined
		}
		return a.callOutcome(n.Rule)
	}
	return undefined
}

// callOutcome returns the outcome of a call of the rule id: the call entered, then the failure of its
// body. A leader, an Operators Rule, a rule whose outcome is being computed (a left call) and a rule
// whose body can succeed outside its set have none.
func (a *analyzer) callOutcome(id int) *outcome {
	if id < 0 || id >= len(a.m.Rules) || a.m.Rules[id] == nil {
		return undefined
	}
	switch a.state[id] {
	case 1:
		return undefined
	case 2:
		return a.calls[id]
	}
	a.state[id] = 1
	r := a.m.Rules[id]
	o := undefined
	if _, ops := r.Body.(*OperatorsRule); !ops && !r.Policy.Leader {
		if body := a.outcomeOf(r.Body); body.ok && body.fails {
			bf := body.failOf()
			o = &outcome{ok: true, fails: true, set: body.set, one: body.one, chain: body.chain,
				steps: []FailStep{{Rule: id, Body: bf}}, exps: body.exps, calls: min(body.calls+1, maxCalls+1),
				depth: body.depth, memo: body.memo || r.Policy.Memo && !r.Policy.Transient, doc: body.doc || r.Policy.Memo,
				decodes: body.decodes, lits: body.lits, frames: body.frames || takes(len(r.Scope), r.FreshFrame),
				stores: body.stores}
			if r.Policy.Rec {
				o.depth++
			}
		}
	}
	a.calls[id] = o
	a.state[id] = 2
	return o
}

// failOf returns the Fail of the failing outcome o.
func (o *outcome) failOf() *Fail {
	return &Fail{Steps: o.steps, Exps: o.exps, Calls: o.calls, Depth: o.depth, Memo: o.memo, DocMemo: o.doc,
		Decodes: o.decodes, Lits: o.lits, Frames: o.frames}
}

// succeeds returns the outcome of an expression that succeeds without consuming input or recording
// anything, building a value if want.
func succeeds(want bool) *outcome {
	if !want {
		return none
	}
	return &outcome{ok: true, stores: true}
}

// storing returns o, marked as storing where it succeeds and build holds: a node that builds a value
// of its body's success, or a capture that writes it.
func storing(o *outcome, build bool) *outcome {
	if !build || !o.ok || o.fails || o.stores {
		return o
	}
	p := *o
	p.stores = true
	return &p
}

// classRanges returns the characters of the class c as sorted, disjoint positive ranges.
func classRanges(c *Class) []Range {
	rs := normalRanges(c.Ranges)
	if !c.Negated {
		return rs
	}
	var out []Range
	lo := rune(0)
	for _, r := range rs {
		if r.Lo > lo {
			out = append(out, Range{lo, r.Lo - 1})
		}
		lo = r.Hi + 1
	}
	if lo <= utf8.MaxRune {
		out = append(out, Range{lo, utf8.MaxRune})
	}
	return out
}

// normalRanges returns rs sorted and merged into disjoint ranges that do not touch.
func normalRanges(rs []Range) []Range {
	xs := slices.Clone(rs)
	slices.SortFunc(xs, func(a, b Range) int { return int(a.Lo) - int(b.Lo) })
	var out []Range
	for _, r := range xs {
		if n := len(out); n > 0 && r.Lo <= out[n-1].Hi+1 {
			out[n-1].Hi = max(out[n-1].Hi, r.Hi)
			continue
		}
		out = append(out, r)
	}
	return out
}

func unionRanges(x, y []Range) []Range {
	if len(x) == 0 {
		return y
	}
	if len(y) == 0 {
		return x
	}
	return normalRanges(append(slices.Clip(x), y...))
}

// SetContains reports whether the set of f holds the character r.
func (f *First) SetContains(r rune) bool {
	if f.Lit {
		return r == f.Rune || f.Fold && r == f.Rune-('a'-'A')
	}
	return classHas(f.Class, r)
}

func classHas(c *Class, r rune) bool {
	in := false
	for _, x := range c.Ranges {
		if x.Lo <= r && r <= x.Hi {
			in = true
			break
		}
	}
	return in != c.Negated
}

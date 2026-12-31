package state

import (
	"errors"
	"fmt"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/ir/code"
	"syntaxir.dev/sxir/internal/ir/code/exec/conform"
	"syntaxir.dev/sxir/internal/ir/code/exec/ref"
	"syntaxir.dev/sxir/pkg/runtime"
	"syntaxir.dev/sxir/pkg/runtime/value"
)

// The engine implements the memo table and deferred memoization of the parser VM (design 065)
// in MemoTable and the Parser's memo functions. The binding calls them as the printed call protocol
// does (call_exec.go): memo.store allocates an entry and stores it with MemoPut.

type engineMachine struct {
	p    *Parser
	vals map[int64][]any
	// envRules are the rules of ref.Config.RuleVars, and nextKey the Values handle that env.key made last.
	envRules []*Rule
	nextKey  int64
	// lists are the Errs handles of the entries that rec.since returned, one for each entry, so that
	// a list that two calls share is one handle.
	lists map[RecEntry]*errorList
	// at is the position of each entry that a store or a lookup at its key named last, which memo.examine
	// and memo.before read as the engine reads the position of its call.
	at map[*MemoEntry]int
}

// documentMemo moves the slots of t to those of the table of a Document (NewDocumentMemo): a case that
// edits the text becomes a Document at its first edit, and the others run on the slots of a parse from
// scratch.
func documentMemo(t *MemoTable) {
	if t.Doc != nil {
		return
	}
	d := &docSlots[*MemoEntry]{}
	for pos, e := range t.Slots {
		if e != nil {
			*d.need(pos, len(t.Slots)) = e
		}
	}
	t.Slots, t.Doc, t.MemBytes = nil, d, 0
}

func newEngineMachine(cfg ref.Config, controlled, sparse bool) conform.Impl {
	p := &Parser{Memo: NewMemoTable(), MaxDepth: int(cfg.MaxDepth), DeferMemo: true}
	p.Memo.stride, p.Memo.sparse = cfg.Rules, sparse
	m := &engineMachine{p: p, vals: map[int64][]any{}, lists: map[RecEntry]*errorList{}, at: map[*MemoEntry]int{}}
	if len(cfg.Vars) > 0 {
		vals := make([]any, len(cfg.Vars))
		for i, id := range cfg.Vars {
			vals[i] = ref.Value(id)
		}
		p.SetVars(vals)
		p.initEnv = p.Env
		for _, slots := range cfg.RuleVars {
			r := &Rule{}
			for _, slot := range slots {
				r.Vars = append(r.Vars, fmt.Sprint("v", slot))
				r.VarSlots = append(r.VarSlots, int(slot))
				r.InitVals = append(r.InitVals, vals[slot])
			}
			m.envRules = append(m.envRules, r)
		}
	}
	if !controlled {
		return m
	}
	limit := cfg.Limit
	if limit == 0 {
		limit = runtime.Unlimited
	}
	p.Control = NewBudgetControl(nil, runtime.Limits{Compute: limit})
	return meteredEngine{m}
}

type meteredEngine struct{ *engineMachine }

func (m meteredEngine) Used() uint64 { return m.p.Control.Used }

func (m *engineMachine) Values(id int64) any {
	if m.vals[id] == nil {
		m.vals[id] = []any{id}
	}
	return id
}

func (m *engineMachine) Datum(id int64) any { return ref.Value(id) }

func (m *engineMachine) Rule(index int64) any { return m.envRules[index] }

func (m *engineMachine) Err(id int64) any { return &value.SyntaxError{Pos: int(id)} }

// unrolled returns the number of lists that listing the errors of e visits, counted as the model
// counts them: one for an error, and one for a list with those of its entries.
func unrolled(e RecEntry) int {
	switch {
	case e.list != nil:
		n := 1
		for _, x := range e.list.entries {
			n += unrolled(x)
		}
		return n
	case e.err != nil:
		return 1
	}
	return 0
}

func (m *engineMachine) Unrolled() int {
	n := 0
	for _, e := range m.p.Recovered {
		n += unrolled(e)
	}
	return n
}

func (m *engineMachine) List(l any) (visits, errs int) {
	e := l.(*errorList).e
	return unrolled(e), e.Len()
}

func (m *engineMachine) Recovered() []int64 {
	var ids []int64
	for _, e := range m.p.RecoveredErrors() {
		ids = append(ids, int64(e.Pos))
	}
	return ids
}

// errorList is an Errs handle: the entry that rec.since returned.
type errorList struct{ e RecEntry }

// handle returns the Errs handle of the entry e: the one of the entry for an error or a list, and a
// new one for no errors, which has no identity of its own.
func (m *engineMachine) handle(e RecEntry) *errorList {
	if e.None() {
		return &errorList{}
	}
	h := m.lists[e]
	if h == nil {
		h = &errorList{e}
		m.lists[e] = h
	}
	return h
}

// key returns the memo key of the first four arguments of a memo operation.
func (m *engineMachine) key(args []any) MemoKey {
	return MemoKey{Rule: int(args[0].(int64)), Pos: int(args[1].(int64)), Min: int(args[2].(int64)), Env: m.vals[args[3].(int64)]}
}

// interrupt turns a panic that ends a parse into the interruption of the conformance harness: the
// nesting limit is "nesting", the compute limit "limit" and an evaluation error, a Fatal that is no
// limit, "error". The other limits are outside the model and stay what they are.
func interrupt() {
	if x := recover(); x != nil {
		f, ok := x.(Fatal)
		if !ok {
			panic(x)
		}
		var le *runtime.LimitError
		var me *runtime.MissingTokenLimitError
		switch {
		case errors.As(f.Err, &le) && le.Kind == runtime.LimitDepth:
			panic(code.Interrupt{Reason: "nesting"})
		case errors.As(f.Err, &le) && le.Kind == runtime.LimitCompute:
			panic(code.Interrupt{Reason: "limit"})
		case le == nil && !errors.As(f.Err, &me):
			panic(code.Interrupt{Reason: "error"})
		}
		panic(x)
	}
}

func (m *engineMachine) Call(o *code.Op, args []any) (res []any) {
	defer interrupt()
	p := m.p
	switch o.Name {
	case "rec.mark":
		return []any{int64(len(p.Recovered))}
	case "rec.push":
		p.PushRecovered(args[0].(*value.SyntaxError))
		return nil
	case "rec.truncate":
		p.Recovered = p.Recovered[:args[0].(int64)]
		return nil
	case "rec.since":
		return []any{m.handle(p.RecSince(int(args[0].(int64))))}
	case "rec.add":
		// The null handle is a list of no errors (ctx.errs): there is nothing to record.
		if l, _ := args[0].(*errorList); l != nil {
			p.RecAdd(l.e)
		}
		return nil
	case "rec.none":
		// The null handle is a list of no errors (ctx.errs).
		l, _ := args[0].(*errorList)
		return []any{l == nil || l.e.None()}
	case "stream.settleErrors":
		p.streamSettleErrors()
		return nil
	case "memo.lookup":
		e, found := p.MemoGet(m.key(args))
		if found && e.Vgen() != p.Gen && !p.AdvanceEntry(e.withExt(p.Memo), p.Edits[:p.Gen]) {
			found = false
		}
		if found {
			m.at[e] = m.key(args).Pos
		}
		return []any{e, found}
	case "memo.store":
		e := p.Memo.Alloc()
		// Every entry the call protocol stores has a record of the input it examined; the seed of a
		// growth has none that an edit can keep, and stands here for an entry without a record.
		*e = docEntry(MemoEntry{Ok: args[4].(bool), End: int32(args[5].(int64)), silent: args[6].(bool), Growing: true, From: int32(args[1].(int64))}, p.Gen, 0)
		e.SetRecs(p.Memo, engineErrors(args[8]))
		e = p.MemoPut(m.key(args), e)
		m.at[e] = m.key(args).Pos
		return []any{e}
	case "memo.examine":
		e := args[0].(*MemoEntry)
		e.Growing, e.Examined, e.From, e.Positional = false, uint32(args[2].(int64)), int32(m.at[e]), false
		if args[1].(bool) {
			e.From--
		}
		return nil
	case "memo.examined":
		return []any{int64(args[0].(*MemoEntry).Examined)}
	case "memo.before":
		e := args[0].(*MemoEntry)
		return []any{int(e.From) < m.at[e]}
	case "memo.pin":
		args[0].(*MemoEntry).Positional = true
		return nil
	case "memo.splice":
		documentMemo(p.Memo)
		p.Edits = EditMemo(p.Memo, p.Edits, DocEdit{Start: int(args[0].(int64)), End: int(args[1].(int64)), Delta: int(args[2].(int64))})
		p.Gen = uint32(len(p.Edits))
		return nil
	case "memo.ok":
		return []any{args[0].(*MemoEntry).Ok}
	case "memo.end":
		return []any{int64(args[0].(*MemoEntry).End)}
	case "memo.silent":
		return []any{args[0].(*MemoEntry).silent}
	case "seen.first":
		return []any{p.confSeenFirst(int(args[0].(int64)), int(args[1].(int64)))}
	case "budget.charge":
		p.Control.Charge(args[0].(uint64))
		return nil
	case "budget.used":
		return []any{p.Control.Used}
	case "env.lookup":
		return []any{p.VarValue(int(args[0].(int64)))}
	case "env.bind":
		p.Bind(int(args[0].(int64)), args[1])
		return nil
	case "env.scope":
		return []any{p.Env}
	case "env.restore":
		p.Env = args[0].(*Env)
		return nil
	case "env.key":
		m.nextKey--
		m.vals[m.nextKey] = p.keyVals(args[0].(*Rule)).Env
		return []any{m.nextKey}
	}
	panic("engine binding: no operation " + o.Name)
}

// engineErrors returns the errors that an entry of the engine holds for the recovered errors of an
// argument of memo.store: none for nil, one error for the errors that conform.ErrsOp makes, and the
// entry of a handle that rec.since returned.
func engineErrors(arg any) RecEntry {
	switch a := arg.(type) {
	case nil:
		return RecEntry{}
	case *errorList:
		return a.e
	}
	return ErrEntry(&value.SyntaxError{})
}

var (
	engineMemoOps   = []string{"memo.lookup", "memo.store", "memo.ok", "memo.end", "memo.silent", "seen.first"}
	engineBudgetOps = []string{"budget.charge", "budget.used"}
	// engineDocOps are the operations of a Document's memo. With only these, the entries a case
	// examines survive its edits and are found again, as in the suites of the generated runtimes.
	engineDocOps = []string{"memo.lookup", "memo.store", "memo.end", "memo.examine", "memo.examined", "memo.before", "memo.pin", "memo.splice"}
	// engineEnvOps are the operations of the variable environment, with the memo operations that keys
	// of the environment reach.
	engineEnvOps = []string{"env.lookup", "env.bind", "env.scope", "env.restore", "env.key", "memo.lookup", "memo.store"}
	// engineEnvFree are the environment operations that count no compute unit: the key of a call is
	// counted where the call counts it (units.key).
	engineEnvFree = []string{"env.lookup", "env.bind", "env.key"}
	// recoveryOps are the operations of the recovered errors, and recoveryFree those that count no
	// compute unit: the entries a stored result takes are counted where it is stored (rec.entries).
	recoveryOps  = []string{"rec.mark", "rec.push", "rec.truncate", "rec.since", "rec.add", "rec.none", "stream.settleErrors"}
	recoveryFree = []string{"rec.mark", "rec.push", "rec.truncate", "rec.since", "rec.add", "rec.none", "stream.settleErrors"}
)

// exactCharges returns ops, the operations whose charges a suite holds to their declared cost or to
// none, or none in the budget-controls reference build, which charges nothing; its charges still stay
// within the bounds.
func exactCharges(ops []string) []string {
	if !BudgetControlsEnabled {
		return nil
	}
	return ops
}

func engineSuites() []conform.Suite {
	var suites []conform.Suite
	for _, controlled := range []bool{false, true} {
		for _, sparse := range []bool{false, true} {
			ops := append([]string(nil), engineMemoOps...)
			if controlled {
				ops = append(ops, engineBudgetOps...)
			}
			suites = append(suites, conform.Suite{
				Name: fmt.Sprintf("engine (controlled=%v, sparse seen=%v)", controlled, sparse),
				Ops:  ops,
				Free: exactCharges(engineMemoOps),
				New:  func(c ref.Config) conform.Impl { return newEngineMachine(c, controlled, sparse) },
			})
		}
	}
	for _, controlled := range []bool{false, true} {
		ops := slices.Clone(recoveryOps)
		if controlled {
			ops = append(ops, engineBudgetOps...)
		}
		suites = append(suites, conform.Suite{
			Name: fmt.Sprintf("engine recovered errors (controlled=%v)", controlled),
			Ops:  ops,
			Free: exactCharges(recoveryFree),
			New:  func(c ref.Config) conform.Impl { return newEngineMachine(c, controlled, false) },
		})
	}
	for _, controlled := range []bool{false, true} {
		ops := slices.Clone(engineDocOps)
		if controlled {
			ops = append(ops, engineBudgetOps...)
		}
		suites = append(suites, conform.Suite{
			Name:      fmt.Sprintf("engine Document memo (controlled=%v)", controlled),
			Ops:       ops,
			Free:      exactCharges(engineDocOps),
			New:       func(c ref.Config) conform.Impl { return newEngineMachine(c, controlled, false) },
			LazyEdits: true,
		})
		ops = slices.Clone(engineEnvOps)
		if controlled {
			ops = append(ops, engineBudgetOps...)
		}
		suites = append(suites, conform.Suite{
			Name: fmt.Sprintf("engine environment (controlled=%v)", controlled),
			Ops:  ops,
			Free: exactCharges(engineEnvFree),
			New:  func(c ref.Config) conform.Impl { return newEngineMachine(c, controlled, false) },
		})
	}
	return suites
}

// engineConformanceFailures runs the handwritten cases and seeds randomized cases of n calls on s,
// and returns the failures and the number of cases that ran.
func engineConformanceFailures(s conform.Suite, seeds, n int) (fails []error, ran int) {
	run := func(c conform.Case) {
		skipped, err := conform.Run(s, c)
		if !skipped {
			ran++
		}
		if err != nil {
			fails = append(fails, err)
		}
	}
	for _, c := range conform.Cases() {
		run(c)
	}
	for seed := range seeds {
		// One case in four has a limit that the case may reach; the others run to their end.
		var limit uint64
		if seed%4 == 0 {
			limit = uint64(200 + seed)
		}
		rng := rand.New(rand.NewPCG(uint64(seed), 65))
		run(conform.Random(fmt.Sprint("random_", seed), rng, s.Ops, n, ref.Config{Rules: 3 + seed%2*130, Limit: limit, MaxDepth: 4,
			Vars: conform.RandomVars(seed), RuleVars: conform.RandomRuleVars}))
	}
	return fails, ran
}

func TestEngineExecConformance(t *testing.T) {
	seeds := 300
	if testing.Short() {
		seeds = 30
	}
	for _, s := range engineSuites() {
		t.Run(s.Name, func(t *testing.T) {
			fails, ran := engineConformanceFailures(s, seeds, 150)
			if ran < seeds {
				t.Fatalf("only %d cases ran", ran)
			}
			for _, err := range fails {
				t.Error(err)
			}
		})
	}
}

// TestSettlingKeepsASmallScratch measures stream.settleErrors, whose declared cost is the bound of a
// representation: it keeps a scratch of at most streamRecoveryScratchMax slots, cleared so that it
// holds no error, and releases a larger list. Clearing the scratch and releasing a list are no
// events, so it counts nothing either way.
func TestSettlingKeepsASmallScratch(t *testing.T) {
	if !BudgetControlsEnabled {
		t.Skip("the reference build counts nothing")
	}
	for _, slots := range []int{0, streamRecoveryScratchMax, streamRecoveryScratchMax + 1} {
		m := newEngineMachine(ref.Config{}, true, false).(meteredEngine)
		m.p.Recovered = make([]RecEntry, slots)
		for i := range m.p.Recovered {
			m.p.Recovered[i] = ErrEntry(&value.SyntaxError{Pos: i})
		}
		before := m.Used()
		m.p.streamSettleErrors()
		if got := m.Used() - before; got != 0 {
			t.Errorf("settling a list of %d slots counted %d units", slots, got)
		}
		kept := slots <= streamRecoveryScratchMax
		if len(m.p.Recovered) != 0 || kept != (m.p.Recovered != nil) || kept && cap(m.p.Recovered) != slots {
			t.Errorf("settling a list of %d slots left len %d cap %d nil=%v, want the scratch kept=%v", slots,
				len(m.p.Recovered), cap(m.p.Recovered), m.p.Recovered == nil, kept)
			continue
		}
		for i, e := range m.p.Recovered[:cap(m.p.Recovered)] {
			if e != (RecEntry{}) {
				t.Errorf("settling a list of %d slots left slot %d holding an error", slots, i)
			}
		}
	}
}

// TestRecSinceSharesTheListsItTakes holds rec.since to its representation: the errors after a mark
// become one shared list of the entries after it, a list that an earlier call made staying one entry
// of the new list, whatever the number of its errors, so that a list of any length is taken for the
// number of its entries. Taking them counts nothing itself: the call protocol counts the entries
// taken (rec.entries) before it calls rec.since (spec/runtime/parsing.md#compute-units).
func TestRecSinceSharesTheListsItTakes(t *testing.T) {
	if !BudgetControlsEnabled {
		t.Skip("the reference build counts nothing")
	}
	m := newEngineMachine(ref.Config{}, true, false).(meteredEngine)
	for i := range 3 {
		m.p.Recovered = append(m.p.Recovered, ErrEntry(&value.SyntaxError{Pos: i}))
	}
	before := m.Used()
	inner := m.p.RecSince(0)
	if got := m.Used() - before; got != 0 || inner.list == nil || inner.list.n != 3 || len(inner.list.entries) != 3 {
		t.Fatalf("taking 3 errors counted %d units and made %+v", got, inner.list)
	}
	m.p.Recovered = append(m.p.Recovered, ErrEntry(&value.SyntaxError{Pos: 3}))
	before = m.Used()
	outer := m.p.RecSince(0)
	if got := m.Used() - before; got != 0 || outer.list == nil || outer.list.n != 4 || len(outer.list.entries) != 2 || outer.list.entries[0] != inner {
		t.Fatalf("taking a list of 3 errors and one more error counted %d units and made %+v, want the 2 entries", got, outer.list)
	}
}

// TestEngineExecConformanceDetectsBrokenEngine is the negative control: deliberately broken
// variants of the engine's memo operations must fail conformance.
func TestEngineExecConformanceDetectsBrokenEngine(t *testing.T) {
	type broken struct {
		op   string
		call func(m *engineMachine, args []any) []any
		// controlled runs the variant on the engine with charge controls, with the budget operations. A
		// variant sets it when what it breaks is a charge, which only a build with charges can exceed.
		controlled bool
		// document runs the variant on the operations of a Document's memo.
		document bool
		// want is a part of the failure message that names the reason, when the variant has one.
		want string
	}
	variants := map[string]broken{
		// A lookup that forgets the level, as a key without Min would.
		"lookup ignores the level": {op: "memo.lookup", call: func(m *engineMachine, args []any) []any {
			k := m.key(args)
			k.Min = 0
			e, found := m.p.MemoGet(k)
			return []any{e, found}
		}},
		// A store that links a new entry behind the chain instead of replacing the entry under the
		// same key: lookups keep finding the old entry.
		"store appends without replacing": {op: "memo.store", call: func(m *engineMachine, args []any) []any {
			k := m.key(args)
			e := m.p.Memo.Alloc()
			*e = MemoEntry{Ok: args[4].(bool), End: int32(args[5].(int64)), Rule: int32(k.Rule), Min: int32(k.Min)}
			e.SetEnvKey(k.Env)
			t := m.p.Memo
			link := t.need(k.Pos, 0)
			for *link != nil {
				link = &(*link).Next
			}
			*link = e
			return []any{e}
		}},
		// A first-call record that drops the rule (every rule shares one record).
		"seen ignores the rule": {op: "seen.first", call: func(m *engineMachine, args []any) []any {
			return []any{m.p.confSeenFirst(0, int(args[1].(int64)))}
		}},
		// A lookup that charges each entry it passes twice: within the results, beyond the bound.
		"lookup charges twice": {op: "memo.lookup", controlled: true, want: "more than the bound", call: func(m *engineMachine, args []any) []any {
			k := m.key(args)
			if head := m.p.Memo.at(k.Pos - m.p.Memo.Base); head != nil {
				for e := *head; e != nil; e = e.Next {
					m.p.Spend()
					m.p.Spend()
				}
			}
			e, found := m.p.MemoGet(k)
			return []any{e, found}
		}},
		// A lookup that does not apply the pending edits finds an entry where the edit moved it or
		// after the edit invalidated it.
		"lookup skips the edits": {op: "memo.lookup", document: true, call: func(m *engineMachine, args []any) []any {
			e, found := m.p.MemoGet(m.key(args))
			return []any{e, found}
		}},
		// An edit that forgets its log moves the slots, and no entry learns how far.
		"splice keeps no log": {op: "memo.splice", document: true, call: func(m *engineMachine, args []any) []any {
			log := []DocEdit{{Start: int(args[0].(int64)), End: int(args[1].(int64)), Delta: int(args[2].(int64))}}
			documentMemo(m.p.Memo)
			m.p.Memo.Splice(log)
			return nil
		}},
		// A lookup that applies each pending edit twice over: within the results, beyond the bound.
		"lookup charges each edit twice": {op: "memo.lookup", document: true, controlled: true, want: "no event", call: func(m *engineMachine, args []any) []any {
			e, found := m.p.MemoGet(m.key(args))
			if found && e.Vgen() != m.p.Gen {
				for range m.p.Gen - e.Vgen() {
					m.p.Spend()
				}
				if !m.p.AdvanceEntry(e, m.p.Edits[:m.p.Gen]) {
					found = false
				}
			}
			return []any{e, found}
		}},
	}
	for name, b := range variants {
		t.Run(name, func(t *testing.T) {
			if b.controlled && !BudgetControlsEnabled {
				t.Skip("the variant breaks a charge, and the reference build charges nothing, so a charge cannot exceed its bound")
			}
			memoOps := engineMemoOps
			if b.document {
				memoOps = engineDocOps
			}
			s := conform.Suite{Name: "broken: " + name, Ops: memoOps, LazyEdits: b.document, New: func(c ref.Config) conform.Impl {
				if b.controlled {
					return meteredBrokenEngine{brokenEngine{newEngineMachine(c, true, false).(meteredEngine).engineMachine, b.op, b.call}}
				}
				return brokenEngine{newEngineMachine(c, false, false).(*engineMachine), b.op, b.call}
			}}
			if b.controlled {
				s.Ops = append(slices.Clone(memoOps), engineBudgetOps...)
				if b.document {
					// A lookup applies the pending edits as Document work, which counts no unit.
					s.Free = engineDocOps
				}
			}
			fails, _ := engineConformanceFailures(s, 200, 150)
			if len(fails) == 0 {
				t.Fatal("conformance did not detect the broken operation")
			}
			var f *conform.Failure
			if !errors.As(fails[0], &f) {
				t.Fatalf("not a conformance failure: %v", fails[0])
			}
			if !strings.Contains(f.Msg, b.want) {
				t.Fatalf("failed for another reason than %q:\n%v", b.want, fails[0])
			}
		})
	}
}

type brokenEngine struct {
	*engineMachine
	op   string
	call func(m *engineMachine, args []any) []any
}

func (b brokenEngine) Call(o *code.Op, args []any) []any {
	if o.Name == b.op {
		defer interrupt()
		return b.call(b.engineMachine, args)
	}
	return b.engineMachine.Call(o, args)
}

type meteredBrokenEngine struct{ brokenEngine }

func (m meteredBrokenEngine) Used() uint64 { return m.p.Control.Used }

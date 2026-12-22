package print

import (
	"fmt"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/ir/code"
	"syntaxir.dev/sxir/internal/ir/code/exec/library"
	"syntaxir.dev/sxir/internal/ir/code/exec/prim"
	"syntaxir.dev/sxir/internal/middleend/flowplan/plandata"
)

// The sizes by which a generated TypeScript parser counts its call stack (Grammar.levelBytes), as the
// library counts its objects (objectBytes in budget.ts): an object of n slots takes tsObjectHeader bytes
// and tsSlotBytes for each slot.
const (
	tsObjectHeader = 24
	tsSlotBytes    = 8
	// tsFrameSlots are the slots that a function's frame or generator holds besides its parameters and
	// locals: the receiver, the point of resumption and the value in flight.
	tsFrameSlots = 3
	// tsDriverSlot is the entry of a body's generator on the stack of the driver (Parser.drive).
	tsDriverSlot = tsSlotBytes
)

// tsFrameBytes returns what the frame of the function f holds, as a generator holds it when it runs on
// the stack of generators: its parameters, its locals, the variables that its body binds and the slots
// of every frame (tsFrameSlots).
func tsFrameBytes(f *code.Func) uint64 {
	n := len(f.Params) + len(f.Locals) + tsFrameSlots
	code.Walk(f.Body, func(s code.Stmt) {
		if l, ok := s.(*code.Let); ok {
			n += len(l.Names)
		}
	}, nil)
	return uint64(tsObjectHeader + tsSlotBytes*n)
}

// tsProtocolBytes returns the most that the call protocol of the library lib holds on the call stack
// for a call, besides the body of the rule it calls: the longest chain of the library's compositions
// that call one another (the methods of the call, the memoized call, the growth of a leader, the
// wrappers of Document and observed parses, the levels of an Operators Rule, and their resumable
// forms), each with its frame (tsFrameBytes), then the request of the body (Parser.enter or
// Parser.enterLevel, a frame of two parameters) and its entry on the driver's stack. A chain ends where a
// composition runs a body, a line or a level, which the driver runs as a call of its own.
func tsProtocolBytes(lib *library.Library) (uint64, error) {
	frames := map[string]uint64{}
	calls := map[string][]string{}
	for i, s := range tsSpecs {
		f := lib.Funcs[i]
		frames[s.fn] = max(frames[s.fn], tsFrameBytes(f))
		code.Walk(f.Body, nil, func(e code.Expr) {
			if c, ok := e.(*code.Call); ok && c.Fn == nil && !tsLevelCalls[c.Callee] && !tsTypeRecursion[c.Callee] {
				calls[s.fn] = append(calls[s.fn], c.Callee)
			}
		})
	}
	longest := map[string]uint64{}
	open := map[string]bool{}
	var chain func(fn string) (uint64, error)
	chain = func(fn string) (uint64, error) {
		if n, ok := longest[fn]; ok {
			return n, nil
		}
		if open[fn] {
			return 0, fmt.Errorf("internal error: the library compositions call one another on a cycle through %s", fn)
		}
		open[fn] = true
		var most uint64
		for _, c := range calls[fn] {
			if _, ok := frames[c]; !ok {
				// An operation of the target or a function that no request specialized: it holds no frame of
				// the library's call stack.
				continue
			}
			n, err := chain(c)
			if err != nil {
				return 0, err
			}
			most = max(most, n)
		}
		open[fn] = false
		longest[fn] = frames[fn] + most
		return longest[fn], nil
	}
	var most uint64
	for _, s := range tsSpecs {
		n, err := chain(s.fn)
		if err != nil {
			return 0, err
		}
		most = max(most, n)
	}
	const request = tsObjectHeader + tsSlotBytes*(2+tsFrameSlots)
	return most + request + tsDriverSlot, nil
}

// tsBodyBytes returns, for each rule of the table t, the most that its body holds on the call stack: the
// frame of its body function, or for an Operators Rule the largest frame of its skip and its lines, with
// the longest chain of the outlined functions that the function calls.
func tsBodyBytes(t *plandata.Table[code.Exec]) ([]uint64, error) {
	fs := t.Module.Module().Funcs
	memo := make([]uint64, len(fs))
	state := make([]uint8, len(fs))
	var chain func(i int) (uint64, error)
	chain = func(i int) (uint64, error) {
		switch state[i] {
		case 1:
			return 0, fmt.Errorf("internal error: the outlined functions of %s call one another on a cycle", fs[i].Name)
		case 2:
			return memo[i], nil
		}
		state[i] = 1
		var most uint64
		var err error
		code.Walk(fs[i].Body, nil, func(e code.Expr) {
			c, ok := e.(*code.Call)
			if !ok || err != nil || c.Callee != prim.OpCallOutline {
				return
			}
			k, ok := t.Plan.Outlined(c.Imm.(prim.Outline).Call)
			if !ok {
				err = fmt.Errorf("internal error: an outlined call of %s has no function of the plan", fs[i].Name)
				return
			}
			j, ok := t.Index(k)
			if !ok {
				err = fmt.Errorf("internal error: an outlined call of %s has no function of the table", fs[i].Name)
				return
			}
			var n uint64
			if n, err = chain(j); err == nil {
				most = max(most, n)
			}
		})
		if err != nil {
			return 0, err
		}
		state[i] = 2
		memo[i] = tsFrameBytes(fs[i]) + most
		return memo[i], nil
	}
	out := make([]uint64, len(t.IR.M.Rules))
	if t.Plan == nil {
		return out, nil
	}
	for _, s := range t.Plan.Funcs {
		switch s.Key.Use {
		case plandata.RuleBody, plandata.OperatorsSkip, plandata.OperatorsLine:
		default:
			continue
		}
		j, ok := t.Index(s.Key)
		if !ok {
			continue // a function that the lowering left out runs nothing
		}
		n, err := chain(j)
		if err != nil {
			return nil, err
		}
		out[s.Key.Rule] = max(out[s.Key.Rule], n)
	}
	return out, nil
}

// levelBytes returns the bytes of a level of the call stack of the parser p, which the grammar of the
// parser carries (Grammar.levelBytes): over the tables of p, the most that the calls of a level hold
// (common.LevelBytes), each call the call protocol of the library (tsProtocolBytes) and the body of the
// rule it calls (tsBodyBytes). A plain call, which holds the body alone, counts as much: the count is a
// bound of the call stack, the same whether the calls run on the JavaScript stack or on the stack of
// generators.
func levelBytes(p *Parser, tsg *Generator) (uint64, error) {
	if tsg.tables.Library == nil {
		return 0, fmt.Errorf("internal error: the tables of the TypeScript parser have no library")
	}
	protocol, err := tsProtocolBytes(tsg.tables.Library)
	if err != nil {
		return 0, err
	}
	var most uint64
	for _, tt := range p.tables() {
		t := tsg.tables.Table(tt.table)
		bodies, err := tsBodyBytes(t)
		if err != nil {
			return 0, err
		}
		n, err := common.LevelBytes(t.IR.M, func(i int) uint64 { return protocol + bodies[i] })
		if err != nil {
			return 0, err
		}
		most = max(most, n)
	}
	return most, nil
}

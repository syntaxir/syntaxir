package print

import (
	"syntaxir.dev/sxir/internal/ir/code"
	"syntaxir.dev/sxir/internal/ir/code/exec/prim"
)

// A sequence gathers the values of its elements in a list (newVals, then one append for each element)
// that the branch node of the sequence takes. Where the list has a known number of elements, the
// printer builds it once, as an array literal of the appended values where the node is made: a list
// built by pushes onto an empty array takes the backing store that the JavaScript engine allocates on
// the first push (17 elements in V8), while the literal holds exactly its elements, which is the size
// the memory count charges (arrayBytes).
//
// exactLists returns, for each local of f whose list can be built so, the locals it appends in order.
// A list qualifies when, in the statements of one block, it is assigned an empty list, then appended
// one value at a time (not the children of a node), each a local that no statement assigns again
// before the node is made, and then read by exactly one branch node, made by a statement of the same
// block; nothing else names it. A failure between the appends leaves the block before the node, so
// the literal is built only from values that were all appended.
func exactLists(f *code.Func) map[string][]string {
	mentions := map[string]int{}
	code.Walk(f.Body, nil, func(e code.Expr) {
		if l, ok := e.(*code.Local); ok {
			mentions[l.Name]++
		}
	})
	assigned := map[string]int{}
	code.Walk(f.Body, func(s code.Stmt) {
		for _, set := range setsOf(s) {
			for _, d := range set.Dst {
				if !d.Reg && d.Name != "" {
					assigned[d.Name]++
				}
			}
		}
	}, nil)
	blocks := []*code.Block{f.Body}
	code.Walk(f.Body, func(s code.Stmt) {
		switch s := s.(type) {
		case *code.Block:
			blocks = append(blocks, s)
		case *code.Loop:
			blocks = append(blocks, s.Body)
		case *code.If:
			blocks = append(blocks, s.Then, s.Else)
		case *code.Protect:
			blocks = append(blocks, s.Body, s.Finally)
		}
	}, nil)
	out := map[string][]string{}
	for _, b := range blocks {
		if b == nil {
			continue
		}
		for i, s := range b.Stmts {
			if name, ok := newValsSet(s); ok {
				if vals, ok := exactList(b.Stmts[i+1:], name, mentions[name], assigned[name]); ok {
					out[name] = vals
				}
			}
		}
	}
	return out
}

// setsOf returns the assignments that the statement s makes itself, not those of the statements it holds.
func setsOf(s code.Stmt) []*code.Set {
	switch s := s.(type) {
	case *code.Set:
		return []*code.Set{s}
	case *code.Loop:
		var out []*code.Set
		for _, x := range []*code.Set{s.Init, s.Post} {
			if x != nil {
				out = append(out, x)
			}
		}
		return out
	case *code.If:
		if s.Init != nil {
			return []*code.Set{s.Init}
		}
	}
	return nil
}

// newValsSet reports the local that the statement s assigns an empty list of values, if it does.
func newValsSet(s code.Stmt) (string, bool) {
	set, ok := s.(*code.Set)
	if !ok || len(set.Dst) != 1 || set.Dst[0].Reg || len(set.Values) != 1 {
		return "", false
	}
	c, ok := set.Values[0].(*code.Call)
	if !ok || c.Callee != prim.OpNewVals {
		return "", false
	}
	return set.Dst[0].Name, true
}

// appendSet reports the local that the statement s appends to list, if it appends one value to it.
func appendSet(s code.Stmt, list string) (string, bool) {
	set, ok := s.(*code.Set)
	if !ok || len(set.Dst) != 1 || set.Dst[0].Reg || set.Dst[0].Name != list || len(set.Values) != 1 {
		return "", false
	}
	c, ok := set.Values[0].(*code.Call)
	if !ok || c.Callee != prim.OpAppend || bool(c.Imm.(prim.Spread)) || len(c.Args) != 2 {
		return "", false
	}
	if l, ok := c.Args[0].(*code.Local); !ok || l.Name != list {
		return "", false
	}
	v, ok := c.Args[1].(*code.Local)
	if !ok || v.Name == list {
		return "", false
	}
	return v.Name, true
}

// exactList reports the locals appended to list by the statements rest, which follow its empty list,
// if the list qualifies (exactLists); mentions and assigned count the reads and the assignments of
// list in the whole function.
func exactList(rest []code.Stmt, list string, mentions, assigned int) ([]string, bool) {
	var vals []string
	for _, s := range rest {
		if v, ok := appendSet(s, list); ok {
			vals = append(vals, v)
			continue
		}
		reads := 0
		code.Walk(&code.Block{Stmts: []code.Stmt{s}}, nil, func(e code.Expr) {
			if l, ok := e.(*code.Local); ok && l.Name == list {
				reads++
			}
		})
		if reads == 0 {
			if assignsAny(s, append(vals, list)) {
				return nil, false
			}
			continue
		}
		// The statement that reads the list must be the only other one that names it, and read it as
		// the children of one branch node.
		if reads != 1 || !branchKids(s, list) || assignsAny(s, vals) || mentions != len(vals)+1 || assigned != 1+len(vals) {
			return nil, false
		}
		return vals, true
	}
	return nil, false
}

// assignsAny reports whether the statement s, or one it holds, assigns one of the locals names.
func assignsAny(s code.Stmt, names []string) bool {
	found := false
	code.Walk(&code.Block{Stmts: []code.Stmt{s}}, func(x code.Stmt) {
		for _, set := range setsOf(x) {
			for _, d := range set.Dst {
				for _, n := range names {
					if !d.Reg && d.Name == n {
						found = true
					}
				}
			}
		}
	}, nil)
	return found
}

// branchKids reports whether the statement s reads list as the children of a branch node.
func branchKids(s code.Stmt, list string) bool {
	found := false
	code.Walk(&code.Block{Stmts: []code.Stmt{s}}, nil, func(e code.Expr) {
		if c, ok := e.(*code.Call); ok && c.Callee == prim.OpNewBranchNode && len(c.Args) == 2 {
			if l, ok := c.Args[1].(*code.Local); ok && l.Name == list {
				found = true
			}
		}
	})
	return found
}

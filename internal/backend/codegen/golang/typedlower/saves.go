package typedlower

import (
	"slices"

	"syntaxir.dev/sxir/internal/ir/code"
	"syntaxir.dev/sxir/internal/ir/code/exec/prim"
)

// unsetSaves rewrites the saves in f of locals that cannot be assigned yet, and their restores, as
// assignments of null. A body saves a capture before an alternative that may assign it and restores it
// where the alternative fails; the save that runs before any assignment of the capture, outside every
// loop, reads null, and so does every read of a local that only such saves assign. Without the rewrite,
// the save and the restore are reads and assignments of a value that no static type has, which keep the
// capture in the value of the runtime. The function's values do not change.
func unsetSaves(f *code.Func) {
	value := map[string]bool{}
	for _, p := range f.Locals {
		if p.Type == code.THandle(prim.TValue) {
			value[p.Name] = true
		}
	}
	protected := false
	code.Walk(f.Body, func(s code.Stmt) {
		_, ok := s.(*code.Protect)
		protected = protected || ok
	}, nil)
	if protected {
		return
	}
	// saves holds the saves that read null, by the local they assign; assigned holds the locals that a
	// statement before the current one assigns, in the order of the body.
	saves := map[string][]*code.Set{}
	assigned := map[string]bool{}
	set := func(s *code.Set, loops int) {
		if s == nil {
			return
		}
		if loops == 0 && len(s.Dst) == 1 && len(s.Values) == 1 && !s.Dst[0].Reg && value[s.Dst[0].Name] {
			if x, ok := s.Values[0].(*code.Local); ok && value[x.Name] && !assigned[x.Name] {
				saves[s.Dst[0].Name] = append(saves[s.Dst[0].Name], s)
			}
		}
		for _, d := range s.Dst {
			if !d.Reg {
				assigned[d.Name] = true
			}
		}
	}
	var block func(b *code.Block, loops int)
	block = func(b *code.Block, loops int) {
		if b == nil {
			return
		}
		for _, st := range b.Stmts {
			switch st := st.(type) {
			case *code.Set:
				set(st, loops)
			case *code.Let:
				for _, n := range st.Names {
					assigned[n] = true
				}
			case *code.Block:
				block(st, loops)
			case *code.If:
				set(st.Init, loops)
				block(st.Then, loops)
				block(st.Else, loops)
			case *code.Loop:
				set(st.Init, loops)
				set(st.Post, loops+1)
				block(st.Body, loops+1)
			}
		}
	}
	block(f.Body, 0)
	if len(saves) == 0 {
		return
	}
	// A local that something other than its saves assigns, or that an expression reads in a place other than
	// the whole value of an assignment, keeps its saves.
	copies := map[string][]*code.Set{}
	other := map[string]bool{}
	code.Walk(f.Body, func(s code.Stmt) {
		switch s := s.(type) {
		case *code.Set:
			for _, d := range s.Dst {
				if !d.Reg && saves[d.Name] != nil && !slices.Contains(saves[d.Name], s) {
					other[d.Name] = true
				}
			}
			if len(s.Values) == len(s.Dst) {
				for _, v := range s.Values {
					if x, ok := v.(*code.Local); ok && saves[x.Name] != nil {
						copies[x.Name] = append(copies[x.Name], s)
					}
				}
			}
		case *code.Let:
			for _, n := range s.Names {
				other[n] = true
			}
		}
	}, nil)
	reads := map[string]int{}
	code.Walk(f.Body, nil, func(e code.Expr) {
		if x, ok := e.(*code.Local); ok && saves[x.Name] != nil {
			reads[x.Name]++
		}
	})
	null := func() code.Expr { return code.Null(code.THandle(prim.TValue)) }
	for name, ss := range saves {
		if other[name] || reads[name] != len(copies[name]) {
			continue
		}
		for _, s := range ss {
			s.Values[0] = null()
		}
		for _, s := range copies[name] {
			for i, v := range s.Values {
				if isLocal(v, name) {
					s.Values[i] = null()
				}
			}
		}
	}
}

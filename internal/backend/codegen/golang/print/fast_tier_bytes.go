package print

import (
	"syntaxir.dev/sxir/internal/ir/code"
	"syntaxir.dev/sxir/internal/ir/code/exec/prim"
	"syntaxir.dev/sxir/pkg/grammar/ast"
)

// Characters that the fast tier reads as bytes.
//
// The read of a character decodes it: it gives the character, its size and whether there is one. A test
// against a class whose members are all ASCII needs none of that. A byte below 0x80 is a character of one
// byte. A byte from 0x80 up begins a longer character or is invalid, and the character that the decoder gives
// for it (U+FFFD for an invalid one) is never ASCII, so it is no member. The end of the input is none either.
// So the test compares the byte itself, and its outcome is the outcome of the test of the character. Where it
// matched, the character is one byte long and one unit wide in both position units, so the advance adds 1 to
// the position and to the counter.
//
// The read is left out only where nothing else reads what it assigns (byteReads), and it has no other
// effect: the fast tier serves only a string that is read in place and not tracked, and the host position
// that the read stores is stored again before every call that reads it.

// byteRead is a read of a character that the tests of a class follow: the statement that assigns the
// character ch, its size and whether there is one, some, the statement that tests it, and the one that
// advances over it, if there is one.
type byteRead struct {
	ch, size, some string
	test           *code.If
	in             *code.Call // the call that tests the character, inClass or guardFails
	advance        *code.Do
}

// asciiMembers reports whether all members of the class e are ASCII characters.
func asciiMembers(e *ast.CharClass) bool {
	_, wide := classBits(e)
	return len(wide) == 0 && (!e.Negated || !fastLowerings["byteMembers"])
}

// byteReads rewrites the function f to compare bytes where it tests a character against a class whose members
// are all ASCII. It returns the calls that the printer answers with the byte (fastPrinter.byteTest) and the
// reads that it prints without decoding (fastPrinter.byteRead).
//
// A test right after the read, which leaves the statement list where it fails, needs no read at all if every
// other use of the locals of the read comes right after an assignment of its own, another read or the outcome
// of a call or a literal: then what the read assigns reaches no use but the test and the advance. A read that several tests share, as the guards of a choice do, stays, but gives the byte
// for the character if it is the only assignment of its locals and only such tests use the character.
func (g *Generator) byteReads(f *code.Func) map[*code.Call]bool {
	bytes := map[*code.Call]bool{}
	members := func(c *code.Call) bool {
		id, ok := c.Imm.(prim.ClassID)
		if c.Callee == prim.OpGuardFails {
			id, ok = c.Imm.(prim.Guard).Class, true
		}
		return ok && asciiMembers(grammarClass(g.Tables().Class(id)))
	}
	uses := map[string]int{} // the uses of each local
	sets := map[string]int{} // the assignments of each local
	code.Walk(f.Body, func(st code.Stmt) {
		if s, ok := st.(*code.Set); ok {
			for _, d := range s.Dst {
				if !d.Reg {
					sets[d.Name]++
				}
			}
		}
	}, func(e code.Expr) {
		if l, ok := e.(*code.Local); ok {
			uses[l.Name]++
		}
	})
	reads := map[*code.Set]*byteRead{}
	code.EachList(f.Body, func(list []code.Stmt) []code.Stmt {
		for i := range list {
			testedAfter(list[i:], func(name string) { uses[name]-- })
			if s, r := readAt(list[i:]); r != nil {
				reads[s] = r
				uses[r.ch]--
				uses[r.some]--
				if r.advance != nil {
					uses[r.size]--
				}
			}
		}
		return list
	})
	code.EachList(f.Body, func(list []code.Stmt) []code.Stmt {
		var out []code.Stmt
		for _, st := range list {
			s, ok := st.(*code.Set)
			r := reads[s]
			if !ok || r == nil || !members(r.in) || uses[r.ch] != 0 || uses[r.some] != 0 || r.size != "" && uses[r.size] != 0 {
				out = append(out, st)
				continue
			}
			bytes[r.in] = true
			for i := range r.in.Args {
				r.in.Args[i] = code.Int(0)
			}
			if r.in.Callee == prim.OpInClass {
				r.test.Cond = code.Not(r.in)
			}
			if r.advance != nil {
				r.advance.Call.Args[0] = code.Int(1)
			}
		}
		return out
	})
	sharedReads(f, members, sets, bytes)
	return bytes
}

// sharedReads adds to bytes the reads of f that are the only assignment of their locals, whose character is
// only used by guards of classes with ASCII members (members), and whose size only by the advances right after
// such guards. A guard asks first whether there is a character, so what the read assigns to the character at the
// end of the input is never used, and after a guard that holds the size is 1.
func sharedReads(f *code.Func, members func(*code.Call) bool, sets map[string]int, bytes map[*code.Call]bool) {
	type locals struct{ ch, some string }
	uses, tests, sizes := map[string]int{}, map[locals]int{}, map[string]int{}
	code.Walk(f.Body, nil, func(e code.Expr) {
		if l, ok := e.(*code.Local); ok {
			uses[l.Name]++
		}
	})
	advances := map[locals][]*byteRead{}
	code.EachList(f.Body, func(list []code.Stmt) []code.Stmt {
		for i := range list {
			c := guardOf(list[i])
			if c == nil || bytes[c] || !members(c) {
				continue
			}
			ch, ok := c.Args[0].(*code.Local)
			some, ok2 := c.Args[1].(*code.Local)
			if !ok || !ok2 {
				continue
			}
			k := locals{ch.Name, some.Name}
			tests[k]++
			r := &byteRead{ch: k.ch, some: k.some}
			if next := following(list[i+1:]); len(next) > 0 && doOf(next[0], prim.OpAdvance, "") {
				r.advance = next[0].(*code.Do)
				if l, ok := r.advance.Call.Args[0].(*code.Local); ok {
					r.size = l.Name
					sizes[l.Name]++
					advances[k] = append(advances[k], r)
				}
			}
		}
		return list
	})
	code.Walk(f.Body, func(st code.Stmt) {
		s, ok := st.(*code.Set)
		if !ok {
			return
		}
		c, r := peekOf(s)
		if r == nil || r.ch == "" || r.some == "" || sets[r.ch] != 1 || sets[r.some] != 1 || uses[r.ch] != tests[locals{r.ch, r.some}] {
			return
		}
		if r.size != "" && (sets[r.size] != 1 || uses[r.size] != sizes[r.size]) {
			return
		}
		bytes[c] = true
		for _, a := range advances[locals{r.ch, r.some}] {
			if a.size == r.size {
				a.advance.Call.Args[0] = code.Int(1)
			}
		}
	}, nil)
}

// guardOf returns the call of guardFails that the statement st tests, if it leaves the statement list where the
// guard fails.
func guardOf(st code.Stmt) *code.Call {
	s, ok := st.(*code.If)
	if !ok || s.Init != nil || s.Else != nil || !leaves(s.Then) {
		return nil
	}
	if c, ok := s.Cond.(*code.Call); ok && c.Callee == prim.OpGuardFails {
		return c
	}
	return nil
}

// peekOf returns the call of the read s and the locals that it assigns, or nil if s is no read of a character.
func peekOf(s *code.Set) (*code.Call, *byteRead) {
	if len(s.Values) != 1 || len(s.Dst) != 3 || s.Dst[0].Reg || s.Dst[1].Reg || s.Dst[2].Reg {
		return nil, nil
	}
	c, ok := s.Values[0].(*code.Call)
	if !ok || c.Callee != prim.OpPeek {
		return nil, nil
	}
	return c, &byteRead{ch: s.Dst[0].Name, size: s.Dst[1].Name, some: s.Dst[2].Name}
}

// readAt returns the read of a character at the start of list and its test and advance, or nil if the
// statements after the read are not a test that leaves the list where the character is no member and, where the
// size is used, the advance over the character.
func readAt(list []code.Stmt) (*code.Set, *byteRead) {
	s, ok := list[0].(*code.Set)
	if !ok {
		return nil, nil
	}
	_, r := peekOf(s)
	if r == nil {
		return nil, nil
	}
	next := following(list[1:])
	if len(next) == 0 {
		return nil, nil
	}
	if r.test, ok = next[0].(*code.If); !ok || r.test.Init != nil || r.test.Else != nil || !leaves(r.test.Then) {
		return nil, nil
	}
	switch x := r.test.Cond.(type) {
	case *code.Binary:
		if x.Op != "||" || !isLocal(negated(x.X), r.some) {
			return nil, nil
		}
		if r.in, ok = negated(x.Y).(*code.Call); !ok || r.in.Callee != prim.OpInClass || !isLocal(r.in.Args[0], r.ch) {
			return nil, nil
		}
	case *code.Call:
		if x.Callee != prim.OpGuardFails || !isLocal(x.Args[0], r.ch) || !isLocal(x.Args[1], r.some) {
			return nil, nil
		}
		r.in = x
	default:
		return nil, nil
	}
	if next = following(next[1:]); len(next) > 0 && r.size != "" && doOf(next[0], prim.OpAdvance, r.size) {
		r.advance = next[0].(*code.Do)
	}
	return s, r
}

// following returns list from the statement that runs first on: a block at the start of the list is entered.
func following(list []code.Stmt) []code.Stmt {
	for len(list) > 0 {
		b, ok := list[0].(*code.Block)
		if !ok {
			break
		}
		list = b.Stmts
	}
	return list
}

// testedAfter calls fn with the local of each use in the condition of an If that an assignment of the local
// runs right before: the Init of the If, or the statement before it, where list starts. That is how the
// outcome of a call or of a literal is tested.
func testedAfter(list []code.Stmt, fn func(name string)) {
	var set *code.Set
	test, ok := list[0].(*code.If)
	if ok {
		set = test.Init
	} else if s, isSet := list[0].(*code.Set); isSet && len(list) > 1 {
		if c, _ := peekOf(s); c != nil {
			return // readAt
		}
		set = s
		if test, ok = list[1].(*code.If); ok && test.Init != nil {
			return
		}
	}
	if !ok || set == nil {
		return
	}
	assigned := map[string]bool{}
	for _, d := range set.Dst {
		if !d.Reg {
			assigned[d.Name] = true
		}
	}
	code.Walk(&code.Block{Stmts: []code.Stmt{&code.Assert{Cond: test.Cond}}}, nil, func(e code.Expr) {
		if l, ok := e.(*code.Local); ok && assigned[l.Name] {
			fn(l.Name)
		}
	})
}

// leaves reports whether the block b ends with a jump.
func leaves(b *code.Block) bool {
	if len(b.Stmts) == 0 {
		return false
	}
	switch b.Stmts[len(b.Stmts)-1].(type) {
	case *code.Break, *code.Continue, *code.Exit, *code.Return:
		return true
	}
	return false
}

// byteFails returns the condition under which the byte at the position begins no member of the class id, whose
// members are all ASCII.
func (fp *fastPrinter) byteFails(id prim.ClassID) string {
	return "pos >= len(src) || " + chIdent.ReplaceAllString(classReject(grammarClass(fp.exact.class(id))), "src[pos]")
}

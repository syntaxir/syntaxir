package state

import (
	"unsafe"

	"syntaxir.dev/sxir/internal/runtime/nodes"
	valueimpl "syntaxir.dev/sxir/pkg/runtime/value/impl"
)

// actionRegs holds the registers of the action programs that a parser evaluates, in four files (see
// ActionProgram). An evaluation takes its registers above the current tops and gives them back when
// it returns. peaks are the most registers of each file taken at once, by which the memory count
// holds the files, a working stack (bytes).
type actionRegs struct {
	a     []any
	n     []int
	s     [][]*valueimpl.Node
	t     []string
	peaks actionPeaks
	// lists holds, for a register of s that is empty, the list whose elements it stands for and that is read in place,
	// because having them as a slice would copy them (valFlat). It is empty until an evaluation reads such a list.
	// The instructions look here only where they find an empty register, or an index beyond its elements: a program
	// over lists that nothing shares pays nothing for them.
	lists []sharedList
	one   [1]*valueimpl.Node // the last element read of such a list (sharedOne)
}

// sharedList is a list that a register stands for, with the reader of the loop over the register: a loop reads the
// elements in order, so it takes amortized constant time for each.
type sharedList struct {
	n *valueimpl.Node
	r elemReader
}

// setList makes n, or no list if nil, the list of the register i of the evaluation whose registers are s.
func (r *actionRegs) setList(s [][]*valueimpl.Node, i int32, n *valueimpl.Node) {
	k := len(r.s) - len(s) + int(i)
	if k >= len(r.lists) {
		if n == nil {
			return
		}
		r.lists = append(r.lists, make([]sharedList, k+1-len(r.lists))...)
	}
	if n == nil {
		r.lists[k] = sharedList{}
		return
	}
	r.lists[k] = sharedList{n: n, r: readerOf(n)}
}

// moveList makes the list of the register from, or no list, that of the register to.
func (r *actionRegs) moveList(s [][]*valueimpl.Node, to, from int32) {
	r.setList(s, to, r.list(s, from))
}

// list returns the list of the register i of the evaluation whose registers are s, or nil.
func (r *actionRegs) list(s [][]*valueimpl.Node, i int32) *valueimpl.Node {
	if k := len(r.s) - len(s) + int(i); k < len(r.lists) {
		return r.lists[k].n
	}
	return nil
}

// reader returns the reader of the list of the register i of s, which has one.
func (r *actionRegs) reader(s [][]*valueimpl.Node, i int32) *elemReader {
	return &r.lists[len(r.s)-len(s)+int(i)].r
}

// seqLen returns the number of elements of the register i of s.
func (r *actionRegs) seqLen(s [][]*valueimpl.Node, i int32) int {
	if k := len(s[i]); k != 0 {
		return k
	}
	if x := r.list(s, i); x != nil {
		return nodeCount(x)
	}
	return 0
}

// seqAll returns the elements of the register i of s, for a reader of all of them.
func (p *Parser) seqAll(s [][]*valueimpl.Node, i int32) []*valueimpl.Node {
	if len(s[i]) == 0 {
		if x := p.actionExprs.list(s, i); x != nil {
			return p.nodeElems(x)
		}
	}
	return s[i]
}

// emptyItems ends TItems for a value x of which valFlat returned no elements, and flat: a list that is shared is read in
// place, since a loop over its elements may end at any of them and many loops may read one list; any other value has
// no elements or fails.
func (p *Parser) emptyItems(s [][]*valueimpl.Node, i int32, fn string, x any, flat bool) error {
	n, _ := x.(*valueimpl.Node)
	if flat || n == nil {
		n = nil
	}
	p.actionExprs.setList(s, i, n)
	if flat || n != nil {
		return nil
	}
	_, err := p.actionItems(fn, x)
	return err
}

// sharedItemAt is TItemAt for the index i, which is beyond the elements of the register r of s: that of an element of
// the list that r stands for, or an index that no compiler makes.
func (p *Parser) sharedItemAt(s [][]*valueimpl.Node, r int32, i int, right bool, pc int) any {
	x := p.actionExprs.list(s, r)
	if len(s[r]) != 0 || x == nil || uint(i) >= uint(nodeCount(x)) {
		p.Fail("invalid bytecode: ITEMAT at %d: index %d of %d elements", pc, i, p.actionExprs.seqLen(s, r))
	}
	if right {
		i = nodeCount(x) - 1 - i
	}
	return nodes.UnboxNode(p.readElem(p.actionExprs.reader(s, r), i))
}

// sharedOne returns element i of the list that the empty register r of s stands for, as the one element of a slice,
// which the next call overwrites.
func (p *Parser) sharedOne(s [][]*valueimpl.Node, r int32, i int) []*valueimpl.Node {
	one := &p.actionExprs.one
	one[0] = p.readElem(p.actionExprs.reader(s, r), i)
	return one[:]
}

// actionPeaks are the high-water marks of the files of actionRegs.
type actionPeaks struct{ a, n, s, t, lists int }

// bytes returns the bytes of the most registers of each file taken at once.
func (r *actionRegs) bytes() uint64 {
	k := &r.peaks
	return notePeak(&k.a, r.a)*anyBytes + notePeak(&k.n, r.n)*intBytes +
		notePeak(&k.s, r.s)*uint64(unsafe.Sizeof([]*valueimpl.Node(nil))) + notePeak(&k.t, r.t)*uint64(unsafe.Sizeof("")) +
		notePeak(&k.lists, r.lists)*uint64(unsafe.Sizeof(sharedList{}))
}

// growRegs extends s by n registers. The registers above the tops are zero: Eval clears what it
// used before it gives them back.
func growRegs[T any](s []T, n int32) []T {
	l := len(s) + int(n)
	if l > cap(s) {
		s = append(s[:cap(s)], make([]T, l-cap(s))...)
	}
	return s[:l]
}

// Eval evaluates the action expression in the context c and returns its value, or the failure of the action expression. It
// is the action expression's Evaluator.
func (t *ActionProgram) Eval(c *EvalCtx) (any, error) {
	p := c.P
	r := &p.actionExprs
	ab, nb, sb, tb := len(r.a), len(r.n), len(r.s), len(r.t)
	r.a, r.n, r.s, r.t = growRegs(r.a, t.NA), growRegs(r.n, t.NN), growRegs(r.s, t.NS), growRegs(r.t, t.NT)
	a, n, s, ts := r.a[ab:], r.n[nb:], r.s[sb:], r.t[tb:]
	v, err := t.run(c, a, n, s, ts)
	clear(a)
	clear(s)
	clear(ts)
	k := &r.peaks
	if len(r.lists) > sb {
		clear(r.lists[sb:])
		r.one[0] = nil
		r.lists = cutStack(&k.lists, r.lists, sb)
	}
	r.a, r.n, r.s, r.t = cutStack(&k.a, r.a, ab), cutStack(&k.n, r.n, nb), cutStack(&k.s, r.s, sb), cutStack(&k.t, r.t, tb)
	return v, err
}

// capturedSlot reports whether t only returns the capture in a slot of the frame, with its box
// opened (TCap, then TRet of its register), and returns the slot. Such a program counts nothing,
// makes nothing and cannot fail.
func (t *ActionProgram) capturedSlot() (int32, bool) {
	if len(t.Code) != 2 {
		return 0, false
	}
	c, r := t.Code[0], t.Code[1]
	if c.Op != TCap || r.Op != TRet || r.A != c.Dst || c.A < 0 {
		return 0, false
	}
	return c.A, true
}

func b2i(b bool) int {
	if b {
		return 1
	}
	return 0
}

func (t *ActionProgram) run(c *EvalCtx, a []any, n []int, s [][]*valueimpl.Node, ts []string) (any, error) {
	p := c.P
	code := t.Code
	var err error
	for pc := 0; ; pc++ {
		in := &code[pc]
		switch in.Op {
		case TNop:
		case TConst:
			a[in.Dst] = t.Consts[in.A]
		case TIntK:
			n[in.Dst] = int(in.A)
		case TMoveA:
			a[in.Dst] = a[in.A]
		case TMoveN:
			n[in.Dst] = n[in.A]
		case TMoveS:
			if s[in.Dst] = s[in.A]; len(s[in.A]) == 0 {
				p.actionExprs.moveList(s, in.Dst, in.A)
			}
		case TMoveT:
			ts[in.Dst] = ts[in.A]
		case TCap:
			a[in.Dst] = nodes.UnboxNode(c.Frame.Vals[in.A])
		case TLocal:
			v, ok := c.local(t.Names[in.A])
			if !ok {
				return nil, p.ActionError("undefined capture $", t.Names[in.A])
			}
			a[in.Dst] = v
		case TVar:
			a[in.Dst] = p.VarValue(int(in.A))
		case TUnbox:
			a[in.Dst] = unboxed(a[in.A])
		case TFromB:
			a[in.Dst] = n[in.A] != 0
		case TFromT:
			a[in.Dst] = ts[in.A]
		case TNot:
			n[in.Dst] = 1 - n[in.A]
		case TLt:
			n[in.Dst] = b2i(n[in.A] < n[in.B])
		case TAdd:
			n[in.Dst] = n[in.A] + n[in.B]
		case TEqN:
			n[in.Dst] = b2i(n[in.A] == n[in.B])
		case TIsNil:
			n[in.Dst] = b2i(a[in.A] == nil)
		case TMember:
			m := &t.Members[in.B]
			if a[in.Dst], err = p.actionMember(c, m.Kind, a[in.A], m.Name, m.Field); err != nil {
				return nil, err
			}
		case TUnary:
			if a[in.Dst], err = p.actionUnary(int(in.B), a[in.A]); err != nil {
				return nil, err
			}
		case TBinary:
			if a[in.Dst], err = p.actionBinary(int(in.C), a[in.A], a[in.B]); err != nil {
				return nil, err
			}
		case TLogic:
			var b bool
			if b, err = p.actionLogic(int(in.B), a[in.A]); err != nil {
				return nil, err
			}
			n[in.Dst] = b2i(b)
		case TText:
			if ts[in.Dst], err = p.actionText(a[in.A]); err != nil {
				return nil, err
			}
		case TTextEq:
			n[in.Dst] = b2i(p.TextEqual(ts[in.A], ts[in.B]))
		case TLength:
			if a[in.Dst], err = p.actionLength(a[in.A]); err != nil {
				return nil, err
			}
		case TConvert:
			if a[in.Dst], err = p.actionConvert(t.NodeTypes[in.B], a[in.A]); err != nil {
				return nil, err
			}
		case TConforms:
			n[in.Dst] = b2i(p.actionConforms(t.Casts[in.B].Type, a[in.A]))
		case TCastErr:
			ct := &t.Casts[in.B]
			a[in.Dst] = p.CastError(a[in.A], ct.Type, c.Start, ct.Line, ct.Col)
		case TKids:
			n[in.Dst] = len(p.KidStack)
		case TPush:
			if err = p.actionPush(c, t.Names[in.B], a[in.A]); err != nil {
				return nil, err
			}
		case TPushAll:
			if err = p.actionPushItems(c, n[in.C], t.Names[in.B], a[in.A]); err != nil {
				return nil, err
			}
		case TAbove:
			if s[in.Dst] = p.ElemsAbove(n[in.A]); len(s[in.Dst]) == 0 {
				p.actionExprs.setList(s, in.Dst, nil)
			}
		case THull:
			p.countUnits(p.actionExprs.seqLen(s, in.A))
			a[in.Dst] = p.actionHull(c, in.B != 0, p.seqAll(s, in.A))
		case TItems:
			items, flat := valFlat(a[in.A])
			if s[in.Dst] = items; len(items) == 0 {
				if err = p.emptyItems(s, in.Dst, t.Names[in.B], a[in.A], flat); err != nil {
					return nil, err
				}
			}
		case TItemAt:
			// The loader cannot prove the index (it is not a loop index in general), so the module may hold a
			// wrong one, and the parse ends with the error of invalid bytecode. The check is here and not in
			// actionItemAt, which the generated parsers also use, from code that the compiler made.
			if i := n[in.B]; uint(i) >= uint(len(s[in.A])) {
				a[in.Dst] = p.sharedItemAt(s, in.A, i, in.C != 0, pc)
				continue
			}
			a[in.Dst] = p.actionItemAt(s[in.A], n[in.B], in.C != 0)
		case TSeqLen:
			n[in.Dst] = p.actionExprs.seqLen(s, in.A)
		case TStep:
			p.Spend()
		case TKeep:
			items, i := s[in.A], n[in.B]
			if uint(i) >= uint(len(items)) {
				items, i = p.sharedOne(s, in.A, i), 0
			}
			p.KidStack = append(p.KidStack, items[i])
		case TFilter:
			var b bool
			if b, err = p.actionFilterKeep(a[in.A]); err != nil {
				return nil, err
			}
			n[in.Dst] = b2i(b)
		case TCopy:
			// The elements that map visits and those of the list that it builds.
			p.countUnits(2 * p.actionExprs.seqLen(s, in.A))
			if x := p.actionExprs.list(s, in.A); x != nil && len(s[in.A]) == 0 {
				a[in.Dst] = c.newListOf(x)
				continue
			}
			a[in.Dst] = c.NewList(s[in.A])
		case TStruct:
			st := &t.Structs[in.A]
			a[in.Dst] = p.NewStruct(st.Kind, st.Fields)
		case TSetField:
			p.SetValueField(a[in.A].(*valueimpl.Node), t.Names[in.C], a[in.B])
		case TField:
			x := a[in.A].(*valueimpl.Node)
			p.SetValueField(x, t.Names[in.C], a[in.B])
			n[in.Dst] = b2i(p.actionCover(x, a[in.B], n[in.Dst] != 0))
		case TCover:
			n[in.Dst] = b2i(p.actionCover(a[in.A].(*valueimpl.Node), a[in.B], n[in.C] != 0))
		case TMade:
			p.actionMade(c, a[in.A].(*valueimpl.Node), n[in.B] != 0)
		case TJump:
			pc = int(in.Dst) - 1
		case TJumpF:
			if n[in.A] == 0 {
				pc = int(in.Dst) - 1
			}
		case TLoop:
			n[in.C], n[in.B] = p.actionExprs.seqLen(s, in.A), 0
			if n[in.C] == 0 {
				pc = int(in.Dst) - 1
			}
		case TEndLoop:
			n[in.B]++
			if n[in.B] < n[in.C] {
				pc = int(in.Dst) - 1
			}
		case TEnter:
			items, i := s[in.A], n[in.B]
			if uint(i) >= uint(len(items)) {
				items, i = p.sharedOne(s, in.A, i), 0
			}
			n[in.Dst], n[in.C] = p.actionEnter(c, items, i)
		case TLeave:
			c.setSpan(n[in.A], n[in.B])
		case TRet:
			return a[in.A], nil
		case TRetErr:
			return nil, a[in.A].(error)
		case TUnits:
			p.countUnits(int(in.A))
		case TUnitsOf:
			if k, ok := valLen(a[in.A]); ok {
				p.countUnits(int(in.B) * k)
			}
		case TUnitsSince:
			p.countUnits(len(p.KidStack) - n[in.A])
		default:
			panic("core: action instruction " + string(rune('0'+in.Op)))
		}
	}
}

// local returns the value of the Operators Rule local name ($lhs, $rhs, $op or $value), with a box
// opened, and false if c has none of that name. Reading a local is no event: it counts nothing.
func (c *EvalCtx) local(name string) (any, bool) {
	for l := c.Locals; l != nil; l = l.Next {
		if l.Name == name {
			return nodes.UnboxValue(l.Val), true
		}
	}
	return nil, false
}

package json

import (
	"unsafe"

	types "syntaxir.dev/sxir/internal/bench/typedproto/json/types"
	sxirruntime "syntaxir.dev/sxir/pkg/runtime"
	sxirinput "syntaxir.dev/sxir/pkg/runtime/input"
	rt "syntaxir.dev/sxir/pkg/runtime/libgo"
)

// ParseValueLowered is ParseValue by the hand-lowered typed table of design record 102 (see
// proto_doc.go). It returns what ParseValue returns, and its parse counts the same compute units.
func ParseValueLowered(input string, opts ...sxirruntime.ParseOption) (types.Value, error) {
	a := &lslabs{}
	return rt.TParse(lmain, input, opts, a, func(v any) types.Value { return v.(types.Value) })
}

// lmain is the start rule of the lowered table: the rule main, entered through lu0.
var lmain *rt.TRule

// The literals of the prototype. It has its own, because the generated parser numbers its literals in
// the order it prints them: a borrowed name could mean another literal after a change of the printer.
var (
	protoOpen      = []rune("{")
	protoClose     = []rune("}")
	protoComma     = []rune(",")
	protoColon     = []rune(":")
	protoListOpen  = []rune("[")
	protoListClose = []rune("]")
	protoQuote     = []rune("\"")
	protoMinus     = []rune("-")
	protoTrue      = []rune("true")
	protoFalse     = []rune("false")
	protoNull      = []rune("null")
)

func init() {
	lmain = &rt.TRule{Rule: rules[0], Entry: func(p *rt.TParser) (any, bool) {
		v, ok := lu0(p)
		if !ok {
			return nil, false
		}
		return v, true
	}}
}

// stackRange is a range of a typed scratch stack: record 102's range<E>, a mark and a length.
type stackRange struct{ mark, n int }

// lslabs is the result storage of a lowered parse, as tslabs is that of ParseValue, with the typed
// scratch stacks of the two list element types and the side slots of the memoized offset pairs.
type lslabs struct {
	tArray   rt.Chunk[types.Array]
	tMember  rt.Chunk[types.Member]
	tObject  rt.Chunk[types.Object]
	nodes    rt.Chunk[rt.TNode[string]]
	tl0Chunk rt.Chunk[types.Value]
	tl1Chunk rt.Chunk[*types.Member]
	offsets  rt.Chunk[[2]int]
	sValue   []types.Value
	sMember  []*types.Member
}

// MemoryBytes counts the result storage and the scratch stacks by capacity, for the Memory limit.
func (a *lslabs) MemoryBytes() uint64 {
	return a.tArray.MemoryBytes() + a.tMember.MemoryBytes() + a.tObject.MemoryBytes() + a.nodes.MemoryBytes() +
		a.tl0Chunk.MemoryBytes() + a.tl1Chunk.MemoryBytes() + a.offsets.MemoryBytes() +
		uint64(cap(a.sValue))*uint64(unsafe.Sizeof(types.Value(nil))) +
		uint64(cap(a.sMember))*uint64(unsafe.Sizeof((*types.Member)(nil)))
}

func lext(p *rt.TParser) *lslabs { return p.Ext.(*lslabs) }

// str is record 102's tval.str: the string node of the input between the offsets s and e, built in
// result storage where it is stored.
func (a *lslabs) str(p *rt.TParser, s, e int) *rt.TNode[string] {
	n := rt.Alloc(&a.nodes)
	*n = rt.TNode[string]{Value: p.Text(s, e), Span: span(p, s, e)}
	return n
}

// span is record 102's tval.span: the range of a value from two offsets.
func span(p *rt.TParser, s, e int) sxirinput.Span {
	return sxirinput.Span{Start: int32(p.At(s)), End: int32(p.At(e))}
}

// rule main
func lu0(p *rt.TParser) (types.Value, bool) {
	p.Units++
	start := p.Pos
	v, ok := li0(p)
	if !ok {
		p.Pos = start
	}
	return v, ok
}

func li0(p *rt.TParser) (types.Value, bool) {
	var v types.Value
	var ok bool
	if _, ok = s18(p); !ok {
		goto fail
	}
	if v, ok = lu1(p); !ok {
		goto fail
	}
	if _, ok = s18(p); !ok {
		goto fail
	}
	if !p.AtEndOrdinary() {
		p.Expect(p.Pos, rt.IdEndInput)
		goto fail
	}
	return v, true
fail:
	return nil, false
}

// rule value: memoized, its value is the join.
func lu1(p *rt.TParser) (types.Value, bool) {
	p.Units++
	if p.Units > p.UnitsCheck {
		p.PollUnits()
	}
	if !p.FirstCall(rules[1]) {
		v, ok := p.CallMemo(trules[1], lv1Box)
		if !ok {
			return nil, false
		}
		return v.(types.Value), true
	}
	return lv1(p)
}

// lv1Box is the adapter of the memo door: the stored value is the interface word of the join.
func lv1Box(p *rt.TParser) (any, bool) {
	v, ok := lv1(p)
	if !ok {
		return nil, false
	}
	return v, true
}

func lv1(p *rt.TParser) (types.Value, bool) {
	var start, x1, s, e int
	var v types.Value
	var obj *types.Object
	var arr *types.Array
	var ok bool
	start = p.Pos
	p.Enter()
	x1 = p.Pos
	if (uint(p.Pos) < uint(len(p.Src)) && p.Src[p.Pos] < 0x80 && p.Src[p.Pos] != 123 || !(uint(p.Pos) < uint(len(p.Src)) && p.Src[p.Pos] < 0x80) && !p.HasCharOrdinary(123, false)) && p.Depth+1 <= p.MaxDepth {
		p.Expect(p.Pos, 5)
		p.SkipUnits(1)
		goto L4
	}
	if obj, ok = lu2(p); !ok {
		goto L5
	}
	v = obj
	goto L3
L5:
	p.Pos = x1
L4:
	if (uint(p.Pos) < uint(len(p.Src)) && p.Src[p.Pos] < 0x80 && p.Src[p.Pos] != 91 || !(uint(p.Pos) < uint(len(p.Src)) && p.Src[p.Pos] < 0x80) && !p.HasCharOrdinary(91, false)) && p.Depth+1 <= p.MaxDepth {
		p.Expect(p.Pos, 6)
		p.SkipUnits(1)
		goto L7
	}
	if arr, ok = lu5(p); !ok {
		goto L8
	}
	v = arr
	goto L3
L8:
	p.Pos = x1
L7:
	if (uint(p.Pos) < uint(len(p.Src)) && p.Src[p.Pos] < 0x80 && p.Src[p.Pos] != 34 || !(uint(p.Pos) < uint(len(p.Src)) && p.Src[p.Pos] < 0x80) && !p.HasCharOrdinary(34, false)) && p.Depth <= p.MaxDepth {
		p.Expect(p.Pos, 7)
		p.SkipCall(rules[7], 7)
		goto L10
	}
	if s, e, ok = lu7(p); !ok {
		goto L11
	}
	// The join holds the string node, so it is built here (record 102, Selection rule 3: a store).
	v = (*types.String)(unsafe.Pointer(lext(p).str(p, s, e)))
	goto L3
L11:
	p.Pos = x1
L10:
	if s, e, ok = ls11(p); !ok {
		goto L13
	}
	v = (*types.Number)(unsafe.Pointer(lext(p).str(p, s, e)))
	goto L3
L13:
	p.Pos = x1
	if s, e, ok = ls15(p); !ok {
		goto L15
	}
	v = (*types.Bool)(unsafe.Pointer(lext(p).str(p, s, e)))
	goto L3
L15:
	p.Pos = x1
	if (uint(p.Pos) < uint(len(p.Src)) && p.Src[p.Pos] < 0x80 && p.Src[p.Pos] != 110 || !(uint(p.Pos) < uint(len(p.Src)) && p.Src[p.Pos] < 0x80) && !p.HasCharOrdinary(110, false)) && p.Depth <= p.MaxDepth {
		p.Expect(p.Pos, 8)
		p.SkipUnits(1)
		goto L17
	}
	if s, e, ok = ls16(p); !ok {
		goto L18
	}
	v = (*types.Null)(unsafe.Pointer(lext(p).str(p, s, e)))
	goto L3
L18:
	p.Pos = x1
L17:
	goto fail
L3:
	p.Depth--
	return v, true
fail:
	p.Depth--
	p.Pos = start
	return nil, false
}

// rule object
func lu2(p *rt.TParser) (*types.Object, bool) {
	p.Units++
	if p.Units > p.UnitsCheck {
		p.PollUnits()
	}
	start := p.Pos
	v, ok := li2(p)
	if !ok {
		p.Pos = start
	}
	return v, ok
}

func li2(p *rt.TParser) (*types.Object, bool) {
	var start, x3, mark int
	var ms stackRange
	var o *types.Object
	var ok bool
	a := lext(p)
	start = p.Pos
	mark = len(a.sMember)
	p.Enter()
	if uint(p.Pos) < uint(len(p.Src)) && p.Src[p.Pos] == 123 {
		p.Pos++
		p.Units += 1
	} else if p.UntrackedInPlace {
		p.Expect(p.Pos, 5)
		goto fail
	} else if _, ok = p.Parser.MatchLiteralLogical(protoOpen, "{", 5, false); !ok {
		goto fail
	}
	if _, ok = s18(p); !ok {
		goto fail
	}
	x3 = p.Pos
	if ms, ok = lu3(p); !ok {
		p.Pos = x3
		ms = stackRange{}
	}
	if _, ok = s18(p); !ok {
		goto fail
	}
	if uint(p.Pos) < uint(len(p.Src)) && p.Src[p.Pos] == 125 {
		p.Pos++
		p.Units += 1
	} else if p.UntrackedInPlace {
		p.Expect(p.Pos, 9)
		goto fail
	} else if _, ok = p.Parser.MatchLiteralLogical(protoClose, "}", 9, false); !ok {
		goto fail
	}
	// Object{Members: concat($ms)}: concat builds n elements, then the struct takes the range.
	p.UnitsSized(ms.n)
	o = rt.Alloc(&a.tObject)
	o.Members = takeMembers(a, ms)
	o.Span = span(p, start, p.Pos)
	a.sMember = a.sMember[:mark]
	p.Depth--
	return o, true
fail:
	a.sMember = a.sMember[:mark]
	p.Depth--
	return nil, false
}

// takeMembers is record 102's tval.take: the list of the range r of the member stack, in exact-size
// storage.
func takeMembers(a *lslabs, r stackRange) []*types.Member {
	out := rt.AllocSlice(&a.tl1Chunk, r.n)
	copy(out, a.sMember[r.mark:r.mark+r.n])
	return out
}

// rule members: its value is a range of the member stack.
func lu3(p *rt.TParser) (stackRange, bool) {
	p.Units++
	if p.Units > p.UnitsCheck {
		p.PollUnits()
	}
	start := p.Pos
	v, ok := li3(p)
	if !ok {
		p.Pos = start
	}
	return v, ok
}

func li3(p *rt.TParser) (stackRange, bool) {
	var x8, mark, n int
	var first, m *types.Member
	var ok bool
	a := lext(p)
	mark = len(a.sMember)
	p.Enter()
	if first, ok = lu4(p); !ok {
		goto fail
	}
	a.sMember = append(a.sMember, first)
	for {
		if p.Units > p.UnitsCheck {
			p.PollUnits()
		}
		x8 = p.Pos
		if _, ok = s18(p); !ok {
			goto L10
		}
		if uint(p.Pos) < uint(len(p.Src)) && p.Src[p.Pos] == 44 {
			p.Pos++
			p.Units += 1
		} else if p.UntrackedInPlace {
			p.Expect(p.Pos, 10)
			goto L10
		} else if _, ok = p.Parser.MatchLiteralLogical(protoComma, ",", 10, false); !ok {
			goto L10
		}
		if _, ok = s18(p); !ok {
			goto L10
		}
		if m, ok = lu4(p); !ok {
			goto L10
		}
		a.sMember = append(a.sMember, m)
		if p.Pos == x8 {
			break
		}
		continue
	L10:
		p.Pos = x8
		break
	}
	// The action runs after the loop, as in the generated parser, with its three sized events.
	n = len(a.sMember) - mark
	p.UnitsSized(1)           // list($first) builds 1 element
	p.UnitsSized(2 * (n - 1)) // map visits each element of $rest and builds one
	p.UnitsSized(n)           // concat builds n elements
	p.Depth--
	return stackRange{mark, n}, true
fail:
	a.sMember = a.sMember[:mark]
	p.Depth--
	return stackRange{}, false
}

// rule member: memoized.
func lu4(p *rt.TParser) (*types.Member, bool) {
	p.Units++
	if p.Units > p.UnitsCheck {
		p.PollUnits()
	}
	if !p.FirstCall(rules[4]) {
		v, ok := p.CallMemo(trules[4], li4Box)
		if !ok {
			return nil, false
		}
		return v.(*types.Member), true
	}
	start := p.Pos
	v, ok := li4(p)
	if !ok {
		p.Pos = start
	}
	return v, ok
}

func li4Box(p *rt.TParser) (any, bool) {
	v, ok := li4(p)
	if !ok {
		return nil, false
	}
	return v, true
}

func li4(p *rt.TParser) (*types.Member, bool) {
	var start, k0, k1 int
	var val types.Value
	var m *types.Member
	var ok bool
	var a *lslabs
	start = p.Pos
	p.Enter()
	if k0, k1, ok = lu7(p); !ok {
		goto fail
	}
	if _, ok = s18(p); !ok {
		goto fail
	}
	if uint(p.Pos) < uint(len(p.Src)) && p.Src[p.Pos] == 58 {
		p.Pos++
		p.Units += 1
	} else if p.UntrackedInPlace {
		p.Expect(p.Pos, 11)
		goto fail
	} else if _, ok = p.Parser.MatchLiteralLogical(protoColon, ":", 11, false); !ok {
		goto fail
	}
	if _, ok = s18(p); !ok {
		goto fail
	}
	if val, ok = lu1(p); !ok {
		goto fail
	}
	a = lext(p)
	m = rt.Alloc(&a.tMember)
	m.Key = (*types.String)(unsafe.Pointer(a.str(p, k0, k1))) // built where it is stored
	m.Value = val
	m.Span = span(p, start, p.Pos)
	p.Depth--
	return m, true
fail:
	p.Depth--
	return nil, false
}

// rule array
func lu5(p *rt.TParser) (*types.Array, bool) {
	p.Units++
	if p.Units > p.UnitsCheck {
		p.PollUnits()
	}
	start := p.Pos
	v, ok := li5(p)
	if !ok {
		p.Pos = start
	}
	return v, ok
}

func li5(p *rt.TParser) (*types.Array, bool) {
	var start, x3, mark int
	var es stackRange
	var arr *types.Array
	var ok bool
	a := lext(p)
	start = p.Pos
	mark = len(a.sValue)
	p.Enter()
	if uint(p.Pos) < uint(len(p.Src)) && p.Src[p.Pos] == 91 {
		p.Pos++
		p.Units += 1
	} else if p.UntrackedInPlace {
		p.Expect(p.Pos, 6)
		goto fail
	} else if _, ok = p.Parser.MatchLiteralLogical(protoListOpen, "[", 6, false); !ok {
		goto fail
	}
	if _, ok = s18(p); !ok {
		goto fail
	}
	x3 = p.Pos
	if es, ok = lu6(p); !ok {
		p.Pos = x3
		es = stackRange{}
	}
	if _, ok = s18(p); !ok {
		goto fail
	}
	if uint(p.Pos) < uint(len(p.Src)) && p.Src[p.Pos] == 93 {
		p.Pos++
		p.Units += 1
	} else if p.UntrackedInPlace {
		p.Expect(p.Pos, 12)
		goto fail
	} else if _, ok = p.Parser.MatchLiteralLogical(protoListClose, "]", 12, false); !ok {
		goto fail
	}
	p.UnitsSized(es.n)
	arr = rt.Alloc(&a.tArray)
	arr.Elements = takeValues(a, es)
	arr.Span = span(p, start, p.Pos)
	a.sValue = a.sValue[:mark]
	p.Depth--
	return arr, true
fail:
	a.sValue = a.sValue[:mark]
	p.Depth--
	return nil, false
}

func takeValues(a *lslabs, r stackRange) []types.Value {
	out := rt.AllocSlice(&a.tl0Chunk, r.n)
	copy(out, a.sValue[r.mark:r.mark+r.n])
	return out
}

// rule elements: its value is a range of the value stack.
func lu6(p *rt.TParser) (stackRange, bool) {
	p.Units++
	if p.Units > p.UnitsCheck {
		p.PollUnits()
	}
	start := p.Pos
	v, ok := li6(p)
	if !ok {
		p.Pos = start
	}
	return v, ok
}

func li6(p *rt.TParser) (stackRange, bool) {
	var x8, mark, n int
	var first, v types.Value
	var ok bool
	a := lext(p)
	mark = len(a.sValue)
	p.Enter()
	if first, ok = lu1(p); !ok {
		goto fail
	}
	a.sValue = append(a.sValue, first)
	for {
		if p.Units > p.UnitsCheck {
			p.PollUnits()
		}
		x8 = p.Pos
		if _, ok = s18(p); !ok {
			goto L10
		}
		if uint(p.Pos) < uint(len(p.Src)) && p.Src[p.Pos] == 44 {
			p.Pos++
			p.Units += 1
		} else if p.UntrackedInPlace {
			p.Expect(p.Pos, 10)
			goto L10
		} else if _, ok = p.Parser.MatchLiteralLogical(protoComma, ",", 10, false); !ok {
			goto L10
		}
		if _, ok = s18(p); !ok {
			goto L10
		}
		if v, ok = lu1(p); !ok {
			goto L10
		}
		a.sValue = append(a.sValue, v)
		if p.Pos == x8 {
			break
		}
		continue
	L10:
		p.Pos = x8
		break
	}
	n = len(a.sValue) - mark
	p.UnitsSized(1)
	p.UnitsSized(2 * (n - 1))
	p.UnitsSized(n)
	p.Depth--
	return stackRange{mark, n}, true
fail:
	a.sValue = a.sValue[:mark]
	p.Depth--
	return stackRange{}, false
}

// rule string: memoized; its value is the offsets of the string node, kept in a side slot by the
// memo door.
func lu7(p *rt.TParser) (int, int, bool) {
	p.Units++
	if !p.FirstCall(rules[7]) {
		v, ok := p.CallMemo(trules[7], li7Box)
		if !ok {
			return 0, 0, false
		}
		o := v.(*[2]int)
		return o[0], o[1], true
	}
	start := p.Pos
	s, e, ok := li7(p)
	if !ok {
		p.Pos = start
	}
	return s, e, ok
}

func li7Box(p *rt.TParser) (any, bool) {
	s, e, ok := li7(p)
	if !ok {
		return nil, false
	}
	o := rt.Alloc(&lext(p).offsets)
	*o = [2]int{s, e}
	return o, true
}

func li7(p *rt.TParser) (int, int, bool) {
	var s, e int
	var ok bool
	if uint(p.Pos) < uint(len(p.Src)) && p.Src[p.Pos] == 34 {
		p.Pos++
		p.Units += 1
	} else if p.UntrackedInPlace {
		p.Expect(p.Pos, 7)
		goto fail
	} else if _, ok = p.Parser.MatchLiteralLogical(protoQuote, "\"", 7, false); !ok {
		goto fail
	}
	if s, e, ok = ls8(p); !ok {
		goto fail
	}
	if uint(p.Pos) < uint(len(p.Src)) && p.Src[p.Pos] == 34 {
		p.Pos++
		p.Units += 1
	} else if p.UntrackedInPlace {
		p.Expect(p.Pos, 7)
		goto fail
	} else if _, ok = p.Parser.MatchLiteralLogical(protoQuote, "\"", 7, false); !ok {
		goto fail
	}
	return s, e, true
fail:
	return 0, 0, false
}

// rule chars: s8 with its value as two offsets.
func ls8(p *rt.TParser) (int, int, bool) {
	p.Units++
	var x1, x3, x5, x7, size, x10 int
	var x2, ok bool
	var ch rune
	x1 = p.Pos
	x3 = p.Pos
	x2 = p.RunHot(3)
	if x2 {
		p.RunBegin(3, false, false)
	}
	for {
		if x2 {
			if p.SkipHit() {
				break
			}
			p.SkipVisit()
		}
		if p.Units > p.UnitsCheck {
			p.PollUnits()
		}
		x5 = p.Pos
		x7 = p.Pos
		x10 = 0
		for {
			if p.Units > p.UnitsCheck {
				p.PollUnits()
			}
			if p.Pos < len(p.Src) && p.Src[p.Pos] < 0x80 {
				ch, size, ok = rune(p.Src[p.Pos]), 1, true
			} else {
				ch, size, ok = p.PeekOrdinary()
			}
			if !ok || (ch == 34 || ch == 92 || ch >= 0 && ch <= 31) {
				p.Expect(p.Pos, 13)
				break
			}
			p.Pos += size
			p.Units += uint64(1 + (size-1)&p.WideMask)
			x10++
		}
		if x10 < 1 {
			goto L9
		}
		goto L8
	L9:
		p.Pos = x7
		if (uint(p.Pos) < uint(len(p.Src)) && p.Src[p.Pos] < 0x80 && p.Src[p.Pos] != 92 || !(uint(p.Pos) < uint(len(p.Src)) && p.Src[p.Pos] < 0x80) && !p.HasCharOrdinary(92, false)) && p.Depth <= p.MaxDepth {
			p.Expect(p.Pos, 14)
			p.SkipUnits(1)
			goto L11
		}
		if _, ok = s19(p); !ok {
			goto L12
		}
		goto L8
	L12:
		p.Pos = x7
	L11:
		goto L6
	L8:
		if p.Pos == x5 {
			break
		}
		continue
	L6:
		p.Pos = x5
		break
	}
	if x2 {
		p.SkipEnd()
	} else {
		if p.Pos-x3 >= rt.RunHotSpan {
			p.RunWalked(3, x3)
		}
	}
	return x1, p.Pos, true
}

// rule number: s11 with its value as two offsets.
func ls11(p *rt.TParser) (int, int, bool) {
	p.Units++
	var start, x1, x2, x5, x8 int
	var ok bool
	start = p.Pos
	x1 = p.Pos
	x2 = p.Pos
	if uint(p.Pos) < uint(len(p.Src)) && p.Src[p.Pos] == 45 {
		p.Pos++
		p.Units += 1
	} else if p.UntrackedInPlace {
		p.Expect(p.Pos, 18)
		goto L3
	} else if _, ok = p.Parser.MatchLiteralLogical(protoMinus, "-", 18, false); !ok {
		goto L3
	}
	goto L4
L3:
	p.Pos = x2
L4:
	if _, ok = s20(p); !ok {
		goto fail
	}
	x5 = p.Pos
	if _, ok = s21(p); !ok {
		goto L6
	}
	goto L7
L6:
	p.Pos = x5
L7:
	x8 = p.Pos
	if _, ok = s22(p); !ok {
		goto L9
	}
	goto L10
L9:
	p.Pos = x8
L10:
	return x1, p.Pos, true
fail:
	p.Pos = start
	return 0, 0, false
}

// rule bool: s15 with its value as two offsets.
func ls15(p *rt.TParser) (int, int, bool) {
	p.Units++
	var start, x1, x2 int
	var ok bool
	start = p.Pos
	x1 = p.Pos
	x2 = p.Pos
	if (uint(p.Pos) < uint(len(p.Src)) && p.Src[p.Pos] < 0x80 && p.Src[p.Pos] != 116 || !(uint(p.Pos) < uint(len(p.Src)) && p.Src[p.Pos] < 0x80) && !p.HasCharOrdinary(116, false)) && p.Depth <= p.MaxDepth {
		p.Expect(p.Pos, 25)
		goto L4
	}
	if p.Pos+4 <= len(p.Src) && p.Src[p.Pos:p.Pos+4] == "true" {
		p.Pos += 4
		p.Units += 4
	} else if p.UntrackedInPlace {
		p.Expect(p.Pos, 25)
		goto L5
	} else if _, ok = p.Parser.MatchLiteralLogical(protoTrue, "true", 25, false); !ok {
		goto L5
	}
	goto L3
L5:
	p.Pos = x2
L4:
	if (uint(p.Pos) < uint(len(p.Src)) && p.Src[p.Pos] < 0x80 && p.Src[p.Pos] != 102 || !(uint(p.Pos) < uint(len(p.Src)) && p.Src[p.Pos] < 0x80) && !p.HasCharOrdinary(102, false)) && p.Depth <= p.MaxDepth {
		p.Expect(p.Pos, 26)
		goto L6
	}
	if _, ok = p.Parser.MatchLiteralLogical(protoFalse, "false", 26, false); !ok {
		goto L7
	}
	goto L3
L7:
	p.Pos = x2
L6:
	goto fail
L3:
	return x1, p.Pos, true
fail:
	p.Pos = start
	return 0, 0, false
}

// rule null: s16 with its value as two offsets.
func ls16(p *rt.TParser) (int, int, bool) {
	p.Units++
	var start, x1 int
	var ok bool
	start = p.Pos
	x1 = p.Pos
	if p.Pos+4 <= len(p.Src) && p.Src[p.Pos:p.Pos+4] == "null" {
		p.Pos += 4
		p.Units += 4
	} else if p.UntrackedInPlace {
		p.Expect(p.Pos, 8)
		goto fail
	} else if _, ok = p.Parser.MatchLiteralLogical(protoNull, "null", 8, false); !ok {
		goto fail
	}
	return x1, p.Pos, true
fail:
	p.Pos = start
	return 0, 0, false
}

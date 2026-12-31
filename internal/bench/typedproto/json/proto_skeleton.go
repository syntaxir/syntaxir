package json

import (
	types "syntaxir.dev/sxir/internal/bench/typedproto/json/types"
	sxirruntime "syntaxir.dev/sxir/pkg/runtime"
	rt "syntaxir.dev/sxir/pkg/runtime/libgo"
)

// ParseValueSkeleton is the skeleton of ParseValueLowered (see proto_doc.go): the same functions,
// signatures, wrappers and memo doors with every value operation removed, each rule returning its
// zero value. It accepts the inputs that ParseValue accepts and returns nil for them; its parse
// counts no units for the values that it does not build.
func ParseValueSkeleton(input string, opts ...sxirruntime.ParseOption) (types.Value, error) {
	return rt.TParse(kmain, input, opts, nil, func(any) types.Value { return nil })
}

// kmain is the start rule of the skeleton, entered through ku0. Its value is a placeholder that
// tells the library that the parse succeeded.
var kmain *rt.TRule

func init() {
	kmain = &rt.TRule{Rule: rules[0], Entry: func(p *rt.TParser) (any, bool) {
		_, ok := ku0(p)
		if !ok {
			return nil, false
		}
		return true, true
	}}
}

// rule main
func ku0(p *rt.TParser) (types.Value, bool) {
	p.Units++
	start := p.Pos
	v, ok := ki0(p)
	if !ok {
		p.Pos = start
	}
	return v, ok
}

func ki0(p *rt.TParser) (types.Value, bool) {
	var ok bool
	if _, ok = s18(p); !ok {
		goto fail
	}
	if _, ok = ku1(p); !ok {
		goto fail
	}
	if _, ok = s18(p); !ok {
		goto fail
	}
	if !p.AtEndOrdinary() {
		p.Expect(p.Pos, rt.IdEndInput)
		goto fail
	}
	return nil, true
fail:
	return nil, false
}

// rule value
func ku1(p *rt.TParser) (types.Value, bool) {
	p.Units++
	if p.Units > p.UnitsCheck {
		p.PollUnits()
	}
	if !p.FirstCall(rules[1]) {
		_, ok := p.CallMemo(trules[1], kv1Box)
		return nil, ok
	}
	return kv1(p)
}

func kv1Box(p *rt.TParser) (any, bool) {
	_, ok := kv1(p)
	return nil, ok
}

func kv1(p *rt.TParser) (types.Value, bool) {
	var start, x1 int
	var ok bool
	start = p.Pos
	p.Enter()
	x1 = p.Pos
	if (uint(p.Pos) < uint(len(p.Src)) && p.Src[p.Pos] < 0x80 && p.Src[p.Pos] != 123 || !(uint(p.Pos) < uint(len(p.Src)) && p.Src[p.Pos] < 0x80) && !p.HasCharOrdinary(123, false)) && p.Depth+1 <= p.MaxDepth {
		p.Expect(p.Pos, 5)
		p.SkipUnits(1)
		goto L4
	}
	if _, ok = ku2(p); !ok {
		goto L5
	}
	goto L3
L5:
	p.Pos = x1
L4:
	if (uint(p.Pos) < uint(len(p.Src)) && p.Src[p.Pos] < 0x80 && p.Src[p.Pos] != 91 || !(uint(p.Pos) < uint(len(p.Src)) && p.Src[p.Pos] < 0x80) && !p.HasCharOrdinary(91, false)) && p.Depth+1 <= p.MaxDepth {
		p.Expect(p.Pos, 6)
		p.SkipUnits(1)
		goto L7
	}
	if _, ok = ku5(p); !ok {
		goto L8
	}
	goto L3
L8:
	p.Pos = x1
L7:
	if (uint(p.Pos) < uint(len(p.Src)) && p.Src[p.Pos] < 0x80 && p.Src[p.Pos] != 34 || !(uint(p.Pos) < uint(len(p.Src)) && p.Src[p.Pos] < 0x80) && !p.HasCharOrdinary(34, false)) && p.Depth <= p.MaxDepth {
		p.Expect(p.Pos, 7)
		p.SkipCall(rules[7], 7)
		goto L10
	}
	if _, _, ok = ku7(p); !ok {
		goto L11
	}
	goto L3
L11:
	p.Pos = x1
L10:
	if _, _, ok = ls11(p); !ok {
		goto L13
	}
	goto L3
L13:
	p.Pos = x1
	if _, _, ok = ls15(p); !ok {
		goto L15
	}
	goto L3
L15:
	p.Pos = x1
	if (uint(p.Pos) < uint(len(p.Src)) && p.Src[p.Pos] < 0x80 && p.Src[p.Pos] != 110 || !(uint(p.Pos) < uint(len(p.Src)) && p.Src[p.Pos] < 0x80) && !p.HasCharOrdinary(110, false)) && p.Depth <= p.MaxDepth {
		p.Expect(p.Pos, 8)
		p.SkipUnits(1)
		goto L17
	}
	if _, _, ok = ls16(p); !ok {
		goto L18
	}
	goto L3
L18:
	p.Pos = x1
L17:
	goto fail
L3:
	p.Depth--
	return nil, true
fail:
	p.Depth--
	p.Pos = start
	return nil, false
}

// rule object
func ku2(p *rt.TParser) (*types.Object, bool) {
	p.Units++
	if p.Units > p.UnitsCheck {
		p.PollUnits()
	}
	start := p.Pos
	v, ok := ki2(p)
	if !ok {
		p.Pos = start
	}
	return v, ok
}

func ki2(p *rt.TParser) (*types.Object, bool) {
	var x3 int
	var ok bool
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
	if _, ok = ku3(p); !ok {
		p.Pos = x3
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
	p.Depth--
	return nil, true
fail:
	p.Depth--
	return nil, false
}

// rule members
func ku3(p *rt.TParser) (stackRange, bool) {
	p.Units++
	if p.Units > p.UnitsCheck {
		p.PollUnits()
	}
	start := p.Pos
	v, ok := ki3(p)
	if !ok {
		p.Pos = start
	}
	return v, ok
}

func ki3(p *rt.TParser) (stackRange, bool) {
	var x8 int
	var ok bool
	p.Enter()
	if _, ok = ku4(p); !ok {
		goto fail
	}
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
		if _, ok = ku4(p); !ok {
			goto L10
		}
		if p.Pos == x8 {
			break
		}
		continue
	L10:
		p.Pos = x8
		break
	}
	p.Depth--
	return stackRange{}, true
fail:
	p.Depth--
	return stackRange{}, false
}

// rule member
func ku4(p *rt.TParser) (*types.Member, bool) {
	p.Units++
	if p.Units > p.UnitsCheck {
		p.PollUnits()
	}
	if !p.FirstCall(rules[4]) {
		_, ok := p.CallMemo(trules[4], ki4Box)
		return nil, ok
	}
	start := p.Pos
	v, ok := ki4(p)
	if !ok {
		p.Pos = start
	}
	return v, ok
}

func ki4Box(p *rt.TParser) (any, bool) {
	_, ok := ki4(p)
	return nil, ok
}

func ki4(p *rt.TParser) (*types.Member, bool) {
	var ok bool
	p.Enter()
	if _, _, ok = ku7(p); !ok {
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
	if _, ok = ku1(p); !ok {
		goto fail
	}
	p.Depth--
	return nil, true
fail:
	p.Depth--
	return nil, false
}

// rule array
func ku5(p *rt.TParser) (*types.Array, bool) {
	p.Units++
	if p.Units > p.UnitsCheck {
		p.PollUnits()
	}
	start := p.Pos
	v, ok := ki5(p)
	if !ok {
		p.Pos = start
	}
	return v, ok
}

func ki5(p *rt.TParser) (*types.Array, bool) {
	var x3 int
	var ok bool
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
	if _, ok = ku6(p); !ok {
		p.Pos = x3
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
	p.Depth--
	return nil, true
fail:
	p.Depth--
	return nil, false
}

// rule elements
func ku6(p *rt.TParser) (stackRange, bool) {
	p.Units++
	if p.Units > p.UnitsCheck {
		p.PollUnits()
	}
	start := p.Pos
	v, ok := ki6(p)
	if !ok {
		p.Pos = start
	}
	return v, ok
}

func ki6(p *rt.TParser) (stackRange, bool) {
	var x8 int
	var ok bool
	p.Enter()
	if _, ok = ku1(p); !ok {
		goto fail
	}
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
		if _, ok = ku1(p); !ok {
			goto L10
		}
		if p.Pos == x8 {
			break
		}
		continue
	L10:
		p.Pos = x8
		break
	}
	p.Depth--
	return stackRange{}, true
fail:
	p.Depth--
	return stackRange{}, false
}

// rule string
func ku7(p *rt.TParser) (int, int, bool) {
	p.Units++
	if !p.FirstCall(rules[7]) {
		_, ok := p.CallMemo(trules[7], ki7Box)
		return 0, 0, ok
	}
	start := p.Pos
	s, e, ok := ki7(p)
	if !ok {
		p.Pos = start
	}
	return s, e, ok
}

func ki7Box(p *rt.TParser) (any, bool) {
	_, _, ok := ki7(p)
	return nil, ok
}

func ki7(p *rt.TParser) (int, int, bool) {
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
	if _, _, ok = ls8(p); !ok {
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
	return 0, 0, true
fail:
	return 0, 0, false
}

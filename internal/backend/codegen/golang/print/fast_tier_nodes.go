package print

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/frontend/check"
	"syntaxir.dev/sxir/internal/ir/code"
	"syntaxir.dev/sxir/internal/ir/code/exec/prim"
	"syntaxir.dev/sxir/internal/middleend/execlower/execdata"
	"syntaxir.dev/sxir/internal/middleend/flowlower/lowerdata"
	"syntaxir.dev/sxir/internal/middleend/flowplan/plandata"
	"syntaxir.dev/sxir/pkg/grammar/ast"
)

// The fast tier of Parse (design record 092).
//
// Its functions are printed from the lowered functions of the Node table: fastNK(p, pos, adj) calls rule K and
// returns its value, the end of its match and whether it matched. One function matches the body of the rule and
// then makes its value, with the statements of the rule's end (plandata.RuleEnd) after those of the body. The
// nodes, lists and values are made by the operations of the exact tier, or by operations that make the same
// value, with the same units at the same points. What differs is where the state of the parse is:
//
//   - The position is the local pos, as in the fast tier of Recognize. An operation of the library that reads
//     the position of the host is preceded by its assignment, and one that moves it is followed by the
//     assignment of pos (fastNodePrinter.host).
//   - The local adj is the number of continuation bytes of the input before pos, so that pos - adj is the
//     position in code points. In a parse in bytes it stays 0. Each local that holds an offset has a companion
//     that holds its adj (fastNode.positions), so that no range of a value converts an offset. The input that the
//     tier reads is valid UTF-8, or it bails out (FastPeekValid), so the text of a range is its slice.
//   - The captures are locals, one for each slot of each frame of the function. The frame current at each capture
//     is found by the control flow of the function (fastValuer.frames). A mark that restores the captures saves
//     them in locals, and the frames and the trail of the library are not used.
//   - The operations of expectations are left out.
//
// A syntax error, an invalid byte and an action that fails bail out (FastBail), and the exact tier parses again
// and reports them.

// fastAdj is the register of the continuation bytes before the position, and fastDepth that of the nesting count.
const (
	fastAdj   = "adj"
	fastDepth = "depth"
)

// fastNodeLowerings are the lowerings of the tier's printer that fastLowerings has not, each on by default. The
// variable is a test hook as fastLowerings is (TestFastNodesMutants).
//   - nodeSync off calls the host without storing the position in it first.
//   - nodeMoved off leaves the position where it was after a host call that moves it.
//   - nodeValid off reads an invalid byte as a character of its own, without a bail-out.
//   - nodeCaptures off leaves the captures as they were at the reset of a mark.
//   - nodeFrame off keeps the captures of the iteration before in a new frame.
//   - nodeStart off takes the offset of the start of a range for its position.
//   - nodeReset off keeps the number of continuation bytes at the reset of a mark.
//   - runSpan off lets a byte run pass the hot span of its scan site, runUnits off does not count its units, and
//     runCheck off lets it pass the next check of the counter.
//   - runEmpty off leaves out a walk whose first literal is not there also at a hot run site.
//   - actPlain off takes every capture for a plain value, actUnits off makes a direct list without its units, and
//     actCtx off opens no context also for an action that reads it.
var fastNodeLowerings = map[string]bool{
	"nodeSync": true, "nodeMoved": true, "nodeValid": true, "nodeCaptures": true, "nodeFrame": true,
	"nodeStart": true, "nodeReset": true, "runSpan": true, "runUnits": true, "runCheck": true,
	"runEmpty": true, "actPlain": true, "actUnits": true, "actCtx": true,
}

// fastNodeDrops are the operations that the fast tier of Parse leaves out: those of the expectations, and those
// of the frames and the trail, whose captures it holds in locals.
var fastNodeDrops = map[string]bool{
	prim.OpExpect: true, prim.OpIsolate: true, prim.OpUnisolate: true, prim.OpMergeExpected: true,
	prim.OpMergeRenamed: true, prim.OpFrame: true, prim.OpSetFrame: true, prim.OpDropTrail: true,
	prim.OpFreeFrame: true, prim.OpNewFrame: true,
}

// fastNodeMoves are the operations of its subset that move the position of the host, and fastNodeReads the other
// ones that read it.
var (
	fastNodeMoves = map[string]bool{prim.OpSkipHit: true, prim.OpScanReach: true}
	fastNodeReads = map[string]bool{
		prim.OpSkipVisit: true, prim.OpSkipEnd: true, prim.OpSkipBegin: true, prim.OpRunHot: true,
		prim.OpRunBegin: true, prim.OpScanEnd: true, prim.OpSkippedCalls: true, prim.OpSkipUnits: true,
		prim.OpSkipKids: true, prim.OpScanKids: true, prim.OpShapeSingle: true, prim.OpShapeCapture: true,
		prim.OpScopeValue: true, prim.OpPred: true,
	}
)

// fastNodeOps are the other operations of its subset; a function that calls an operation of none of these maps is
// outside.
var fastNodeOps = map[string]bool{
	prim.OpStep: true, prim.OpSilent: true, prim.OpPeek: true, prim.OpAdvance: true, prim.OpAdvanceLit: true,
	prim.OpReset: true, prim.OpMarkState: true, prim.OpMarkPos: true, prim.OpHasLit: true, prim.OpMatchLit: true,
	prim.OpInClass: true, prim.OpGuardFails: true, prim.OpGuardLitFails: true, prim.OpAtEnd: true,
	prim.OpAtAnchor: true, prim.OpCallRule: true, prim.OpSkipValue: true, prim.OpUntrackedInPlace: true,
	prim.OpRunWalked: true, prim.OpSetCapture: true, prim.OpClearVals: true, prim.OpFrameVal: true,
	prim.OpDeclareNames: true, prim.OpAttachFrame: true, prim.OpPushKid: true, prim.OpDropKids: true,
	prim.OpKidsLen: true, prim.OpKids: true, prim.OpNewVals: true, prim.OpAppend: true,
	prim.OpText: true, prim.OpTextOf: true, prim.OpLiteralText: true, prim.OpStr: true, prim.OpTextValue: true,
	prim.OpNewTerminalNode: true, prim.OpNewBranchNode: true, prim.OpUseCtx: true, prim.OpEval: true,
	prim.OpFinishMade: true, prim.OpFinishRead: true, prim.OpBox: true, prim.OpCtxFinish: true, prim.OpReach: true,
	prim.OpDropCreated: true, prim.OpConvertResult: true, prim.OpFinishScope: true,
}

// fastNodeFunc names the function of the fast tier of Parse for the rule id.
func fastNodeFunc(id int) string { return "fastN" + strconv.Itoa(id) }

// fastNodes prints the fast tier of the Node table, whose rules g.rules has printed, from the start rule named
// start, and records in g.fastNodeStart the function that runs it, or in g.FastNodesOff why the table has none.
func (g *Generator) fastNodes(start string) {
	first := g.Prog.ByName[start]
	if first == nil {
		g.FastNodesOff = "no start rule"
		return
	}
	var fns []*fastNode
	work, seen := []int{first.ID}, map[int]bool{first.ID: true}
	for len(work) > 0 {
		r := g.RuleOf(work[0])
		work = work[1:]
		fn, why := g.fastNode(r)
		if why != "" {
			g.FastNodesOff = fmt.Sprintf("rule %s: %s", r.Name, why)
			return
		}
		fns = append(fns, fn)
		for _, k := range fn.calls {
			if !seen[k] {
				seen[k] = true
				work = append(work, k)
			}
		}
	}
	slices.SortFunc(fns, func(a, b *fastNode) int { return a.r.ID - b.r.ID })
	g.plainValues(fns)
	for _, fn := range fns {
		g.Cur = fn.r
		fn.directEnd()
		fn.print()
	}
	g.fastNodeStart = fastNodeFunc(first.ID)
}

// fastNode is the function of the fast tier of Parse for one rule: the copy l of the lowered function of its
// body, rewritten to end with the rule's end.
type fastNode struct {
	g *Generator
	r *common.Rule
	l *execdata.Lowered
	f *code.Func
	v *fastValuer // the frames of the function

	calls []int
	// slots are the slots that the function captures, in the order of the function.
	slots []fastSlot
	held  map[fastSlot]bool
	// offsets are the locals that hold offsets, each with a companion (companion).
	offsets map[string]bool
	// made are the locals that hold a frame that the function makes (newFrame).
	made  map[string]bool
	hosts int // the locals made for the conditions that call the host
	// plain are the locals that hold plain values only (plainValues), and direct is the action of the rule's end in
	// its direct form, or nil if it has none (directEnd).
	plain  map[string]bool
	direct *directAction
	why    string
}

// memoized reports whether the calls of the rule go through the memo in an ordinary parse.
func (n *fastNode) memoized() bool { return n.r.Memo && !n.r.Transient && fastLowerings["door"] }

func (n *fastNode) fail(format string, args ...any) {
	if n.why == "" {
		n.why = fmt.Sprintf(format, args...)
	}
}

// fastNode returns the function of the fast tier for the rule r, or why the rule is outside its subset.
func (g *Generator) fastNode(r *common.Rule) (*fastNode, string) {
	if _, ok := r.Def.Expr.(*ast.OperatorsRule); ok {
		return nil, "an Operators Rule"
	}
	if r.Leader {
		return nil, "left recursion"
	}
	spec, ok := g.plan.Func(plandata.Key{Use: plandata.RuleBody, Rule: r.ID})
	if !ok || spec.Form != lowerdata.Flat && spec.Form != lowerdata.Frame {
		return nil, "a body with outlined parts"
	}
	n := &fastNode{g: g, r: r, l: g.planned(spec.Key).Clone(), held: map[fastSlot]bool{}, offsets: map[string]bool{}, made: map[string]bool{}}
	n.f = n.l.Func
	a := prim.AttrsOf(n.f)
	switch {
	case a.Cut != "":
		return nil, "a cut"
	case a.Binds:
		return nil, "a binding"
	case a.Document || a.Traced || a.Suspend || !a.Node:
		return nil, "a table of another form of parse"
	}
	n.v = &fastValuer{g: g, f: n.f, frameOf: map[*code.Call]string{}}
	n.v.frames()
	if n.v.why != "" {
		return nil, n.v.why
	}
	n.end()
	n.subset()
	if n.why != "" {
		return nil, n.why
	}
	n.captures(n.f.Body)
	n.unread()
	n.calling(n.f.Body)
	n.positions()
	n.emptyRuns()
	return n, n.why
}

// local declares the local name of the type t in the function, once, and returns its name.
func (n *fastNode) local(name string, t code.Type) string {
	for _, l := range n.f.Locals {
		if l.Name == name {
			return name
		}
	}
	n.f.Locals = append(n.f.Locals, code.Param{Name: name, Type: t})
	return name
}

// fastBodyEnd is the label of the block of the body, which a match of the body exits to the end of the rule.
const fastBodyEnd = "matched"

// end appends the statements of the rule's end to the body, with the value of the body, the start and the
// captures of the rule as they are in the function, and makes the function return its value, its end, the
// continuation bytes before it and whether it matched.
func (n *fastNode) end() {
	a := prim.AttrsOf(n.f)
	start, body := a.Start, a.Result
	if start == "" {
		start = "start"
	}
	if body == "" {
		body = "body"
	}
	n.local(start, code.TInt)
	n.local(body, prim.CodeType(prim.TypeValue))
	null := func() code.Expr { return code.Null(prim.CodeType(prim.TypeValue)) }
	leave := func(v code.Expr, ok bool) *code.Return {
		return &code.Return{Values: []code.Expr{v, &code.Reg{Name: prim.Pos}, &code.Reg{Name: fastAdj}, code.BoolC(ok)}}
	}
	// The body is entered against the nesting limit, and left before the end of the rule and on failure.
	level := func() []code.Stmt {
		if !n.r.Rec {
			return nil
		}
		depth := &code.Reg{Name: fastDepth}
		return []code.Stmt{&code.Set{Dst: []code.Place{{Name: fastDepth, Reg: true}}, Values: []code.Expr{&code.Binary{Op: "-", X: depth, Y: code.Int(1)}}}}
	}
	// A failure returns the position where the body left it, which nothing reads (fastExits.exit).
	failed := func() []code.Stmt { return append(level(), leave(null(), false)) }
	flat := n.f.Body
	if !a.Frame {
		flat.Stmts = append(flat.Stmts, &code.Exit{Label: fastBodyEnd})
	} else {
		n.returns(flat, func(s *code.Return) []code.Stmt {
			if ok, isConst := s.Values[1].(*code.Const); !isConst {
				n.fail("a return of a computed outcome")
			} else if ok.Value == true {
				return []code.Stmt{assign([]string{body}, s.Values[0]), &code.Exit{Label: fastBodyEnd}}
			}
			return failed()
		})
	}
	matched := &code.Block{Label: fastBodyEnd, Stmts: []code.Stmt{flat}}
	if !a.Frame {
		matched.Stmts = append(matched.Stmts, failed()...)
	}
	stmts := append([]code.Stmt{assign([]string{start}, &code.Reg{Name: prim.Pos}), matched}, level()...)
	result := null()
	if l, ok := execdata.Func(n.g.table, plandata.Key{Use: plandata.RuleEnd, Rule: n.r.ID}); ok {
		e := l.Clone().Func
		ea := prim.AttrsOf(e)
		// The context keeps its name, which the text of an action names.
		names := map[string]string{ea.Start: start, ea.Body: body, ea.Ctx: ea.Ctx}
		for _, p := range e.Locals {
			if names[p.Name] == "" {
				names[p.Name] = "end_" + p.Name
			}
		}
		if ea.Ctx != "" {
			n.local(ea.Ctx, prim.CodeType(prim.TypeCtx))
		}
		n.local("end_"+ea.Result, prim.CodeType(prim.TypeValue))
		names[ea.Result] = "end_" + ea.Result
		for _, p := range e.Locals {
			n.local(names[p.Name], p.Type)
		}
		names[ea.Captures] = "" // the captures of the function
		delete(names, "")       // a discarded result stays discarded
		rename(e.Body, names)
		if e.Body.Label != "" {
			e.Body.Label = "end_" + e.Body.Label
		}
		stmts = append(stmts, e.Body)
		result = local("end_" + ea.Result)
	} else if !n.r.Novalue {
		n.fail("a rule without an end of its own")
	}
	n.f.Body = &code.Block{Stmts: append(stmts, leave(result, true))}
}

// returns replaces each return in b with the statements that with makes of it.
func (n *fastNode) returns(b *code.Block, with func(*code.Return) []code.Stmt) {
	if b == nil {
		return
	}
	var out []code.Stmt
	for _, st := range b.Stmts {
		switch s := st.(type) {
		case *code.Block:
			n.returns(s, with)
		case *code.Loop:
			n.returns(s.Body, with)
		case *code.If:
			n.returns(s.Then, with)
			n.returns(s.Else, with)
		case *code.Return:
			out = append(out, with(s)...)
			continue
		}
		out = append(out, st)
	}
	b.Stmts = out
}

// rename renames the locals of b and its labels, which take the prefix of the end of a rule.
func rename(b *code.Block, names map[string]string) {
	places := func(s *code.Set) {
		if s != nil {
			for i, d := range s.Dst {
				if to, ok := names[d.Name]; ok && !d.Reg {
					s.Dst[i].Name = to
				}
			}
		}
	}
	code.Walk(b, func(st code.Stmt) {
		switch s := st.(type) {
		case *code.Block:
			if s != b && s.Label != "" {
				s.Label = "end_" + s.Label
			}
		case *code.Loop:
			if s.Label != "" {
				s.Label = "end_" + s.Label
			}
			places(s.Init)
			places(s.Post)
		case *code.If:
			places(s.Init)
		case *code.Set:
			places(s)
		case *code.Exit:
			s.Label = "end_" + s.Label
		case *code.Break:
			s.Label = "end_" + s.Label
		case *code.Continue:
			s.Label = "end_" + s.Label
		}
	}, func(e code.Expr) {
		if l, ok := e.(*code.Local); ok {
			if to, ok := names[l.Name]; ok {
				l.Name = to
			}
		}
	})
}

// subset checks the operations of the function and records its calls and captures.
func (n *fastNode) subset() {
	code.Walk(n.f.Body, func(st code.Stmt) {
		switch s := st.(type) {
		case *code.Protect:
			n.fail("a cleanup")
		case *code.Set:
			for i, x := range s.Values {
				if c, ok := x.(*code.Call); ok && c.Callee == prim.OpNewFrame && i < len(s.Dst) {
					n.made[s.Dst[i].Name] = true
				}
			}
		}
	}, func(e code.Expr) {
		if r, ok := e.(*code.Reg); ok && r.Name == prim.Cut {
			n.fail("a cut")
		}
		c, ok := e.(*code.Call)
		if !ok {
			return
		}
		if !fastNodeOps[c.Callee] && !fastNodeDrops[c.Callee] && !fastNodeMoves[c.Callee] && !fastNodeReads[c.Callee] {
			n.fail("the operation %s", strings.TrimPrefix(c.Callee, "runtime."))
			return
		}
		switch c.Callee {
		case prim.OpCallRule:
			x := c.Imm.(prim.RuleCall)
			if x.Level != 0 || x.Left || x.Growing {
				n.fail("a call at a binding level or a left call")
				return
			}
			n.calls = append(n.calls, n.g.RuleOf(x.Rule).ID)
		case prim.OpAtEnd, prim.OpAtAnchor:
			if k := c.Imm.(prim.Anchor); k != prim.EndInput && k != prim.BeginInput {
				n.fail("a line anchor")
			}
		case prim.OpHasLit, prim.OpMatchLit, prim.OpAdvanceLit:
			// Such a literal also matches an invalid byte, whose text is not its bytes.
			if strings.ContainsRune(c.Imm.(prim.Lit).Text, utf8.RuneError) {
				n.fail("a literal with U+FFFD")
			}
		case prim.OpSetCapture:
			s := fastSlot{n.v.frameOf[c], int(c.Imm.(prim.Captured).Slot)}
			if !n.held[s] {
				n.held[s] = true
				n.slots = append(n.slots, s)
			}
		}
	})
}

// capture returns the local that holds the slot s, or the null value of a slot that nothing sets.
func (n *fastNode) capture(s fastSlot) code.Expr {
	if !n.held[s] {
		return code.Null(prim.CodeType(prim.TypeValue))
	}
	return local(n.captureName(s))
}

func (n *fastNode) captureName(s fastSlot) string {
	name := "cap" + strconv.Itoa(s.slot)
	if s.frame != "" {
		name = "cap" + s.frame + "_" + strconv.Itoa(s.slot)
	}
	return n.local(name, prim.CodeType(prim.TypeValue))
}

// frame returns the locals of the captures of the frame that the expression x names, one for each of the n slots.
func (n *fastNode) frame(x code.Expr, slots int) []code.Expr {
	l, ok := x.(*code.Local)
	if !ok {
		n.fail("a frame that is no local")
		return nil
	}
	if l.Name != "" && !n.made[l.Name] {
		n.fail("the captures of a frame that the function did not make")
		return nil
	}
	var out []code.Expr
	for i := range slots {
		out = append(out, n.capture(fastSlot{l.Name, i}))
	}
	return out
}

// unset returns the statements that unset the captures of the frame.
func (n *fastNode) unset(frame string) []code.Stmt {
	var out []code.Stmt
	for _, s := range n.slots {
		if s.frame == frame && fastNodeLowerings["nodeFrame"] {
			out = append(out, assign([]string{n.captureName(s)}, code.Null(prim.CodeType(prim.TypeValue))))
		}
	}
	return out
}

// setPos returns the statement that moves the position to x, an offset (positions).
func setPos(x code.Expr) *code.Set {
	return &code.Set{Dst: []code.Place{{Name: prim.Pos, Reg: true}}, Values: []code.Expr{x}}
}

// saved names the local that holds the capture named name at the mark.
func saved(mark, name string) string { return mark + "_" + name }

// captures rewrites b to hold the captures in locals: a capture assigns the local of its slot, a frame that the
// function makes or clears unsets its slots, and a mark with the trail saves the captures, which its reset
// restores. It leaves out the operations of fastNodeDrops.
func (n *fastNode) captures(b *code.Block) {
	trail := map[string]bool{}
	code.Walk(b, func(st code.Stmt) {
		if s, ok := st.(*code.Set); ok && len(s.Values) == 1 {
			if c, ok := s.Values[0].(*code.Call); ok && c.Callee == prim.OpMarkState {
				m := c.Imm.(prim.StateMark)
				trail[s.Dst[0].Name] = trail[s.Dst[0].Name] || m.Trail
			}
		}
	}, nil)
	set := func(s *code.Set) []code.Stmt {
		c, ok := s.Values[0].(*code.Call)
		if !ok || len(s.Values) != 1 {
			return []code.Stmt{s}
		}
		switch {
		case c.Callee == prim.OpNewFrame:
			return n.unset(s.Dst[0].Name)
		case c.Callee == prim.OpMarkState:
			out := []code.Stmt{s}
			if m := s.Dst[0].Name; trail[m] {
				for _, x := range n.slots {
					name := n.captureName(x)
					out = append(out, assign([]string{n.local(saved(m, name), prim.CodeType(prim.TypeValue))}, local(name)))
				}
			}
			return out
		case fastNodeDrops[c.Callee]:
			return nil
		}
		return []code.Stmt{s}
	}
	do := func(s *code.Do) []code.Stmt {
		c := s.Call
		switch {
		case c.Callee == prim.OpSetCapture:
			slot := fastSlot{n.v.frameOf[c], int(c.Imm.(prim.Captured).Slot)}
			return []code.Stmt{assign([]string{n.captureName(slot)}, c.Args[0])}
		case c.Callee == prim.OpClearVals:
			l, ok := c.Args[0].(*code.Local)
			if !ok || !n.made[l.Name] {
				n.fail("a clear of a frame that the function did not make")
				return nil
			}
			return n.unset(l.Name)
		case c.Callee == prim.OpReset:
			m, ok := c.Args[0].(*code.Local)
			if !ok {
				n.fail("a reset of a mark that is no local")
				return nil
			}
			out := []code.Stmt{setPos(m)}
			if trail[m.Name] && fastNodeLowerings["nodeCaptures"] {
				for _, x := range n.slots {
					name := n.captureName(x)
					out = append(out, assign([]string{name}, local(saved(m.Name, name))))
				}
			}
			return out
		case fastNodeDrops[c.Callee]:
			return nil
		}
		return []code.Stmt{s}
	}
	code.EachList(b, func(list []code.Stmt) []code.Stmt {
		var out []code.Stmt
		for _, st := range list {
			switch s := st.(type) {
			case *code.Set:
				out = append(out, set(s)...)
			case *code.Do:
				out = append(out, do(s)...)
			case *code.Let:
				if c, ok := s.Value.(*code.Call); ok && fastNodeDrops[c.Callee] {
					continue
				}
				out = append(out, st)
			case *code.If:
				// The host reads the whole input in place and tracks nothing (StartFast), so a literal that is
				// missed in place fails.
				if c, ok := s.Cond.(*code.Call); ok && c.Callee == prim.OpUntrackedInPlace && s.Init == nil {
					out = append(out, s.Then)
					continue
				}
				if s.Init != nil && len(set(s.Init)) != 1 {
					n.fail("a frame in the header of a condition")
				}
				out = append(out, st)
			default:
				out = append(out, st)
			}
		}
		return out
	})
	code.RewriteExprs(b, func(e code.Expr) code.Expr {
		c, ok := e.(*code.Call)
		if !ok {
			return e
		}
		switch c.Callee {
		case prim.OpFrameVal:
			slot := int(c.Imm.(prim.Slot))
			if vals := n.frame(c.Args[0], slot+1); vals != nil {
				return vals[slot]
			}
		case prim.OpAttachFrame:
			names := c.Imm.(prim.Attach).Names
			c.Args = append(c.Args[:2:2], n.frame(c.Args[2], len(names.List))...)
		case prim.OpPred:
			if x := c.Imm.(prim.Predicate); x.Frame {
				x.Frame = false
				c.Imm = x
				c.Args = n.frame(local(n.v.frameOf[c]), len(x.Names))
			}
		case prim.OpMarkPos:
			return c.Args[0]
		}
		return e
	})
}

// fastNodePure are the operations that only make a value of their operands, which counts nothing.
var fastNodePure = map[string]bool{
	prim.OpText: true, prim.OpTextOf: true, prim.OpLiteralText: true, prim.OpStr: true, prim.OpNewVals: true,
	prim.OpNewTerminalNode: true, prim.OpNewBranchNode: true, prim.OpMarkState: true,
}

// unread leaves out the values that nothing reads: the value of a body whose action reads captures only, with the
// lists gathered for it.
func (n *fastNode) unread() {
	pure := func(x code.Expr) bool {
		return Pure(x, nil) || pureCall(x)
	}
	for changed := true; changed; {
		changed = false
		read := map[string]bool{}
		appends := map[*code.Call]bool{}
		code.Walk(n.f.Body, func(st code.Stmt) {
			if s, ok := st.(*code.Do); ok && s.Call.Callee == prim.OpAppend {
				appends[s.Call] = true
			}
		}, nil)
		own := map[*code.Local]bool{}
		for c := range appends {
			if l, ok := c.Args[0].(*code.Local); ok {
				own[l] = true
			}
		}
		code.Walk(n.f.Body, nil, func(e code.Expr) {
			if l, ok := e.(*code.Local); ok && !own[l] {
				read[l.Name] = true
			}
		})
		code.EachList(n.f.Body, func(list []code.Stmt) []code.Stmt {
			return slices.DeleteFunc(list, func(st code.Stmt) bool {
				gone := false
				switch s := st.(type) {
				case *code.Set:
					gone = len(s.Dst) == 1 && !s.Dst[0].Reg && !read[s.Dst[0].Name] && pure(s.Values[0])
				case *code.Do:
					if appends[s.Call] {
						l, ok := s.Call.Args[0].(*code.Local)
						gone = ok && !read[l.Name] && pure(s.Call.Args[1])
					}
				}
				changed = changed || gone
				return gone
			})
		})
	}
}

// pureCall reports whether x is a call of an operation of fastNodePure on pure operands.
func pureCall(x code.Expr) bool {
	c, ok := x.(*code.Call)
	if !ok || !fastNodePure[c.Callee] {
		return false
	}
	for _, a := range c.Args {
		if !Pure(a, nil) && !pureCall(a) {
			return false
		}
	}
	return true
}

// calling rewrites the calls of the statements of b: the call of a rule and the match of a literal assign the
// position with their outcome, and a host call that a condition makes is a statement before it, so that the printer
// can store the position before it and read it back after.
func (n *fastNode) calling(b *code.Block) {
	outcome := func(s *code.Set) {
		if s == nil || len(s.Values) != 1 {
			return
		}
		c, ok := s.Values[0].(*code.Call)
		if !ok || c.Callee != prim.OpCallRule && c.Callee != prim.OpMatchLit {
			return
		}
		pos := []code.Place{{Name: prim.Pos, Reg: true}, {Name: fastAdj, Reg: true}}
		if c.Callee == prim.OpMatchLit {
			if d := s.Dst[0]; d.Name != "" && readsLocal(n.f.Body, d.Name) {
				n.fail("a literal whose text is kept")
			}
			s.Dst = append(pos, s.Dst[1:]...)
			return
		}
		s.Dst = slices.Concat(s.Dst[:1], pos, s.Dst[1:])
	}
	host := func(e code.Expr) bool {
		c, ok := e.(*code.Call)
		return ok && (fastNodeMoves[c.Callee] || fastNodeReads[c.Callee])
	}
	statement := map[*code.Call]bool{} // the host calls that are statements
	keep := func(e code.Expr) {
		if c, ok := e.(*code.Call); ok && host(e) {
			statement[c] = true
		}
	}
	code.EachList(b, func(list []code.Stmt) []code.Stmt {
		var out []code.Stmt
		for _, st := range list {
			switch s := st.(type) {
			case *code.Set:
				outcome(s)
				if len(s.Values) == 1 {
					keep(s.Values[0])
				}
			case *code.Let:
				keep(s.Value)
				if c, ok := s.Value.(*code.Call); ok && (c.Callee == prim.OpCallRule || c.Callee == prim.OpMatchLit) {
					n.fail("a call whose value is declared")
				}
			case *code.Do:
				keep(s.Call)
			case *code.If:
				if s.Init != nil {
					outcome(s.Init)
					if host(s.Init.Values[0]) {
						keep(s.Init.Values[0])
						out = append(out, s.Init)
						s.Init = nil
					}
				}
				x, not := s.Cond, false
				if u, ok := x.(*code.Unary); ok && u.Op == "!" {
					x, not = u.X, true
				}
				if host(x) {
					n.hosts++
					keep(x)
					name := n.local("h"+strconv.Itoa(n.hosts), code.TBool)
					out = append(out, assign([]string{name}, x))
					s.Cond = local(name)
					if not {
						s.Cond = code.Not(s.Cond)
					}
				}
			}
			out = append(out, st)
		}
		return out
	})
	// A host call that is an operand of a call on otherwise pure operands is a statement before it.
	code.EachList(b, func(list []code.Stmt) []code.Stmt {
		var out []code.Stmt
		for _, st := range list {
			if s, ok := st.(*code.Set); ok && len(s.Values) == 1 {
				if c, ok := s.Values[0].(*code.Call); ok {
					if i, t := hostOperand(c); i >= 0 {
						n.hosts++
						x := c.Args[i].(*code.Call)
						statement[x] = true
						name := n.local("h"+strconv.Itoa(n.hosts), prim.CodeType(t))
						out = append(out, assign([]string{name}, x))
						c.Args[i] = local(name)
					}
				}
			}
			out = append(out, st)
		}
		return out
	})
	code.Walk(b, nil, func(e code.Expr) {
		if c, ok := e.(*code.Call); ok && host(e) && !statement[c] {
			n.fail("the operation %s inside an expression", strings.TrimPrefix(c.Callee, "runtime."))
		}
	})
}

// fastNodeLists are the host calls that make the list of a node, which are its operands.
var fastNodeLists = map[string]bool{prim.OpSkipKids: true, prim.OpScanKids: true}

// hostOperand returns the index and the type of the only operand of the call c that is no pure expression, if it is
// a call of fastNodeLists, or -1.
func hostOperand(c *code.Call) (int, prim.Type) {
	at := -1
	for i, a := range c.Args {
		if Pure(a, nil) {
			continue
		}
		x, ok := a.(*code.Call)
		if !ok || !fastNodeLists[x.Callee] || at >= 0 {
			return -1, prim.TypeVals
		}
		at = i
	}
	return at, prim.TypeVals
}

// fastNodeStarts are the operations that take the start of a range, with the index of its operand.
var fastNodeStarts = map[string]int{
	prim.OpNewTerminalNode: 0, prim.OpNewBranchNode: 0, prim.OpTextValue: 0, prim.OpFinishMade: 1,
	prim.OpFinishRead: 1, prim.OpBox: 1, prim.OpAttachFrame: 1, prim.OpUseCtx: 0,
}

// companion names the local that holds the adj of the offset that the local name holds.
func companion(name string) string { return name + "a" }

// positions gives each local that holds an offset a companion with its adj. A local holds an offset if each
// assignment of it is of the position or of another such local.
func (n *fastNode) positions() {
	kind := map[string]prim.Type{}
	for _, l := range n.f.Locals {
		if t := prim.TypeOf(l.Type); t == prim.TypeInt || t == prim.TypeMark {
			kind[l.Name] = t
		}
	}
	offset := func(x code.Expr) bool {
		switch x := x.(type) {
		case *code.Reg:
			return x.Name == prim.Pos
		case *code.Local:
			return n.offsets[x.Name]
		case *code.Call:
			return x.Callee == prim.OpMarkState
		}
		return false
	}
	each := func(fn func(s *code.Set)) {
		code.Walk(n.f.Body, func(st code.Stmt) {
			if s, ok := st.(*code.Set); ok {
				fn(s)
			}
		}, nil)
	}
	each(func(s *code.Set) {
		for _, d := range s.Dst {
			if _, ok := kind[d.Name]; ok && !d.Reg {
				n.offsets[d.Name] = true
			}
		}
	})
	for changed := true; changed; {
		changed = false
		each(func(s *code.Set) {
			for i, d := range s.Dst {
				if !d.Reg && n.offsets[d.Name] && (len(s.Dst) != len(s.Values) || !offset(s.Values[i])) {
					delete(n.offsets, d.Name)
					changed = true
				}
			}
		})
	}
	adj := func(x code.Expr) code.Expr {
		if l, ok := x.(*code.Local); ok {
			return local(companion(l.Name))
		}
		return &code.Reg{Name: fastAdj}
	}
	each(func(s *code.Set) {
		if len(s.Dst) != len(s.Values) {
			return
		}
		for i := range len(s.Dst) {
			d := s.Dst[i]
			switch {
			case d.Reg && d.Name == prim.Pos:
				if !offset(s.Values[i]) {
					n.fail("a position that is computed")
					return
				}
				s.Dst = append(s.Dst, code.Place{Name: fastAdj, Reg: true})
			case !d.Reg && n.offsets[d.Name]:
				s.Dst = append(s.Dst, code.Place{Name: n.local(companion(d.Name), code.TInt)})
			default:
				continue
			}
			if d.Reg && !fastNodeLowerings["nodeReset"] {
				s.Values = append(s.Values, &code.Reg{Name: fastAdj})
			} else {
				s.Values = append(s.Values, adj(s.Values[i]))
			}
			if c, ok := s.Values[i].(*code.Call); ok && c.Callee == prim.OpMarkState {
				s.Values[i] = &code.Reg{Name: prim.Pos}
			}
		}
	})
	// The start of a range reads its companion, which is the last operand of the call.
	code.Walk(n.f.Body, nil, func(e code.Expr) {
		c, ok := e.(*code.Call)
		if !ok {
			return
		}
		if i, ok := fastNodeStarts[c.Callee]; ok {
			if !offset(c.Args[i]) {
				n.fail("a start that is computed")
				return
			}
			c.Args = append(slices.Clip(c.Args), adj(c.Args[i]))
		}
	})
	for name, t := range kind {
		if t == prim.TypeMark && !n.offsets[name] && readsLocal(n.f.Body, name) {
			n.fail("a mark that is no position")
		}
	}
}

// fastNodePrinter prints the operations of the function n.
type fastNodePrinter struct {
	*fastPrinter
	n *fastNode
	// at is the local of a threshold rule that holds the start of its evaluation in position units.
	at string
	// inner counts the names in the expressions of the predicates, whose context is a parameter of their own.
	inner map[string]int
}

// print prints the function of the fast tier for its rule.
func (n *fastNode) print() {
	g, r := n.g, n.r
	exact := newPrimPrinter(g, true, n.l)
	np := &fastNodePrinter{fastPrinter: &fastPrinter{g: g, exact: exact}, n: n, inner: map[string]int{}}
	var names []string
	for _, l := range n.f.Locals {
		names = append(names, l.Name)
	}
	t := np.target()
	door := np.threshold(t)
	res := Body(n.l.Module, n.f, t, names)
	st := res.Stores
	used, count := map[string]bool{}, map[string]int{}
	for _, id := range freeIdents(res.Text) {
		used[id] = true
		count[id]++
	}
	if np.at != "" && !used[np.at] {
		door += "_ = " + np.at + "\n" // no path reaches the end of a repetition
	}
	var vs []dvar
	quiet := map[string]bool{}
	for _, l := range n.f.Locals {
		if !used[l.Name] {
			continue
		}
		typ := "int" // a mark is its position
		if t := prim.TypeOf(l.Type); t == prim.TypeCtx {
			typ = "*ActCtx"
			// The actions of the function do not name their context: it is assigned only.
			quiet[l.Name] = count[l.Name]-np.inner[l.Name] == strings.Count(res.Text, l.Name+" = p.LineCtx(")
		} else if t != prim.TypeMark {
			typ = exact.goType(t)
		}
		vs = append(vs, dvar{l.Name, typ})
		if !st.Read[l.Name] {
			quiet[l.Name] = true
		}
	}
	m := &g.Methods
	name := fastNodeFunc(r.ID)
	if n.memoized() {
		// The door counts the units of the call. The store reads the position only for a match, whose end it is.
		row, body, end := fmt.Sprintf("%s[%d]", g.tableVar(), r.ID), "fastNBody"+strconv.Itoa(r.ID), "end"
		if !fastLowerings["storeEnd"] {
			end = "pos"
		}
		fmt.Fprintf(m, "// %s, called in the fast tier of Parse through the memo (design record 092).\nfunc %s(p *Parser, pos, adj int) (*StoredNode, int, int, bool) {\n", r.Name, name)
		m.WriteString(g.doorAround(r, "store", fmt.Sprintf("v, door := p.FastLookupNode(%s)\nswitch door {\ncase FastMatched:\npos, adj = p.FastMoved()\nreturn v, pos, adj, true\ncase FastFailed:\nreturn nil, pos, adj, false\n}\n", row)))
		fmt.Fprintf(m, "\tv, end, endAdj, ok := %s(p, pos, adj)\n\tif store {\n\t\tp.Pos = %s\n\t\tp.FastStoreNode(%s, pos, v, ok)\n\t}\n", body, end, row)
		m.WriteString("\treturn v, end, endAdj, ok\n}\n\n")
		name = body
	}
	fmt.Fprintf(m, "// %s, evaluated in the fast tier of Parse (design record 092).\nfunc %s(p *Parser, pos, adj int) (*StoredNode, int, int, bool) {\n", r.Name, name)
	if !n.memoized() {
		m.WriteString(g.fastUnit(r, "units", "poll"))
	}
	if fastLowerings["nesting"] {
		m.WriteString(enterRec(r))
	}
	if used["src"] {
		m.WriteString("\tsrc := p.Src\n")
	}
	m.WriteString(varLinesExcept(vs, nil, quiet))
	m.WriteString(door)
	m.WriteString(res.Text)
	m.WriteString("}\n\n")
}

// threshold makes the returns that t prints store the result of a long evaluation of the function's rule, if it is a
// threshold rule, as a threshold entry, and returns the statements before the body, after the locals of the function:
// its start, the local that says whether the evaluation was long, and the lookup of an entry, at a start that the
// start table marks. It does nothing for any other rule.
func (np *fastNodePrinter) threshold(t *Target) string {
	g, r := np.g, np.n.r
	pol := g.Core().Rules[r.ID].Policy
	if !pol.Threshold {
		return ""
	}
	np.begin, np.long, np.at = freshLocal(np.n.f, "begin"), freshLocal(np.n.f, "long"), freshLocal(np.n.f, "at")
	row := fmt.Sprintf("%s[%d]", g.tableVar(), r.ID)
	s := fmt.Sprintf("%s, %s, %s := pos, pos-adj, %t\n", np.begin, np.at, np.long, pol.StoreAll)
	if fastLowerings["thrStore"] {
		t.Return = func(vals []string) string {
			return fmt.Sprintf("if %s {\np.Pos = pos\np.FastThresholdNode(%s, %s, %s, %s)\n}\nreturn %s\n",
				np.long, row, np.begin, vals[0], vals[3], strings.Join(vals, ", "))
		}
	} else {
		s += "_, _ = " + np.begin + ", " + np.long + "\n"
	}
	if fastLowerings["thrDoor"] {
		s += fmt.Sprintf("if p.ThresholdMarked(pos) {\np.Pos = pos\nswitch v, door := p.FastLookupNode(%s); door {\ncase FastMatched:\npos, adj = p.FastMoved()\nreturn v, pos, adj, true\ncase FastFailed:\nreturn nil, pos, adj, false\n}\n}\n", row)
	}
	return s
}

// host returns the statements that make the call text of the host with the position in it, and with moves read
// back a position that the call moved, whose continuation bytes the host counts.
func (np *fastNodePrinter) host(text string, moves bool) string {
	s := text
	if fastNodeLowerings["nodeSync"] {
		s = "p.Pos = pos\n" + text
	}
	if moves && fastNodeLowerings["nodeMoved"] {
		s += "\nif p.Pos != pos {\npos, adj = p.FastMoved()\n}"
	}
	return s
}

// startOf returns the position of the start of the range that the call c takes (fastNodeStarts), and its operands
// without the companion of the start.
func startOf(c *code.Call, args []string) (string, []string) {
	last := len(args) - 1
	if !fastNodeLowerings["nodeStart"] {
		return "int32(" + args[fastNodeStarts[c.Callee]] + "-0*" + args[last] + ")", args[:last]
	}
	return "int32(" + args[fastNodeStarts[c.Callee]] + "-" + args[last] + ")", args[:last]
}

// fastEnd is the position of pos.
const fastEnd = "int32(pos-adj)"

// target returns the Go implementation of the operations of the fast tier of Parse.
func (np *fastNodePrinter) target() *Target {
	t := np.exact.target()
	t.Reg = func(name string) string {
		return map[string]string{prim.Pos: "pos", fastAdj: "adj", fastDepth: "p.Depth"}[name]
	}
	t.Op = np.op
	t.Negate = func(c *code.Call, args []string) (string, bool) {
		switch c.Callee {
		case prim.OpAtEnd, prim.OpAtAnchor, prim.OpInClass:
			return np.negate(c, args), true
		}
		s := np.op(c, args)
		if !code.Atomic(s) {
			s = "(" + s + ")"
		}
		return "!" + s, true
	}
	t.Scan = nil
	t.Run = np.run
	t.Stmt = func(c *code.Call, args []string, dst []string, define bool) (string, bool) {
		assign := func(s string) string {
			if len(dst) == 0 {
				return s
			}
			op := " = "
			if define {
				op = " := "
			}
			return strings.Join(dst, ", ") + op + s
		}
		// An action expression has statements of its own before its value.
		text := func() string {
			s := assign(np.op(c, args))
			if pre := np.exact.pre; pre != "" {
				np.exact.pre = ""
				return "{ " + pre + s + "\n}"
			}
			return s
		}
		switch {
		case c.Callee == prim.OpPeek:
			peek := "FastPeekValid"
			if !fastNodeLowerings["nodeValid"] {
				peek = "FastPeek"
			}
			return fmt.Sprintf("if pos < len(src) && src[pos] < 0x80 {\n%[1]s, %[2]s, %[3]s = rune(src[pos]), 1, true\n} else {\n%[1]s, %[2]s, %[3]s = p.%[4]s(pos)\n}", dst[0], dst[1], dst[2], peek), true
		case c.Callee == prim.OpAppend:
			return np.exact.appendText(c, args), true
		case c.Callee == prim.OpRunWalked:
			return fmt.Sprintf("if pos-%[1]s >= RunHotSpan {\np.Pos = pos\np.RunWalked(%[2]d, %[1]s)\n}", args[0], c.Imm.(prim.Site)), true
		case fastNodeMoves[c.Callee]:
			return np.host(text(), true), true
		case fastNodeReads[c.Callee]:
			return np.host(text(), false), true
		case c.Callee == prim.OpEval, np.exact.pre != "":
			return text(), true
		}
		return "", false
	}
	return t
}

// op returns the Go text of the call c of an operation of the fast tier of Parse with the printed arguments args.
func (np *fastNodePrinter) op(c *code.Call, args []string) string {
	g := np.g
	var from string // the start of a range
	if _, ok := fastNodeStarts[c.Callee]; ok {
		from, args = startOf(c, args)
	}
	switch c.Callee {
	case prim.OpReach:
		pos := "pos-adj"
		if !fastLowerings["thrUnits"] {
			pos = "pos"
		}
		return thresholdReach(np.long, np.at, args[0], pos, "")
	case prim.OpAdvance:
		s := np.fastPrinter.op(c, args)
		if n, ok := c.Args[0].(*code.Const); ok {
			if k := n.Value.(int64); k > 1 {
				s += fmt.Sprintf("\nadj += %d &^ p.WideMask", k-1)
			}
			return s
		}
		return s + "\nadj += (" + args[0] + " - 1) &^ p.WideMask"
	case prim.OpAdvanceLit:
		s, text := np.fastPrinter.op(c, args), c.Imm.(prim.Lit).Text
		if wide := len(text) - utf8.RuneCountInString(text); wide > 0 {
			s += fmt.Sprintf("\nadj += %d &^ p.WideMask", wide)
		}
		return s
	case prim.OpMatchLit:
		lit := c.Imm.(prim.Lit)
		text := lit.Text
		if lit.Fold {
			text = string(common.FoldedRunes([]rune(text)))
		}
		return fmt.Sprintf("p.FastLiteralAt(%s, pos, adj, %t)", g.literal(text), lit.Fold && fastLowerings["fold"])
	case prim.OpCallRule:
		return fastNodeFunc(g.RuleOf(c.Imm.(prim.RuleCall).Rule).ID) + "(p, pos, adj)"
	case prim.OpText:
		return "src[" + args[0] + ":pos]"
	case prim.OpTextOf:
		return "src[" + args[0] + ":" + args[1] + "]"
	case prim.OpLiteralText:
		// Only a parse in bytes takes the input for the text of a folded literal, whose length differs.
		return fmt.Sprintf("p.FastLiteralText(%s, pos, %q)", args[0], string(c.Imm.(prim.Chars)))
	case prim.OpNewTerminalNode:
		return fmt.Sprintf("p.NewTerminalOrdinary(%s, %s, %s, %s)", from, fastEnd, args[1], terminalFlags(bool(c.Imm.(prim.Own))))
	case prim.OpNewBranchNode:
		imm := c.Imm.(prim.Branch)
		kind, flags := "SeqKind", "0"
		if imm.List {
			kind = "ListKind"
		}
		if imm.Own {
			flags = "FlagOwn"
		}
		return fmt.Sprintf("p.NewBranchOrdinary(%s, %s, %s, %s, %s)", kind, from, fastEnd, args[1], flags)
	case prim.OpTextValue:
		return fmt.Sprintf("p.FinishText(%s[%d], %s, %s, src[%s:pos])", g.tableVar(), int(c.Imm.(prim.RuleOf)), from, fastEnd, args[0])
	case prim.OpEval:
		// The only action of the function is that of the rule's end, whose result keeps its type.
		x := c.Imm.(prim.Action)
		defer np.exact.caps(x.Names, args[1:])()
		if d := np.n.direct; d != nil {
			stmts, res := np.directStmts(d)
			np.exact.pre += stmts
			return res
		}
		stmts, res := g.actionStmts(x.Action, check.NewScope(), nil, true)
		np.exact.pre += stmts
		return res
	case prim.OpFinishMade:
		if d := np.n.direct; d != nil && d.final {
			return args[0]
		}
		return fmt.Sprintf("p.FinishMade(%s, %s, %s)", args[0], from, fastEnd)
	case prim.OpFinishRead, prim.OpBox:
		if d := np.n.direct; d != nil && d.final {
			return args[0]
		}
		name := "FinishRead"
		if c.Callee == prim.OpBox {
			name = "FinishBox"
		}
		return fmt.Sprintf("p.%s(%s, %s, %s)", name, args[0], from, fastEnd)
	case prim.OpUseCtx:
		return fmt.Sprintf("p.LineCtx(%s, %s)", from, fastEnd)
	case prim.OpAttachFrame:
		x := c.Imm.(prim.Attach)
		return fmt.Sprintf("p.FastAttach(%s, %s, %s, %s, %t, %s)", args[0], np.exact.scopeNames(x.Names), from, fastEnd, x.Own, strings.Join(args[2:], ", "))
	case prim.OpPred:
		x := c.Imm.(prim.Predicate)
		vals := slices.Clone(args)
		for i, a := range vals {
			if a == "nil" {
				vals[i] = "(*StoredNode)(nil)"
			}
		}
		defer np.exact.caps(x.Names, vals)()
		s := fmt.Sprintf("p.Predicate(func(c *%s) (any, any) { %s })", g.ctxType(), g.actionBody(x.Action, check.NewScope(), nil))
		for _, id := range freeIdents(s) {
			np.inner[id]++
		}
		return s
	}
	return np.fastPrinter.op(c, args)
}

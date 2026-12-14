package print

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	"syntaxir.dev/sxir/internal/ir/code"
	"syntaxir.dev/sxir/internal/ir/code/action"
	"syntaxir.dev/sxir/internal/ir/code/exec/prim"
	"syntaxir.dev/sxir/internal/ir/code/flow"
	"syntaxir.dev/sxir/internal/ir/core"
	"syntaxir.dev/sxir/internal/middleend/fastsubset"
)

// The captures and predicates of the fast tier (design record 098, stage F1).
//
// The fast tier builds no value. Its copy of a lowered function drops every operation that builds a
// value, a frame or an expectation record (fastValues), which counts nothing and cannot fail in a
// recognizer whose captures read by predicates run no action (fastsubset). It keeps:
//   - the slots that the in-place predicates of the function read, as offsets in locals of their
//     frame: the start and the end of the capture's match, the iteration count of a captured
//     repetition and whether the slot is set. The frame current at each capture and predicate is
//     found by the control flow of the function, and one reached in different frames is outside
//     the subset (frames). A new frame (newFrame) and the clearing of the frame of a projected
//     repetition for each iteration (clearVals) unset them, and a mark that restores the captures
//     (markState with the trail) saves them, which its reset restores;
//   - the effects of the value operations on the records of sites: the end of a walk of a scan site
//     that builds its elements (scanKids) is that of the value-free walk (scanEnd), and the walks of
//     run sites that build values keep their elements, one nil for each iteration, whose number is
//     the count of the list (skipValue, skipKids);
//   - the count of the elements gathered on the stack (pushKid, kidsLen, kids, dropKids), in the
//     local fastKids, which gives the iteration count of a list.
//
// A predicate is printed in place from its Core action expression over the offsets (fastPred), with
// the units of its string comparisons; one that compares the text of a capture with literals
// dispatches on the text without limit controls, as the exact tier does (predExpr). A function that reads a value the fast tier does not hold is
// outside the subset.

// fastKids is the local of the fast tier that counts the elements gathered on the stack.
const fastKids = "fastKids"

// fastSlot is a capture slot of a frame of a function of the fast tier: the frame is the local of
// the newFrame that made it, or "" for the function's own frame.
type fastSlot struct {
	frame string
	slot  int
}

// fastOffsets returns the locals that hold the slot s as offsets: its start, end, iteration count
// and whether it is set.
func fastOffsets(s fastSlot) (start, end, count, set string) {
	b := strconv.Itoa(s.slot)
	if s.frame != "" {
		b = s.frame + "_" + b
	}
	return "cs" + b, "ce" + b, "cn" + b, "cv" + b
}

// fastPred is a predicate printed in place: its Core predicate and the frame whose slots it reads.
type fastPred struct {
	pred  *core.Pred
	frame string
	// dispatch, if not nil, is the text dispatch of the predicate, which the exact tier's lowering
	// of it holds (G070, actionpass.TextDispatch).
	dispatch *fastDispatch
}

// fastDispatch is the text dispatch of a predicate that compares the text of the slot with the
// literals lits, in the order of the exact tier's dispatch (action.Membership).
type fastDispatch struct {
	slot int
	lits []string
}

// fastValuer rewrites the copy of one lowered function (fastValues).
type fastValuer struct {
	g   *Generator
	sub *fastsubset.Analysis
	f   *code.Func
	// frameOf is the frame current at each call of pred and setCapture.
	frameOf map[*code.Call]string
	// need holds the slots that the predicates read, with how len of each is computed.
	need map[fastSlot]fastsubset.LenKind
	// slots are the slots of need in a fixed order.
	slots []fastSlot
	// trail holds the marks that restore the captures; marks, the same in the order of the function.
	trail map[string]bool
	marks []string
	// counts are the locals of the iteration counts of list values, by the value's local.
	counts map[string]string
	preds  map[*code.Call]*fastPred
	// counting is whether the function counts the elements of its lists: whether a predicate reads
	// the length of a list node that it captures.
	counting bool
	added    []code.Param
	why      string
}

func (v *fastValuer) fail(format string, args ...any) {
	if v.why == "" {
		v.why = fmt.Sprintf(format, args...)
	}
}

// fastValues rewrites f, the copy of a lowered function of the recognizer, to build no value, and
// returns the predicates that it prints in place and how len of each slot they read is computed, or
// why the function is outside the subset.
func (g *Generator) fastValues(f *code.Func, sub *fastsubset.Analysis) (map[*code.Call]*fastPred, map[fastSlot]fastsubset.LenKind, string) {
	v := &fastValuer{g: g, sub: sub, f: f, frameOf: map[*code.Call]string{}, need: map[fastSlot]fastsubset.LenKind{},
		trail: map[string]bool{}, counts: map[string]string{}, preds: map[*code.Call]*fastPred{}}
	v.scan()
	if v.why != "" {
		return nil, nil, v.why
	}
	v.block(f.Body)
	if v.why != "" {
		return nil, nil, v.why
	}
	v.locals()
	return v.preds, v.need, v.why
}

// fastFrameConflict is the frame of a point that paths reach with different current frames.
const fastFrameConflict = "?"

// fastFrameFlow follows the current frame through the control flow of a function (fastValuer.frames):
// a frame is a local that newFrame made, "" the frame that the function was called in, or
// fastFrameConflict. A point that two paths reach with different frames takes fastFrameConflict.
type fastFrameFlow struct {
	v *fastValuer
	// made holds the locals that hold a frame that the function made; saved, the frame that each
	// local that saved the current frame (frame()) holds, and savedAt the one statement that saves
	// it.
	made    map[string]bool
	saved   map[string]string
	savedAt map[string]*code.Set
	// exits, breaks and continues hold the frames with which the exits, breaks and continues to
	// each label leave.
	exits, breaks, continues map[string][]string
}

// join returns the frame of a point that paths with the frames fs reach, and whether one reaches it.
func (*fastFrameFlow) join(fs ...string) (string, bool) {
	out, live := "", false
	for _, f := range fs {
		switch {
		case !live:
			out, live = f, true
		case f != out:
			out = fastFrameConflict
		}
	}
	return out, live
}

// frames finds the frame current at each call of pred and setCapture by the control flow of the
// function, not the order of its statements, and fails when one is reached with different frames:
// the predicate would then read slots that the exact tier does not.
func (v *fastValuer) frames() {
	ff := &fastFrameFlow{v: v, made: map[string]bool{}, saved: map[string]string{}, savedAt: map[string]*code.Set{},
		exits: map[string][]string{}, breaks: map[string][]string{}, continues: map[string][]string{}}
	ff.block(v.f.Body, "", true)
	for c, f := range v.frameOf {
		if f == fastFrameConflict {
			v.fail("a %s reached in different frames", strings.TrimPrefix(c.Callee, "runtime."))
			return
		}
	}
}

// block follows the frame through b, entered with the frame cur if live, and returns the frame
// with which control leaves its end or an exit to its label.
func (ff *fastFrameFlow) block(b *code.Block, cur string, live bool) (string, bool) {
	if b == nil {
		return cur, live
	}
	if b.Label != "" {
		ff.exits[b.Label] = nil
	}
	for _, st := range b.Stmts {
		if live {
			cur, live = ff.stmt(st, cur)
		}
	}
	if b.Label == "" {
		return cur, live
	}
	in := ff.exits[b.Label]
	if live {
		in = append(in, cur)
	}
	return ff.join(in...)
}

// stmt follows the frame through st, entered with the frame cur.
func (ff *fastFrameFlow) stmt(st code.Stmt, cur string) (string, bool) {
	switch s := st.(type) {
	case *code.Block:
		return ff.block(s, cur, true)
	case *code.If:
		if s.Init != nil {
			ff.exprs(cur, s.Init.Values...)
		}
		ff.exprs(cur, s.Cond)
		t, tl := ff.block(s.Then, cur, true)
		e, el := ff.block(s.Else, cur, true)
		var in []string
		if tl {
			in = append(in, t)
		}
		if el {
			in = append(in, e)
		}
		return ff.join(in...)
	case *code.Loop:
		return ff.loop(s, cur)
	case *code.Exit:
		ff.exits[s.Label] = append(ff.exits[s.Label], cur)
		return cur, false
	case *code.Break:
		ff.breaks[s.Label] = append(ff.breaks[s.Label], cur)
		return cur, false
	case *code.Continue:
		ff.continues[s.Label] = append(ff.continues[s.Label], cur)
		return cur, false
	case *code.Return:
		ff.exprs(cur, s.Values...)
		return cur, false
	case *code.Protect:
		// The cleanup runs after the body however it ends, its exits and returns included, so it
		// may not depend on the frame: it holds no operation on frames or captures and no
		// predicate.
		code.Walk(s.Finally, nil, func(e code.Expr) {
			if c, ok := e.(*code.Call); ok {
				switch c.Callee {
				case prim.OpFrame, prim.OpSetFrame, prim.OpNewFrame, prim.OpClearVals, prim.OpSetCapture, prim.OpPred:
					ff.v.fail("the operation %s in a cleanup", strings.TrimPrefix(c.Callee, "runtime."))
				}
			}
		})
		return ff.block(s.Body, cur, true)
	case *code.Set:
		ff.exprs(cur, s.Values...)
		for i, x := range s.Values {
			c, ok := x.(*code.Call)
			if !ok || i >= len(s.Dst) {
				continue
			}
			switch c.Callee {
			case prim.OpFrame:
				// A local saves the frame at one statement only; on the paths that reach it again (a
				// loop) it holds one frame only if they agree.
				name := s.Dst[i].Name
				if at, ok := ff.savedAt[name]; ok && at != s {
					ff.v.fail("a local that saves the frame at two points")
				}
				ff.savedAt[name] = s
				f, ok := ff.saved[name]
				if !ok {
					f = cur
				}
				ff.saved[name], _ = ff.join(f, cur)
			case prim.OpNewFrame:
				ff.made[s.Dst[i].Name] = true
			}
		}
		return cur, true
	case *code.Let:
		ff.exprs(cur, s.Value)
		return cur, true
	case *code.Do:
		ff.exprs(cur, s.Call)
		if s.Call.Callee != prim.OpSetFrame {
			return cur, true
		}
		l, ok := s.Call.Args[0].(*code.Local)
		switch {
		case !ok:
			ff.v.fail("a frame that is no local")
		case ff.made[l.Name]:
			return l.Name, true
		default:
			f, ok := ff.saved[l.Name]
			if !ok {
				ff.v.fail("a frame that the function did not save")
			}
			return f, true
		}
		return cur, true
	case *code.Assert:
		ff.exprs(cur, s.Cond)
		return cur, true
	}
	return cur, true
}

// loop follows the frame through the loop s, entered with the frame cur: its body is followed again
// with the frames that its continues and its end bring back until they agree.
func (ff *fastFrameFlow) loop(s *code.Loop, cur string) (string, bool) {
	if s.Init != nil {
		ff.exprs(cur, s.Init.Values...)
	}
	entry := cur
	for {
		ff.breaks[s.Label], ff.continues[s.Label], ff.exits[s.Label] = nil, nil, nil
		ff.exprs(entry, s.Cond)
		end, live := ff.block(s.Body, entry, true)
		back := append([]string{entry}, ff.continues[s.Label]...)
		if live {
			back = append(back, end)
		}
		if s.Post != nil {
			ff.exprs(entry, s.Post.Values...)
		}
		next, _ := ff.join(back...)
		if next == entry {
			break
		}
		entry = next
	}
	out := append(ff.breaks[s.Label], ff.exits[s.Label]...)
	if s.Cond != nil {
		out = append(out, entry)
	}
	return ff.join(out...)
}

// exprs records the frame cur at the calls of pred and setCapture in xs.
func (ff *fastFrameFlow) exprs(cur string, xs ...code.Expr) {
	for _, x := range xs {
		if x == nil {
			continue
		}
		code.Walk(&code.Block{Stmts: []code.Stmt{&code.Return{Values: []code.Expr{x}}}}, nil, func(e code.Expr) {
			if c, ok := e.(*code.Call); ok && (c.Callee == prim.OpSetCapture || c.Callee == prim.OpPred) {
				ff.v.frameOf[c] = cur
			}
		})
	}
}

// scan finds the frame current at each call of pred and setCapture (frames) and records the slots
// that the predicates read.
func (v *fastValuer) scan() {
	v.frames()
	if v.why != "" {
		return
	}
	code.Walk(v.f.Body, nil, func(e code.Expr) {
		if c, ok := e.(*code.Call); ok && c.Callee == prim.OpPred {
			v.pred(c, v.frameOf[c])
		}
	})
	slices.SortFunc(v.slots, func(a, b fastSlot) int {
		if c := strings.Compare(a.frame, b.frame); c != 0 {
			return c
		}
		return a.slot - b.slot
	})
	names, types := v.all()
	for i, n := range names {
		v.local(n, types[i])
	}
	// A call reads the offsets that its expression reads, which the analyses of the printer see as
	// its operands.
	for c, p := range v.preds {
		c.Args = nil
		for _, n := range fastReads(p.pred.Action, p.frame, v.need) {
			c.Args = append(c.Args, local(n))
		}
	}
}

// fastReads returns the offsets that the in-place expression t over the slots of the frame reads,
// as fastPrinter.actionExpr prints it.
func fastReads(t core.ActionExpr, frame string, lens map[fastSlot]fastsubset.LenKind) []string {
	var out []string
	var walk func(t core.ActionExpr)
	walk = func(t core.ActionExpr) {
		switch t := t.(type) {
		case *core.Builtin:
			s := fastSlot{frame, t.Args[0].(*core.SlotRef).Slot}
			start, end, count, _ := fastOffsets(s)
			if t.Func == "len" && lens[s] == fastsubset.LenList {
				out = append(out, count)
			} else {
				out = append(out, start, end)
			}
		case *core.Unary:
			walk(t.X)
		case *core.Binary:
			for _, side := range [][2]core.ActionExpr{{t.L, t.R}, {t.R, t.L}} {
				if c, ok := side[1].(*core.Const); ok && c.Value == nil && (t.Op == "==" || t.Op == "!=") {
					_, _, _, set := fastOffsets(fastSlot{frame, side[0].(*core.SlotRef).Slot})
					out = append(out, set)
					return
				}
			}
			walk(t.L)
			walk(t.R)
		}
	}
	walk(t)
	slices.Sort(out)
	return slices.Compact(out)
}

// pred records the predicate of the call c, which reads the frame cur, if it is in place.
func (v *fastValuer) pred(c *code.Call, cur string) {
	x := c.Imm.(prim.Predicate)
	site := v.g.ActionSite(x.Action)
	p, ok := site.Node.(*core.Pred)
	if !ok {
		v.fail("a predicate without its Core node")
		return
	}
	caps, ok := v.sub.InPlace[p]
	if !ok {
		v.fail("the predicate {%s}, which is outside the in-place fragment", core.ActionExprString(p.Action))
		return
	}
	if !x.Frame {
		v.fail("the predicate {%s}, over the captures of a local function", core.ActionExprString(p.Action))
		return
	}
	fp := &fastPred{pred: p, frame: cur}
	if _, f := v.g.SiteFunc(x.Action, false); f != nil && dispatches(f) {
		// The exact tier tests the text against the literals at once in a parse without limit
		// controls; the fast tier must do the same, with the same literals.
		slot, lits, ok := literalSet(p.Action)
		if !ok || !slices.Equal(lits, dispatchLits(f)) {
			v.fail("the predicate {%s}, whose text dispatch the fast tier does not print", core.ActionExprString(p.Action))
			return
		}
		fp.dispatch = &fastDispatch{slot: slot, lits: lits}
	}
	v.preds[c] = fp
	for _, k := range caps {
		s := fastSlot{cur, k.Slot}
		l, seen := v.need[s]
		if !seen {
			v.slots = append(v.slots, s)
		}
		if n := v.sub.Offsets[k]; n != fastsubset.LenNone {
			l = n
		}
		if l == fastsubset.LenList {
			v.counting = true
		}
		v.need[s] = l
	}
}

// fastDropped are the operations that the fast tier leaves out: they build values, frames and
// expectation records, which count nothing and cannot fail.
var fastDropped = map[string]bool{
	prim.OpNewVals: true, prim.OpAppend: true, prim.OpNewTerminalNode: true, prim.OpNewBranchNode: true,
	prim.OpStr: true, prim.OpText: true, prim.OpLiteralText: true, prim.OpTextValue: true, prim.OpNewMatch: true,
	prim.OpNewNode: true, prim.OpShapeSingle: true, prim.OpShapeCapture: true, prim.OpScopeValue: true,
	prim.OpAttachCaptures: true, prim.OpAttachFrame: true, prim.OpFrame: true, prim.OpNewFrame: true,
	prim.OpFrameVal: true, prim.OpConvertResult: true, prim.OpIsolate: true, prim.OpUnisolate: true,
	prim.OpSetFrame: true, prim.OpDeclareNames: true, prim.OpMergeExpected: true,
	prim.OpDropTrail: true, prim.OpFreeFrame: true, prim.OpUnfresh: true, prim.OpExpect: true,
}

// valueType reports whether t is the type of a local that the fast tier does not hold.
func valueType(t prim.Type) bool {
	switch t {
	case prim.TypeInt, prim.TypeBool, prim.TypeRune, prim.TypeMark:
		return false
	}
	return true
}

func (v *fastValuer) typeOf(name string) (prim.Type, bool) {
	for _, l := range v.f.Locals {
		if l.Name == name {
			return prim.TypeOf(l.Type), true
		}
	}
	return 0, false
}

func (v *fastValuer) local(name string, t code.Type) {
	if _, ok := v.typeOf(name); ok {
		return
	}
	v.f.Locals = append(v.f.Locals, code.Param{Name: name, Type: t})
	v.added = append(v.added, code.Param{Name: name, Type: t})
}

func assign(dst []string, vals ...code.Expr) *code.Set {
	s := &code.Set{Values: vals}
	for _, d := range dst {
		s.Dst = append(s.Dst, code.Place{Name: d})
	}
	return s
}

func local(name string) code.Expr { return &code.Local{Name: name} }

// all returns the offsets of every slot that the function holds, in a fixed order, with their types.
func (v *fastValuer) all() ([]string, []code.Type) {
	var names []string
	var types []code.Type
	for _, s := range v.slots {
		a, b, c, d := fastOffsets(s)
		names = append(names, a, b, c, d)
		types = append(types, code.TInt, code.TInt, code.TInt, code.TBool)
	}
	return names, types
}

// block rewrites the statements of b.
func (v *fastValuer) block(b *code.Block) {
	if b == nil {
		return
	}
	var out []code.Stmt
	for _, st := range b.Stmts {
		out = append(out, v.stmt(st)...)
	}
	b.Stmts = out
}

// stmt returns the statements that st is rewritten to.
func (v *fastValuer) stmt(st code.Stmt) []code.Stmt {
	switch s := st.(type) {
	case *code.Block:
		v.block(s)
	case *code.Loop:
		v.block(s.Body)
		if s.Init != nil && len(v.set(s.Init)) != 1 || s.Post != nil && len(v.set(s.Post)) != 1 {
			v.fail("a loop header that builds a value")
		}
		s.Cond = v.expr(s.Cond)
	case *code.If:
		if s.Init != nil {
			if r := v.set(s.Init); len(r) != 1 || r[0] != s.Init {
				v.fail("a condition that builds a value")
			}
		}
		s.Cond = v.expr(s.Cond)
		v.block(s.Then)
		v.block(s.Else)
	case *code.Set:
		return v.set(s)
	case *code.Do:
		return v.do(s)
	case *code.Return:
		if len(s.Values) == 2 {
			// The value of a framed function, which fastRewrite replaces with its end.
			s.Values[0] = &code.Reg{Name: prim.Pos}
		}
		for i, x := range s.Values {
			s.Values[i] = v.expr(x)
		}
	}
	return []code.Stmt{st}
}

// expr rewrites the reads of the count of gathered elements in x.
func (v *fastValuer) expr(x code.Expr) code.Expr {
	switch e := x.(type) {
	case *code.Call:
		if e.Callee == prim.OpKidsLen {
			if !v.counting {
				return code.Int(0)
			}
			v.local(fastKids, code.TInt)
			return local(fastKids)
		}
		for i, a := range e.Args {
			e.Args[i] = v.expr(a)
		}
	case *code.Unary:
		e.X = v.expr(e.X)
	case *code.Binary:
		e.X, e.Y = v.expr(e.X), v.expr(e.Y)
	}
	return x
}

// do rewrites a call made for its effects.
func (v *fastValuer) do(s *code.Do) []code.Stmt {
	c := s.Call
	switch c.Callee {
	case prim.OpPushKid:
		if !v.counting {
			return nil
		}
		v.local(fastKids, code.TInt)
		return []code.Stmt{assign([]string{fastKids}, code.Add(local(fastKids), code.Int(1)))}
	case prim.OpDropKids:
		if !v.counting {
			return nil
		}
		v.local(fastKids, code.TInt)
		return []code.Stmt{assign([]string{fastKids}, v.expr(c.Args[0]))}
	case prim.OpSetCapture:
		return v.setCapture(c)
	case prim.OpClearVals:
		if !fastLowerings["clearFrame"] {
			return nil
		}
		l, ok := c.Args[0].(*code.Local)
		if !ok {
			v.fail("a cleared frame that is no local")
			return nil
		}
		return v.unset(l.Name)
	case prim.OpSkipValue:
		// The element of the iteration, which the fast tier does not build: a nil takes its place.
		c.Args = nil
		return []code.Stmt{s}
	case prim.OpReset:
		out := []code.Stmt{s}
		if m, ok := c.Args[0].(*code.Local); ok && v.trail[m.Name] && fastLowerings["restore"] {
			// The reset restores the slots of every frame, as the trail does. A predicate reads only
			// those of the frame current at the reset before they are set again: a frame entered
			// after the mark is opened (newFrame) or cleared (clearVals) again before a predicate
			// reads it.
			mark := m.Name
			if !fastLowerings["restoreMark"] {
				for _, o := range v.marks {
					if o != m.Name {
						mark = o
						break
					}
				}
			}
			var names []string
			var saved []code.Expr
			for _, s := range v.slots {
				a, b, cn, d := fastOffsets(s)
				for _, n := range []string{a, b, cn, d} {
					names = append(names, n)
					saved = append(saved, local(mark+"_"+n))
				}
			}
			if len(names) > 0 {
				out = append(out, assign(names, saved...))
			}
		}
		return out
	}
	if fastDropped[c.Callee] {
		return nil
	}
	for i, a := range c.Args {
		c.Args[i] = v.expr(a)
	}
	return []code.Stmt{s}
}

// setCapture rewrites the setting of a slot: a slot that a predicate reads gets the offsets of the
// match, and the others are left out.
func (v *fastValuer) setCapture(c *code.Call) []code.Stmt {
	x := c.Imm.(prim.Captured)
	s := fastSlot{v.frameOf[c], int(x.Slot)}
	kind, ok := v.need[s]
	if !ok {
		return nil
	}
	if x.Start == "" {
		v.fail("a capture whose match has no start")
		return nil
	}
	if t, ok := v.typeOf(x.Start); !ok || t != prim.TypeInt {
		v.fail("a capture whose start is no local position")
		return nil
	}
	start, end, count, set := fastOffsets(s)
	vals := []code.Expr{local(x.Start), &code.Reg{Name: prim.Pos}, code.Int(0), code.BoolC(fastLowerings["setFlag"])}
	if kind == fastsubset.LenList {
		l, ok := c.Args[0].(*code.Local)
		n, counted := "", false
		if ok {
			n, counted = v.counts[l.Name]
		}
		if !counted {
			v.fail("a captured list whose count is not kept")
			return nil
		}
		vals[2] = local(n)
	}
	var out []code.Stmt
	for i, n := range []string{start, end, count, set} {
		out = append(out, assign([]string{n}, vals[i]))
	}
	return out
}

// set rewrites an assignment.
func (v *fastValuer) set(s *code.Set) []code.Stmt {
	// One call of several results.
	if len(s.Values) == 1 && len(s.Dst) > 1 {
		c, ok := s.Values[0].(*code.Call)
		if ok && fastDropped[c.Callee] {
			return nil
		}
		if ok && c.Callee == prim.OpCallRule {
			// The fast tier's call of a rule gives its end, not its value (posResult).
			s.Dst[0] = code.Place{Name: prim.Pos, Reg: true}
		}
		s.Values[0] = v.expr(s.Values[0])
		return []code.Stmt{s}
	}
	var dst []code.Place
	var vals []code.Expr
	var after []code.Stmt
	for i, x := range s.Values {
		d := s.Dst[i]
		keep, more := v.value(d, x)
		after = append(after, more...)
		if keep != nil {
			dst, vals = append(dst, d), append(vals, keep)
		}
	}
	var out []code.Stmt
	if len(dst) > 0 {
		s.Dst, s.Values = dst, vals
		out = append(out, s)
	}
	return append(out, after...)
}

// value rewrites the assignment of x to d: it returns the value that d keeps, or nil if the
// assignment is left out, and the statements that follow it.
func (v *fastValuer) value(d code.Place, x code.Expr) (code.Expr, []code.Stmt) {
	if !d.Reg && d.Name != "" {
		if t, ok := v.typeOf(d.Name); ok && valueType(t) {
			return nil, v.built(d.Name, x)
		}
	}
	if c, ok := x.(*code.Call); ok && c.Callee == prim.OpMarkState && c.Imm.(prim.StateMark).Trail && len(v.slots) > 0 {
		names, types := v.all()
		var saved []string
		var cur []code.Expr
		for i, n := range names {
			v.local(d.Name+"_"+n, types[i])
			saved = append(saved, d.Name+"_"+n)
			cur = append(cur, local(n))
		}
		if !v.trail[d.Name] {
			v.trail[d.Name] = true
			v.marks = append(v.marks, d.Name)
		}
		return x, []code.Stmt{assign(saved, cur...)}
	}
	return v.expr(x), nil
}

// built rewrites the assignment of x to the local name, which holds a value, a frame or an
// expectation record: it returns the statements that keep the effects that the fast tier needs of
// it.
func (v *fastValuer) built(name string, x code.Expr) []code.Stmt {
	c, ok := x.(*code.Call)
	if !ok {
		// A copy of a value, or the null value.
		return nil
	}
	switch c.Callee {
	case prim.OpNewFrame:
		// The frame's slots start unset.
		return v.unset(name)
	case prim.OpNewBranchNode:
		if c.Imm.(prim.List) {
			return v.list(name, c.Args[1])
		}
		return nil
	case prim.OpSkipKids:
		return v.list(name, c)
	}
	if fastDropped[c.Callee] {
		return nil
	}
	v.fail("the value of the operation %s", strings.TrimPrefix(c.Callee, "runtime."))
	return nil
}

// unset returns the statements that make the slots of the frame that the function holds unset: at
// a new frame, and at each element of a projected repetition, whose frame is made once and
// cleared for each element (clearVals).
func (v *fastValuer) unset(frame string) []code.Stmt {
	var out []code.Stmt
	for _, s := range v.slots {
		if s.frame == frame && fastLowerings["frameReset"] {
			a, b, cn, d := fastOffsets(s)
			for i, n := range []string{a, b, cn, d} {
				out = append(out, assign([]string{n}, []code.Expr{code.Int(0), code.Int(0), code.Int(0), code.BoolC(false)}[i]))
			}
		}
	}
	return out
}

// list rewrites the gathering of the elements kids of the list value name: it keeps the count of
// the elements in a local of its own and the effects of the gathering on the records of sites.
func (v *fastValuer) list(name string, kids code.Expr) []code.Stmt {
	c, ok := kids.(*code.Call)
	if !ok {
		v.fail("a list of a value")
		return nil
	}
	n := "n" + name
	// count returns the statements that set the count of the list to x and the stack of the
	// gathered elements back to base, in a function that counts them.
	count := func(x, base code.Expr) []code.Stmt {
		if !v.counting {
			return nil
		}
		v.counts[name] = n
		v.local(n, code.TInt)
		v.local(fastKids, code.TInt)
		return []code.Stmt{assign([]string{n}, x), assign([]string{fastKids}, base)}
	}
	switch c.Callee {
	case prim.OpKids:
		base := v.expr(c.Args[0])
		return count(code.Bin("-", local(fastKids), base), base)
	case prim.OpScanKids:
		// The walk ends as the value-free walk of the site does (Parser.ScanKids, Parser.ScanEnd).
		start, base, n := v.expr(c.Args[0]), v.expr(c.Args[1]), v.expr(c.Args[2])
		threshold := int64(flow.ScanHotSpan - 1)
		if !fastLowerings["scanThreshold"] {
			threshold++
		}
		end := &code.If{Cond: code.Lt(code.Int(threshold), n), Then: &code.Block{Stmts: []code.Stmt{
			&code.Do{Call: &code.Call{Callee: prim.OpScanEnd, Imm: c.Imm, Args: []code.Expr{start, n}}}}}}
		var out []code.Stmt
		if fastLowerings["scanEnd"] {
			out = append(out, end)
		}
		if !fastLowerings["hitCount"] {
			// The elements that the walk matched itself, which leave out those of a record it took.
			return append(out, count(code.Bin("-", local(fastKids), base), base)...)
		}
		return append(out, count(n, base)...)
	case prim.OpSkipKids:
		// The elements of the walk, one for each iteration, those of its records included.
		if !v.counting {
			return []code.Stmt{&code.Do{Call: c}}
		}
		v.counts[name] = n
		v.local(n, code.TInt)
		if !fastLowerings["walkCount"] {
			return []code.Stmt{&code.Do{Call: c}, assign([]string{n}, code.Int(0))}
		}
		return []code.Stmt{assign([]string{n}, c)}
	}
	v.fail("a list of the operation %s", strings.TrimPrefix(c.Callee, "runtime."))
	return nil
}

// locals keeps the locals of the function that its rewritten body names, adds the ones it made and
// checks that no value is left.
func (v *fastValuer) locals() {
	named := map[string]bool{}
	note := func(e code.Expr) {
		if l, ok := e.(*code.Local); ok {
			named[l.Name] = true
		}
	}
	code.Walk(v.f.Body, func(st code.Stmt) {
		var dst []code.Place
		switch s := st.(type) {
		case *code.Set:
			dst = s.Dst
		case *code.Loop:
			for _, x := range []*code.Set{s.Init, s.Post} {
				if x != nil {
					dst = append(dst, x.Dst...)
				}
			}
		case *code.If:
			if s.Init != nil {
				dst = s.Init.Dst
			}
		case *code.Let:
			for _, n := range s.Names {
				named[n] = true
			}
		}
		for _, d := range dst {
			if !d.Reg && d.Name != "" {
				named[d.Name] = true
			}
		}
	}, note)
	a := prim.AttrsOf(v.f)
	for _, l := range v.f.Locals {
		if named[l.Name] && valueType(prim.TypeOf(l.Type)) && l.Name != a.Result {
			v.fail("the local %s, which holds a value", l.Name)
			return
		}
	}
	var vars []string
	for _, n := range a.Vars {
		if named[n] {
			vars = append(vars, n)
		}
	}
	for _, l := range v.added {
		vars = append(vars, l.Name)
	}
	a.Vars = vars
}

// predExpr returns the Go expression of the in-place predicate p: its action expression over the
// offsets of the slots of its frame, with the units of its string comparisons, counted in its order
// of evaluation.
func (fp *fastPrinter) predExpr(p *fastPred) string {
	s, _ := fp.actionExpr(p.pred.Action, p.frame)
	if p.dispatch == nil {
		return s
	}
	slot, lits := p.dispatch.slot, p.dispatch.lits
	// A predicate that compares the text of one capture with literals tests, as the exact tier's
	// text dispatch does (G070, actionpass.TextDispatch), the text against the literals at once in
	// a parse without limit controls, which counts no unit of the comparisons, and evaluates the
	// comparisons as written otherwise, each counting its units.
	start, end, _, _ := fastOffsets(fastSlot{p.frame, slot})
	var cases []string
	for _, l := range lits {
		cases = append(cases, strconv.Quote(l))
	}
	if !fastLowerings["dispatchLiterals"] && len(cases) > 1 {
		cases = cases[:len(cases)-1]
	}
	cond := "p.Control == nil"
	if !fastLowerings["dispatchUncontrolled"] {
		cond = "true"
	}
	return fmt.Sprintf("func() bool {\nif %s {\nswitch %s {\ncase %s:\nreturn true\n}\nreturn false\n}\nreturn %s\n}()",
		cond, fastText(start, end), strings.Join(cases, ", "), s)
}

// actionExpr returns the Go text of the expression t of the in-place fragment over the slots of the
// frame, and its kind: "string", "int" or "bool".
func (fp *fastPrinter) actionExpr(t core.ActionExpr, frame string) (string, string) {
	switch t := t.(type) {
	case *core.Const:
		switch x := t.Value.(type) {
		case string:
			return strconv.Quote(x), "string"
		case int:
			return strconv.Itoa(x), "int"
		case bool:
			return strconv.FormatBool(x), "bool"
		}
	case *core.Builtin:
		ref := t.Args[0].(*core.SlotRef)
		start, end, count, _ := fastOffsets(fastSlot{frame, ref.Slot})
		switch {
		case t.Func == "text":
			// The text of the range is the text of its node: the input, decoded as the node's is.
			return fastText(start, end), "string"
		case fp.lenOf(frame, ref.Slot) == fastsubset.LenList:
			return count, "int"
		case !fastLowerings["positions"]:
			return fmt.Sprintf("(%s - %s)", end, start), "int"
		default:
			// The length of a string node is that of its range in positions.
			return fmt.Sprintf("int(p.At(%s)-p.At(%s))", end, start), "int"
		}
	case *core.Unary:
		x, k := fp.actionExpr(t.X, frame)
		return fmt.Sprintf("%s(%s)", t.Op, x), k
	case *core.Binary:
		return fp.binaryExpr(t, frame)
	}
	panic(fmt.Sprintf("internal error: the action expression %s is outside the in-place fragment", core.ActionExprString(t)))
}

// lenOf returns how len of the slot of the frame is computed.
func (fp *fastPrinter) lenOf(frame string, slot int) fastsubset.LenKind {
	return fp.lens[fastSlot{frame, slot}]
}

// dispatches reports whether the lowered action expression f tests the text of a capture against
// literals at once in a parse without limit controls (action.uncontrolled).
func dispatches(f *code.Func) bool {
	found := false
	code.Walk(f.Body, nil, func(e code.Expr) {
		if c, ok := e.(*code.Call); ok && c.Callee == action.OpActionUncontrolled {
			found = true
		}
	})
	return found
}

// dispatchLits returns the literals that the text dispatch of the lowered action expression f tests
// the text against (action.textIn).
func dispatchLits(f *code.Func) []string {
	var lits []string
	code.Walk(f.Body, nil, func(e code.Expr) {
		if c, ok := e.(*code.Call); ok && c.Callee == action.OpActionTextIn {
			lits = c.Imm.([]string)
		}
	})
	return lits
}

// literalSet reports whether t compares the text of one capture with string literals,
// text($x) == "a" || text($x) == "b" || ..., as the exact tier's text dispatch takes a predicate
// (actionlower's textMembership): it returns the slot and the distinct literals in the order
// written.
func literalSet(t core.ActionExpr) (slot int, lits []string, ok bool) {
	slot = -1
	var walk func(x core.ActionExpr) bool
	walk = func(x core.ActionExpr) bool {
		b, isBin := x.(*core.Binary)
		if isBin && b.Op == "||" {
			return walk(b.L) && walk(b.R)
		}
		if !isBin || b.Op != "==" {
			return false
		}
		for _, side := range [][2]core.ActionExpr{{b.L, b.R}, {b.R, b.L}} {
			call, isCall := side[0].(*core.Builtin)
			c, isConst := side[1].(*core.Const)
			if !isCall || call.Func != "text" || len(call.Args) != 1 || !isConst {
				continue
			}
			ref, isRef := call.Args[0].(*core.SlotRef)
			lit, isStr := c.Value.(string)
			if !isRef || !isStr || slot >= 0 && ref.Slot != slot {
				return false
			}
			slot = ref.Slot
			if !slices.Contains(lits, lit) {
				lits = append(lits, lit)
			}
			return true
		}
		return false
	}
	if !walk(t) {
		return 0, nil, false
	}
	return slot, lits, true
}

// fastText returns the Go text of the text of the capture whose match runs from the offset start to
// the offset end: the decoded text, with U+FFFD for each invalid byte (Parser.Text).
func fastText(start, end string) string {
	if !fastLowerings["decodedText"] {
		return fmt.Sprintf("p.Src[%s:%s]", start, end)
	}
	return fmt.Sprintf("p.Text(%s, %s)", start, end)
}

// binaryExpr returns the Go text of the binary operation t and its kind.
func (fp *fastPrinter) binaryExpr(t *core.Binary, frame string) (string, string) {
	if t.Op == "==" || t.Op == "!=" {
		// $x == nil and $x != nil read whether the slot is set.
		for _, side := range [][2]core.ActionExpr{{t.L, t.R}, {t.R, t.L}} {
			if c, ok := side[1].(*core.Const); ok && c.Value == nil {
				_, _, _, set := fastOffsets(fastSlot{frame, side[0].(*core.SlotRef).Slot})
				if t.Op == "==" {
					return "!" + set, "bool"
				}
				return set, "bool"
			}
		}
	}
	l, k := fp.actionExpr(t.L, frame)
	r, _ := fp.actionExpr(t.R, frame)
	if k != "string" {
		kind := k
		switch t.Op {
		case "==", "!=", "<", "<=", ">", ">=":
			kind = "bool"
		}
		return fmt.Sprintf("(%s %s %s)", l, t.Op, r), kind
	}
	// A string comparison counts the bytes of its shorter operand, then checks the counter
	// (Parser.TextEqual, Parser.compareText).
	size := "min(len(a), len(b))"
	if !fastLowerings["shorter"] {
		size = "max(len(a), len(b))"
	}
	return fmt.Sprintf("func(a, b string) bool {\np.UnitsSized(%s)\nreturn a %s b\n}(%s, %s)", size, t.Op, l, r), "bool"
}

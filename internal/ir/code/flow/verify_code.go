package flow

import (
	"fmt"
	"slices"

	"syntaxir.dev/sxir/internal/ir/code"
	"syntaxir.dev/sxir/internal/ir/code/exec/prim"
)

// VerifyModule checks a module of grammar code at the Flow stage: the invariants of Code IR
// (code.Verify, which also checks that each label an exit, break or continue names encloses it,
// that each local is declared and that each assignment has as many places as values), and for each
// function the invariants of lowered grammar code that hold from lowering on:
//
//   - its attributes (Attrs) are set; a local function has the entry variables Start, Result and
//     Ctx, a framed one none and no other local function has a cut flag; the locals are the entry
//     variables and the variables (Attrs.Vars), each once;
//   - every block statement has a label, and no two blocks or loops of a function have the same one,
//     because the printers name them in one scope of labels; a loop is left (break) or continued only from its own body,
//     outside nested loops, as a printed break or continue without a label does; a loop without a
//     condition breaks to itself;
//   - a peek assigns the variable for whether there is a character;
//   - a scan end, a skip-run begin, the threshold of a scan site and the operations of a run site
//     have a positive site;
//   - a commit point and a committed call have at most one guard, a variable, and only a committed
//     call has one; flow.minReached compares pairs of a count and its least value;
//   - a stream start and a stream element are in framed Node functions only, and a frame trail and
//     a frame release are not in a Node function;
//   - the step of a growth, the units of a call made in place, a left read and a rule's nesting level
//     taken and given back in place are in growth-loop functions (Attrs.Loop) only; an activation of a
//     rule opened and ended in place is in framed ones only, which are Node functions;
//   - a growth-loop function that makes the step of a growth makes it once, as the first statement of
//     its outermost loop, the growth loop, so that each iteration counts one step before it evaluates
//     the body; it makes the step exactly when it makes a left read, and each left read is of the
//     function's leader (Attrs.Rule) and inside the growth loop, the only place where the current
//     result that it reads is that of the growth; flow.callUnits counts no call of the leader, whose
//     left calls are the left reads;
//   - a Node function calls no typed value operation (opsTyped), and a typed one no Node one (opsNode);
//   - a traced function (Attrs.Traced) reads no input in place (opsInPlace);
//   - in a Document function (Attrs.Document), an in-place literal read is the whole condition of a
//     branch whose alternative records the read (matchLit);
//   - the operations of the runs that a Document parse resumes are in functions lowered for
//     Documents only, and a run starts at a positive site;
//   - flow.inDocument is in functions lowered for Documents only;
//   - the module's attributes are its tables (prim.Tables) or none, and each immediate that indexes
//     them indexes an entry (prim.VerifyTables).
func VerifyModule(m *code.Module) error {
	if err := code.Verify(m); err != nil {
		return err
	}
	return verifyFuncs(m)
}

// verifyFuncs checks the invariants of the Flow dialect on each function of m, which code.Verify
// has verified, and the tables of m (prim.VerifyTables): the check of the Flow stage
// (code.RegisterStageCheck).
func verifyFuncs(m *code.Module) error {
	for _, fn := range m.Funcs {
		if err := verifyFunc(fn); err != nil {
			return fmt.Errorf("%s: %w", fn.Name, err)
		}
	}
	return prim.VerifyTables(m)
}

func init() { code.RegisterStageCheck[code.Flow](verifyFuncs) }

// Names of the operations that the invariants of VerifyModule name.
var (
	// opsTyped are the operations of the typed runtime: a Node function has none.
	opsTyped = map[string]string{OpNewMatch: "match", OpNewNode: "node", OpErrorValue: "error value", OpMissingValue: "missing value",
		OpFreshNode: "fresh node", OpConvertResult: "result conversion", OpUseCtx: "action context",
		OpCtxFinish: "action context", OpEval: "action context",
		// The Node runtime attaches the captures of a frame (attachFrame); the values of local
		// variables are the typed runtime's form.
		OpAttachCaptures: "capture values of local variables"}
	// opsNode are the operations of the Node runtime: a typed function has none.
	opsNode = map[string]string{OpNewTerminalNode: "terminal", OpTextValue: "text value", OpNewBranchNode: "branch", OpNewErrorNode: "error node", OpNewMissingNode: "missing node"}
	// opsInPlace read the input in place: a traced function has none.
	opsInPlace = map[string]string{OpHasLit: "an in-place literal read", OpUntrackedInPlace: "an in-place literal miss", OpMatchClass: "a class table read",
		OpSkipTerminal: "a terminal program", OpSkipClasses: "a class run"}
)

func verifyFunc(fn *code.Func) error {
	a := AttrsOf(fn)
	if a == nil {
		return fmt.Errorf("no Flow attributes")
	}
	entry := []string{a.Start, a.Result, a.Ctx}
	for _, x := range entry {
		if a.Frame != (x == "") {
			return fmt.Errorf("entry variable missing or in a framed function")
		}
	}
	if a.Loop && a.Frame && !a.Node {
		return fmt.Errorf("framed growth-loop function of the typed runtime")
	}
	if !a.Frame && a.Cut != "" {
		return fmt.Errorf("cut flag of a local function")
	}
	listed := map[string]bool{}
	for _, x := range a.Vars {
		if listed[x] || slices.Contains(entry, x) {
			return fmt.Errorf("variable %s listed twice or as an entry variable", x)
		}
		listed[x] = true
	}
	if a.Cut != "" && !listed[a.Cut] {
		return fmt.Errorf("cut flag %s is not a variable", a.Cut)
	}
	for _, l := range fn.Locals {
		if !listed[l.Name] && (l.Name == "" || !slices.Contains(entry, l.Name)) {
			return fmt.Errorf("local %s is neither a variable nor an entry variable", l.Name)
		}
	}
	v := &flowVerifier{a: a, labels: map[string]bool{}}
	v.label(fn.Body.Label)
	v.block(fn.Body)
	if v.steps > 1 {
		v.fail("%d growth steps, not one in the growth loop", v.steps)
	}
	if (v.steps == 0) != (v.reads == 0) {
		v.fail("%d growth steps and %d left reads: a growth loop counts its step exactly when it reads its result", v.steps, v.reads)
	}
	if v.err == nil {
		code.Walk(fn.Body, nil, func(x code.Expr) {
			if c, ok := x.(*code.Call); ok {
				v.call(c)
			}
		})
	}
	return v.err
}

type flowVerifier struct {
	a     *Attrs
	loops []*code.Loop // the enclosing loops, innermost last
	// labels holds the labels of the blocks and loops seen so far.
	labels map[string]bool
	// growth is the loop of the growth of a growth-loop function, whose first statement is the step of
	// the growth (flow.growStep); steps and reads count the steps and the left reads (flow.leftRead).
	growth       *code.Loop
	steps, reads int
	err          error
}

func (v *flowVerifier) fail(format string, args ...any) {
	if v.err == nil {
		v.err = fmt.Errorf(format, args...)
	}
}

func (v *flowVerifier) block(b *code.Block) {
	if b == nil {
		return
	}
	for _, s := range b.Stmts {
		v.stmt(s)
	}
}

// label records the label of a block or a loop, which no other block or loop of the function has.
func (v *flowVerifier) label(l string) {
	if l != "" && v.labels[l] {
		v.fail("label %s of more than one block or loop", l)
	}
	v.labels[l] = true
}

// innermost reports whether the label names the innermost enclosing loop, and outer whether it
// names another enclosing loop.
func (v *flowVerifier) innermost(label string) (innermost, outer bool) {
	for k, l := range v.loops {
		if l.Label == label {
			return k == len(v.loops)-1, k < len(v.loops)-1
		}
	}
	return false, false
}

func (v *flowVerifier) stmt(s code.Stmt) {
	switch s := s.(type) {
	case *code.Block:
		if s.Label == "" {
			v.fail("block without a label of its own")
		}
		v.label(s.Label)
		v.block(s)
	case *code.Loop:
		v.label(s.Label)
		if s.Cond == nil && !breaks(s.Body, s.Label) {
			v.fail("unbounded loop that never exits")
		}
		v.loops = append(v.loops, s)
		v.block(s.Body)
		v.loops = v.loops[:len(v.loops)-1]
	case *code.If:
		if v.a.Document {
			v.documentRead(s)
		}
		v.block(s.Then)
		v.block(s.Else)
	case *code.Break:
		if _, outer := v.innermost(s.Label); outer {
			v.fail("exit to a loop that is not the innermost one")
		}
	case *code.Continue:
		if _, outer := v.innermost(s.Label); outer {
			v.fail("continue of a loop that is not the innermost one")
		}
	case *code.Do:
		if v.a.Loop {
			v.growthOp(s)
		}
	case *code.Set:
		if c := callOf(s.Values); c != nil && c.Callee == OpPeek && (len(s.Dst) != 3 || s.Dst[2].Name == "") {
			v.fail("peek without a variable for whether there is a character")
		}
	}
}

// growthOp checks the place of the step of a growth and of a left read, the statement s, in the
// growth loop: the step is the first statement of the outermost loop, which is then the growth loop,
// and a left read is inside that loop. Outside a growth-loop function the calls themselves are the
// error (call).
func (v *flowVerifier) growthOp(s *code.Do) {
	switch s.Call.Callee {
	case OpGrowStep:
		v.steps++
		if len(v.loops) != 1 || v.loops[0].Body.Stmts[0] != code.Stmt(s) {
			v.fail("%s not the first statement of the outermost loop", s.Call.Callee)
			return
		}
		v.growth = v.loops[0]
	case OpLeftRead:
		v.reads++
		if v.growth == nil || len(v.loops) == 0 || v.loops[0] != v.growth {
			v.fail("%s outside the growth loop", s.Call.Callee)
		}
	}
}

// call checks the call c of an operation against the attributes of the function.
func (v *flowVerifier) call(c *code.Call) {
	a := v.a
	switch c.Callee {
	case OpScanEnd, OpSkipBegin, OpRunHot, OpRunWalked, OpScanHot:
		if site, _ := c.Imm.(prim.Site); site <= 0 {
			v.fail("%s site %d", c.Callee, site)
		}
	case OpRunBegin:
		if w, _ := c.Imm.(prim.RunWalk); w.Site <= 0 {
			v.fail("%s site %d", c.Callee, w.Site)
		}
	case OpResumeStart, OpResumeOn, OpResumeMore, OpResumeNext, OpResumeBegin, OpResumeEnd, OpResumeFinish:
		if !a.Document {
			v.fail("%s outside a function lowered for Documents", c.Callee)
		}
		if r, ok := c.Imm.(prim.Resume); c.Callee == OpResumeStart && (!ok || r.Site <= 0) {
			v.fail("%s site %d", c.Callee, r.Site)
		}
	case OpInDocument:
		if !a.Document {
			v.fail("%s outside a function lowered for Documents", c.Callee)
		}
	case OpCommit:
		v.guard(c)
	case OpCallRule:
		if r, _ := c.Imm.(prim.RuleCall); len(c.Args) > 0 && !r.Commit {
			v.fail("%s with a guard is not committed", c.Callee)
		}
		v.guard(c)
	case OpMinReached:
		if len(c.Args) == 0 || len(c.Args)%2 != 0 {
			v.fail("%s with %d arguments, not pairs of a count and its least value", c.Callee, len(c.Args))
		}
	case OpStreamStart, OpEmitStream:
		if !a.Node || !a.Frame {
			v.fail("%s outside a framed Node function", c.Callee)
		}
	case OpCallUnits, OpEnterRule, OpLeaveRule:
		// A growth-loop function evaluates the step rules of its leader in place, and a local function of an
		// ordinary typed parse the rules of its calls.
		if !a.Loop && (a.Frame || a.Node || a.Document || a.Traced) {
			v.fail("%s outside a growth-loop function and a local function of an ordinary typed parse", c.Callee)
		}
		r, _ := c.Imm.(prim.RuleOf)
		if own := int(r) == a.Rule; own && c.Callee == OpCallUnits && a.Loop {
			v.fail("%s of the leader %d, whose left calls are left reads", c.Callee, r)
		} else if own && !a.Loop {
			v.fail("%s of the rule %d of the function, which no call in it evaluates in place", c.Callee, r)
		}
	case OpGrowStep, OpLeftRead:
		if !a.Loop {
			v.fail("%s outside a growth-loop function", c.Callee)
		}
		if r, _ := c.Imm.(prim.RuleOf); c.Callee == OpLeftRead && int(r) != a.Rule {
			v.fail("%s of rule %d in the growth loop of rule %d", c.Callee, r, a.Rule)
		}
	case OpOpenRule, OpFinishRule, OpDropRule:
		if !a.Loop || !a.Frame || !a.Node {
			v.fail("%s outside a framed growth-loop function of the Node runtime", c.Callee)
		}
	case OpDropTrail, OpFreeFrame:
		if a.Node {
			v.fail("%s in a Node function", c.Callee)
		}
	}
	if what, ok := opsTyped[c.Callee]; ok && a.Node {
		v.fail("typed %s in a Node function", what)
	}
	if what, ok := opsNode[c.Callee]; ok && !a.Node {
		v.fail("Node %s in a typed function", what)
	}
	if what, ok := opsInPlace[c.Callee]; ok && a.Traced {
		v.fail("%s in a traced function", what)
	}
}

// guard checks the guard of a commit point or a committed call c: at most one, a variable, which
// the lowering sets from flow.minReached.
func (v *flowVerifier) guard(c *code.Call) {
	if len(c.Args) > 1 {
		v.fail("%s with %d guards", c.Callee, len(c.Args))
	}
	for _, x := range c.Args {
		if _, ok := x.(*code.Local); !ok {
			v.fail("%s with a guard that is not a variable", c.Callee)
		}
	}
}

// documentRead checks the condition of the branch s in a function lowered for Documents: a read of the
// input in place (hasLit) is the whole condition, and the alternative is the recording primitive
// (matchLit), which the target takes when the parse is a Document's; otherwise a Document parse would
// read without recording how far it examined.
func (v *flowVerifier) documentRead(s *code.If) {
	if !hasCall(s.Cond, func(c *code.Call) bool { return c.Callee == OpHasLit }) {
		return
	}
	if c, ok := s.Cond.(*code.Call); !ok || c.Callee != OpHasLit {
		v.fail("an in-place read is part of a larger condition in a Document function")
		return
	}
	found := false
	if s.Else != nil {
		code.Walk(s.Else, func(st code.Stmt) {
			if set, ok := st.(*code.Set); ok {
				for _, x := range set.Values {
					if c, ok := x.(*code.Call); ok && c.Callee == OpMatchLit {
						found = true
					}
				}
			}
		}, nil)
	}
	if !found {
		v.fail("an in-place read without the recording primitive as its alternative in a Document function")
	}
}

// callOf returns the value of a one-value assignment if it is a call.
func callOf(xs []code.Expr) *code.Call {
	if len(xs) != 1 {
		return nil
	}
	c, _ := xs[0].(*code.Call)
	return c
}

// hasCall reports whether the expression x contains a call for which pred holds.
func hasCall(x code.Expr, pred func(*code.Call) bool) bool {
	if x == nil {
		return false
	}
	found := false
	code.Walk(&code.Block{Stmts: []code.Stmt{&code.Assert{Cond: x}}}, nil, func(y code.Expr) {
		if c, ok := y.(*code.Call); ok && pred(c) {
			found = true
		}
	})
	return found
}

// breaks reports whether the block b contains a break of the loop label.
func breaks(b *code.Block, label string) bool {
	found := false
	code.Walk(b, func(s code.Stmt) {
		if br, ok := s.(*code.Break); ok && br.Label == label {
			found = true
		}
	}, nil)
	return found
}

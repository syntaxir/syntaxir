package print

import (
	"fmt"
	"strconv"
	"strings"
	"unicode/utf8"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/frontend/check"
	"syntaxir.dev/sxir/internal/frontend/types"
	"syntaxir.dev/sxir/internal/ir/code"
	"syntaxir.dev/sxir/internal/ir/code/exec/prim"
	"syntaxir.dev/sxir/internal/ir/code/tval"
	"syntaxir.dev/sxir/internal/ir/core"
	rprogram "syntaxir.dev/sxir/internal/runtime/program"
	"syntaxir.dev/sxir/pkg/grammar/ast"
	"syntaxir.dev/sxir/pkg/runtime/value/impl"
)

// The Go forms of the primitive operations of grammar code at the Exec stage. The name of a primitive
// (package prim) selects its form; the immediate holds its static data and args its printed arguments. A primitive without results prints as a statement,
// without its final newline.

// op returns the Go text of the call c of a primitive operation with the printed arguments args.
func (p *primPrinter) op(c *code.Call, args []string) string {
	g := p.g
	switch name := c.Callee; name {
	// Statements.
	case prim.OpStep:
		// Only the lowering of logical units steps (lowerdata.Options.Logical): the parser charges no
		// budget.
		return logicalPoll
	case prim.OpSilent:
		s := c.Imm.(prim.Silence)
		if s.Delta > 0 {
			if s.Site != 0 {
				return fmt.Sprintf("p.Silent++\np.LookBegin(%d)", s.Site)
			}
			return "p.Silent++"
		}
		if s.Site != 0 {
			return fmt.Sprintf("p.LookEnd(%t)\np.Silent--", s.Ok)
		}
		return "p.Silent--"
	case prim.OpAdvance:
		// The character is 1 unit wide in code points and its size in bytes (Parser.WideMask).
		if n, ok := c.Args[0].(*code.Const); ok {
			k := int(n.Value.(int64))
			if !g.Logical {
				return advance(k)
			}
			if k == 1 {
				return advance(k) + "\np.Units++"
			}
			return advance(k) + fmt.Sprintf("\np.Units += uint64(1 + %d&p.WideMask)", k-1)
		}
		if g.Logical {
			return "p.Pos += " + args[0] + "\np.Units += uint64(1 + (" + args[0] + "-1)&p.WideMask)"
		}
		return "p.Pos += " + args[0]
	case prim.OpAdvanceLit:
		// The literal is as many units long as it has code points in code points, and as it has bytes
		// in bytes (Parser.WideMask).
		text := c.Imm.(prim.Lit).Text
		n, k := len(text), utf8.RuneCountInString(text)
		if !g.Logical {
			return advance(n)
		}
		if n == k {
			return advance(n) + "\np.Units += " + strconv.Itoa(n)
		}
		return advance(n) + fmt.Sprintf("\np.Units += uint64(%d + %d&p.WideMask)", k, n-k)
	case prim.OpExpect:
		x := c.Imm.(prim.Expectation)
		if x.Message {
			return fmt.Sprintf("p.%s(%s, MsgBit|%d)", p.expectHelper(), args[0], p.desc(x.Exp))
		}
		return fmt.Sprintf("p.%s(%s, %s)", p.expectHelper(), args[0], p.exp(x.Exp))
	case prim.OpRestore:
		return fmt.Sprintf("p.Restore(%s, %s)", args[0], args[1])
	case prim.OpMergeExpected:
		return fmt.Sprintf("p.MergeExpected(%s, %s)", args[0], args[1])
	case prim.OpMergeRenamed:
		return fmt.Sprintf("p.MergeExpected(%s, RenamedExpected(%s, %s, %d))", args[0], p.matcher(), args[1], p.desc(c.Imm.(prim.ExpID)))
	case prim.OpPushKid:
		if p.frame {
			return fmt.Sprintf("p.KidStack = append(p.KidStack, %s)", args[0])
		}
		return fmt.Sprintf("p.PushKid(%s)", args[0])
	case prim.OpStreamStart:
		return "p.StreamStart()"
	case prim.OpSkipBegin:
		return fmt.Sprintf("p.SkipBegin(%d)", c.Imm.(prim.Site))
	case prim.OpRunBegin:
		w := c.Imm.(prim.RunWalk)
		return fmt.Sprintf("p.RunBegin(%d, %t, %t)", w.Site, w.Build, w.KeyEnv)
	case prim.OpSkipVisit:
		return "p.SkipVisit()"
	case prim.OpSkipValue:
		return fmt.Sprintf("p.SkipValue(%s)", args[0])
	case prim.OpSkipEnd:
		return "p.SkipEnd()"
	case prim.OpRunWalked:
		// A walk shorter than RunHotSpan changes nothing. One of fewer bytes is, in either position unit,
		// so the call is left out; RunWalked counts the characters of the others.
		return fmt.Sprintf("if p.Pos-%s >= RunHotSpan {\np.RunWalked(%d, %s)\n}", args[0], c.Imm.(prim.Site), args[0])
	case prim.OpScanEnd:
		return fmt.Sprintf("p.ScanEnd(%d, %s, %s)", c.Imm.(prim.Site), args[0], args[1])
	case prim.OpResumeBegin:
		return fmt.Sprintf("p.ResumeBegin(%s)", args[0])
	case prim.OpResumeEnd:
		return fmt.Sprintf("p.ResumeEnd(%s, %s, %s)", args[0], args[1], args[2])
	case prim.OpResumeFinish:
		return fmt.Sprintf("p.ResumeFinish(%s)", args[0])
	case prim.OpEmitStream:
		return fmt.Sprintf("p.EmitStream(%s, p.Pos)", args[0])
	case prim.OpDropKids:
		return fmt.Sprintf("p.DropKids(%s)", args[0])
	case prim.OpSetWhere:
		return fmt.Sprintf("p.Where = %q", string(c.Imm.(prim.Chars)))
	case prim.OpDropCreated:
		if p.untyped() {
			return args[0] + ".DropCreated()"
		}
		return fmt.Sprintf("p.DropCreated(%s.Cbase)", args[0])
	case prim.OpUnfresh:
		return fmt.Sprintf("if n := AsTval(%s); n != nil {\nn.TSetFresh(false)\n}", args[0])
	case prim.OpReset:
		return fmt.Sprintf("p.Reset(%s)", args[0])
	case prim.OpSetCapture:
		return fmt.Sprintf("p.%s(%d, %s)", g.helper("SetCapture"), c.Imm.(prim.Slot), args[0])
	case prim.OpClearVals:
		return fmt.Sprintf("clear(%s.Vals)", args[0])
	case prim.OpDropTrail:
		return fmt.Sprintf("p.DropTrail(%s.Trail)", args[0])
	case prim.OpFreeFrame:
		return fmt.Sprintf("p.FreeFrame(%s)", args[0])
	case prim.OpAppendError:
		return fmt.Sprintf("p.PushRecovered(%s)", args[0])
	case prim.OpDeclareNames:
		// The lowering places the declaration after the repetition whose frames use the names, a
		// point that is reachable wherever one of those uses is, so it is printed wherever they are.
		n := c.Imm.(*prim.Names)
		p.scopeNames(n)
		p.declare(n)
		return ""
	case prim.OpObserveSkip:
		return g.traceSkip(c.Imm.(prim.ObservedSkip))
	case prim.OpSkippedCalls:
		return p.skippedCalls(c.Imm.(prim.SkippedCalls))
	case prim.OpSkipUnits:
		return fmt.Sprintf("p.SkipRunUnits(%s, %s)", args[0], args[1])
	case prim.OpSetEnv:
		return "p.Env = " + args[0]
	case prim.OpSetFrame:
		return "p.Frame = " + args[0]
	case prim.OpAppend:
		return p.appendText(c, args)

	// Expressions.
	case prim.OpEnv:
		return "p.Env"
	case prim.OpFrame:
		return "p.Frame"
	case prim.OpRecLen:
		return "len(p.Recovered)"
	case prim.OpKidsLen:
		return "len(p.KidStack)"
	case prim.OpStreamOn:
		return fmt.Sprintf("p.StreamsIn(%d, %v)", g.Cur.ID, g.Cur.Rec)
	// The checkpoints of the stream body of a start rule (stream_checkpoint.go of the library).
	case prim.OpCheckpointOn:
		return fmt.Sprintf("p.CheckpointsIn(%d, %v)", g.Cur.ID, g.Cur.Rec)
	case prim.OpResumeTop:
		return fmt.Sprintf("p.ResumesIn(%d, %v)", g.Cur.ID, g.Cur.Rec)
	case prim.OpCheckpointItem:
		return fmt.Sprintf("p.CheckpointItem(%s)", args[0])
	case prim.OpCheckpointSlot:
		return fmt.Sprintf("p.CheckpointSlot(%s)", args[0])
	case prim.OpRestoreItem:
		return "p.RestoreItem()"
	case prim.OpRestoreSlot:
		return "p.RestoreSlot()"
	case prim.OpCheckpoint:
		return fmt.Sprintf("p.Checkpoint(%s, %s, %s, %s)", args[0], args[1], args[2], args[3])
	case prim.OpResumeStream:
		return fmt.Sprintf("p.ResumeStream(%s)", args[0])
	case prim.OpSkipHit:
		return "p.SkipHit()"
	case prim.OpRunHot:
		return fmt.Sprintf("p.RunHot(%d)", c.Imm.(prim.Site))
	case prim.OpSkipKids:
		return "p.SkipKids()"
	case prim.OpScanReach:
		return fmt.Sprintf("p.ScanReach(%d, %s, %s)", c.Imm.(prim.Site), args[0], args[1])
	case prim.OpScanKids:
		return fmt.Sprintf("p.ScanKids(%d, %s, %s, %s)", c.Imm.(prim.Site), args[0], args[1], args[2])
	case prim.OpResumeOn:
		return "p.ResumeOn()"
	case prim.OpInDocument:
		return "(p.Document != nil)" // parenthesized: a guard negates it
	case prim.OpUntrackedInPlace:
		return "p.UntrackedInPlace"
	case prim.OpStrict:
		return "p.Strict"
	case prim.OpResumeStart:
		x := c.Imm.(prim.Resume)
		return fmt.Sprintf("p.ResumeStart(%d, %d, %d, %t, %t)", x.Site, x.Min, x.Max, x.Shiftable, x.Seeded)
	case prim.OpResumeMore:
		return fmt.Sprintf("p.ResumeMore(%s)", args[0])
	case prim.OpResumeNext:
		return fmt.Sprintf("p.ResumeNext(%s)", args[0])
	case prim.OpHasLit:
		return p.hasLit(c.Imm.(prim.Lit))
	case prim.OpMatchLit:
		lit := c.Imm.(prim.Lit)
		if lit.Fold {
			return fmt.Sprintf("%s.%s(%s, %d, false)", p.matcher(), p.helper("MatchLiteralFold"), g.literal(string(common.FoldedRunes([]rune(lit.Text)))), p.desc(lit.Exp))
		}
		name := g.literal(lit.Text)
		var desc rprogram.ExpID
		if lit.Text == "" {
			desc = g.Desc(core.LiteralDesc(&ast.Literal{}))
		} else {
			desc = p.desc(lit.Exp)
		}
		return fmt.Sprintf("%s.%s(%s, %q, %d, false)", p.matcher(), p.helper(literalMatcher(lit.Text)), name, lit.Text, desc)
	case prim.OpGuardFails:
		guard := c.Imm.(prim.Guard)
		cond := NegateCondition(classReject(grammarClass(p.class(guard.Class))))
		return fmt.Sprintf("!(%s && (%s)) && %s", args[1], chIdent.ReplaceAllString(cond, args[0]), depthLimit(guard.Depth))
	case prim.OpGuardLitFails:
		guard := c.Imm.(prim.Guard)
		if !g.Traced && !guard.Fold && guard.Rune >= 0 && guard.Rune < utf8.RuneSelf {
			return fmt.Sprintf("(%s) && %s", p.guardLitFailsInPlace(guard.Rune), depthLimit(guard.Depth))
		}
		return fmt.Sprintf("!p.%s(%d, %t) && %s", g.helper("HasChar"), guard.Rune, guard.Fold, depthLimit(guard.Depth))
	case prim.OpCallRule:
		x := c.Imm.(prim.RuleCall)
		if _, operators := g.Core().Rules[x.Rule].Body.(*core.OperatorsRule); operators && x.Static != "" {
			// The call of a typed Operators Rule, which takes the binding level (operatorsDoor).
			return fmt.Sprintf("%s(p, %d)", g.ruleFunc("u", x.Rule), x.Level)
		}
		return g.ruleCallAt(g.RuleOf(x.Rule), x.Level, x.Left)
	case prim.OpIsolate:
		return "p.Isolate(p.Pos)"
	case prim.OpUnisolate:
		return fmt.Sprintf("p.Unisolate(%s)", args[0])
	case prim.OpText:
		return fmt.Sprintf("p.Text(%s, p.Pos)", args[0])
	case prim.OpTextOf:
		return fmt.Sprintf("p.Text(%s, %s)", args[0], args[1])
	case prim.OpLiteralText:
		return fmt.Sprintf("p.LiteralText(%s, %q)", args[0], string(c.Imm.(prim.Chars)))
	case prim.OpStr:
		return strconv.Quote(string(c.Imm.(prim.Chars)))
	case prim.OpNewMatch:
		return fmt.Sprintf("p.%s(%s, p.Pos, %s, %v)", g.helper("NewMatch"), args[0], args[1], bool(c.Imm.(prim.Own)))
	case prim.OpNewTerminalNode:
		// The node holds positions: At converts the offsets here, where it inlines (Parser.NewTerminal).
		return fmt.Sprintf("p.%s(p.At(%s), p.At(p.Pos), %s, %s)", g.helper("NewTerminal"), args[0], args[1], terminalFlags(bool(c.Imm.(prim.Own))))
	case prim.OpTextValue:
		if r := int(c.Imm.(prim.RuleOf)); g.textRule(r) {
			// The end of a text rule, which makes the terminal with the kind of the rule.
			return fmt.Sprintf("p.FinishText(%s[%d], p.At(%s), p.At(p.Pos), p.Text(%s, p.Pos))", g.tableVar(), r, args[0], args[0])
		}
		// The rule's end (Finish) of a marked terminal of the match, as the rule's own call makes it.
		return fmt.Sprintf("p.Finish(%s[%d], %s, p.%s(p.At(%s), p.At(p.Pos), p.Text(%s, p.Pos), %s), %s)", g.tableVar(), int(c.Imm.(prim.RuleOf)), g.frameVar(), g.helper("NewTerminal"), args[0], args[0], terminalFlags(true), args[0])
	case prim.OpNewBranchNode:
		imm := c.Imm.(prim.Branch)
		kind, flags := "SeqKind", "0"
		if imm.List {
			kind = "ListKind"
		}
		if imm.Own {
			flags = "FlagOwn"
		}
		return fmt.Sprintf("p.%s(%s, p.At(%s), p.At(p.Pos), %s, %s)", g.helper("NewBranch"), kind, args[0], args[1], flags)
	case prim.OpNewNode:
		imm := c.Imm.(prim.Branch)
		typ := "tuple"
		if imm.List {
			typ = valueimpl.TypeList
		}
		return fmt.Sprintf("p.%s(%q, %s, p.Pos, %s, %v)", g.helper("NewNode"), typ, args[0], args[1], imm.Own)
	case prim.OpNewVals:
		if p.untyped() {
			return fmt.Sprintf("p.Nodes(%d)[:0]", c.Imm.(prim.Room))
		}
		return fmt.Sprintf("p.NewVals(%d)[:0]", c.Imm.(prim.Room))
	case prim.OpKids:
		return fmt.Sprintf("p.Kids(%s)", args[0])
	case prim.OpShapeSingle:
		return fmt.Sprintf("p.ShapeSingle(%s, %s, %s)", p.shaper(c.Imm.(prim.Shape)), args[0], args[1])
	case prim.OpShapeCapture:
		return fmt.Sprintf("p.ShapeCapture(%s, %s, %s)", p.shaper(c.Imm.(prim.Shape)), args[0], args[1])
	case prim.OpScopeValue:
		return fmt.Sprintf("p.ScopeValue(%s, %s, %s)", p.shaper(c.Imm.(prim.Shape)), args[0], args[1])
	case prim.OpAttachFrame:
		x := c.Imm.(prim.Attach)
		names := p.scopeNames(x.Names)
		if p.untyped() {
			// The Node library's AttachCaptures takes the frame.
			return fmt.Sprintf("p.AttachCaptures(%s, %s, %s, %s, p.Pos, %t)", args[0], names, args[2], args[1], x.Own)
		}
		return fmt.Sprintf("p.AttachCaptures(%s, %s, %s.Vals, %s, p.Pos, %t)", args[0], names, args[2], args[1], x.Own)
	case prim.OpAttachCaptures:
		x := c.Imm.(prim.Attach)
		names := p.scopeNames(x.Names)
		return fmt.Sprintf("p.AttachCaptures(%s, %s, []any{%s}, %s, p.Pos, %t)", args[0], names, strings.Join(args[2:], ", "), args[1], x.Own)
	case prim.OpMarkState:
		return "p.Mark()"
	case prim.OpMarkPos:
		return args[0] + ".Pos"
	case prim.OpNewFrame:
		if n := c.Imm.(*prim.Names); n.Fresh {
			return "p.FreshFrame()"
		}
		return fmt.Sprintf("p.NewFrame(len(%s))", p.scopeNames(c.Imm.(*prim.Names)))
	case prim.OpFrameVal:
		return fmt.Sprintf("%s.Vals[%d]", args[0], c.Imm.(prim.Slot))
	case prim.OpKeep:
		return fmt.Sprintf("p.Keep(%s)", args[0])
	case prim.OpMakeError:
		// Under logical units the syntax error that a recovery builds is an event of one compute unit,
		// which the operation that builds it counts (flow.makeError).
		return fmt.Sprintf("p.%s(%s, %s)", g.pickLogical("MakeError"), args[0], args[1])
	case prim.OpInsertMissing:
		// Under logical units the syntax error of an insertion is an event of one compute unit, which
		// the operation that builds it counts (flow.insertMissing).
		return fmt.Sprintf("p.%s(%d, %s, %s)", g.pickLogical("InsertMissing"), c.Imm.(prim.Insertion).Site, args[0], args[1])
	case prim.OpNewMissingNode:
		return fmt.Sprintf("p.NewMissingNode(%s, %q, %s, %v)", args[0], c.Imm.(prim.Insertion).Lit.Text, args[1], c.Imm.(prim.Insertion).Own)
	case prim.OpMissingValue:
		return fmt.Sprintf("p.NewTMissing(%s, %q, %s.Error(), %v)", args[0], c.Imm.(prim.Insertion).Lit.Text, args[1], c.Imm.(prim.Insertion).Own)
	case prim.OpMissingScope:
		return fmt.Sprintf("p.MissingScope(MsgBit|%d)", p.desc(c.Imm.(prim.ExpID)))
	case prim.OpMissingScopeEnd:
		return fmt.Sprintf("p.MissingScopeEnd(%s)", args[0])
	case prim.OpMissingLen:
		return "p.MissingLen()"
	case prim.OpMissingActivation:
		return "p.MissingActivation()"
	case prim.OpResetMissing:
		return fmt.Sprintf("p.ResetMissing(%s)", args[0])
	case prim.OpErrorValue:
		return fmt.Sprintf("p.NewTError(%s, p.Pos, %s.Error(), %v)", args[0], args[1], bool(c.Imm.(prim.Own)))
	case prim.OpNewErrorNode:
		return fmt.Sprintf("p.NewErrorNode(%s, %s, %v)", args[0], args[1], bool(c.Imm.(prim.Own)))
	case prim.OpFreshNode:
		return fmt.Sprintf("TFreshNode(%s)", args[0])
	case prim.OpConvertResult:
		x := c.Imm.(prim.Conversion)
		if p.untyped() {
			return fmt.Sprintf("p.FinishConvert(%s[%d], %s)", g.tableVar(), x.Rule, args[0])
		}
		if x.Owned {
			return fmt.Sprintf("p.TConvertResultOwned(%s[%d], %s, %s)", p.g.Table, x.Rule, args[0], args[1])
		}
		return fmt.Sprintf("p.TConvertResult(%s[%d], %s)", p.g.Table, x.Rule, args[0])
	case prim.OpFinishScope:
		return fmt.Sprintf("p.FinishScope(%s[%d], %s)", g.tableVar(), int(c.Imm.(prim.RuleOf)), args[0])
	case prim.OpFinishMade:
		return fmt.Sprintf("p.FinishMade(%s, p.At(%s), p.At(p.Pos))", args[0], args[1])
	case prim.OpFinishRead:
		return fmt.Sprintf("p.FinishRead(%s, p.At(%s), p.At(p.Pos))", args[0], args[1])
	case prim.OpBox:
		return fmt.Sprintf("p.FinishBox(%s, p.At(%s), p.At(p.Pos))", args[0], args[1])
	case prim.OpUseCtx:
		if p.untyped() {
			return fmt.Sprintf("p.RuleCtx(%s, p.Pos)", args[0])
		}
		return fmt.Sprintf("p.UseCtx(TActCtx{P: p, Start: %s, End: p.Pos, Cbase: len(p.Created)})", args[0])
	case prim.OpEval:
		x := c.Imm.(prim.Action)
		defer p.caps(x.Names, args[1:])()
		stmts, res := g.actionStmts(x.Action, check.NewScope(), nil, prim.AttrsOf(p.fn).End)
		p.pre += stmts
		return res
	case tval.OpEval:
		x := c.Imm.(tval.Eval)
		defer p.caps(x.Names, args[2:2+len(x.Names)])()
		scratch := ""
		if len(x.Parts) > 0 {
			scratch = args[len(args)-1]
		}
		stmts, res := g.typedActionStmts(x.Action.Action, args[1], scratch)
		p.pre += stmts
		return res
	case tval.OpScratch:
		return "p.Ext.(*tslabs)"
	case tval.OpMark:
		return args[0] + "." + g.stackOf(string(c.Imm.(tval.Type))) + ".Len()"
	case tval.OpPush:
		list := string(c.Imm.(tval.Type))
		x := args[1]
		if elem := g.stringElem(g.table.Module.Module(), list); elem != "" {
			x = g.typedGen.strElem(x, elem, p.exprType(c.Args[1]).Kind == code.KStr)
		} else if !p.isStatic(c.Args[1]) {
			x = g.typedGen.dconv(g.listType(list).Elem, x, args[0])
		}
		return args[0] + "." + g.stackOf(list) + ".Push(" + x + ")"
	case tval.OpRange:
		return "StackRange{Start: " + args[1] + ", End: " + args[0] + "." + g.stackOf(p.handleOf(c.Args[1])) + ".Len()}"
	case tval.OpEnd:
		return args[0] + ".End"
	case tval.OpCut:
		stack := args[0] + "." + g.stackOf(p.handleOf(c.Args[1]))
		if g.countsMemory {
			return stack + ".CutHeld(p, " + args[1] + ")"
		}
		return stack + ".Cut(" + args[1] + ")"
	case tval.OpBox:
		m := g.table.Module.Module()
		if t := p.exprType(c.Args[0]); t.Kind == code.KStr && m.Static(t.Handle).String {
			return g.typedGen.strBox(t.Handle, args[0])
		} else if t.Kind == code.KStr {
			panic("internal error: a box of a join that may hold a published string node")
		}
		return "any(" + args[0] + ")"
	case tval.OpOffsets:
		return g.typedGen.strOffsets(c.Imm.(tval.Offsets), args[0], args[1])
	case tval.OpStr:
		m := g.table.Module.Module()
		t := p.exprType(c.Args[0])
		if m.Static(t.Handle).String {
			return g.typedGen.strNode(t.Handle) + "(p, " + args[0] + ")"
		}
		return joinHelper("Node", p.varType(m, t)) + "(p, " + args[0] + ")"
	case tval.OpHold:
		return p.varType(g.table.Module.Module(), p.exprType(c)) + "{v: " + args[0] + "}"
	case tval.OpUp:
		m := g.table.Module.Module()
		to := p.varType(m, p.exprType(c))
		switch t := p.exprType(c.Args[0]); {
		case t.Kind == code.KStr && m.Static(t.Handle).String:
			return g.typedGen.joinHold(to, t.Handle, args[0])
		case t.Kind == code.KStr:
			return g.typedGen.joinUp(to, p.varType(m, t)) + "(" + args[0] + ")"
		}
		return g.staticUp(m, c, args[0])
	case tval.OpUnbox:
		m := g.table.Module.Module()
		if s := m.Static(string(c.Imm.(tval.Type))); tval.HoldsNode(m, s) {
			// The runtime holds a string node as a match cell, which publication copies into the node, also as a
			// member of a join, which a register holds in the offsets form as a published value.
			v := g.typedGen.dconv(s.Source.(types.Ty), args[0], "p.Ext.(*tslabs)")
			if t := p.exprType(c); t.Kind == code.KStr {
				return p.varType(m, t) + "{v: " + v + "}"
			}
			return v
		}
		// The checker proved the type, so a value of another type, or none, is an error of the generator: the
		// assertion panics rather than going on with a nil struct.
		return args[0] + ".(" + g.staticType(m, string(c.Imm.(tval.Type))) + ")"
	case prim.OpCtxFinish:
		return fmt.Sprintf("%s.Finish(%s)", args[0], args[1])
	default:
		panic(fmt.Sprintf("primitive printer: operation %s", c.Callee))
	}
}

// appendText returns the statement of flow.append, which assigns the list it appends to.
func (p *primPrinter) appendText(c *code.Call, args []string) string {
	vals, x := args[0], args[1]
	spread := bool(c.Imm.(prim.Spread))
	if spread && p.untyped() {
		return fmt.Sprintf("%s = p.AppendElemsOf(%s, %s)", vals, vals, x)
	} else if spread {
		x = fmt.Sprintf("AsTval(%s).TKids()...", x)
	}
	return fmt.Sprintf("%s = append(%s, %s)", vals, vals, x)
}

// hasLit returns the condition that the input at the position begins with the literal, read in place:
// the bytes of its UTF-8 encoding, which begin a character where the position does. Where the parse
// reads no input in place (Parser.Src is empty), it is false.
func (p *primPrinter) hasLit(lit prim.Lit) string {
	g := p.g
	if g.Traced {
		panic("internal error: an in-place read of a literal in a traced body")
	}
	var cond string
	if t := lit.Text; len(t) == 1 {
		cond = fmt.Sprintf("%s && p.Src[p.Pos] == %d", p.inputInPlace(), t[0])
	} else {
		cond = fmt.Sprintf("p.Pos+%d <= len(p.Src) && p.Src[p.Pos:p.Pos+%[1]d] == %q", len(t), t)
	}
	if p.document {
		return "p.Document == nil && (" + cond + ")"
	}
	return cond
}

// inputInPlace is the condition that the position is in the input read in place, Parser.Src. The
// unsigned comparison lets the compiler drop the bounds check of the read that follows it.
func (p *primPrinter) inputInPlace() string {
	return "uint(p.Pos) < uint(len(p.Src))"
}

// guardLitFailsInPlace returns the condition that the guard of the ASCII character r fails, read in
// place (HasChar's answer): an ASCII byte at the position decides it, and any other case (a non-ASCII
// byte, the end of the input in place, or a Document) is left to the library's HasChar.
func (p *primPrinter) guardLitFailsInPlace(r rune) string {
	in := p.inputInPlace() + " && p.Src[p.Pos] < 0x80"
	if p.document {
		in = "p.Document == nil && " + in
	}
	return fmt.Sprintf("%s && p.Src[p.Pos] != %d || !(%s) && !p.%s(%d, false)", in, r, in, p.g.helper("HasChar"), r)
}

// negate returns the negation of the call c of a primitive operation with the printed arguments args.
func (p *primPrinter) negate(c *code.Call, args []string) string {
	g := p.g
	switch c.Callee {
	case prim.OpAtAnchor, prim.OpAtEnd:
		switch c.Imm.(prim.Anchor) {
		case prim.BeginInput:
			return "p.Pos != 0"
		case prim.EndInput:
			return "!p." + g.atEnd() + "()"
		case prim.BeginLine:
			return "!p." + g.atLineStart() + "()"
		default:
			return "!p." + g.helper("AtLineEnd") + "()"
		}
	case prim.OpMatchClass:
		class := p.class(c.Imm.(prim.ClassID))
		table := g.classTable(grammarClass(class))
		if g.Logical {
			return fmt.Sprintf("!p.ClassFastLogical(&%s) && !p.ClassSkipLogical(&%s, %d)", table, table, p.desc(class.Exp))
		}
		return fmt.Sprintf("!p.ClassFast(&%s) && !p.ClassSkip(&%s, %d)", table, table, p.desc(class.Exp))
	case prim.OpInClass:
		return p.reject(p.class(c.Imm.(prim.ClassID)), args[0])
	case prim.OpSkipTerminal:
		table, ok := g.terminalTable(c.Imm.(prim.TerminalProgram))
		if !ok {
			panic("primitive printer: an expectation of a terminal program does not fit its word")
		}
		return fmt.Sprintf("!p.%s(%s)", g.pickLogical("SkipTerminal"), table)
	case prim.OpSkipClasses:
		run := c.Imm.(prim.ClassRun)
		items := make([]ast.Expr, len(run))
		for i, cl := range run {
			items[i] = grammarClass(p.class(cl))
		}
		return fmt.Sprintf("!p.%s(%s)", g.pickLogical("ClassesSkip"), g.classSteps(items))
	case prim.OpPred:
		x := c.Imm.(prim.Predicate)
		if x.Frame {
			// The action expression reads the current frame.
			return fmt.Sprintf("!p.Predicate(func(c *%s) (any, any) { %s })", g.ctxType(), g.actionBody(x.Action, common.FrameScope(x.Names), nil))
		}
		defer p.caps(x.Names, args)()
		return fmt.Sprintf("!p.Predicate(func(c *TActCtx) (any, any) { %s })", g.actionBody(x.Action, check.NewScope(), nil))
	case prim.OpBind:
		x := c.Imm.(prim.Binding)
		if x.Frame {
			return fmt.Sprintf("!p.Bind(%d, func(c *%s) (any, any) { %s })", g.Prog.Vars.Index(x.Var), g.ctxType(), g.actionBody(x.Action, common.FrameScope(x.Names), nil))
		}
		defer p.caps(x.Names, args)()
		return fmt.Sprintf("!p.Bind(%d, func(c *TActCtx) (any, any) { %s })", g.Prog.Vars.Index(x.Var), g.actionBody(x.Action, check.NewScope(), nil))
	}
	// The printed forms of some operations are conditions of several operands (flow.guardLitFails),
	// which the negation takes whole.
	s := p.op(c, args)
	if !code.Atomic(s) {
		return "!(" + s + ")"
	}
	return "!" + s
}

// caps sets the capture variables of the generator's action expressions to the captures of the slots names, whose
// printed arguments are args (nil for a slot the action expression does not read), and returns the function that
// restores them.
func (p *primPrinter) caps(names, args []string) func() {
	caps := map[string]string{}
	for i, a := range args {
		if a != "nil" {
			if p.untyped() {
				a = "UnboxNode(" + a + ")" // as ActCtx.Cap reads a slot
			}
			caps[names[i]] = a
		}
	}
	prev := p.g.caps
	p.g.caps = caps
	return func() { p.g.caps = prev }
}

// terminalFlags returns the flags with which a generated parser makes a string node (NewTerminal); own is
// core.Attrs.Own of the node that matched it.
func terminalFlags(own bool) string {
	if own {
		return "FlagTerminal|FlagOwn"
	}
	return "FlagTerminal"
}

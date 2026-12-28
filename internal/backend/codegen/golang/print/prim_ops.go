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
		// A walk shorter than RunHotSpan changes nothing, so the call is left out.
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
	case prim.OpResumeStart:
		x := c.Imm.(prim.Resume)
		return fmt.Sprintf("p.ResumeStart(%d, %d, %d, %t)", x.Site, x.Min, x.Max, x.Shiftable)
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
	case prim.OpSkipLit:
		return p.skipLit(c.Imm.(prim.Lit), "", "||")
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
		if name := g.helper("NewMatch"); args[1] == fmt.Sprintf("p.Text(%s, p.Pos)", args[0]) && slices.Contains(matchTextHelpers, name) && p.constructionHelper() {
			return fmt.Sprintf("p.%s(%s)", insertText(name), args[0])
		}
		return fmt.Sprintf("p.%s(%s, p.Pos, %s, true)", g.helper("NewMatch"), args[0], args[1])
	case prim.OpLookClass:
		return p.lookClass(c.Imm.(prim.ClassLook))
	case prim.OpMatchClasses:
		name := g.pickLogical("ClassesMatch")
		if g.cellsV(g.Cur) {
			name += "V"
		}
		return fmt.Sprintf("p.%s(%s, %s)", name, p.classRun(c.Imm.(prim.ClassRun)), args[0])
	case prim.OpNewTerminalNode:
		// The node holds positions: At converts the offsets here, where it inlines (Parser.NewTerminal).
		return fmt.Sprintf("p.%s(p.At(%s), p.At(p.Pos), %s)", g.helper("NewTerminal"), args[0], args[1])
	case prim.OpTextValue:
		// The rule's end (Finish) of a fresh terminal of the match, as the rule's own call makes it.
		return fmt.Sprintf("p.Finish(%s[%d], %s, p.%s(p.At(%s), p.At(p.Pos), p.Text(%s, p.Pos)), %s)", g.tableVar(), int(c.Imm.(prim.RuleOf)), g.frameVar(), g.helper("NewTerminal"), args[0], args[0], args[0])
	case prim.OpNewBranchNode:
		kind := "SeqKind"
		if c.Imm.(prim.List) {
			kind = "ListKind"
		}
		return fmt.Sprintf("p.%s(%s, p.At(%s), p.At(p.Pos), %s)", g.helper("NewBranch"), kind, args[0], args[1])
	case prim.OpNewNode:
		typ := "tuple"
		if c.Imm.(prim.List) {
			typ = valueimpl.TypeList
		}
		return fmt.Sprintf("p.%s(%q, %s, p.Pos, %s)", g.helper("NewNode"), typ, args[0], args[1])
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
		names := p.scopeNames(c.Imm.(prim.Attach).Names)
		if p.untyped() {
			// The Node library's AttachCaptures takes the frame.
			return fmt.Sprintf("p.AttachCaptures(%s, %s, %s, %s, p.Pos)", args[0], names, args[2], args[1])
		}
		return fmt.Sprintf("p.AttachCaptures(%s, %s, %s.Vals, %s, p.Pos)", args[0], names, args[2], args[1])
	case prim.OpAttachCaptures:
		names := p.scopeNames(c.Imm.(prim.Attach).Names)
		return fmt.Sprintf("p.AttachCaptures(%s, %s, []any{%s}, %s, p.Pos)", args[0], names, strings.Join(args[2:], ", "), args[1])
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
		return fmt.Sprintf("p.NewMissingNode(%s, %q, %s)", args[0], c.Imm.(prim.Insertion).Lit.Text, args[1])
	case prim.OpMissingValue:
		return fmt.Sprintf("p.NewTMissing(%s, %q, %s.Error())", args[0], c.Imm.(prim.Insertion).Lit.Text, args[1])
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
		return fmt.Sprintf("p.NewTError(%s, p.Pos, %s.Error())", args[0], args[1])
	case prim.OpNewErrorNode:
		return fmt.Sprintf("p.NewErrorNode(%s, %s)", args[0], args[1])
	case prim.OpFreshNode:
		return fmt.Sprintf("TFreshNode(%s)", args[0])
	case prim.OpConvertResult:
		x := c.Imm.(prim.Conversion)
		if x.Owned {
			return fmt.Sprintf("p.TConvertResultOwned(%s[%d], %s, %s)", p.g.Table, x.Rule, args[0], args[1])
		}
		return fmt.Sprintf("p.TConvertResult(%s[%d], %s)", p.g.Table, x.Rule, args[0])
	case prim.OpUseCtx:
		if p.constructionHelper() {
			return fmt.Sprintf("p.UseCtxFrom(%s)", args[0])
		}
		return fmt.Sprintf("p.UseCtx(TActCtx{P: p, Start: %s, End: p.Pos, Cbase: len(p.Created)})", args[0])
	case prim.OpEval:
		x := c.Imm.(prim.Action)
		defer p.caps(x.Names, args[1:])()
		stmts, res := g.actionStmts(x.Action, check.NewScope(), nil)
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
		if !p.isStatic(c.Args[1]) {
			x = g.typedGen.dconv(g.listType(list).Elem, x, args[0])
		}
		return args[0] + "." + g.stackOf(list) + ".Push(" + x + ")"
	case tval.OpRange:
		return "StackRange{Start: " + args[1] + ", End: " + args[0] + "." + g.stackOf(p.handleOf(c.Args[1])) + ".Len()}"
	case tval.OpEnd:
		return args[0] + ".End"
	case tval.OpCut:
		return args[0] + "." + g.stackOf(p.handleOf(c.Args[1])) + ".Cut(" + args[1] + ")"
	case tval.OpBox:
		return "any(" + args[0] + ")"
	case tval.OpUp:
		return g.staticUp(g.table.Module.Module(), c, args[0])
	case tval.OpUnbox:
		// The checker proved the type, so a value of another type, or none, is an error of the generator: the
		// assertion panics rather than going on with a nil struct.
		return args[0] + ".(" + g.staticType(g.table.Module.Module(), string(c.Imm.(tval.Type))) + ")"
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
	case prim.OpSkipLit:
		return p.skipLit(c.Imm.(prim.Lit), "!", "&&")
	case prim.OpLookClass:
		return "!" + p.lookClass(c.Imm.(prim.ClassLook))
	case prim.OpInClass:
		return p.reject(p.class(c.Imm.(prim.ClassID)), args[0])
	case prim.OpSkipTerminal:
		table, ok := g.terminalTable(c.Imm.(prim.TerminalProgram))
		if !ok {
			panic("primitive printer: an expectation of a terminal program does not fit its word")
		}
		return fmt.Sprintf("!p.%s(%s)", g.pickLogical("SkipTerminal"), table)
	case prim.OpSkipClasses:
		return fmt.Sprintf("!p.%s(%s)", g.pickLogical("ClassesSkip"), p.classRun(c.Imm.(prim.ClassRun)))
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
			caps[names[i]] = a
		}
	}
	prev := p.g.caps
	p.g.caps = caps
	return func() { p.g.caps = prev }
}

// guardIf prints the failure test of a first-character guard or of a character class of up to two
// characters, and the failure's expectation, as one call of the library (GuardHelpers): s is one of
//
//	if guardFails(ch, more) { expect(pos); exit }
//	if !more || !inClass(ch) { expect(pos); exit }
//	if guardLitFails(r) { expect(pos); exit }
//
// and the call, GuardRunes or RejectRunes, tests the condition, records the expectation if it holds
// and returns whether it did, so that the printed statement keeps only the jump. The call takes the
// expectation over (taken is 1); a condition of another form is printed as it is.
func (p *primPrinter) guardIf(s *code.If, args func(*code.Call) []string) (string, int, bool) {
	g := p.g
	if !g.params.GuardHelpers || s.Else != nil || s.Init != nil || len(s.Then.Stmts) < 2 {
		return "", 0, false
	}
	do, ok := s.Then.Stmts[0].(*code.Do)
	if !ok || do.Call.Callee != prim.OpExpect {
		return "", 0, false
	}
	x := do.Call.Imm.(prim.Expectation)
	if x.Message || p.expectHelper() != "Expect" || args(do.Call)[0] != "p.Pos" {
		return "", 0, false
	}
	if c, isCall := s.Cond.(*code.Call); isCall && c.Callee == prim.OpGuardLitFails {
		gd := c.Imm.(prim.Guard)
		// Only the ordinary read has the helper.
		if p.g.helper("HasChar") != "HasCharOrdinary" {
			return "", 0, false
		}
		g.guardSites++
		if !g.Params.Decide(GuardHelpers, guardHelper(g.guardSites)) {
			return "", 0, false
		}
		return fmt.Sprintf("p.GuardCharOrdinary(%d, %t, %d, %s)", gd.Rune, gd.Fold, gd.Depth, p.exp(x.Exp)), 1, true
	}
	var (
		cls      prim.Class
		ch, more string
		depth    int
		helper   string
	)
	switch c := s.Cond.(type) {
	case *code.Call:
		if c.Callee != prim.OpGuardFails {
			return "", 0, false
		}
		gd := c.Imm.(prim.Guard)
		cls, depth, helper = p.class(gd.Class), gd.Depth, "GuardRunes"
		a := args(c)
		ch, more = a[0], a[1]
	case *code.Binary:
		not, isNot := c.X.(*code.Unary)
		if c.Op != "||" || !isNot || not.Op != "!" {
			return "", 0, false
		}
		okVar, isLocal := not.X.(*code.Local)
		in, isIn := c.Y.(*code.Unary)
		if !isLocal || !isIn || in.Op != "!" {
			return "", 0, false
		}
		call, isCall := in.X.(*code.Call)
		if !isCall || call.Callee != prim.OpInClass {
			return "", 0, false
		}
		cls, helper = p.class(call.Imm.(prim.ClassID)), "RejectRunes"
		ch, more = args(call)[0], okVar.Name
	default:
		return "", 0, false
	}
	var runes []rune
	for _, r := range cls.Ranges {
		if r.Lo != r.Hi {
			return "", 0, false
		}
		runes = append(runes, r.Lo)
	}
	if len(runes) == 0 || len(runes) > 2 || helper == "GuardRunes" && cls.Negated {
		return "", 0, false
	}
	// The site is decided last, so that a guard printed in full is no site.
	g.guardSites++
	if !g.Params.Decide(GuardHelpers, guardHelper(g.guardSites)) {
		return "", 0, false
	}
	b := runes[len(runes)-1]
	if helper == "GuardRunes" {
		return fmt.Sprintf("p.GuardRunes(%s, %s, %d, %d, %d, %s)", more, ch, runes[0], b, depth, p.exp(x.Exp)), 1, true
	}
	return fmt.Sprintf("p.RejectRunes(%s, %s, %d, %d, %t, %s)", more, ch, runes[0], b, cls.Negated, p.exp(x.Exp)), 1, true
}

// skipLit returns the match of a literal without its value: the library's call, after an inlined test
// of the input read in place for a literal of one byte. not, "" or "!", precedes each call and or joins
// the two. A parser with Documents makes only the library's call, which records what the match reads.
func (p *primPrinter) skipLit(lit prim.Lit, not, or string) string {
	call := fmt.Sprintf("%sp.%s(%s, %q, %d)", not, p.g.pickLogical("SkipLiteral"), p.g.literal(lit.Text), lit.Text, p.desc(lit.Exp))
	if len(lit.Text) != 1 || p.document {
		return call
	}
	return fmt.Sprintf("%sp.%s(%d) %s %s", not, p.g.pickLogical("SkipByte"), lit.Text[0], or, call)
}

// lookClass returns the call of the lookahead of a class through its membership table.
func (p *primPrinter) lookClass(x prim.ClassLook) string {
	return fmt.Sprintf("p.%s(&%s, %d)", p.g.pickLogical("LookClass"), p.g.classTable(grammarClass(p.class(x.Class))), x.Site)
}

// classRun returns the name of the package variable that lists the steps of the class run (classSteps).
func (p *primPrinter) classRun(run prim.ClassRun) string {
	items := make([]ast.Expr, len(run))
	for i, cl := range run {
		items[i] = grammarClass(p.class(cl))
	}
	return p.g.classSteps(items)
}

// matchTextHelpers are the names of the library's NewMatch forms that have a form of their own for the
// text of the input up to the position (ConstructionHelpers).
var matchTextHelpers = []string{"NewMatch", "NewMatchV", "NewMatchOrdinary", "NewMatchOrdinaryV"}

// constructionHelper reports whether the form that the printer prints next is a call of the library's
// helper: ConstructionHelpers is on and the form, a site of its own, is decided so (Params.Decide).
func (p *primPrinter) constructionHelper() bool {
	g := p.g
	if !g.params.ConstructionHelpers {
		return false
	}
	g.constructionSites++
	return g.Params.Decide(ConstructionHelpers, constructionHelper(g.constructionSites))
}

// ruleValue prints the value of a scope and the end of its freshness as one call of the library
// (Target.Pair), a form of ConstructionHelpers.
func (p *primPrinter) ruleValue(c, next *code.Call, args func(*code.Call) []string, dst string) (string, bool) {
	if c.Callee != prim.OpScopeValue || next.Callee != prim.OpUnfresh || p.untyped() || !p.constructionHelper() {
		return "", false
	}
	a := args(c)
	return fmt.Sprintf("%s = p.RuleValue(%s, %s, %s)", dst, p.shaper(c.Imm.(prim.Shape)), a[0], a[1]), true
}

// insertText returns the name of the library form of NewMatch form name for the text up to the
// position: Text goes before the suffix V of a parser whose values have no ranges.
func insertText(name string) string {
	if base, ok := strings.CutSuffix(name, "V"); ok {
		return base + "TextV"
	}
	return name + "Text"
}

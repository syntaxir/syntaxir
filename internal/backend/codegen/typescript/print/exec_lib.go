package print

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/ir/code"
	"syntaxir.dev/sxir/internal/ir/code/action"
	"syntaxir.dev/sxir/internal/ir/code/exec"
	"syntaxir.dev/sxir/internal/ir/code/exec/library"
)

// tsMethod is a printed method of the TypeScript library's Parser class.
type tsMethod struct {
	// Name is the method's name, Text its source, indented for the class body.
	Name, Text string
}

// tsSpecs are the methods of the TypeScript library that the compositions replace. The methods of the
// Parser class that run rule bodies have resumable forms too, which the StreamParser class, the parser
// of a stream, takes (tsGenMethods). A parser with limit controls counts logical compute units (exec.Units): the call
// protocol counts the calls, their keys, the steps of growths and the entries of recovered errors it
// takes. The batch Parser's callBody observes nothing: the parsers of observed and Document parses
// override call, and count the entry of the call there (Parser.enterCall). The methods of tsDocClass
// belong to the DocumentParser class, the parser of a Document parse: its call takes callDocument,
// which memoizes the rules that the Document memoizes and records the input that each call examined.
// The work of a Document is free, so its methods count only the entries of recovered errors that the
// memoized call takes. memoAdvance applies the pending edits of the Document to an entry that a lookup
// finds; advanceEntry, the same form, belongs to the DocumentMemo class, which applies the edits to
// the entries at an edit and to an entry that a store joins. callTracked, of tsObsClass, is the
// memoized call of the ObservedParser class, which records how far each call examined the input
// without a Document; callUnmemoized belongs to the class that trackedLayer makes, which both extend.
// streamEmit, streamCommit and streamsIn, of tsStreamClass, belong to the StreamParser class: they
// deliver and commit the elements of the start rule's #stream repetition, as the Go stream does.
var tsSpecs = []struct {
	fn     string
	on     []string
	name   string
	target tsClass
}{
	{fn: "call", on: []string{exec.Missing, exec.Units}, name: "callBody"},
	{fn: "firstCall", name: "firstCall"},
	{fn: "threshold", on: []string{exec.Units}, name: "callThreshold"},
	{fn: "thresholdCall", on: []string{exec.Units}, name: "thresholdCall"},
	{fn: "threshold", on: []string{exec.Document, exec.Observe, exec.Units}, name: "callThresholdTracked", target: tsObsClass},
	{fn: "document", on: []string{exec.Document}, name: "callDocument", target: tsDocClass},
	{fn: "unmemoized", on: []string{exec.Missing}, name: "callUnmemoized", target: tsDocClass},
	{fn: "memoized", on: []string{exec.Document, exec.Observe, exec.Missing, exec.Units}, name: "callMemo", target: tsDocClass},
	{fn: "memoized", on: []string{exec.Document, exec.Observe, exec.Missing, exec.Units}, name: "callTracked", target: tsObsClass},
	{fn: "memoAdvance", on: []string{exec.Document}, name: "memoAdvance", target: tsDocClass},
	{fn: "memoAdvance", on: []string{exec.Document}, name: "advanceEntry", target: tsDocClass},
	// The repetition runs of a Document parse, which the rule bodies run through the resume methods of
	// DocumentParser (resumeStart and the others), the forms of the Flow operations of the same names.
	// runBegin and runEnd take other names, since runBegin is the walk of a run site.
	{fn: "runStart", on: tsRunOn, name: "runStart", target: tsDocClass},
	{fn: "runMore", on: tsRunOn, name: "runMore", target: tsDocClass},
	{fn: "runReplay", on: tsRunOn, name: "runReplay", target: tsDocClass},
	{fn: "runPrefix", on: tsRunOn, name: "runPrefix", target: tsDocClass},
	{fn: "runResync", on: tsRunOn, name: "runResync", target: tsDocClass},
	{fn: "runTail", on: tsRunOn, name: "runTail", target: tsDocClass},
	{fn: "runTake", on: tsRunOn, name: "runTake", target: tsDocClass},
	{fn: "runBegin", on: tsRunOn, name: "runElemBegin", target: tsDocClass},
	{fn: "runEnd", on: tsRunOn, name: "runElemEnd", target: tsDocClass},
	{fn: "runFinish", on: tsRunOn, name: "runFinish", target: tsDocClass},
	{fn: "grow", on: []string{exec.Missing, exec.Units}, name: "grow"},
	// The invocation of a rule's body (rule.invoke and rule.invokePlain), whose units the caller counts.
	{fn: "invoke", name: "invoke"},
	{fn: "invokePlain", on: []string{exec.Missing}, name: "invokePlainBody"},
	{fn: "expect", name: "expect"},
	{fn: "mergeKept", name: "mergeKept"},
	{fn: "mergeExpected", name: "mergeExpected"},
	{fn: "keep", name: "keep"},
	// The Operators Rule loop and backtracking.
	{fn: "operatorsParse", on: []string{exec.Missing, exec.Units}, name: "operatorsRuleParse"},
	{fn: "operatorsLevel", on: []string{exec.Missing, exec.Units}, name: "operatorsRuleLevel"},
	{fn: "operatorsExpr", on: []string{exec.Missing, exec.Units}, name: "operatorsRuleExpr"},
	{fn: "operatorsNud", on: []string{exec.Missing, exec.Units}, name: "operatorsRuleNud"},
	{fn: "longest", on: []string{exec.Missing, exec.Units}, name: "longest"},
	{fn: "skipTrivia", on: []string{exec.Missing}, name: "skipTrivia"},
	{fn: "reset", on: []string{exec.Missing}, name: "reset"},
	// Predicates and bindings.
	{fn: "predicate", name: "predicate"},
	{fn: "bind", name: "bind"},
	// The operators of action expressions.
	{fn: "equal", name: "actionEqual"},
	{fn: "index", name: "actionIndex"},
	{fn: "binary", name: "actionBinary"},
	{fn: "unary", name: "actionUnary"},
	{fn: "logic", name: "actionLogic"},
	{fn: "member", name: "actionMember"},
	{fn: "push", name: "actionPush"},
	{fn: "items", name: "actionItems"},
	{fn: "filterKeep", name: "actionFilterKeep"},
	{fn: "length", name: "actionLength"},
	{fn: "text", name: "actionText"},
	{fn: "convert", name: "actionConvert"},
	{fn: "cover", name: "actionCover"},
	{fn: "made", name: "actionMade"},
	{fn: "hull", name: "actionHull"},
	{fn: "enter", name: "actionEnter"},
	{fn: "conforms", name: "fieldConforms"},
	{fn: "valueConforms", name: "valueConforms"},
	{fn: "elemsConform", name: "elemsConform"},
	{fn: "tupleConform", name: "tupleConform"},
	{fn: "streamEmit", on: []string{exec.Stream, exec.Units}, name: "streamEmit", target: tsStreamClass},
	{fn: "streamCommit", on: []string{exec.Stream}, name: "streamCommit", target: tsStreamClass},
	{fn: "streamsIn", on: []string{exec.Stream}, name: "streamsIn", target: tsStreamClass},
}

// tsClassTarget returns the target that prints the methods of the class c, in a library specialized for
// the missing-token mode if missing is set (tsMissingTarget), with the forms of the library's own code that
// refs leaves: packed failures unless refs has refTupleFailures (tsPackedTarget), and carries in fields
// unless it has refObjectCarries (tsCarryTarget).
func tsClassTarget(c tsClass, missing bool, refs libRef) *Target {
	t := tsTarget
	switch c {
	case tsDocClass:
		t = tsDocTarget
	case tsObsClass:
		t = tsObsTarget
	case tsStreamClass:
		t = tsStreamTarget
	}
	if missing {
		t = tsMissingTarget(t)
	}
	if refs&refTupleFailures == 0 {
		t = tsPackedTarget(t)
	}
	if refs&refObjectCarries == 0 {
		t = tsCarryTarget(t)
	}
	return t
}

// tsFailClass is the class of the failures of action expressions in a library with ts-packed-failures.
const tsFailClass = "ActFailure"

// tsPackedTarget returns the target that prints the methods of base in a library with ts-packed-failures: a
// pair of a result and the failure of an action expression is one value (Target.Failure), and a failure
// that is not null is an ActFailure that holds the text of the failure.
func tsPackedTarget(base *Target) *Target {
	t := *base
	t.Failure, t.FailClass = action.Fail, tsFailClass
	t.Handle = func(name string) string { return tsPackedHandle(name, base.Handle) }
	t.Op = func(c *code.Call, a []string) string {
		if c.Callee == "val.fail" {
			return "new " + tsFailClass + "(" + base.Op(c, a) + ")"
		}
		return base.Op(c, a)
	}
	return &t
}

// tsCarryParts are the parts of a carry of an Operators Rule in a library with ts-carry-fields: the fields of
// the parser named carry with the suffix of each part hold the carry of the running activation, and a carry
// that the printed code saves is held in locals of the parts (Target.Parts).
var tsCarryParts = []Part{{Suffix: "A", Type: "OperatorsRuleAttempt | null"}, {Suffix: "Pos", Type: "number"},
	{Suffix: "Depth", Type: "number"}, {Suffix: "Newest", Type: "number"}, {Suffix: "Env", Type: "Env | null"},
	{Suffix: "CutFailed", Type: "boolean"}, {Suffix: "FailOp", Type: "OperatorsRuleOp | null"}, {Suffix: "FailMin", Type: "number"}}

// tsCarryNull is the null carry of the model (no carry kept) in the parts of tsCarryParts, for the
// conformance harness (OperationMethods): the tuple of the parts of an empty carry, and the test of a tuple of
// them, at the index of its first part, for one. A carry is empty when its position is -1, which dropCarry sets
// and keepCarry replaces with the position of the parse.
var tsCarryNull = partsNull{tuple: "[null, -1, 0, 0, null, false, null, 0]", test: "r[%d + 1] === -1"}

// tsCarryTarget returns the target that prints the methods of base in a library with ts-carry-fields: the carry
// of the running activation is held in the parser's fields (tsCarryParts), with carryPos -1 for none, and a saved
// carry in the locals of its parts, so that no carry is an object of its own.
func tsCarryTarget(base *Target) *Target {
	t := *base
	t.Parts = maps.Clone(base.Parts)
	t.Parts[exec.Carry] = tsCarryParts
	t.Op = func(c *code.Call, a []string) string {
		switch c.Callee {
		case "opr.clearCarry":
			return "this.dropCarry()"
		case "opr.failed":
			// An empty carry records no failure: its failOp is null.
			return fmt.Sprintf("(this.carryFailOp === %s && this.carryFailMin === %s)", a[0], a[1])
		case "opr.carry", "opr.setCarry", "opr.take":
			panic("core: " + c.Callee + " prints as statements under ts-carry-fields")
		}
		return base.Op(c, a)
	}
	t.Stmt = func(c *code.Call, a []string, dst []string, decl string) (string, bool) {
		var lines []string
		switch c.Callee {
		case "opr.carry":
			if decl == "" {
				panic("core: opr.carry sets a local of parts that is not declared there")
			}
			if dst[0] == "_" {
				return "", true
			}
			for _, q := range tsCarryParts {
				lines = append(lines, fmt.Sprintf("%s %s%s = this.carry%s;", decl, dst[0], q.Suffix, q.Suffix))
			}
			return strings.Join(lines, "\n"), true
		case "opr.setCarry":
			for _, q := range tsCarryParts {
				lines = append(lines, fmt.Sprintf("this.carry%s = %s%s;", q.Suffix, a[0], q.Suffix))
			}
			return strings.Join(lines, "\n"), true
		case "opr.take":
			took := dst[1]
			if took == "_" {
				panic("core: opr.take without its second result")
			}
			lhs := func(name string) string {
				if decl != "" {
					return decl + " " + name
				}
				return name
			}
			return fmt.Sprintf("%s = this.takeCarry(%s);\n%s = %s ? this.carryA : null;", lhs(took), a[0], lhs(dst[0]), took), true
		}
		if base.Stmt == nil {
			return "", false
		}
		return base.Stmt(c, a, dst, decl)
	}
	return &t
}

// tsPackedHandle returns the TypeScript type of the handle type name under ts-packed-failures, which handle
// returns otherwise: a failure is an ActFailure or null.
func tsPackedHandle(name string, handle func(string) string) string {
	if name == action.Fail {
		return tsFailClass + " | null"
	}
	return handle(name)
}

// tsLevelCalls are the calls of compositions of the library that the printed forms run on the stack of generators of the
// driver, not nested (tsDeepTarget, tsGenTarget): the one recursion of the library's own methods, the levels of an
// Operators Rule.
var tsLevelCalls = map[string]bool{"operatorsLevel": true}

// tsTypeRecursion are the compositions that recurse along the structure of a declared type, not of the input: the check
// that a value conforms to a type, whose depth is the nesting of the grammar's types. The nesting that the input adds
// is that of the values, which the check reads without recursion into them (a named type is compared by name).
var tsTypeRecursion = map[string]bool{"conforms": true, "valueConforms": true, "elemsConform": true, "tupleConform": true}

// checkLibraryCycles reports an internal error if the compositions of the library lib call one another on a cycle that
// no call of breaks cuts: a recursion of the library's own methods, not through the call of a rule, that the heap stack
// would not run, so that a deep nesting would grow the host stack.
func checkLibraryCycles(lib *library.Library, breaks map[string]bool) error {
	calls := map[string][]string{}
	for i, s := range tsSpecs {
		code.Walk(lib.Funcs[i].Body, nil, func(e code.Expr) {
			if c, ok := e.(*code.Call); ok && c.Fn == nil && !breaks[c.Callee] && !tsTypeRecursion[c.Callee] {
				calls[s.fn] = append(calls[s.fn], c.Callee)
			}
		})
	}
	const (
		open = iota + 1
		done
	)
	state := map[string]int{}
	var visit func(fn string, path []string) error
	visit = func(fn string, path []string) error {
		switch state[fn] {
		case open:
			return fmt.Errorf("tslib: the library methods %s call one another on a cycle that the heap stack does not run", strings.Join(append(path, fn), " -> "))
		case done:
			return nil
		}
		state[fn] = open
		for _, c := range calls[fn] {
			if err := visit(c, append(path, fn)); err != nil {
				return err
			}
		}
		state[fn] = done
		return nil
	}
	for _, s := range tsSpecs {
		if err := visit(s.fn, nil); err != nil {
			return err
		}
	}
	return nil
}

// tsDeepTarget returns the target that prints the methods of base in a library with ts-deep-calls: the body of a rule runs
// on the stack of generators of Parser.drive from the nesting Parser.deepAt, if the rule has a resumable form
// (Parser.deepBody), and in place as Rule.body otherwise.
func tsDeepTarget(base *Target) *Target {
	t := *base
	t.Op = func(c *code.Call, a []string) string {
		if c.Callee == "rule.body" {
			return fmt.Sprintf("(this.depth > this.deepAt ? this.deepBody(%s, %s) : %s.body(this, %[2]s))", a[0], a[1], a[0])
		}
		return base.Op(c, a)
	}
	t.Call = func(callee string, a []string, call string) (string, bool) {
		if callee == "operatorsLevel" {
			// A level of the recursion of the Operators Rule loop past the nesting runs on the stack of generators.
			return fmt.Sprintf("(this.depth > this.deepAt ? this.drive(this.operatorsRuleLevelGen(%s, %s)) : %s)", a[0], a[1], call), true
		}
		return "", false
	}
	return &t
}

// tsRunOn are the features of the methods of the repetition runs of a Document. Their work counts no
// units; under exec.Units a reused element is a step at which a cancellation is observed (budget.poll).
var tsRunOn = []string{exec.Document, exec.Units}

// tsClass selects the target that prints a method of the library (tsSpecs): tsTarget, tsDocTarget,
// tsObsTarget or tsStreamTarget.
type tsClass int

const (
	tsBatchClass tsClass = iota
	tsDocClass
	tsObsClass
	// tsStreamClass is the StreamParser class, the parser of a stream: its methods deliver and commit
	// the elements of the #stream repetition (tsStreamTarget).
	tsStreamClass
)

// specFeatures maps the features of the compositions that the library's methods are specialized
// for to the features of a parser: a parser with limit controls counts logical compute units.
var specFeatures = map[string]common.Feature{exec.Document: common.FeatureDocument, exec.Observe: common.FeatureObserve, exec.Units: common.FeatureBudget, exec.Stream: common.FeatureStream,
	exec.Missing: common.FeatureMissing}

// LibraryRequests returns the specializations that the TypeScript library of a parser with the
// features fs requests of the compositions (library.Request), one per method of tsSpecs, in its
// order: each is specialized for the features of its specification that fs has, under the name of
// its method, which is unique in the library; the printer prints it under the name of its
// composition, which the calls of the other methods take.
func LibraryRequests(fs common.FeatureSet) ([]library.Request, error) {
	rs := make([]library.Request, len(tsSpecs))
	for i, s := range tsSpecs {
		var on []string
		for _, o := range s.on {
			f, ok := specFeatures[o]
			if !ok {
				return nil, fmt.Errorf("tslib: the method %s is specialized for %s, which no feature of a parser maps to", s.name, o)
			}
			if fs.Has(f) {
				on = append(on, o)
			}
		}
		rs[i] = library.Request{Fn: s.fn, On: on, Name: s.name}
	}
	return rs, nil
}

// tsMethodsFor returns the printed methods of the TypeScript library from lib, the specialized
// compositions of the requests of LibraryRequests, in the forms of the library's own code that refs leaves
// (tsClassTarget), with deep calls unless refs has refNoDeep (tsDeepTarget).
func tsMethodsFor(lib *library.Library, refs libRef) ([]tsMethod, error) {
	deep := refs&refNoDeep == 0
	methods, _, err := libraryFuncs(lib)
	if err != nil {
		return nil, err
	}
	if len(methods) != len(tsSpecs) {
		return nil, fmt.Errorf("tslib: the library holds no specialized method for each request of the TypeScript library")
	}
	m := lib.Module
	missing := libMissing(lib)
	var out []tsMethod
	for i, s := range tsSpecs {
		if f := lib.Funcs[i]; lib.Requests[i].Fn != s.fn || f.Name != s.name {
			return nil, fmt.Errorf("tslib: the specialized function %d of the library is %s of %s, not the method %s", i, f.Name, lib.Requests[i].Fn, s.name)
		}
		// The method is printed from a copy named after its composition, whose name the printer maps
		// to the name that calls of the composition take (FuncName).
		f := *lib.Funcs[i]
		f.Name = s.fn
		t := tsClassTarget(s.target, missing, refs)
		if deep {
			t = tsDeepTarget(t)
		}
		src, err := Method(m, &f, t)
		if err != nil {
			return nil, err
		}
		if printed := t.FuncName(s.fn); printed != s.name {
			// The method is printed under the name that calls of fn take; this form has its own.
			head := "\n  " + printed + "("
			if strings.Count(src, head) != 1 {
				return nil, fmt.Errorf("tslib: the printed method %s has %d heads %q", s.name, strings.Count(src, head), head)
			}
			src = strings.Replace(src, head, "\n  "+s.name+"(", 1)
			// The comment of the method names it too.
			if doc := "  // " + printed + " "; strings.HasPrefix(src, doc) {
				src = "  // " + s.name + " " + src[len(doc):]
			}
		}
		out = append(out, tsMethod{Name: s.name, Text: src})
	}
	// The resumable forms are the parser's only where a stream or a deep nesting runs them: a library without
	// either carries none of them, nor the driver that runs them.
	if deep || libStream(lib) {
		if err := checkLibraryCycles(lib, tsLevelCalls); err != nil {
			return nil, err
		}
		gens, err := tsGenMethods(lib, refs)
		if err != nil {
			return nil, err
		}
		out = append(out, gens...)
	}
	kind, name := tsMemberKind()
	out = append(out, tsMethod{Name: "actionError", Text: tsActionError()}, tsMethod{Name: "memberKind", Text: kind},
		tsMethod{Name: "memberName", Text: name})
	return out, nil
}

// tsFrameMark returns the declarations, with decl, of the parts of the backtracking point m, whose number
// of insertions is missing.
func tsFrameMark(decl, m, missing string) string {
	return fmt.Sprintf("%s %sPos = this.pos;\n%[1]s %[2]sEnv = this.env;\n%[1]s %[2]sTrail = this.trail.length;\n%[1]s %[2]sRec = this.recovered.length;\n%[1]s %[2]sMissing = %[3]s;", decl, m, missing)
}

// libStream reports whether the library lib serves a parser with a stream: a request of its methods is
// specialized for exec.Stream, which LibraryRequests asks for a parser with common.FeatureStream.
func libStream(lib *library.Library) bool {
	for _, r := range lib.Requests {
		if slices.Contains(r.On, exec.Stream) {
			return true
		}
	}
	return false
}

// libMissing reports whether the library lib is specialized for the missing-token mode: a request
// of its methods is specialized for exec.Missing, which LibraryRequests asks for a parser with
// common.FeatureMissing.
func libMissing(lib *library.Library) bool {
	for _, r := range lib.Requests {
		if slices.Contains(r.On, exec.Missing) {
			return true
		}
	}
	return false
}

// tsMissingTarget returns the target that prints the methods of base in a library specialized for the
// missing-token mode (libMissing). The rule operations exclude a rule that can insert from the memo in
// the mode, as the Exec IR contracts and the engine do: rule.memo, and rule.docMemo except for a
// leader, which still grows through its memo; and a backtracking point keeps the number of insertions on
// the path. Without the mode no rule inserts, so base prints the plain flags and no insertion.
func tsMissingTarget(base *Target) *Target {
	t := *base
	t.Op = func(c *code.Call, a []string) string {
		s := base.Op(c, a)
		switch c.Callee {
		case "rule.memo", "rule.docOnlyMemo":
			if s == "false" {
				return s
			}
			return "(" + s + " && !this.insertsRule(" + a[0] + "))"
		case "rule.docMemo":
			return fmt.Sprintf("(%s && (%s.leader || !this.insertsRule(%[2]s)))", s, a[0])
		}
		return s
	}
	t.Stmt = func(c *code.Call, a []string, dst []string, decl string) (string, bool) {
		if c.Callee == "frame.mark" {
			return tsFrameMark(decl, dst[0], "this.missingLen()"), true
		}
		return base.Stmt(c, a, dst, decl)
	}
	return &t
}

// tsResumeOps are the operations that run the body of a rule or the skip or a line of an Operators Rule,
// which suspend in the parse of a stream where they demand input that has not arrived: a method that
// reaches one of them has a resumable form.
var tsResumeOps = map[string]bool{"rule.invoke": true, "rule.invokePlain": true, "rule.body": true, "opr.match": true, "opr.skip": true}

// tsResuming returns the compositions of the methods of the library's Parser class (tsBatchClass) that
// reach the body of a rule (tsResumeOps), directly or through another such composition, specialized as
// the methods are: those with a resumable form. Only the parse of a stream, which is neither a Document
// nor an observed parse, takes the resumable forms, so the other classes have none.
func tsResuming(lib *library.Library) (map[string]bool, error) {
	calls := map[string][]string{}
	for i, s := range tsSpecs {
		if s.target != tsBatchClass && !tsObservedGens[s.name] {
			continue
		}
		if _, ok := calls[s.fn]; ok && s.target == tsBatchClass {
			return nil, fmt.Errorf("tslib: the composition %s has two methods in the Parser class", s.fn)
		}
		cs := calls[s.fn]
		if cs == nil {
			cs = []string{}
		}
		code.Walk(lib.Funcs[i].Body, nil, func(e code.Expr) {
			if c, ok := e.(*code.Call); ok && c.Fn == nil {
				cs = append(cs, c.Callee)
			}
		})
		calls[s.fn] = cs
	}
	res := map[string]bool{}
	for changed := true; changed; {
		changed = false
		for fn, cs := range calls {
			if res[fn] {
				continue
			}
			for _, c := range cs {
				if tsResumeOps[c] || res[c] {
					res[fn], changed = true, true
					break
				}
			}
		}
	}
	// A resumable method calls the resumable forms of the compositions that reach a body, which only
	// the methods of the Parser class have.
	for fn := range res {
		for _, c := range calls[fn] {
			if _, ok := calls[c]; !ok && lib.Module.Op(c) == nil {
				return nil, fmt.Errorf("tslib: the resumable method of %s calls %s, which is no method of the Parser class", fn, c)
			}
		}
	}
	return res, nil
}

// tsGenMethods returns the resumable forms of the methods of the library's Parser class that reach the
// body of a rule (tsResuming), printed from the same specialized compositions under the method's name
// with the suffix Gen as generator methods of the StreamParser class: each runs the resumable body of a
// rule (StreamParser.bodyGens) and the resumable forms of the methods it calls with yield*, and so
// yields the units of input that they lack; every other operation is the method's own. The parser of
// an observed stream, ObservedStreamParser, calls rules as the parser of an observed parse does: it
// has the resumable forms of the calls of that parser (tsObservedGens), printed for its classes, in
// the forms of the library's own code that refs leaves (tsClassTarget).
func tsGenMethods(lib *library.Library, refs libRef) ([]tsMethod, error) {
	res, err := tsResuming(lib)
	if err != nil {
		return nil, err
	}
	missing := libMissing(lib)
	var out []tsMethod
	for i, s := range tsSpecs {
		var base *Target
		switch {
		case s.target == tsBatchClass && res[s.fn]:
			base = tsClassTarget(tsBatchClass, missing, refs)
		case tsObservedGens[s.name]:
			base = tsClassTarget(tsDocClass, missing, refs)
			if s.target == tsObsClass {
				base = tsClassTarget(tsObsClass, missing, refs)
			}
			reaches := false
			code.Walk(lib.Funcs[i].Body, nil, func(e code.Expr) {
				if c, ok := e.(*code.Call); ok && c.Fn == nil && (tsResumeOps[c.Callee] || res[c.Callee]) {
					reaches = true
				}
			})
			if !reaches {
				return nil, fmt.Errorf("tslib: the method %s of an observed parse reaches no rule body, so it has no resumable form", s.name)
			}
		default:
			continue
		}
		f := *lib.Funcs[i]
		f.Name = s.fn
		f.Doc = strings.TrimSpace(f.Doc) + "\nThis is its resumable form, which yields the units of input that the bodies it runs lack."
		t := tsGenTarget(base, res)
		src, err := Method(lib.Module, &f, t)
		if err != nil {
			return nil, err
		}
		if printed := t.FuncName(s.fn); printed != s.name+"Gen" {
			// The method is printed under the name that calls of fn take; this form has its own.
			head := "\n  *" + printed + "("
			if strings.Count(src, head) != 1 {
				return nil, fmt.Errorf("tslib: the printed method %sGen has %d heads %q", s.name, strings.Count(src, head), head)
			}
			src = strings.Replace(src, head, "\n  *"+s.name+"Gen(", 1)
			if doc := "  // " + printed + " "; strings.HasPrefix(src, doc) {
				src = "  // " + s.name + "Gen " + src[len(doc):]
			}
		}
		out = append(out, tsMethod{Name: "*" + s.name + "Gen", Text: src})
	}
	return out, nil
}

// tsObservedGens are the methods of the parsers of observed parses whose resumable forms the parser
// of an observed stream (ObservedStreamParser) takes: the unmemoized call of TrackedParser and the
// memoized call of ObservedParser (callTracked), which ObservedStreamParser.callBodyGen runs.
var tsObservedGens = map[string]bool{"callUnmemoized": true, "callTracked": true, "callThresholdTracked": true, "callDocument": true, "callMemo": true}

// tsGenTarget returns the target that prints the resumable form of a method that base prints: the
// compositions of res and the operations that run a body (tsResumeOps) are the resumable forms, which
// yield what they yield.
func tsGenTarget(base *Target, res map[string]bool) *Target {
	t := *base
	t.Generator = true
	t.Yields = func(name string) bool { return res[name] }
	t.FuncName = func(name string) string {
		if res[name] {
			return base.FuncName(name) + "Gen"
		}
		return base.FuncName(name)
	}
	t.Op = func(c *code.Call, a []string) string {
		switch c.Callee {
		case "rule.invoke":
			return fmt.Sprintf("(yield* this.invokeGen(%s, %s))", a[0], a[1])
		case "rule.invokePlain":
			return fmt.Sprintf("(yield* this.invokePlainBodyGen(%s, %s))", a[0], a[1])
		case "rule.body":
			// The rules that a resumable form calls are those whose bodies are resumable, which have one: the body
			// runs on the stack of generators of the driver (Parser.drive), not nested in this generator.
			return fmt.Sprintf("(yield* this.enter(this.genOf(%s)!, %s))", a[0], a[1])
		case "opr.match":
			// A line that cannot suspend has no resumable form.
			l := "(" + a[0] + " as ResumableLine)"
			return fmt.Sprintf("(%s.mGen === undefined ? %s.m(this) : (yield* %s.mGen!(this)))", l, a[0], l)
		case "opr.row":
			// The row reads the unit at the position, which the parse of a stream suspends for.
			return "(yield* this.operatorsRuleRowGen(" + a[0] + "!))"
		case "opr.skip":
			o := "(" + a[0] + ".operatorsRule! as ResumableOperatorsRule)"
			return fmt.Sprintf("(%s.skipGen === undefined ? %s.skip!(this) : (yield* %s.skipGen!(this))) !== undefined", o, o, o)
		}
		return base.Op(c, a)
	}
	t.Call = func(callee string, a []string, call string) (string, bool) {
		if callee == "operatorsLevel" {
			// The recursion of the Operators Rule loop runs on the stack of generators of the driver, not nested.
			return fmt.Sprintf("(yield* this.enterLevel(%s, %s))", a[0], a[1]), true
		}
		return "", false
	}
	return &t
}

// tsOpTable returns the TypeScript array of the names of the operators that the failure code indexes.
func tsOpTable(code int) string {
	list := action.BinaryOps
	switch code {
	case action.ErrUnary:
		list = action.UnaryOps
	case action.ErrLogical:
		list = action.LogicalOps
	}
	q := make([]string, len(list))
	for i, o := range list {
		q[i] = fmt.Sprintf("%q", o)
	}
	return "[" + strings.Join(q, ", ") + "]"
}

// tsTruncatePeak prints the truncation of the working stack a to n elements with the library's
// truncatePeak, which raises the stack's high-water mark peak to its length first, since the memory
// count holds a working stack at the most it has held at once (StackPeaks in lib.ts), and truncates
// with truncate, which stores the length only when the array is longer: V8 runs every store to an
// array's length in its runtime, even one that keeps the length (see the head of lib.ts). The library
// of the setting ts-guarded-lengths off stores the length bare.
func tsTruncatePeak(a, peak, n string) string {
	return fmt.Sprintf("%[2]s = truncatePeak(%[1]s, %[3]s, %[2]s);", a, peak, n)
}

// tsMemberKind returns the methods that classify a member name by action.MemberKinds: memberKind returns
// its kind, and memberName the name of the field or capture that a member of that kind reads.
func tsMemberKind() (kind, name string) {
	var b strings.Builder
	b.WriteString("  // memberKind returns the kind of the member read name (action.MemberKinds).\n  memberKind(name: string): number {\n    switch (name) {\n")
	for code, k := range action.MemberKinds {
		if code != action.MemberCapture && k.Spelling != "" {
			fmt.Fprintf(&b, "      case %q:\n        return %d; // %s\n", k.Spelling, code, k.Name)
		}
	}
	b.WriteString("    }\n")
	k := action.MemberKinds[action.MemberCapture]
	fmt.Fprintf(&b, "    if (name.startsWith(%q)) {\n      return %d; // %s\n    }\n", k.Spelling, action.MemberCapture, k.Name)
	fmt.Fprintf(&b, "    return %d; // %s\n  }", action.MemberField, action.MemberKinds[action.MemberField].Name)
	return b.String(), fmt.Sprintf("  // memberName returns the name of the field or capture that the member read name of the kind reads.\n  memberName(kind: number, name: string): string {\n    return kind === %d ? name.slice(%d) : name;\n  }",
		action.MemberCapture, len(k.Spelling))
}

// tsActionError returns the method that makes the text of a failure of an action expression from action.ActionErrors.
func tsActionError() string {
	var b strings.Builder
	b.WriteString("  actionError(code: number, a: Value, b: Value, op: number, n: number): string {\n    switch (code) {\n")
	for code, e := range action.ActionErrors {
		var t strings.Builder
		for _, seg := range e.Segments() {
			switch seg.Hole {
			case "":
				t.WriteString(strings.NewReplacer("\\", "\\\\", "`", "\\`", "$", "\\$").Replace(seg.Text))
			case "a", "b":
				t.WriteString("${typeName(" + seg.Hole + ")}")
			case "op":
				t.WriteString("${" + tsOpTable(code) + "[op]}")
			case "name":
				t.WriteString("${b as string}")
			case "i":
				t.WriteString("${a}")
			case "n":
				t.WriteString("${n}")
			}
		}
		t.WriteString(e.Hint)
		fmt.Fprintf(&b, "      case %d: // %s\n        return `%s`;\n", code, e.Name, t.String())
	}
	b.WriteString("    }\n    throw new Error(\"no action expression failure\");\n  }")
	return b.String()
}

// tsIsolationParts are the parts of the mark that exp.isolate returns and exp.unisolate takes: the farthest
// position and the base of the record that the isolation set aside. The two operations print the mark as
// the locals of these parts, and tsTarget.Parts names them for the callers that hold such a mark.
var tsIsolationParts = []Part{{Suffix: "Far", Type: "number"}, {Suffix: "Base", Type: "number"}}

// tsTarget is the TypeScript implementation of the operations in the library's Parser class.
var tsTarget = &Target{
	Source: "internal/ir/code/exec/compose",
	Packed: exec.Value,
	Parts: map[string][]Part{
		// The set of an isolation is the range of the stack of the record that it ended.
		exec.Set: {{Suffix: "From", Type: "number"}, {Suffix: "To", Type: "number"}},
		// A backtracking point is the position, the environment, the length of the trail, the
		// number of recovered errors and the number of insertions on the path of the missing-token mode.
		exec.Backtrack: {{Suffix: "Pos", Type: "number"}, {Suffix: "Env", Type: "Env | null"}, {Suffix: "Trail", Type: "number"},
			{Suffix: "Rec", Type: "number"}, {Suffix: "Missing", Type: "number"}},
		// The mark of an isolation is the farthest position and the base of the record that it set aside.
		exec.Mark: tsIsolationParts,
	},
	Handle: func(name string) string {
		return map[string]string{
			exec.Rule: "Rule", exec.Value: "R", exec.Entry: "MemoEntry | null", exec.Draft: "MemoEntry", exec.Values: "Value[] | null",
			exec.Errs: "Errs", exec.Kept: "number[]", exec.ExpID: "number", exec.EditLog: "DocumentEdit[]",
			exec.Ctx: "CtxCall", exec.Res: "CtxResult | null", exec.Grow: "GrowState", exec.Run: "RunState",
			exec.Frame: "Frame", exec.Scope: "Env | null", exec.Operators: "OperatorsRuleOp[]", exec.Operator: "OperatorsRuleOp",
			exec.Dispatch: "OperatorsRuleTable | null", exec.Row: "Uint32Array | null",
			exec.Line: "OperatorsRuleLine", exec.Attempt: "OperatorsRuleAttempt | null",
			exec.Carry: "OperatorsRuleCarry | null", action.Action: "Action", exec.Datum: "Value", action.Seq: "readonly (Node | null)[]",
			action.Obj: "Node", action.Name: "string", action.Str: "string", action.Act: "Actx", action.Fail: "Value", action.Elem: "Node | null", action.List: "readonly (Node | null)[]", action.Reader: "readonly (Node | null)[]",
			action.NodeType: "string", action.FType: "FieldType",
		}[name]
	},
	Zero: func(name string) string {
		// A set of expectations starts empty.
		return map[string]string{exec.Kept: "noExp"}[name]
	},
	FuncName: func(name string) string {
		for _, s := range tsSpecs {
			if s.fn == name {
				return s.name
			}
		}
		return ""
	},
	Reg: func(name string) string {
		return map[string]string{exec.Pos: "this.pos", exec.Silent: "this.silent", exec.Cut: "this.cut"}[name]
	},
	Negate: func(c *code.Call, a []string) (string, bool) {
		switch c.Callee {
		case "opr.found":
			return a[0] + " === null", true
		case "opr.hasSkip":
			return a[0] + ".operatorsRule!.skip === null", true
		case "opr.infix":
			return a[0] + `.kind !== "infix"`, true
		case "rec.none":
			return a[0] + " !== null", true
		}
		return "", false
	},
	Op: func(c *code.Call, a []string) string {
		switch c.Callee {
		case "val.kind":
			return "valKind(" + a[0] + ")"
		case "val.unbox":
			return "unboxValue(" + a[0] + ")"
		case "val.fromBool":
			return a[0]
		case "val.toBool":
			return "(" + a[0] + " as boolean)"
		case "val.fail":
			return fmt.Sprintf("this.actionError(%s, %s, %s, %s, %s)", a[0], a[1], a[2], a[3], a[4])
		case "int.add", "int.sub", "int.mul", "int.quo", "int.rem", "int.cmp", "int.index":
			return "int" + strings.ToUpper(c.Callee[4:5]) + c.Callee[5:] + "(" + strings.Join(a, ", ") + ")"
		case "int.neg":
			return "intNeg(" + a[0] + ")"
		case "int.zero":
			return "(" + a[0] + " === 0)"
		case "str.add", "str.cmp", "str.eq":
			return "this.str" + strings.ToUpper(c.Callee[4:5]) + c.Callee[5:] + "(" + strings.Join(a, ", ") + ")"
		case "reader.open", "list.open":
			return "seqItems(" + a[0] + ")"
		case "seq.len", "list.len", "reader.len":
			return a[0] + ".length"
		case "list.at":
			return "unboxValue(" + a[0] + "[" + a[1] + "]!)"
		case "seq.at", "reader.at":
			return a[0] + "[" + a[1] + "]!"
		case "elem.value":
			return "unboxValue(" + a[0] + ")"
		case "val.name", "val.fromInt":
			return a[0]
		case "node.elem":
			return a[0]
		case "val.box":
			return a[0] + ".box(" + a[1] + ")"
		case "node.hasText":
			return a[0] + ".terminal"
		case "node.width":
			return "(" + a[0] + ".end - " + a[0] + ".start)"
		case "node.count":
			return a[0] + ".children.length"
		case "node.rangeText":
			// The text of a node in a stream is an event (Parser.heldText, Parser.rangeText).
			return "this.rangeText(" + a[0] + ".start, " + a[0] + ".end)"
		case "str.len":
			return "this.unitLen(" + a[0] + " as string)"
		case "str.of":
			return "(" + a[0] + " as string)"
		case "str.empty":
			return `""`
		case "node.isNode":
			return "isValueNode(" + a[0] + ")"
		case "node.start", "node.end":
			return a[0] + "." + c.Callee[5:]
		case "node.value":
			return "this.nodeValue(" + a[0] + ")"
		case "node.isStruct":
			return "(this.g.structFields.get(" + a[0] + ".type) !== undefined)"
		case "node.setSpan":
			return fmt.Sprintf("setNodeSpan(%s, %s, %s)", a[0], a[1], a[2])
		case "act.setSpan":
			return fmt.Sprintf("%s.setSpan(%s, %s)", a[0], a[1], a[2])
		case "act.made":
			return "this.created.push(" + a[1] + ")"
		case "act.push":
			return "this.kidStack.push(" + a[1] + ")"
		case "act.pushAll":
			return a[0] + ".pushAll(" + a[1] + ")"
		case "ftype.kind":
			return a[0] + ".kind.charCodeAt(0)"
		case "ftype.elem":
			return a[0] + ".elem!"
		case "ftype.count":
			return a[0] + ".alts.length"
		case "ftype.alt":
			return a[0] + ".alts[" + a[1] + "]!"
		case "node.shape":
			return "nodeShape(" + a[0] + ")"
		case "node.isType":
			return "(" + a[0] + ".type === " + a[1] + ".name)"
		case "node.isMissing":
			return "(" + a[0] + `.type === "missing")`
		case "node.reader":
			return a[0] + ".children"
		case "seq.step":
			// The visit of an element that a cast examines, counted and checked before the examination.
			return "this.unitsSized(1)"
		case "val.seq":
			return fmt.Sprintf("this.counted(new Node(%s ? typeTupleValue : typeListValue, \"\", 0, 0, \"\", %s, noFields, false, false), nodeBytes)", a[1], a[2])
		case "node.typeName":
			return a[0]
		case "node.hasBase":
			return "(nodeShape(" + a[0] + ") <= shapeList)"
		case "node.convert":
			return fmt.Sprintf("this.retyped(%s, %s)", a[0], a[1])
		case "depth.exit":
			return "this.depth--"
		case "frame.markPos", "frame.markEnv", "frame.markTrail", "frame.markRec", "frame.markMissing":
			return a[0] + strings.TrimPrefix(c.Callee, "frame.mark")
		case "frame.current":
			return "this.frame"
		case "frame.use":
			return "this.frame = " + a[0]
		case "frame.set":
			return fmt.Sprintf("this.setCapture(%s, %s)", a[0], a[1])
		case "frame.close":
			// The library keeps the closed frames of each size for frame.open (freeFrame).
			return "this.freeFrame(" + a[0] + ")"
		case "frame.open":
			if k, ok := c.Args[1].(*code.Const); !ok || k.Value != false {
				return "this.openFrame(" + a[0] + ", " + a[1] + ")"
			}
			if k, ok := c.Args[0].(*code.Const); ok && k.Value == int64(0) {
				// A frame of no slots is never written: every such frame that is not fresh is the
				// library's one.
				return "emptyFrame"
			}
			return "this.newFrame(" + a[0] + ")"
		case "frame.trail":
			return "this.trail.length"
		case "frame.top":
			return "this.frameTop"
		case "frame.slots":
			return a[0] + ".length"
		case "env.scope":
			return "this.env"
		case "env.restore":
			return "this.env = " + a[0]
		case "env.bind":
			return fmt.Sprintf("this.bindValue(%s, %s)", a[0], a[1])
		case "action.ctx":
			return "this.useCtx(this.frame, this.pos, this.pos, null, null, null)"
		case "action.created":
			return "this.created.length"
		case "action.dropCreated":
			return "this.pk.created = this.dropAbove(this.created, " + a[0] + ", this.pk.created)"
		case "action.kids":
			return "this.kidStack.length"
		case "action.dropKids":
			return "this.pk.kids = this.dropAbove(this.kidStack, " + a[0] + ", this.pk.kids)"
		case "opr.led", "opr.prefix":
			return a[0] + ".operatorsRule!." + strings.TrimPrefix(c.Callee, "opr.")
		case "opr.ledTable":
			return a[0] + ".operatorsRule!.ledTable"
		case "opr.prefixTable":
			return a[0] + ".operatorsRule!.prefixTable"
		case "opr.dispatches":
			return a[0] + " !== null"
		case "opr.row":
			return "this.operatorsRuleRow(" + a[0] + "!)"
		case "opr.runs":
			return "((" + a[0] + "![" + a[1] + " >>> 5]! >>> (" + a[1] + " & 31)) & 1) !== 0"
		case "opr.firsts":
			return a[0] + ".skip.length"
		case "opr.first":
			return a[0] + ".skip[" + a[1] + "]!"
		case "opr.count":
			return a[0] + ".length"
		case "opr.at":
			return a[0] + "[" + a[1] + "]!"
		case "opr.operands":
			return a[0] + ".operatorsRule!.operands.length"
		case "opr.operand":
			return a[0] + ".operatorsRule!.operands[" + a[1] + "]!"
		case "opr.line", "opr.level":
			return a[0] + "." + strings.TrimPrefix(c.Callee, "opr.")
		case "opr.infix", "opr.postfix":
			return fmt.Sprintf("%s.kind === %q", a[0], strings.TrimPrefix(c.Callee, "opr."))
		case "opr.right":
			return a[0] + `.assoc === "right"`
		case "opr.nonAssoc":
			return a[0] + `.assoc === "none"`
		case "opr.scope":
			return a[0] + ".scope.length"
		case "opr.freshFrame":
			return a[0] + ".freshFrame"
		case "opr.hasSkip":
			return a[0] + ".operatorsRule!.skip !== null"
		case "opr.skip":
			return a[0] + ".operatorsRule!.skip!(this) !== undefined"
		case "opr.match":
			return a[0] + ".m(this)"
		case "opr.lineValue":
			return fmt.Sprintf("this.lineResult(%s, %s, %s, %s as Node | null, %s)", a[0], a[1], a[2], a[3], a[4])
		case "opr.build":
			return fmt.Sprintf("this.operatorsRuleBuild(%s, %s!, %s as Node | null, %s as Node | null)", a[0], a[1], a[2], a[3])
		case "opr.attempt":
			return fmt.Sprintf("{ op: %s, frame: %s, v: %s as Node | null, start: %s, end: this.pos, env: this.env, cut: %s, errs: %s, ins: null }",
				a[0], a[1], a[2], a[3], a[4], a[5])
		case "opr.attemptMissing":
			// The candidate keeps a copy of the insertions it made, which its selection records again.
			return fmt.Sprintf("{ op: %s, frame: %s, v: %s as Node | null, start: %s, end: this.pos, env: this.env, cut: %s, errs: %s, ins: this.missingSince(%s) }",
				a[0], a[1], a[2], a[3], a[4], a[5], a[6])
		case "opr.replay":
			// Outside the missing-token mode a candidate holds no insertion: its errors are recorded as
			// rec.add records them.
			return fmt.Sprintf("if (this.inserting()) {\n  this.replayMissing(%[1]s!.ins, %[1]s!.errs, false);\n} else if (%[1]s!.errs !== null) {\n  this.recAdd(%[1]s!.errs);\n}", a[0])
		// The missing-token mode (Parser.missing). Only a seed of a growth, a context result, holds
		// insertions: a memo entry that a call in the mode reuses is one of a rule that cannot insert.
		case "missing.active":
			return "this.inserting()"
		case "missing.recompute":
			return "this.insertsRule(" + a[0] + ")"
		case "missing.mark":
			return "this.missingLen()"
		case "missing.reset":
			return "this.resetMissing(" + a[0] + ")"
		case "missing.replayResult":
			return fmt.Sprintf("this.replayMissing(%[1]s!.ins, %[1]s!.errs, true)", a[0])
		case "opr.found":
			return a[0] + " !== null"
		case "opr.op", "opr.end", "opr.cut", "opr.env", "opr.errs":
			return a[0] + "!." + strings.TrimPrefix(c.Callee, "opr.")
		case "opr.setCutFailed":
			return "this.cutFailed = " + a[0]
		case "opr.cutFailed":
			return "this.cutFailed"
		case "opr.setNudBound":
			return "this.nudBound = " + a[0]
		case "opr.nudBound":
			return "this.nudBound"
		case "opr.setAfterEmpty":
			return "this.afterEmpty = " + a[0]
		case "opr.afterEmpty":
			return "this.afterEmpty"
		case "opr.canTake":
			return "this.canTakeCarry(" + a[0] + ")"
		case "opr.keep":
			return fmt.Sprintf("this.keepCarry(%[1]sPos, %[1]sEnv, %[2]s, %[3]s)", a[0], a[1], a[2])
		case "opr.carry":
			return "this.carry"
		case "opr.setCarry":
			return "this.carry = " + a[0]
		case "opr.clearCarry":
			return "this.carry = null"
		case "opr.recordFailure":
			return fmt.Sprintf("this.recordFailure(%s, %s)", a[0], a[1])
		case "opr.failed":
			// The loop settles its match before it asks, so the carry holds it there; an empty carry records no failure.
			return fmt.Sprintf("(this.carry !== null && this.carry.failOp === %s && this.carry.failMin === %s)", a[0], a[1])
		case "opr.backtrack":
			return "this.backtrackCarry(" + a[0] + ")"
		case "missing.newest":
			return "this.newestMissing()"
		case "missing.activation":
			return "this.missingActivation()"
		case "missing.setActivation":
			return "this.setMissingActivation(" + a[0] + ")"
		case "units.count":
			if k, ok := c.Args[0].(*code.Const); ok && k.Value == uint64(1) {
				return "this.units++"
			}
			// The counter is a number; a count of u64 prints as a bigint.
			return "this.units += Number(" + a[0] + ")"
		case "units.check":
			return "if (this.units > this.unitsCheck) {\n  this.pollUnits();\n}"
		case "units.key":
			return "this.keyUnits(" + a[0] + ")"
		case "rule.cyclic":
			return a[0] + ".rec"
		case "rec.entries":
			return "this.recovered.length - " + a[0]
		case "seen.defers":
			return "this.deferMemo"
		case "rule.lexical":
			return a[0] + ".lexical"
		case "rule.reaches":
			return a[0] + ".threshold"
		case "thr.far":
			return "this.thrFar(" + a[0] + ")"
		case "rule.threshold":
			return "this.thresholdRule(" + a[0] + ")"
		case "thr.enter":
			return "this.thrEnter(" + a[0] + ", " + a[1] + ")"
		case "thr.reach":
			return "this.thrReach(" + a[0] + ")"
		case "thr.long":
			return "this.thrLong"
		case "thr.marked":
			return "this.thrMarked(" + a[0] + ")"
		case "thr.mark":
			return "this.thrMark(" + a[0] + ")"
		case "seen.first":
			return "this.seenFirst(" + a[0] + ", " + a[1] + ")"
		case "rule.slots":
			return a[0] + ".scope.length"
		case "rule.freshFrame":
			return a[0] + ".freshFrame"
		case "rule.memo", "rule.leader", "rule.id", "rule.seen":
			return a[0] + "." + strings.TrimPrefix(c.Callee, "rule.")
		case "rule.docOnlyMemo":
			return "false" // TypeScript memoizes the same rules in every parse: none is memoized by a Document alone
		case "rule.plain":
			return a[0] + ".scope.length === 0"
		case "rule.invoke":
			return fmt.Sprintf("this.invoke(%s, %s)", a[0], a[1])
		case "rule.invokePlain":
			return fmt.Sprintf("this.invokePlainBody(%s, %s)", a[0], a[1])
		case "rule.novalue":
			return a[0] + ".novalue"
		case "rule.opensFrames":
			// The library runs the bodies of every rule; the plain functions know theirs (tsTemplateTarget).
			return "true"
		case "rule.body":
			return fmt.Sprintf("%s.body(this, %s)", a[0], a[1])
		case "rule.finish":
			return fmt.Sprintf("this.finish(%s, %s, %s, %s)", a[0], a[1], a[2], a[3])
		case "env.key":
			return "this.memoKey(" + a[0] + ")"
		case "rec.mark":
			return "this.recovered.length"
		case "rec.since":
			return "this.recSince(" + a[0] + ")"
		case "rec.none":
			return a[0] + " === null"
		case "exp.farthest":
			return "this.farthest"
		case "exp.recording":
			return "this.expectations"
		case "exp.reset":
			return fmt.Sprintf("this.farthest = %s;\nthis.expTop = this.expBase", a[0])
		case "exp.advance":
			return "this.farthest = " + a[0]
		case "exp.advances":
			return "!this.expectations && this.expTop !== this.expBase"
		case "exp.fresh":
			return "this.expTop === this.expBase"
		case "exp.placeholder":
			return "this.exp[this.expTop++] = expFar"
		case "exp.maybe":
			return "true" // the record has no filter of its entries
		case "exp.count":
			return "this.expTop - this.expBase"
		case "exp.at":
			return "this.exp[this.expBase + " + a[0] + "]!"
		case "exp.add":
			return "this.exp[this.expTop++] = " + a[0]
		case "exp.keptCount":
			return a[0] + ".length"
		case "exp.keptAt":
			return a[0] + "[" + a[1] + "]!"
		case "exp.setCount":
			return fmt.Sprintf("%sTo - %sFrom", a[0], a[0])
		case "exp.setAt":
			return fmt.Sprintf("this.exp[%sFrom + %s]!", a[0], a[1])
		case "exp.empty":
			return "noExp"
		case "exp.last":
			return "this.lastKept"
		case "memo.far", "memo.expected", "memo.ok", "memo.end", "memo.silent", "memo.errs":
			return a[0] + "." + strings.TrimPrefix(c.Callee, "memo.")
		case "memo.value":
			return a[0] + ".node"
		case "memo.setExpected":
			return fmt.Sprintf("%s.far = %s;\n%s.expected = %s", a[0], a[1], a[0], a[2])
		case "obs.memoHit":
			return "this.observation?.memoHit()"
		case "ctx.found":
			return a[0] + " !== null"
		case "ctx.ok":
			return a[0] + "!.ok"
		case "ctx.value":
			return a[0] + "!.node"
		case "ctx.end", "ctx.errs", "ctx.far", "ctx.expected":
			return a[0] + "!." + strings.TrimPrefix(c.Callee, "ctx.")
		case "ctx.examined":
			return a[0] + "!.examined"
		case "ctx.before":
			return a[0] + "!.from < " + a[1]
		case "ctx.allows":
			return fmt.Sprintf("memoAllows(%s, %s.present)", a[0], a[1])
		case "ctx.active":
			return a[0] + ".ctx"
		case "ctx.lookup":
			return fmt.Sprintf("this.ctxLookup(%s, %s.id, %s, %s)", a[0], a[1], a[2], a[3])
		case "ctx.push", "ctx.pop", "ctx.done":
			return fmt.Sprintf("this.%s(%s)", map[string]string{"ctx.push": "ctxPush", "ctx.pop": "ctxPop", "ctx.done": "ctxDone"}[c.Callee], a[0])
		// The note of the enclosing evaluation is a local beside the context state: a call outside a
		// context has no state of its own (noCtx).
		case "ctx.readsBegin":
			return "const " + a[0] + "Reads = this.readSeed;\nthis.readSeed = false"
		case "memo.keepRead":
			return a[0] + ".readSeed = this.readSeed"
		case "ctx.readsEnd":
			return "this.readSeed = this.readSeed || " + a[0] + "Reads"
		case "ctx.replayRead":
			return "if (" + a[0] + "!.readSeed) this.seedRead()"
		case "ctx.storeMemo":
			return "storeMemo"
		case "ctx.storeCtx":
			return "storeCtx"
		case "memo.draft":
			// The entry itself, which memo.store takes into the table with its position.
			return fmt.Sprintf("newEntry(%s, %s, %s, %s, %s)", a[4], a[1], a[2], a[3], a[5])
		case "memo.setPresent":
			return fmt.Sprintf("%s.present |= %s.present", a[0], a[1])
		case "ctx.keep":
			return fmt.Sprintf("this.ctxKeep(%s, %s.id, %s, %s, %s, newCtxResult(%s, %s, %s, %s, %s, %s, %s, this.examinedNow(), this.fromNow()))",
				a[0], a[1], a[2], a[3], a[4], a[8], a[5], a[6], a[7], a[9], a[10], a[11])
		case "grow.begin":
			return fmt.Sprintf("this.growBegin(%s, %s)", a[0], a[1])
		case "grow.ctx":
			return a[0] + ".ctx"
		case "grow.longer":
			return fmt.Sprintf("this.growLonger(%s, %s)", a[0], a[1])
		case "grow.adopt":
			return fmt.Sprintf("this.growAdopt(%s, %s, %s)", a[0], a[1], a[2])
		case "grow.memoStep":
			return "this.growMemoStep(" + a[0] + ")"
		case "grow.isolate":
			return "this.growIsolate(" + a[0] + ")"
		case "grow.keepStep":
			return fmt.Sprintf("this.growKeepStep(%s, %s, %s, %s)", a[0], a[1], a[2], a[3])
		case "grow.grew":
			return fmt.Sprintf("this.growGrew(%s, %s)", a[0], a[1])
		case "grow.adoptStep":
			return fmt.Sprintf("this.growAdoptStep(%s, %s)", a[0], a[1])
		case "grow.end":
			return "this.growEnd(" + a[0] + ")"
		}
		panic("core: no TypeScript implementation of " + c.Callee)
	},
	Stmt: func(c *code.Call, a []string, dst []string, decl string) (string, bool) {
		lhs := func(name string) string {
			if decl != "" {
				return decl + " " + name
			}
			return name
		}
		key := func() string { return strings.Join(a[:4], ", ") }
		// The argument docOnly of memo.lookup and memo.store has no place in the library: the key of a rule
		// that only a Document memoizes holds the bindings of its strings (DocumentParser.memoKey), which
		// the comparison of keys tells apart by assignment.
		// absent prints an operation whose result is undefined where it has none as its two results.
		absent := func(call string) string {
			if dst[1] == "_" {
				return fmt.Sprintf("%s = %s ?? null;", lhs(dst[0]), call)
			}
			h := dst[0] + "Held"
			return fmt.Sprintf("const %[1]s = %[2]s;\n%[3]s = %[1]s !== undefined;\n%[4]s = %[1]s ?? null;", h, call, lhs(dst[1]), lhs(dst[0]))
		}
		switch c.Callee {
		case "node.of":
			var lines []string
			if dst[0] != "_" {
				lines = append(lines, fmt.Sprintf("%s = %s as Node;", lhs(dst[0]), a[0]))
			}
			if dst[1] != "_" {
				lines = append(lines, fmt.Sprintf("%s = %s instanceof Node;", lhs(dst[1]), a[0]))
			}
			return strings.Join(lines, "\n"), true
		case "node.heldText":
			var lines []string
			if dst[0] != "_" {
				lines = append(lines, fmt.Sprintf("%s = this.heldText(%s);", lhs(dst[0]), a[0]))
			}
			if dst[1] != "_" {
				lines = append(lines, fmt.Sprintf("%s = %s.terminal;", lhs(dst[1]), a[0]))
			}
			return strings.Join(lines, "\n"), true
		case "elem.span":
			var lines []string
			if dst[0] != "_" {
				lines = append(lines, fmt.Sprintf("%s = %s.itemStart(%s);", lhs(dst[0]), a[0], a[1]))
			}
			if dst[1] != "_" {
				lines = append(lines, fmt.Sprintf("%s = %s.itemEnd(%s);", lhs(dst[1]), a[0], a[1]))
			}
			if dst[2] != "_" {
				lines = append(lines, fmt.Sprintf("%s = %s !== null;", lhs(dst[2]), a[1]))
			}
			return strings.Join(lines, "\n"), true
		case "act.span":
			var lines []string
			if dst[0] != "_" {
				lines = append(lines, fmt.Sprintf("%s = %s.spanStart();", lhs(dst[0]), a[0]))
			}
			if dst[1] != "_" {
				lines = append(lines, fmt.Sprintf("%s = %s.spanEnd();", lhs(dst[1]), a[0]))
			}
			return strings.Join(lines, "\n"), true
		case "node.span":
			var lines []string
			if dst[0] != "_" {
				lines = append(lines, fmt.Sprintf("%s = %s.start;", lhs(dst[0]), a[0]))
			}
			if dst[1] != "_" {
				lines = append(lines, fmt.Sprintf("%s = %s.end;", lhs(dst[1]), a[0]))
			}
			return strings.Join(lines, "\n"), true
		case "node.field":
			return absent(fmt.Sprintf("lookupField(%s, %s)", a[0], a[1])), true
		case "node.zero":
			return absent(fmt.Sprintf("%s.memberZero(%s, %s)", a[0], a[1], a[2])), true
		case "depth.enter":
			return "if (++this.depth > this.maxDepth) {\n  this.tooDeep();\n}", true
		case "frame.mark":
			// The parser of a library without the missing-token mode has no insertion (tsMissingTarget).
			return tsFrameMark(decl, dst[0], "0"), true
		case "frame.undo":
			return fmt.Sprintf("for (let t = this.trail.length - 1; t >= %s; t--) {\n  const u = this.trail[t]!;\n  u.f[u.slot] = u.old;\n}\n%s", a[0], tsTruncatePeak("this.trail", "this.pk.trail", a[0])), true
		case "frame.drop":
			return tsTruncatePeak("this.trail", "this.pk.trail", a[0]), true
		case "frame.rewind":
			return fmt.Sprintf("if (this.frameTop !== %s) {\n  this.rewindFrames(%[1]s);\n}", a[0]), true
		case "rec.truncate":
			return tsTruncatePeak("this.recovered", "this.pk.recovered", a[0]), true
		case "frame.save":
			return fmt.Sprintf("%s\nfor (const x of %s) {\n  this.saved.push(x);\n}", tsTruncatePeak("this.saved", "this.pk.saved", "0"), a[0]), true
		case "frame.restore":
			return fmt.Sprintf("for (let t = 0; t < %s.length; t++) {\n  %[1]s[t] = this.saved[t]!;\n}", a[0]), true
		case "opr.take":
			// The carry that takeCarry takes holds the match; the compositions always read whether it
			// took one.
			took := dst[1]
			if took == "_" {
				panic("core: opr.take without its second result")
			}
			return fmt.Sprintf("%s = this.takeCarry(%s);\n%s = %s ? this.carry!.a : null;", lhs(took), a[0], lhs(dst[0]), took), true
		case "memo.lookup":
			s := fmt.Sprintf("%s = this.memoGet(%s);", lhs(dst[0]), key())
			if dst[1] != "_" {
				s += fmt.Sprintf("\n%s = %s !== null;", lhs(dst[1]), dst[0])
			}
			return s, true
		case "memo.store":
			return fmt.Sprintf("this.memoStore(%s, %s);", key(), a[4]), true
		case "memo.storeThreshold":
			return fmt.Sprintf("this.memoStore(%s, %s, true);", key(), a[4]), true
		case "ctx.enter":
			// The context of a call of a rule of no cycle, or outside every growth, is empty.
			c, seed := dst[0], dst[1]
			return fmt.Sprintf("let %s = noCtx;\nlet %s: CtxResult | null = null;\nif (%s.cycle !== 0 && this.gamma.length !== 0) {\n  %s = this.ctxEnter(%s, %s);\n  %s = this.entered;\n}",
				c, seed, a[0], seed, a[0], a[1], c), true
		case "rec.add":
			return "this.recAdd(" + a[0] + ");", true
		case "exp.copy":
			return fmt.Sprintf("this.lastKept = this.exp.slice(%[1]sFrom, %[1]sTo);\n%[2]s = this.lastKept;", a[0], lhs(dst[0])), true
		case "exp.isolate":
			m := dst[0]
			return fmt.Sprintf("const %s%s = this.farthest;\nconst %s%s = this.expBase;\nthis.expBase = this.expTop;\nthis.farthest = %s;",
				m, tsIsolationParts[0].Suffix, m, tsIsolationParts[1].Suffix, a[0]), true
		case "exp.isolateFrom":
			// A mark that shares the record has the base -1 and the position of the call as its
			// farthest position.
			m, far, base := dst[0], tsIsolationParts[0].Suffix, tsIsolationParts[1].Suffix
			return fmt.Sprintf("const %[1]s%[3]s = this.farthest < %[4]s ? -1 : this.expBase;\nconst %[1]s%[2]s = %[1]s%[3]s < 0 ? %[4]s : this.farthest;\n"+
				"if (%[1]s%[3]s >= 0) {\n  this.expBase = this.expTop;\n  this.farthest = %[4]s;\n}", m, far, base, a[0]), true
		case "exp.unisolateFrom":
			far, set, m := dst[0], dst[1], a[0]
			mFar, mBase := m+tsIsolationParts[0].Suffix, m+tsIsolationParts[1].Suffix
			return fmt.Sprintf("const %[1]s = %[4]s < 0 && this.farthest < %[3]s ? %[3]s : this.farthest;\n"+
				"const %[2]sFrom = %[4]s < 0 && this.farthest < %[3]s ? this.expTop : this.expBase;\nconst %[2]sTo = this.expTop;\n"+
				"if (%[4]s >= 0) {\n  this.expTop = this.expBase;\n  this.expBase = %[4]s;\n  this.farthest = %[3]s;\n}", far, set, mFar, mBase), true
		case "exp.unisolate":
			far, set, m := dst[0], dst[1], a[0]
			return fmt.Sprintf("const %s = this.farthest;\nconst %sFrom = this.expBase;\nconst %sTo = this.expTop;\n"+
				"this.expTop = this.expBase;\nthis.expBase = %s%s;\nthis.farthest = %s%s;",
				far, set, set, m, tsIsolationParts[1].Suffix, m, tsIsolationParts[0].Suffix), true
		}
		return "", false
	},
}

// tsDocTarget is tsTarget in the methods of the DocumentParser class, which read the Document
// bookkeeping of the parser and of the rules.
var tsDocTarget = func() *Target {
	t := *tsTarget
	t.Op = func(c *code.Call, a []string) string {
		switch c.Callee {
		case "doc.active":
			return "true"
		case "doc.tracking":
			// These functions serve Document parses, which track the examined input.
			return "true"
		case "rule.docMemo", "rule.positional":
			return a[0] + "." + strings.TrimPrefix(c.Callee, "rule.")
		case "rule.docOnlyMemo":
			return "(" + a[0] + ".docMemo && !" + a[0] + ".memo && !" + a[0] + ".leader)"
		case "doc.touch":
			return "this.documentTouch(" + a[0] + ")"
		case "doc.touchFrom":
			return "this.documentTouchFrom(" + a[0] + ")"
		case "doc.examined":
			return "this.docExamined"
		case "doc.low":
			return "this.docLow"
		case "doc.reused":
			return "this.reused++"
		case "doc.examinedBegin":
			return "this.docExaminedBegin()"
		case "doc.examinedEnd":
			return "this.docExaminedEnd(" + a[0] + ")"
		case "doc.move":
			return "this.documentMove(" + a[0] + ")"
		case "memo.examined":
			return a[0] + "!.examined"
		case "memo.before":
			return a[0] + "!.from < " + a[0] + "!.pos"
		case "memo.pin":
			return a[0] + ".pinned = true"
		case "memo.examine":
			// The draft records the start of the examined input, the low end that memo.before compares
			// with its position: a call examines at most the unit before its position, so the start is
			// the position or the unit before it.
			return fmt.Sprintf("%[1]s.examined = %[2]s;\n%[1]s.from = this.docLow", a[0], a[2])
		case "memo.reach":
			return "(" + a[0] + "!.examined - " + a[0] + "!.pos)"
		case "memo.pinned", "memo.errs":
			// The functions that take an entry as a parameter (memoAdvance) read it without a test.
			return a[0] + "!." + strings.TrimPrefix(c.Callee, "memo.")
		case "memo.applied":
			return a[0] + "!.vgen"
		case "memo.advance":
			// The entry stands at pos after the edits: what it keeps by position moves as far as it did.
			var b strings.Builder
			for _, f := range []string{"end", "from", "examined", "far"} {
				fmt.Fprintf(&b, "%[1]s!.%[2]s += %[3]s - %[1]s!.pos;\n", a[0], f, a[1])
			}
			return b.String() + fmt.Sprintf("%[1]s!.pos = %[2]s;\n%[1]s!.shift += %[4]s;\n%[1]s!.vgen = %[3]s", a[0], a[1], a[2], a[3])
		case "edit.count":
			return a[0] + ".length"
		case "edit.start", "edit.end", "edit.delta":
			return a[0] + "[" + a[1] + "]!." + strings.TrimPrefix(c.Callee, "edit.")
		case "edit.shift":
			// The offsets of a TypeScript Document are its positions, so an edit shifts both alike.
			return a[0] + "[" + a[1] + "]!.delta"
		}
		if s, ok := tsRunOp(c.Callee, a); ok {
			return s
		}
		return tsTarget.Op(c, a)
	}
	t.Stmt = func(c *code.Call, a []string, dst []string, decl string) (string, bool) {
		switch c.Callee {
		case "doc.enter":
			return fmt.Sprintf("%[1]s %[2]s = this.docExamined;\n%[1]s %[3]s = this.docLow;\nthis.docExamined = %[4]s;\nthis.docLow = %[4]s;", decl, dst[0], dst[1], a[0]), true
		case "doc.leave":
			return fmt.Sprintf("this.docExamined = Math.max(%s, this.docExamined);\nif (%s < this.docLow) {\n  this.docLow = %[2]s;\n}", a[0], a[1]), true
		case "memo.lookup":
			// A lookup applies the pending edits of the Document to the entry it finds (memoAdvance):
			// one that cannot take them is not found.
			e, found := dst[0], dst[1]
			if found == "_" {
				panic("tsgen: the Document's memo.lookup needs its found result")
			}
			s, _ := tsTarget.Stmt(c, a, []string{e, "_"}, decl)
			lhs := found
			if decl != "" {
				lhs = decl + " " + found
			}
			return s + fmt.Sprintf("\n%s = %s !== null && (%[2]s.vgen === this.memoState.edits.length || this.memoAdvance(%[2]s, %[3]s, this.memoState.edits));", lhs, e, a[1]), true
		}
		return tsTarget.Stmt(c, a, dst, decl)
	}
	return &t
}()

// tsObsTarget is tsDocTarget in the methods of the ObservedParser class, the parser of an observed
// parse without a Document: it tracks the examined end of each call, but has no Document bookkeeping.
var tsObsTarget = func() *Target {
	t := *tsDocTarget
	t.Op = func(c *code.Call, a []string) string {
		switch c.Callee {
		case "doc.active":
			return "false"
		case "memo.examine":
			return fmt.Sprintf("%s.examined = %s", a[0], a[2])
		case "doc.touchFrom", "doc.low", "doc.reused", "doc.move", "memo.before", "memo.pin",
			"memo.keepRead", "ctx.replayRead",
			"memo.reach", "memo.pinned", "memo.applied", "memo.advance",
			"edit.count", "edit.start", "edit.end", "edit.delta", "edit.shift":
			panic("tsgen: the Document operation " + c.Callee + " in a method of an observed parse")
		}
		return tsDocTarget.Op(c, a)
	}
	// An observed parse without a Document has no edits to apply to the entries it finds.
	t.Stmt = func(c *code.Call, a []string, dst []string, decl string) (string, bool) {
		if c.Callee == "memo.lookup" {
			return tsTarget.Stmt(c, a, dst, decl)
		}
		return tsDocTarget.Stmt(c, a, dst, decl)
	}
	return &t
}()

// tsStreamTarget is tsTarget in the methods of the StreamParser class, the parser of a stream, whose
// host operations deliver its elements and recovered errors, discard the input before a commit and
// release what the committed elements held, as the Go stream's do (spec/exec-ir/operations.md).
var tsStreamTarget = func() *Target {
	t := *tsTarget
	t.Op = func(c *code.Call, a []string) string {
		switch c.Callee {
		case "stream.emits":
			return "true" // a stream parse delivers its elements to the feed that runs it
		case "stream.start":
			return "this.streamStartRule"
		case "stream.check":
			return "this.streamCheck()"
		case "stream.report":
			return "this.streamReport()"
		case "stream.deliver":
			return "this.streamDeliver(" + a[0] + ")"
		case "stream.discard":
			return "this.streamDiscard(" + a[0] + ")"
		case "stream.cutText":
			return "this.textFloor = " + a[0]
		case "stream.release":
			return "this.streamRelease()"
		case "stream.dropRecords":
			return "this.streamDropRecords(" + a[0] + ")"
		case "stream.floorBehind":
			return a[0] + " - this.memoFloor >= " + a[1] // positions are units
		case "stream.tail":
			return "this.streamTail()"
		case "stream.settleErrors":
			return "this.streamSettleErrors()"
		case "memo.prune":
			return "this.memoPrune(" + a[0] + ")"
		case "memo.floor":
			return "this.memoFloor"
		case "depth.current":
			return "this.depth"
		}
		return tsTarget.Op(c, a)
	}
	return &t
}()

// TSActionMethod returns the name of the method of the TypeScript library's Parser class that the

// tsActionMethod returns the name of the method of the TypeScript library's Parser class that the
// composition fn is printed as, for printing calls of the compositions outside the library (lowered
// action expressions).
func tsActionMethod(fn string) string { return tsTarget.FuncName(fn) }

// tsHandle returns the TypeScript type of the handle type name in the TypeScript library.
func tsHandle(name string) string { return tsTarget.Handle(name) }

// tsRunOp returns the TypeScript form, in the methods of DocumentParser, of an operation of the
// repetition runs of a Document and of the edit log they read, given its printed arguments, or
// reports false for another operation. RunState holds the fields of the Run
// record under their names (exec.RunFields), its mark as the parts of an isolation (tsIsolationParts);
// the recorded elements are the library's own.
func tsRunOp(callee string, a []string) (string, bool) {
	switch callee {
	case "doc.log":
		return "this.memoState.edits", true
	case "budget.poll":
		// A reused element counts no unit, but it is a step at which a cancellation is observed.
		return "this.control?.step()", true
	}
	name, ok := strings.CutPrefix(callee, "run.")
	if !ok {
		return "", false
	}
	for _, f := range exec.RunFields() {
		field := strings.ToUpper(f.Name[:1]) + f.Name[1:]
		switch {
		case name == f.Name && f.Name == "mark":
			// The mark is read where exp.unisolate takes it, which reads its parts.
			return a[0] + ".mark", true
		case name == "set"+field && f.Name == "mark":
			return fmt.Sprintf("%[1]s.mark%[3]s = %[2]s%[3]s;\n%[1]s.mark%[4]s = %[2]s%[4]s", a[0], a[1], tsIsolationParts[0].Suffix, tsIsolationParts[1].Suffix), true
		case name == f.Name:
			return a[0] + "." + f.Name, true
		case name == "set"+field:
			return a[0] + "." + f.Name + " = " + a[1], true
		}
	}
	elem := map[string]string{"oldStart": "start", "oldEnd": "end"}
	if f, ok := elem[name]; ok {
		return a[0] + ".old[" + a[1] + "]!." + f, true
	}
	// The summaries of a span of old elements, which the library scans: the records here are arrays,
	// not the trees of the Go runtimes.
	span := map[string]string{"spanExamined": "examined", "spanFrom": "from", "spanFar": "far", "spanKept": "exp"}
	if f, ok := span[name]; ok {
		return "this.runSpan(" + strings.Join(a, ", ") + ")." + f, true
	}
	switch name {
	case "oldSeek":
		return "this.runOldSeek(" + strings.Join(a, ", ") + ")", true
	case "oldBar":
		return "this.runOldBar(" + strings.Join(a, ", ") + ")", true
	case "oldPast":
		return "this.runOldPast(" + strings.Join(a, ", ") + ")", true
	case "init":
		return "this.runInit(" + strings.Join(a, ", ") + ")", true
	case "takeHere":
		return "this.runTakeHere(" + a[0] + ")", true
	case "previous":
		return "(this.lastRuns !== null && this.gen > 0)", true
	case "takeLast":
		return "this.runTakeLast(" + strings.Join(a, ", ") + ")", true
	case "oldCount":
		return a[0] + ".old.length", true
	case "takeSpan":
		return "this.runTakeSpan(" + strings.Join(a, ", ") + ")", true
	case "resumed":
		return "this.reused += " + a[0] + ";\nthis.resumed += " + a[0], true
	case "add":
		return "this.runAdd(" + strings.Join(a, ", ") + ")", true
	case "clean":
		return "this.runClean(" + a[0] + ")", true
	case "readSeed":
		return "this.runReadSeed(" + a[0] + ")", true
	case "minimum":
		return "minRecordedRun", true
	case "record":
		return "this.runRecord(" + a[0] + ")", true
	}
	panic("tsgen: no TypeScript form of " + callee)
}

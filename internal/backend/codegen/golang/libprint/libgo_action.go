package libprint

import (
	"fmt"
	"go/format"
	"strings"

	"syntaxir.dev/sxir/internal/backend/codegen/golang/print"
	"syntaxir.dev/sxir/internal/ir/code/action"
)

// goActionsFile is the file of the printed action expression compositions in the generated Go library, relative to
// the root of the module.
const goActionsFile = "pkg/runtime/libgo/action_exec.go"

// actionFuncs are the compositions of the operators of action expressions, in the order they are printed.
var actionFuncs = []struct{ fn, name string }{
	{"equal", "actionEqual"}, {"index", "actionIndex"}, {"indexShared", "actionIndexShared"}, {"binary", "actionBinary"}, {"unary", "actionUnary"}, {"logic", "actionLogic"},
	{"member", "actionMember"}, {"push", "actionPush"}, {"pushItems", "actionPushItems"}, {"pushShared", "actionPushShared"}, {"items", "actionItems"}, {"itemAt", "actionItemAt"}, {"filterKeep", "actionFilterKeep"}, {"length", "actionLength"}, {"text", "actionText"},
	{"convert", "actionConvert"}, {"cover", "actionCover"}, {"made", "actionMade"}, {"hull", "actionHull"}, {"enter", "actionEnter"},
	{"conforms", "actionConforms"}, {"valueConforms", "actionValueConforms"}, {"elemsConform", "actionElemsConform"},
	{"tupleConform", "actionTupleConform"}, {"elemsShared", "actionElemsShared"}, {"tupleShared", "actionTupleShared"},
}

// goActionSpecs are the compositions of the operators of action expressions in the node and the typed library.
var goActionSpecs = func() []goSpec {
	var specs []goSpec
	for _, typed := range []bool{false, true} {
		for _, f := range actionFuncs {
			specs = append(specs, goSpec{fn: f.fn, typed: typed, name: libGoActionName(f.fn, f.name)})
		}
	}
	return specs
}()

// engineActionSpecs are the compositions of the operators of action expressions in the engine.
var engineActionSpecs = func() []goSpec {
	var specs []goSpec
	for _, f := range actionFuncs {
		specs = append(specs, goSpec{fn: f.fn, name: f.name})
	}
	return specs
}()

// libGoActionName returns the Go name in the library of the composition fn, whose unexported name
// is name.
func libGoActionName(fn, name string) string {
	if n, ok := print.ActionExports[fn]; ok {
		return n
	}
	return name
}

// goActionNames is the name of each composition of the operators of action expressions in the engine.
func goActionNames(names map[string]string) {
	for _, f := range actionFuncs {
		names[f.fn] = f.name
	}
}

// libGoActionNames is the name of each composition of the operators of action expressions in the Go library.
func libGoActionNames(names map[string]string) {
	for _, f := range actionFuncs {
		names[f.fn] = libGoActionName(f.fn, f.name)
	}
}

// errOps returns the Go table of the names of the operators that the failure code indexes.
func errOps(code int) string {
	switch code {
	case action.ErrUnary:
		return "actionUnaryOps"
	case action.ErrLogical:
		return "actionLogicalOps"
	}
	return "actionBinaryOps"
}

// goActionConsts returns the constants and the tables of the operators of action expressions for the Go library.
func goActionConsts() string {
	var b strings.Builder
	b.WriteString("\n// The codes of the binary operators, as the compositions of action expressions take them, for generated parsers;\n// not a stable API.\nconst (\n")
	for i := range action.BinaryNames {
		fmt.Fprintf(&b, "\t%s = %d // %s\n", action.Ident(action.BinaryNames[i]), i, action.BinaryOps[i])
	}
	b.WriteString(")\n\n// The codes of the unary operators, for generated parsers; not a stable API.\nconst (\n")
	for i := range action.UnaryNames {
		fmt.Fprintf(&b, "\t%s = %d // %s\n", action.Ident(action.UnaryNames[i]), i, action.UnaryOps[i])
	}
	b.WriteString(")\n\n// The codes of the logical operators, for generated parsers; not a stable API.\nconst (\n")
	for i := range action.LogicalNames {
		fmt.Fprintf(&b, "\t%s = %d // %s\n", action.Ident(action.LogicalNames[i]), i, action.LogicalOps[i])
	}
	b.WriteString(")\n\n")
	for _, t := range []struct {
		name string
		list []string
	}{{"actionBinaryOps", action.BinaryOps}, {"actionUnaryOps", action.UnaryOps}, {"actionLogicalOps", action.LogicalOps}} {
		fmt.Fprintf(&b, "var %s = [...]string{", t.name)
		for i, s := range t.list {
			if i > 0 {
				b.WriteString(", ")
			}
			fmt.Fprintf(&b, "%q", s)
		}
		b.WriteString("}\n")
	}
	b.WriteString("\n// The codes of the kinds of values.\nconst (\n")
	for _, k := range []struct {
		name string
		code int
	}{{"Nil", action.KindNil}, {"Int", action.KindInt}, {"String", action.KindString}, {"Bool", action.KindBool}, {"Other", action.KindOther}} {
		fmt.Fprintf(&b, "\tvalKind%s = %d\n", k.name, k.code)
	}
	b.WriteString(")\n\n// The codes of the kinds of member reads, for generated parsers; not a stable API.\nconst (\n")
	for code, k := range action.MemberKinds {
		fmt.Fprintf(&b, "\tMember%s = %d\n", k.Name, code)
	}
	b.WriteString(")\n\n// memberKind returns the kind of the member read name and the name of the field or capture that it\n// reads.\nfunc memberKind(name string) (int, string) {\n\tswitch name {\n")
	var prefix []int
	for code, k := range action.MemberKinds {
		switch {
		case code == action.MemberCapture:
			prefix = append(prefix, code)
		case k.Spelling != "":
			fmt.Fprintf(&b, "\tcase %q:\n\t\treturn Member%s, name\n", k.Spelling, k.Name)
		}
	}
	b.WriteString("\t}\n")
	for _, code := range prefix {
		k := action.MemberKinds[code]
		fmt.Fprintf(&b, "\tif field, ok := strings.CutPrefix(name, %q); ok {\n\t\treturn Member%s, field\n\t}\n", k.Spelling, k.Name)
	}
	fmt.Fprintf(&b, "\treturn Member%s, name\n}\n", action.MemberKinds[action.MemberField].Name)
	return b.String()
}

// goActionError returns the function that makes the failure of an action expression for a library whose parser is
// recv, with the types named by typeName. The text is that of action.ActionErrors. A failure of an action expression
// that bounds its work is put together piece by piece by evalErrorValue, as it was before: the
// message of == or != applied to operands that it does not accept is one piece, and every other
// message, including that of the other operators, is cut at its placeholders.
func goActionError(recv, typeName string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "\n// actionError returns the failure of an action expression with the message exec.ActionErrors[code]; it is a value that the\n// caller raises.\nfunc (p %s) actionError(code int, a, b any, op, n int) any {\n\tswitch code {\n", recv)
	for code, e := range action.ActionErrors {
		fmt.Fprintf(&b, "\tcase %d: // %s\n", code, e.Name)
		var format strings.Builder
		var args []string
		for _, seg := range e.Segments() {
			switch seg.Hole {
			case "":
				format.WriteString(strings.ReplaceAll(seg.Text, "%", "%%"))
			case "a", "b":
				args = append(args, typeName+"("+seg.Hole+")")
				format.WriteString("%s")
			case "op":
				args = append(args, errOps(code)+"[op]")
				format.WriteString("%s")
			case "name":
				args = append(args, "b.(string)")
				format.WriteString("%s")
			case "i":
				args = append(args, "a.(int)")
				format.WriteString("%d")
			case "n":
				args = append(args, "n")
				format.WriteString("%d")
			}
		}
		if code == action.ErrOperands || code == action.ErrCompare {
			hint := ""
			if e.Hint != "" {
				hint = fmt.Sprintf("+%q", e.Hint)
			}
			if code == action.ErrOperands {
				// Only == and != put the message together first; the other operators charge it piece by
				// piece.
				fmt.Fprintf(&b, "\t\tif op != %d && op != %d {\n\t\t\treturn p.evalErrorValue(%q, %s)\n\t\t}\n",
					action.OpEq, action.OpNe, format.String(), strings.Join(args, ", "))
			}
			fmt.Fprintf(&b, "\t\treturn p.evalErrorValue(\"%%s\", fmt.Sprintf(%q, %s)%s)\n", format.String(), strings.Join(args, ", "), hint)
			continue
		}
		if len(args) == 0 {
			fmt.Fprintf(&b, "\t\treturn p.evalErrorValue(%q)\n", format.String())
			continue
		}
		fmt.Fprintf(&b, "\t\treturn p.evalErrorValue(%q, %s)\n", format.String(), strings.Join(args, ", "))
	}
	b.WriteString("\t}\n\tpanic(\"runtime: no action expression failure\")\n}\n")
	return b.String()
}

// printGoActions returns the Go file of the printed action expression compositions for package libgo.
func printGoActions(u file) (string, error) {
	m := u.module()
	var b strings.Builder
	b.WriteString(goActionConsts())
	b.WriteString(goActionError("*Parser", "typeName"))
	b.WriteString(goActionError("*TParser", "ttypeName"))
	for _, s := range goActionSpecs {
		f, err := u.fn(s)
		if err != nil {
			return "", err
		}
		if _, ok := print.ActionExports[s.fn]; ok {
			f.Doc = strings.TrimSpace(f.Doc) + "\n\n" + s.name + " is for generated parsers; not a stable API."
		}
		src, err := print.Func(m, f, goTarget(s))
		if err != nil {
			return "", err
		}
		b.WriteString("\n" + src)
	}
	out, err := format.Source([]byte(libFileHeader(b.String(), []string{"fmt", "strings"}) + b.String()))
	return string(out), err
}

// goValueOp returns the Go form of the value primitive named callee in the node or the typed
// library, given its printed arguments, or reports false for another operation.
func goValueOp(callee string, a []string, typed bool) (string, bool) {
	c := callee
	t := ""
	if typed {
		t = "t"
	}
	switch callee {
	case "val.kind":
		return "valKind(" + a[0] + ")", true
	case "val.unbox":
		if typed {
			return a[0], true
		}
		return "UnboxValue(" + a[0] + ")", true
	case "val.fromBool":
		return "any(" + a[0] + ")", true
	case "val.toBool":
		return a[0] + ".(bool)", true
	case "val.fail":
		return fmt.Sprintf("p.actionError(%s, %s, %s, %s, %s)", a[0], a[1], a[2], a[3], a[4]), true
	case "int.add":
		return fmt.Sprintf("any(%s.(int) + %s.(int))", a[0], a[1]), true
	case "int.sub":
		return fmt.Sprintf("any(%s.(int) - %s.(int))", a[0], a[1]), true
	case "int.mul":
		return fmt.Sprintf("any(%s.(int) * %s.(int))", a[0], a[1]), true
	case "int.quo":
		return fmt.Sprintf("any(%s.(int) / %s.(int))", a[0], a[1]), true
	case "int.rem":
		return fmt.Sprintf("any(%s.(int) %% %s.(int))", a[0], a[1]), true
	case "int.neg":
		return fmt.Sprintf("any(-%s.(int))", a[0]), true
	case "int.zero":
		return a[0] + ".(int) == 0", true
	case "int.cmp":
		return fmt.Sprintf("intCmp(%s, %s)", a[0], a[1]), true
	case "int.index":
		return fmt.Sprintf("intIndex(%s, %s)", a[0], a[1]), true
	case "str.add":
		return fmt.Sprintf("p.strAdd(%s, %s)", a[0], a[1]), true
	case "str.cmp":
		return fmt.Sprintf("p.strCmp(%s, %s)", a[0], a[1]), true
	case "str.eq":
		return fmt.Sprintf("p.strEq(%s, %s)", a[0], a[1]), true
	case "seq.items":
		if typed {
			return "tvalItems(" + a[0] + ")", true
		}
		return "p.valItems(" + a[0] + ")", true
	case "seq.flat", "node.flat":
		if typed {
			return "tvalFlat(" + a[0] + ")", true
		}
		return "valFlat(" + a[0] + ")", true
	case "seq.count":
		if typed {
			return "tvalLen(" + a[0] + ")", true
		}
		return "valLen(" + a[0] + ")", true
	case "seq.elem":
		if typed {
			return fmt.Sprintf("tvalElem(%s, %s)", a[0], a[1]), true
		}
		return fmt.Sprintf("UnboxNode(p.valElem(%s, %s))", a[0], a[1]), true
	case "seq.len":
		return "len(" + a[0] + ")", true
	case "val.name", "val.fromInt":
		return "any(" + a[0] + ")", true
	case "node.elem":
		return a[0], true
	case "val.box":
		if typed {
			return a[1], true
		}
		return fmt.Sprintf("%s.box(%s)", a[0], a[1]), true
	case "node.hasText":
		if typed {
			return "tnodeHasText(" + a[0] + ")", true
		}
		return a[0] + ".IsTerminal()", true
	case "node.width":
		if typed {
			return "p.tnodeWidth(" + a[0] + ")", true
		}
		return "any(nodeWidth(" + a[0] + "))", true
	case "node.count":
		if typed {
			return "any(tkidsLen(" + a[0] + "))", true
		}
		return "any(nodeCount(" + a[0] + "))", true
	case "node.size":
		if typed {
			return "tkidsLen(" + a[0] + ")", true
		}
		return "nodeCount(" + a[0] + ")", true
	case "node.reader":
		if typed {
			return "treaderOf(" + a[0] + ")", true
		}
		return "readerOf(" + a[0] + ")", true
	case "reader.at":
		if typed {
			return fmt.Sprintf("%s.at(%s)", a[0], a[1]), true
		}
		return fmt.Sprintf("UnboxNode(p.readElem(&%s, %s))", a[0], a[1]), true
	case "reader.elem":
		if typed {
			return fmt.Sprintf("%s.at(%s)", a[0], a[1]), true
		}
		return fmt.Sprintf("p.readElem(&%s, %s)", a[0], a[1]), true
	case "node.heldText":
		if typed {
			return a[0] + ".TText()", true
		}
		// The text of a node in a stream is an event (Parser.heldText, Parser.rangeText).
		return "p.heldText(" + a[0] + ")", true
	case "node.rangeText":
		if typed {
			return "p.positionText(" + a[0] + ".TSpan())", true
		}
		return "p.rangeText(nodeSpan(" + a[0] + "))", true
	case "str.len":
		return "any(p.unitLen(" + a[0] + ".(string)))", true
	case "str.of":
		return a[0] + ".(string)", true
	case "str.empty":
		return `""`, true
	case "node.of":
		return t + "nodeOf(" + a[0] + ")", true
	case "node.isNode":
		if typed {
			return "tisNode(" + a[0] + ")", true
		}
		return "isNode(" + a[0] + ")", true
	case "node.start", "node.end":
		if typed {
			return "tnode" + strings.ToUpper(c[5:6]) + c[6:] + "(" + a[0] + ")", true
		}
		return "any(" + a[0] + "." + strings.ToUpper(c[5:6]) + c[6:] + "())", true
	case "node.value":
		return "p.nodeValue(" + a[0] + ")", true
	case "node.isStruct":
		if typed {
			return a[0] + ".TStruct()", true
		}
		return "p.g.StructFields[" + a[0] + ".Type()] != nil", true
	case "node.field":
		if typed {
			return fmt.Sprintf("p.valueField(%s, %s)", a[0], a[1]), true
		}
		return fmt.Sprintf("p.nodeField(%s, %s)", a[0], a[1]), true
	case "node.zero":
		return fmt.Sprintf("p.memberZero(%s, %s, %s)", a[0], a[1], a[2]), true
	case "node.span":
		if typed {
			return a[0] + ".TSpan()", true
		}
		return "nodeSpan(" + a[0] + ")", true
	case "node.setSpan":
		if typed {
			return fmt.Sprintf("%s.TSetSpan(%s, %s)", a[0], a[1], a[2]), true
		}
		return fmt.Sprintf("setSpan(%s, %s, %s)", a[0], a[1], a[2]), true
	case "val.seq":
		if typed {
			return fmt.Sprintf("%s.newSeq(%s, %s)", a[0], a[1], a[2]), true
		}
		return fmt.Sprintf("p.NewNodeElems(valueimpl.NewData(seqKind(%s), 0, 0, 0), %s)", a[1], a[2]), true
	case "seq.span":
		return fmt.Sprintf("%s.elemSpan(%s[%s])", a[0], a[1], a[2]), true
	case "act.span":
		return a[0] + ".span()", true
	case "act.setSpan":
		return fmt.Sprintf("%s.setSpan(%s, %s)", a[0], a[1], a[2]), true
	case "act.made":
		return fmt.Sprintf("%s.made(%s)", a[0], a[1]), true
	case "act.push":
		return fmt.Sprintf("p.KidStack = append(p.KidStack, %s)", a[1]), true
	case "act.pushAll":
		if typed {
			return fmt.Sprintf("p.KidStack = appendSpend(p.Parser, p.KidStack, %s)", a[1]), true
		}
		return fmt.Sprintf("p.KidStack = appendSpend(p, p.KidStack, %s)", a[1]), true
	case "node.typeName":
		if typed {
			return "tnodeTypeOf(" + a[0] + ").name", true
		}
		return a[0] + "[0].Type", true
	case "node.hasBase":
		if typed {
			return "tnodeHasBase(" + a[0] + ")", true
		}
		return "hasBase(" + a[0] + ")", true
	case "node.convert":
		if typed {
			return fmt.Sprintf("p.tretype(%s, %s)", a[0], a[1]), true
		}
		return fmt.Sprintf("%s.retype(%s)", a[1], a[0]), true
	case "seq.at":
		if typed {
			return fmt.Sprintf("%s[%s]", a[0], a[1]), true
		}
		return fmt.Sprintf("UnboxNode(%s[%s])", a[0], a[1]), true
	case "ftype.kind":
		return "int(" + a[0] + ".Kind)", true
	case "ftype.elem":
		return a[0] + ".Elem", true
	case "ftype.count":
		return "len(" + a[0] + ".Alts)", true
	case "ftype.alt":
		return fmt.Sprintf("%s.Alts[%s]", a[0], a[1]), true
	case "node.shape":
		if typed {
			return "int(tshape(" + a[0] + "))", true
		}
		return "int(shape(" + a[0] + "))", true
	case "node.isType":
		if typed {
			return fmt.Sprintf("%s.TName() == %s.Name", a[0], a[1]), true
		}
		return fmt.Sprintf("%s.Type() == %s.Name", a[0], a[1]), true
	case "node.isMissing":
		if typed {
			return "isTMissing(" + a[0] + ")", true
		}
		return a[0] + ".Type() == valueimpl.TypeMissing", true
	case "node.children":
		if typed {
			return a[0] + ".TKids()", true
		}
		return "p.nodeElems(" + a[0] + ")", true
	case "seq.step":
		// A step over the elements of a list that an action expression makes or checks is no event,
		// as in the engine: the elements it builds are counted by the units operations of the action.
		return "", true
	case "units.add":
		return "p.UnitsSized(" + a[0] + ")", true
	case "units.items":
		return "p.UnitsOfItems(" + a[0] + ", " + a[1] + ")", true
	case "units.since":
		return "p.UnitsSized(len(p.KidStack) - " + a[0] + ")", true
	case "list.check":
		return "p.ListCheck(" + a[0] + ", " + a[1] + ")", true
	}
	return "", false
}

// engineActionsFile is the file of the printed action expression operator compositions of the engine.
const engineActionsFile = "internal/runtime/state/action_exec.go"

// printEngineActions returns the Go file of the printed action expression operator compositions for package state of the
// engine.
func printEngineActions(u file) (string, error) {
	m := u.module()
	var b strings.Builder
	b.WriteString(goActionConsts())
	b.WriteString(engineActionError())
	for _, s := range engineActionSpecs {
		fn, err := u.fn(s)
		if err != nil {
			return "", err
		}
		src, err := print.Func(m, fn, engineTarget())
		if err != nil {
			return "", err
		}
		b.WriteString("\n" + src)
	}
	out, err := format.Source([]byte("// Code generated by internal/backend/codegen/golang/libprint; DO NOT EDIT.\n\npackage state\n" + engineImports(b.String(), []string{"errors", "strconv", "strings"}) + b.String()))
	return string(out), err
}

// engineActionError returns the function that makes the failure of an action expression in the engine: an error whose
// text is that of action.ActionErrors, put together from the same fragments as the other libraries charge.
func engineActionError() string {
	var b strings.Builder
	b.WriteString("\n// actionError returns the failure of an action expression with the message exec.ActionErrors[code]; it is an error that the\n// caller returns.\nfunc (p *Parser) actionError(code int, a, b any, op, n int) error {\n\tswitch code {\n")
	for code, e := range action.ActionErrors {
		fmt.Fprintf(&b, "\tcase %d: // %s\n", code, e.Name)
		var parts []string
		for _, seg := range e.Segments() {
			switch seg.Hole {
			case "":
				parts = append(parts, fmt.Sprintf("%q", seg.Text))
			case "a", "b":
				parts = append(parts, "TypeName("+seg.Hole+")")
			case "op":
				parts = append(parts, errOps(code)+"[op]")
			case "name":
				parts = append(parts, "b.(string)")
			case "i":
				parts = append(parts, "strconv.Itoa(a.(int))")
			case "n":
				parts = append(parts, "strconv.Itoa(n)")
			}
		}
		if code == action.ErrOperands || code == action.ErrCompare {
			// The hint is a fragment of its own even where it is empty: the controlled engine
			// charges one unit for each fragment of an error.
			parts = append(parts, fmt.Sprintf("%q", e.Hint))
		}
		fmt.Fprintf(&b, "\t\treturn p.ActionError(%s)\n", strings.Join(parts, ", "))
	}
	b.WriteString("\t}\n\treturn errors.New(\"core: no action expression failure\")\n}\n")
	return b.String()
}

// engineValueOp returns the Go form of the value primitive named callee in the engine, given its
// printed arguments, or reports false for another operation.
func engineValueOp(callee string, a []string) (string, bool) {
	switch callee {
	case "seq.step":
		// A step over the elements of a list that an action expression makes or checks is no event: the elements
		// it builds are counted by the units operations of the action (units.since, units.items).
		return "p.stepElem()", true
	case "val.kind":
		return "valKind(" + a[0] + ")", true
	case "val.unbox":
		return "unboxed(" + a[0] + ")", true
	case "val.fromBool":
		return "any(" + a[0] + ")", true
	case "val.toBool":
		return a[0] + ".(bool)", true
	case "val.fail":
		return fmt.Sprintf("p.actionError(%s, %s, %s, %s, %s)", a[0], a[1], a[2], a[3], a[4]), true
	case "seq.items":
		return "p.valItems(" + a[0] + ")", true
	case "seq.elem":
		return fmt.Sprintf("nodes.UnboxNode(p.valElem(%s, %s))", a[0], a[1]), true
	case "seq.at":
		return fmt.Sprintf("nodes.UnboxNode(%s[%s])", a[0], a[1]), true
	case "reader.at":
		return fmt.Sprintf("nodes.UnboxNode(p.readElem(&%s, %s))", a[0], a[1]), true
	case "node.isNode":
		return "nodes.IsNode(" + a[0] + ")", true
	case "node.start":
		return "any(" + a[0] + ".Start())", true
	case "node.end":
		return "any(" + a[0] + ".End())", true
	case "node.isStruct":
		return "p.isStruct(" + a[0] + ")", true
	case "node.field":
		return fmt.Sprintf("p.nodeField(%s, %s)", a[0], a[1]), true
	case "val.box":
		return fmt.Sprintf("%s.box(%s)", a[0], a[1]), true
	case "node.hasText":
		return a[0] + ".IsTerminal()", true
	case "node.heldText":
		// The text of a node in a stream is an event (Parser.HeldText, Parser.RangeText).
		return "p.HeldText(" + a[0] + ")", true
	case "node.rangeText":
		return "p.RangeText(nodeSpan(" + a[0] + "))", true
	case "node.width":
		return "any(nodeWidth(" + a[0] + "))", true
	case "node.count":
		return "any(nodeCount(" + a[0] + "))", true
	case "str.len":
		return "any(p.ValueTextLen(" + a[0] + ".(string)))", true
	case "node.span":
		return "nodeSpan(" + a[0] + ")", true
	case "node.setSpan":
		return fmt.Sprintf("setSpan(%s, %s, %s)", a[0], a[1], a[2]), true
	case "val.seq":
		return fmt.Sprintf("p.NewNodeElems(valueimpl.NewData(seqKind(%s), 0, 0, 0), %s)", a[1], a[2]), true
	case "seq.span":
		return fmt.Sprintf("%s.elemSpan(%s[%s])", a[0], a[1], a[2]), true
	case "act.span":
		return a[0] + ".span()", true
	case "act.setSpan":
		return fmt.Sprintf("%s.setSpan(%s, %s)", a[0], a[1], a[2]), true
	case "act.made":
		return fmt.Sprintf("%s.made(%s)", a[0], a[1]), true
	case "act.push":
		return fmt.Sprintf("p.KidStack = append(p.KidStack, %s)", a[1]), true
	case "act.pushAll":
		return fmt.Sprintf("p.KidStack = appendSpend(p, p.KidStack, %s)", a[1]), true
	case "node.typeName":
		return a[0] + "[0].Type", true
	case "node.shape":
		return "int(nodes.ShapeOf(" + a[0] + "))", true
	case "node.isType":
		return fmt.Sprintf("%s.Type() == %s.Name", a[0], a[1]), true
	case "node.isMissing":
		return a[0] + ".Type() == valueimpl.TypeMissing", true
	case "node.children":
		return "p.nodeElems(" + a[0] + ")", true
	case "node.hasBase":
		return "nodes.HasBase(" + a[0] + ")", true
	case "node.convert":
		return fmt.Sprintf("%s.Retype(%s)", a[1], a[0]), true
	}
	// The remaining primitives read the same in every Go library.
	for _, typed := range []bool{false} {
		if s, ok := goValueOp(callee, a, typed); ok {
			return s, true
		}
	}
	return "", false
}

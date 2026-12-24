package print

import (
	"fmt"
	"slices"
	"strings"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/ir/code"
	"syntaxir.dev/sxir/internal/ir/code/action"
	"syntaxir.dev/sxir/internal/ir/code/exec"
	"syntaxir.dev/sxir/internal/ir/code/exec/library"
)

// The typed library of TypeScript parsers (typed.ts) builds the values of the typed tables: match
// cells, tuple and list nodes, error and missing values of its own, and the structs of the grammar as
// the objects that parseValue returns. Its parser, TParser, extends the library's Parser: the call
// protocol, the memo and the growth of left recursion are the Parser's, and TParser overrides the
// methods that make or read values. The compositions of the library that make or read values are
// printed a second time for TParser, with the typed forms of the value operations (tsTypedTarget):
// each that prints otherwise than for Parser is a method of TParser that overrides the Parser's. A
// typed parse is a batch parse: Documents, streams and observed parses run on the Node results, so the
// compositions are printed for the Parser class alone.

// tsTypedFile is the file of the library's requests of the typed library's methods.
const tsTypedFile = "typed.ts"

// TypedRequests returns the requests of the methods of the typed library for a parser with the features
// fs, in the order of tsSpecs: one for each method of the Parser class, of the composition's typed form
// where the module m has one (operatorsParseTyped for operatorsParse), specialized for the features of
// the method's request (LibraryRequests) and, for a typed form, for exec.Typed.
func TypedRequests(m *code.Module, fs common.FeatureSet) ([]library.Request, error) {
	base, err := LibraryRequests(fs)
	if err != nil {
		return nil, err
	}
	var rs []library.Request
	for i, s := range tsSpecs {
		if s.target != tsBatchClass {
			continue
		}
		fn, on := s.fn, slices.Clone(base[i].On)
		if f := m.Func(s.fn + "Typed"); f != nil {
			fn = f.Name
			on = append(on, exec.Typed)
		}
		rs = append(rs, library.Request{File: tsTypedFile, Fn: fn, On: on, Name: s.name})
	}
	return rs, nil
}

// typedFuncs returns the typed library's requests of lib (TypedRequests) and their specialized functions,
// or nil if lib has none: a library that serves no typed parser.
func typedFuncs(lib *library.Library) ([]library.Request, []*code.Func) {
	var rs []library.Request
	var fs []*code.Func
	for i, r := range lib.Requests {
		if r.File == tsTypedFile {
			rs = append(rs, r)
			fs = append(fs, lib.Funcs[i])
		}
	}
	return rs, fs
}

// typedFuncsOf returns the typed library's requests of lib (TypedRequests).
func typedFuncsOf(lib *library.Library) []library.Request {
	rs, _ := typedFuncs(lib)
	return rs
}

// tsTypedMethods returns the methods of TParser printed from the typed library's requests of lib: those
// whose text differs from the method of the Parser class of the same name among ms, the library's
// printed methods (tsMethodsFor). It returns nil if lib serves no typed parser.
func tsTypedMethods(lib *library.Library, ms []tsMethod, deep bool) ([]tsMethod, error) {
	rs, fns := typedFuncs(lib)
	if rs == nil {
		return nil, nil
	}
	untyped := map[string]string{}
	for _, m := range ms {
		untyped[m.Name] = m.Text
	}
	missing := libMissing(lib)
	var out []tsMethod
	for i, r := range rs {
		k := -1
		for j, s := range tsSpecs {
			if s.name == r.Name && s.target == tsBatchClass {
				k = j
			}
		}
		if k < 0 {
			return nil, fmt.Errorf("tslib: the typed library requests %s, which is no method of the Parser class", r.Name)
		}
		s := tsSpecs[k]
		// The typed form of a composition (operatorsParseTyped) is a method of its own, named after the
		// method of the untyped form with the suffix Typed: its signature differs from that method's.
		name := s.name
		if r.Fn != s.fn {
			name += "Typed"
		}
		f := *fns[i]
		f.Name = r.Fn
		// print prints the method with the typed forms of the operations, and with the typed
		// library's types of the handles if typedHandles.
		print := func(typedHandles bool) (string, error) {
			t := tsTypedTarget(tsClassTarget(tsBatchClass, missing), typedHandles)
			if deep {
				t = tsDeepTarget(t)
			}
			src, err := Method(lib.Module, &f, t)
			if err != nil {
				return "", err
			}
			if printed := t.FuncName(r.Fn); printed != name {
				head := "\n  " + printed + "("
				if strings.Count(src, head) != 1 {
					return "", fmt.Errorf("tslib: the printed typed method %s has %d heads %q", name, strings.Count(src, head), head)
				}
				src = strings.Replace(src, head, "\n  "+name+"(", 1)
				if doc := "  // " + printed + " "; strings.HasPrefix(src, doc) {
					src = "  // " + name + " " + src[len(doc):]
				}
			}
			return src, nil
		}
		// A method whose operations print as for Parser is the Parser's: the types of its handles
		// alone differ, and a value of the typed library is any.
		same, err := print(false)
		if err != nil {
			return nil, err
		}
		if same == untyped[name] {
			continue
		}
		src, err := print(true)
		if err != nil {
			return nil, err
		}
		if name == s.name {
			// The method overrides the Parser's.
			head := "\n  " + name + "("
			if !strings.Contains(src, head) {
				head = "\n  *" + name + "("
			}
			if strings.Count(src, head) != 1 {
				return nil, fmt.Errorf("tslib: the printed typed method %s has %d heads %q", name, strings.Count(src, head), head)
			}
			src = strings.Replace(src, head, "\n  override "+head[3:], 1)
		}
		out = append(out, tsMethod{Name: name, Text: src})
	}
	// The failures of the actions name the types of the typed library's values (ttypeName).
	out = append(out, tsMethod{Name: "actionError", Text: tsActionError("override ", "ttypeName")})
	if deep {
		gens, err := tsTypedGenMethods(lib, rs, fns, untyped, missing)
		if err != nil {
			return nil, err
		}
		out = append(out, gens...)
	}
	return out, nil
}

// tsTypedGenMethods returns the resumable forms of the methods of TParser that a deep nesting runs
// (tsGenMethods), printed from the typed library's requests rs, whose specialized functions are fns:
// those whose text differs from the resumable form of the Parser's method of the same name among
// untyped, the printed methods of the library by name. The typed form of the Operators Rule loop
// enters its levels on the stack of generators with enterLevelTyped, which they come with.
func tsTypedGenMethods(lib *library.Library, rs []library.Request, fns []*code.Func, untyped map[string]string, missing bool) ([]tsMethod, error) {
	res, err := tsResuming(lib)
	if err != nil {
		return nil, err
	}
	// The typed form of a resumable composition reaches the bodies that the composition reaches.
	typedRes := map[string]bool{}
	for fn := range res {
		typedRes[fn], typedRes[fn+"Typed"] = true, true
	}
	var out []tsMethod
	level := false
	for i, r := range rs {
		k := -1
		for j, s := range tsSpecs {
			if s.name == r.Name && s.target == tsBatchClass {
				k = j
			}
		}
		if k < 0 {
			return nil, fmt.Errorf("tslib: the typed library requests %s, which is no method of the Parser class", r.Name)
		}
		s := tsSpecs[k]
		if !res[s.fn] {
			continue
		}
		name := s.name
		if r.Fn != s.fn {
			name += "Typed"
		}
		gen := name + "Gen"
		f := *fns[i]
		f.Name = r.Fn
		f.Doc = strings.TrimSpace(f.Doc) + "\nThis is its resumable form, which yields the units of input that the bodies it runs lack."
		print := func(typedHandles bool) (string, error) {
			t := tsGenTarget(tsTypedTarget(tsClassTarget(tsBatchClass, missing), typedHandles), typedRes)
			src, err := Method(lib.Module, &f, t)
			if err != nil {
				return "", err
			}
			if printed := t.FuncName(r.Fn); printed != gen {
				head := "\n  *" + printed + "("
				if strings.Count(src, head) != 1 {
					return "", fmt.Errorf("tslib: the printed typed method %s has %d heads %q", gen, strings.Count(src, head), head)
				}
				src = strings.Replace(src, head, "\n  *"+gen+"(", 1)
				if doc := "  // " + printed + " "; strings.HasPrefix(src, doc) {
					src = "  // " + gen + " " + src[len(doc):]
				}
			}
			return src, nil
		}
		same, err := print(false)
		if err != nil {
			return nil, err
		}
		if same == untyped["*"+gen] {
			continue
		}
		src, err := print(true)
		if err != nil {
			return nil, err
		}
		if name == s.name {
			// The method overrides the Parser's.
			src = strings.Replace(src, "\n  *"+gen+"(", "\n  override *"+gen+"(", 1)
		}
		if r.Fn == "operatorsLevelTyped" {
			level = true
		}
		out = append(out, tsMethod{Name: "*" + gen, Text: src})
	}
	if level {
		out = append(out, tsMethod{Name: "*enterLevelTyped", Text: tsEnterLevelTyped})
	}
	return out, nil
}

// tsEnterLevelTyped is Parser.enterLevel for the levels of the typed form of the Operators Rule loop.
const tsEnterLevelTyped = `  // enterLevelTyped asks drive for the level of the recursion of the typed form of an Operators Rule at the binding
  // level min, from a resumable form, and returns its result (Parser.enterLevel).
  *enterLevelTyped(r: Rule, min: number): Generator<number, TR, void> {
    this.reqGen = (p, m) => (p as TParser).operatorsRuleLevelTypedGen(r, m);
    this.reqMin = min;
    yield 0;
    return this.ret;
  }`

// tsTypedHandles are the TypeScript types of the handles that hold values in the typed library: a value
// is any value of the library (TV), and the context of an action is the typed library's (TActx).
var tsTypedHandles = map[string]string{
	exec.Value: "TR", exec.Datum: "TV", exec.Values: "TV[] | null", action.Seq: "readonly TV[]", action.Obj: "TV",
	action.Elem: "TV", action.Act: "TActx",
}

// tsTypedTarget returns the target that prints the methods of base for TParser, with the typed library's
// forms of the operations on values, and with its types of the handles (tsTypedHandles) if typedHandles: the values are TV, and a value of the grammar's value model is a
// node of the library (a match cell, a tuple or list node, an error or missing value, or a struct) or
// a scalar, never boxed.
func tsTypedTarget(base *Target, typedHandles bool) *Target {
	t := *base
	if typedHandles {
		t.Handle = func(name string) string {
			if h, ok := tsTypedHandles[name]; ok {
				return h
			}
			return base.Handle(name)
		}
	}
	t.FuncName = func(name string) string {
		if untyped, ok := strings.CutSuffix(name, "Typed"); ok {
			return base.FuncName(untyped) + "Typed"
		}
		return base.FuncName(name)
	}
	t.Op = func(c *code.Call, a []string) string {
		switch c.Callee {
		case "val.unbox":
			return a[0]
		case "seq.at":
			return a[0] + "[" + a[1] + "]"
		case "val.box":
			return a[1]
		case "seq.items":
			return "tvalItems(" + a[0] + ")"
		case "node.hasText":
			return "tnodeHasText(" + a[0] + ")"
		case "node.count":
			return "tkids(" + a[0] + ").length"
		case "node.isNode":
			return "tisNode(" + a[0] + ")"
		case "node.value":
			return "this.tnodeValue(" + a[0] + ")"
		case "node.isStruct":
			return "tisStruct(" + a[0] + ")"
		case "node.setSpan":
			return fmt.Sprintf("tsetSpan(%s, %s, %s)", a[0], a[1], a[2])
		case "node.shape":
			return "tshape(" + a[0] + ")"
		case "node.isType":
			return "(tname(" + a[0] + ") === " + a[1] + ".name)"
		case "node.isMissing":
			return "(" + a[0] + " instanceof TMissing)"
		case "node.children":
			return "tkids(" + a[0] + ")"
		case "val.seq":
			return fmt.Sprintf("this.tvalSeq(%s, %s)", a[1], a[2])
		case "node.hasBase":
			return "tnodeHasBase(" + a[0] + ")"
		case "node.convert":
			return fmt.Sprintf("this.tretype(%s, %s)", a[0], a[1])
		}
		return base.Op(c, a)
	}
	t.Stmt = func(c *code.Call, a []string, dst []string, decl string) (string, bool) {
		lhs := func(name string) string {
			if decl != "" {
				return decl + " " + name
			}
			return name
		}
		pair := func(first, second string) (string, bool) {
			var lines []string
			if dst[0] != "_" {
				lines = append(lines, fmt.Sprintf("%s = %s;", lhs(dst[0]), first))
			}
			if dst[1] != "_" {
				lines = append(lines, fmt.Sprintf("%s = %s;", lhs(dst[1]), second))
			}
			return strings.Join(lines, "\n"), true
		}
		switch c.Callee {
		case "node.of":
			return pair(a[0], "tisVal("+a[0]+")")
		case "node.heldText":
			return pair("ttext("+a[0]+")", "tnodeHasText("+a[0]+")")
		case "opr.buildTyped":
			// The value of the application and where it starts (TParser.operatorsRuleBuildTyped).
			call := fmt.Sprintf("this.operatorsRuleBuildTyped(%s, %s!, %s, %s, %s)", a[0], a[1], a[2], a[3], a[4])
			h := dst[0]
			if h == "_" {
				h = dst[1]
			}
			h += "Built"
			s, _ := pair(h+"[0]", h+"[1]")
			return fmt.Sprintf("const %s = %s;\n%s", h, call, s), true
		case "node.field":
			call := fmt.Sprintf("this.tvalueField(%s, %s)", a[0], a[1])
			if dst[1] == "_" {
				return fmt.Sprintf("%s = %s ?? null;", lhs(dst[0]), call), true
			}
			h := dst[0] + "Held"
			return fmt.Sprintf("const %[1]s = %[2]s;\n%[3]s = %[1]s !== undefined;\n%[4]s = %[1]s ?? null;", h, call, lhs(dst[1]), lhs(dst[0])), true
		}
		return base.Stmt(c, a, dst, decl)
	}
	return &t
}

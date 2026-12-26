package libprint

import (
	"fmt"
	"go/format"
	"slices"
	"strings"

	"syntaxir.dev/sxir/internal/backend/codegen/golang/print"
	"syntaxir.dev/sxir/internal/ir/code"
	"syntaxir.dev/sxir/internal/ir/code/exec"
)

// goDeepFile is the file of the resumable forms of the call and Operators Rule protocols of the node
// and the typed library (design record 094), relative to the root of the module.
const goDeepFile = "pkg/runtime/libgo/deep_exec.go"

// goDeepOps are the operations that run the body of a rule, or the skip or a line of an Operators Rule:
// in a resumable form they push the resumable form of what they run, when it has one (Parser.deepBody,
// Parser.deepMatch, Parser.deepSkip), so that a deep nesting runs on the parser's frame stack.
var goDeepOps = map[string]bool{"rule.invoke": true, "rule.invokePlain": true, "rule.body": true, "opr.match": true, "opr.skip": true}

// goDeepResults are the parser's fields that the resumable forms of functions that return a value and
// a success, which every body, line and skip does, store their results in, for the node and the typed
// library: the frame below reads them when it resumes. Results of other types go to the fields of
// deepResults.
var goDeepResults = map[bool]map[string]string{
	false: {"*valueimpl.Node": "DeepV", "bool": "DeepOK"},
	true:  {"any": "DeepTV", "bool": "DeepOK"},
}

// goDeepAddressed are the handles that the libraries' operations take by address, which a frame
// keeps in place.
var goDeepAddressed = []string{exec.Grow, exec.Ctx, exec.Attempt}

// deepFn is a function of the node or the typed library with a resumable form.
type deepFn struct {
	s goSpec
	f *code.Func
	// made reports that the passes made functions of it (goFuncs).
	made bool
	// frame is the Go name of its frame type, take the name of the method that takes a frame of it, and
	// stack the field of deepStacks that holds its frames.
	frame, take, stack string
}

// deepKey is the key of the composition fn in the node library, or the typed one if typed: the two
// libraries print the same compositions, and a function calls those of its own library.
func deepKey(typed bool, fn string) string {
	if typed {
		return "typed " + fn
	}
	return fn
}

// goDeepFuncs returns the functions of the call and Operators Rule protocols of the node and the typed
// library that reach an operation of goDeepOps, directly or through another such function of the same
// library, in the order of their specs.
func goDeepFuncs(u file) ([]*deepFn, error) {
	var all []*deepFn
	byFn := map[string]*deepFn{}
	calls := map[string][]string{}
	// The outputs of the libraries' protocols, as outputs lists them.
	for _, o := range []*output{{path: libGoFile, recv: "Parser", trecv: "TParser", specs: goSpecs}, {path: goOperatorsFile, recv: "Parser", trecv: "TParser", specs: goOperatorSpecs}} {
		ou := file{l: u.l, o: o, index: u.index}
		for _, s := range o.specs {
			if s.plain {
				continue
			}
			key := deepKey(s.typed, s.fn)
			if _, ok := byFn[key]; ok {
				return nil, fmt.Errorf("the composition %s has two specializations in one library", s.fn)
			}
			fs, err := goFuncs(ou, s)
			if err != nil {
				return nil, err
			}
			d := &deepFn{s: s, f: fs[0], made: len(fs) > 1}
			byFn[key] = d
			all = append(all, d)
			var cs []string
			for _, f := range fs {
				code.Walk(f.Body, nil, func(e code.Expr) {
					if c, ok := e.(*code.Call); ok && c.Fn == nil {
						if goDeepOps[c.Callee] {
							cs = append(cs, c.Callee)
						} else {
							cs = append(cs, deepKey(s.typed, c.Callee))
						}
					}
				})
			}
			calls[key] = cs
		}
	}
	res := map[string]bool{}
	for changed := true; changed; {
		changed = false
		for fn, cs := range calls {
			if res[fn] {
				continue
			}
			for _, c := range cs {
				if goDeepOps[c] || res[c] {
					res[fn], changed = true, true
					break
				}
			}
		}
	}
	var out []*deepFn
	for _, d := range all {
		if !res[deepKey(d.s.typed, d.s.fn)] {
			continue
		}
		if d.made {
			// A function made of it would be called on the host, and could reach a body there.
			return nil, fmt.Errorf("the resumable %s has functions that the passes made of it", d.s.name)
		}
		name := strings.ToUpper(d.s.name[:1]) + d.s.name[1:]
		d.frame, d.take, d.stack = "deep"+name+"Frame", "deepTake"+name, d.s.name
		if d.s.typed {
			// The typed library's methods have the node library's names on their own receiver.
			d.frame, d.stack = "deepT"+name+"Frame", "t"+name
		}
		out = append(out, d)
	}
	return out, nil
}

// printGoDeep returns the Go file of the resumable forms of the protocols of the node and the typed
// library: for each function of goDeepFuncs, its frame type with its Step, Release and Cleanup
// methods and the method that takes and fills a frame of it; the stacks of those frames (deepStacks);
// and the fields of the results of other types than the value and the success (deepResults).
func printGoDeep(u file) (string, error) {
	fns, err := goDeepFuncs(u)
	if err != nil {
		return "", err
	}
	m := u.module()
	byFn := map[string]*deepFn{}
	for _, d := range fns {
		byFn[deepKey(d.s.typed, d.s.fn)] = d
	}
	// The field of deepResults of each other result type, by type and occurrence.
	type slot struct {
		typ string
		k   int
	}
	var extra []slot
	extraName := func(s slot) string {
		r := strings.NewReplacer("*", "", ".", "", "[", "", "]", "")
		return fmt.Sprintf("%s%d", r.Replace(s.typ), s.k)
	}
	places := func(typed bool, t *print.Target, types []code.Type) []string {
		seen := map[string]int{}
		out := make([]string, len(types))
		for i, rt := range types {
			typ := (&goTypePrinter{t}).typ(rt)
			k := seen[typ]
			seen[typ]++
			if f, ok := goDeepResults[typed][typ]; ok && k == 0 {
				out[i] = "p." + f
				continue
			}
			s := slot{typ, k}
			if !slices.Contains(extra, s) {
				extra = append(extra, s)
			}
			out[i] = "p.deep.ret." + extraName(s)
		}
		return out
	}
	var b strings.Builder
	for _, d := range fns {
		t := goDeepTarget(goTarget(d.s))
		recv, driver := "Parser", "p.deep.driver"
		if d.s.typed {
			recv, driver = "TParser", "p.deep.tdriver"
		}
		callee := func(c *code.Call) *deepFn { return byFn[deepKey(d.s.typed, c.Callee)] }
		calleeResults := func(c *code.Call) []code.Type {
			if callee := m.Func(c.Callee); callee != nil {
				return callee.Results
			}
			return m.Op(c.Callee).Results
		}
		r := &print.Resumable{
			Frame: d.frame,
			Suspends: func(c *code.Call) bool {
				return c.Fn == nil && (goDeepOps[c.Callee] || callee(c) != nil)
			},
			Push: func(c *code.Call, args []string) string {
				switch c.Callee {
				case "rule.invoke":
					return fmt.Sprintf("%s.push(p.deepTakeInvoke(%s))", driver, strings.Join(args, ", "))
				case "rule.invokePlain":
					return fmt.Sprintf("%s.push(p.deepTakeInvokePlainBody(%s))", driver, strings.Join(args, ", "))
				case "rule.body":
					return fmt.Sprintf("p.deepBody(%s)", strings.Join(args, ", "))
				case "opr.match":
					return fmt.Sprintf("p.deepMatch(%s)", strings.Join(args, ", "))
				case "opr.skip":
					return fmt.Sprintf("p.deepSkip(%s)", strings.Join(args, ", "))
				}
				return fmt.Sprintf("%s.push(p.%s(%s))", driver, callee(c).take, strings.Join(args, ", "))
			},
			Results: func(c *code.Call, _ []code.Type) []string { return places(d.s.typed, t, calleeResults(c)) },
			Return:  places(d.s.typed, t, d.f.Results),
			Release: fmt.Sprintf("p.deep.stacks.%s.give()", d.stack),
			Addressed: func(x code.Type) bool {
				return x.Kind == code.KHandle && slices.Contains(goDeepAddressed, x.Handle)
			},
		}
		src, err := print.ResumableFunc(m, d.f, t, r)
		if err != nil {
			return "", err
		}
		b.WriteString("\n" + src)
		// The method that takes a frame of the function from its stack and sets its parameters.
		var params, sets []string
		tp := &goTypePrinter{t}
		for _, prm := range d.f.Params {
			params = append(params, prm.Name+" "+tp.typ(prm.Type))
			sets = append(sets, fmt.Sprintf("f.%s = %s", prm.Name, prm.Name))
		}
		fmt.Fprintf(&b, "\n// %s takes a frame of the resumable form of %s from its stack, for the arguments.\n", d.take, d.s.name)
		fmt.Fprintf(&b, "func (p *%s) %s(%s) *%s {\nf := p.deep.stacks.%s.take()\n%s\nreturn f\n}\n",
			recv, d.take, strings.Join(params, ", "), d.frame, d.stack, strings.Join(sets, "\n"))
	}
	b.WriteString("\n// deepStacks holds the frames of the resumable forms of the libraries' protocols, a stack for each\n// frame type.\ntype deepStacks struct {\n")
	for _, d := range fns {
		fmt.Fprintf(&b, "%s frameStack[%s]\n", d.stack, d.frame)
	}
	// A call takes at most one frame of each type of its library, the Node or the typed one.
	var node, typed []string
	for _, d := range fns {
		size := fmt.Sprintf("unsafe.Sizeof(%s{})", d.frame)
		if d.s.typed {
			typed = append(typed, size)
		} else {
			node = append(node, size)
		}
	}
	fmt.Fprintf(&b, "}\n\n// deepCallBytes bounds the frames that a call takes from the stacks of the library's resumable forms\n// (a call of a library takes at most one frame of each of its types), with two entries of a driver's\n// stack for each frame, which appending at most doubles.\nconst deepCallBytes = max(%s+%d*frameEntryBytes, %s+%d*frameEntryBytes)\n",
		strings.Join(node, "+"), 2*len(node), strings.Join(typed, "+"), 2*len(typed))
	b.WriteString("\n// begin starts a parse on the stacks.\nfunc (s *deepStacks) begin() {\n")
	for _, d := range fns {
		fmt.Fprintf(&b, "s.%s.begin()\n", d.stack)
	}
	b.WriteString("}\n\n// keep keeps the leading chunks of the stacks that fit the budget b for the next parse.\nfunc (s *deepStacks) keep(b *keepBudget) {\n")
	for _, d := range fns {
		fmt.Fprintf(&b, "s.%s.keep(b)\n", d.stack)
	}
	b.WriteString("}\n\n// deepResults holds the results of the resumable forms other than a value and a success, which a frame\n// reads when it resumes after the frame of its callee ended.\ntype deepResults struct {\n")
	for _, s := range extra {
		fmt.Fprintf(&b, "%s %s\n", extraName(s), s.typ)
	}
	b.WriteString("}\n")
	body := b.String()
	src, err := format.Source([]byte(libFileHeader(body, []string{"unsafe"}) + body))
	if err != nil {
		return "", fmt.Errorf("%s: %v", goDeepFile, err)
	}
	return string(src), nil
}

// goDeepTarget returns the target that prints the resumable form of a function that base prints. The
// plain form declares the result of grow.end, which the library returns by value, by its value; the
// resumable form declares every local by its type, so it takes the result through a pointer
// (Parser.growEndRef).
func goDeepTarget(base *print.Target) *print.Target {
	t := *base
	t.Op = func(c *code.Call, a []string) string {
		if c.Callee == "grow.end" {
			return "p.growEndRef(&" + a[0] + ")"
		}
		return base.Op(c, a)
	}
	return &t
}

// goTypePrinter prints the Go type of an Exec IR type under a target.
type goTypePrinter struct{ t *print.Target }

func (g *goTypePrinter) typ(x code.Type) string { return print.GoType(x, g.t) }

//go:build !sxir_budget_controls_reference

package engine

import (
	"slices"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/driver/checked"
	checkpkg "syntaxir.dev/sxir/internal/frontend/check"
	"syntaxir.dev/sxir/internal/middleend/flowplan"
	"syntaxir.dev/sxir/internal/pass"
	"syntaxir.dev/sxir/internal/runtime/program"
	"syntaxir.dev/sxir/internal/runtime/state"
	"syntaxir.dev/sxir/pkg/bytecode"
	sxirinput "syntaxir.dev/sxir/pkg/runtime/input"
)

// readerCommitForm is a grammar for the tests of commit points: ops are the operations of commit
// points that its module holds with reader-commits on, and the inputs are parsed from readers and
// strings.
type readerCommitForm struct {
	name, src string
	ops       []bytecode.FlowOp
	inputs    []string
}

// readerCommitForms are grammars whose commit points sit in each form that holds an anchor: a
// sequence, a choice whose first alternative holds the commit site, an optional, the forms of
// repetition (unbounded, at least one, bounded with a minimum of two, a scan), a capture, a group, a
// committed call and a committed call that a repetition guards, alone and nested. The first input of
// each parses and reaches a commit point in a committed frame.
var readerCommitForms = []readerCommitForm{
	{"sequence", "rule main = \"<\" xs:item* \">\"\nrule item = [a-z]",
		[]bytecode.FlowOp{bytecode.FlowAnchor, bytecode.FlowCommit}, []string{"<ab>", "<ab", "<a1>"}},
	{"choice", "rule main = \"a\" xs:item* \"!\" / \"b\" item\nrule item = [a-z]",
		[]bytecode.FlowOp{bytecode.FlowAnchor, bytecode.FlowCommit}, []string{"abc!", "abc?", "bx", "ab"}},
	{"optional", "rule main = (\"<\" xs:item*)? \"!\"\nrule item = [a-z] [0-9]?",
		[]bytecode.FlowOp{bytecode.FlowAnchor, bytecode.FlowCommit}, []string{"<a1b2c!", "!", "<a1?"}},
	{"star", "rule main = xs:item* \"!\"\nrule item = [a-z] [0-9]?",
		[]bytecode.FlowOp{bytecode.FlowAnchor, bytecode.FlowCommit}, []string{"a1bc2!", "a1b", "!"}},
	{"plus", "rule main = xs:item+ \"!\"\nrule item = [a-z] [0-9]?",
		[]bytecode.FlowOp{bytecode.FlowAnchor, bytecode.FlowCommit}, []string{"a1bc2!", "a1b", "!"}},
	{"bounded", "rule main = xs:(item #repeat(2, 5)) \"!\"\nrule item = [a-z] [0-9]?",
		[]bytecode.FlowOp{bytecode.FlowAnchor, bytecode.FlowMinReached, bytecode.FlowCommitIf}, []string{"a1bc2!", "a!", "abcdef!", "abc"}},
	{"scan", "rule main = \"<\" [a-z]* \">\"",
		[]bytecode.FlowOp{bytecode.FlowAnchor, bytecode.FlowScanHot, bytecode.FlowMinReached, bytecode.FlowCommitIf},
		[]string{"<" + strings.Repeat("abcdefgh", 5) + ">", "<ab>", "<" + strings.Repeat("x", 40)}},
	{"capture", "rule main = \"<\" xs:(item*) \">\"\nrule item = [a-z] [0-9]?",
		[]bytecode.FlowOp{bytecode.FlowAnchor, bytecode.FlowCommit}, []string{"<a1b>", "<a1b"}},
	{"group", "rule main = (\"<\" xs:item*) \">\"\nrule item = [a-z] [0-9]?",
		[]bytecode.FlowOp{bytecode.FlowAnchor, bytecode.FlowCommit}, []string{"<a1b>", "<a1b"}},
	{"call", "rule main = \"<\" r \">\"\nrule r = xs:item*\nrule item = [a-z] [0-9]?",
		[]bytecode.FlowOp{bytecode.FlowAnchor, bytecode.FlowCommit, bytecode.FlowCallJump}, []string{"<a1b>", "<a1b", "<>"}},
	{"guarded call", "rule main = xs:(row #repeat(2, 5))\nrule row = \"(\" cells:cell*\nrule cell = [a-z]",
		[]bytecode.FlowOp{bytecode.FlowAnchor, bytecode.FlowMinReached, bytecode.FlowCommitIf, bytecode.FlowCallJumpIf},
		[]string{"(ab(cd(e", "(ab", "(ab(cd(e(f(g(h", ""}},
	{"nested guards", "rule main = xs:((\"[\" (row #repeat(2, 3))) #repeat(2, 3))\nrule row = \"(\" cells:cell*\nrule cell = [a-z]",
		[]bytecode.FlowOp{bytecode.FlowAnchor, bytecode.FlowMinReached, bytecode.FlowMinReachedAnd, bytecode.FlowCommitIf, bytecode.FlowCallJumpIf},
		[]string{"[(a(b[(c(d", "[(a(b[(c", "[(a"}},
}

// readerCommitOps are the operations of commit points.
var readerCommitOps = []bytecode.FlowOp{bytecode.FlowAnchor, bytecode.FlowUnanchor, bytecode.FlowCommit,
	bytecode.FlowCommitIf, bytecode.FlowMinReached, bytecode.FlowMinReachedAnd, bytecode.FlowScanHot,
	bytecode.FlowCallIf, bytecode.FlowCallJumpIf}

// compileReaderCommits compiles src with reader-commits set to on (1) or off (0).
func compileReaderCommits(t *testing.T, src string, on int) (*Program, *bytecode.Module) {
	t.Helper()
	g, err := parseTest(src)
	if err != nil {
		t.Fatalf("syntax error: %v\n%s", err, src)
	}
	s, err := pass.Settings{}.With(flowplan.PassReaderCommits, on)
	if err != nil {
		t.Fatal(err)
	}
	c, err := checked.Compile(g, checked.Options{Settings: s, Compile: checkpkg.Options{SourceInfo: true}}, nil)
	if err != nil {
		t.Fatalf("compile error: %v\n%s", err, src)
	}
	m, err := c.Module()
	if err != nil {
		t.Fatal(err)
	}
	return New(c), m
}

// moduleOps counts the operations of the rule bodies and stream bodies of m.
func moduleOps(m *bytecode.Module) map[bytecode.FlowOp]int {
	ops := map[bytecode.FlowOp]int{}
	count := func(f *bytecode.Flow) {
		for _, in := range f.Code {
			if in.Op == bytecode.FlowCall || in.Op == bytecode.FlowCallJump {
				if c, ok := in.Imm.(bytecode.FlowCallOf); !ok || !c.Commit {
					continue
				}
			}
			ops[in.Op]++
		}
	}
	for _, f := range m.Flows {
		count(f)
	}
	for _, f := range m.Streams {
		count(f)
	}
	return ops
}

// TestReaderCommitsValidate checks that the module the compiler writes for each anchored form with
// reader-commits on holds the operations of its commit points and passes the validation of a loaded
// module, whose load rule accepts a reset to a state saved under an anchor still held at the commit;
// and that with reader-commits off the module holds none of them.
func TestReaderCommitsValidate(t *testing.T) {
	t.Parallel()
	for _, c := range allReaderCommitForms() {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			_, m := compileReaderCommits(t, c.src, 1)
			if err := program.ValidateModule(m); err != nil {
				t.Fatalf("the compiler's module fails validation: %v\n%s", err, m.Disassemble())
			}
			ops := moduleOps(m)
			for _, op := range c.ops {
				if ops[op] == 0 {
					t.Errorf("no %s in the module\n%s", op, m.Disassemble())
				}
			}
			_, off := compileReaderCommits(t, c.src, 0)
			ops = moduleOps(off)
			for _, op := range readerCommitOps {
				if ops[op] != 0 {
					t.Errorf("%d %s with reader-commits off", ops[op], op)
				}
			}
			if ops[bytecode.FlowCall]+ops[bytecode.FlowCallJump] != 0 {
				t.Errorf("committed calls with reader-commits off")
			}
		})
	}
}

// readerCommitSiteForms are the cases of the commit-site analysis (commitSiteCases), with no
// operation required of their modules.
func readerCommitSiteForms() []readerCommitForm {
	var out []readerCommitForm
	for _, c := range commitSiteCases {
		out = append(out, readerCommitForm{"site case " + c.name, c.src, nil, c.inputs})
	}
	return out
}

// allReaderCommitForms are the anchored forms and the cases of the commit-site analysis.
func allReaderCommitForms() []readerCommitForm {
	return append(slices.Clone(readerCommitForms), readerCommitSiteForms()...)
}

// TestReaderCommits checks that with reader-commits on, reader parses of the anchored forms and of
// the cases of the commit-site analysis give what string parses give, on every backend and unit, and
// that the commit points move only in reader parses of the VMs.
func TestReaderCommits(t *testing.T) {
	t.Parallel()
	for _, c := range allReaderCommitForms() {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			prog, _ := compileReaderCommits(t, c.src, 1)
			readerVariants(t, func(t *testing.T, o ParseOptions) {
				for _, in := range c.inputs {
					checkReaderMatchesString(t, prog, in, o)
					checkReaderMatchesStringRecording(t, prog, in, o, false)
					if strings.Contains(c.src, "#missing") {
						ins := o
						ins.MissingTokens = 4
						checkReaderMatchesString(t, prog, in, ins)
					}
				}
			})
		})
	}
}

// TestReaderCommitPoints checks the state of the commit points after a parse: a reader parse on a VM
// marks a commit point past the start of each anchored form's first input and ends holding only the
// anchor of its top call, while a string parse, and every parse of the closure, marks none and holds
// no anchor.
func TestReaderCommitPoints(t *testing.T) {
	t.Parallel()
	for _, c := range readerCommitForms {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			prog, _ := compileReaderCommits(t, c.src, 1)
			in := c.inputs[0]
			for _, b := range []Backend{Closure, Bytecode, BytecodeIterative} {
				for _, u := range []sxirinput.PositionUnit{sxirinput.Bytes, sxirinput.CodePoints} {
					o := ParseOptions{Backend: b, Unit: u}
					point, anchors := commitState(t, prog, in, o, true)
					if b == Closure {
						if point != 0 || anchors != 1 {
							t.Errorf("%s/%s reader parse of %q: commit point %d and %d anchors, want 0 and 1", b, u, in, point, anchors)
						}
					} else if point <= 0 || anchors != 1 {
						t.Errorf("%s/%s reader parse of %q: commit point %d and %d anchors, want a commit point and 1", b, u, in, point, anchors)
					}
					if point, anchors := commitState(t, prog, in, o, false); point != 0 || anchors != 0 {
						t.Errorf("%s/%s string parse of %q: commit point %d and %d anchors, want none", b, u, in, point, anchors)
					}
				}
			}
		})
	}
}

// commitState parses in with the rule main as a reader of chunks (reader) or as a string, as
// ParseReaderWith and ParseWith do, and returns the commit point that the parse marked and the
// number of anchors it held at its end.
func commitState(t *testing.T, prog *Program, in string, o ParseOptions, reader bool) (point, anchors int) {
	t.Helper()
	src := source{text: in}
	if reader {
		src = chunkSource()
	}
	active, _, control, err := prog.admitParse(prog.ResolveStart("main"), o, optionsFamily(o), false, src)
	if err != nil {
		t.Fatal(err)
	}
	p := state.AcquirePooledParser(&active.sharedProgram)
	defer p.ReleaseBatchScratch()
	if reader {
		p.SetReaderInput(&budgetStreamReader{chunks: chunks(in, 3)}, o.Unit, control, int(state.ResolveInput(o.Limits.Input)))
	} else {
		p.Input = state.NewControlledTextInput(in, o.Unit, true, p.Scratch, control)
	}
	control.AttachMemory(p)
	p.MaxDepth, _ = state.DepthLimit(o, o.Backend)
	p.DeferMemo = true
	p.SetTuning(o.Tune)
	if _, err := active.Run(p, o.Backend, prog.ResolveStart("main")); err != nil {
		t.Fatalf("%s/%s parse of %q: %v", o.Backend, o.Unit, in, err)
	}
	return p.CommitPoint, len(p.Anchors)
}

// TestReaderCommitOperatorsCall checks that a module loads only if each committed call calls a rule
// with a Flow body, which takes the committed flag when it starts: the body of an Operators Rule is
// none, and its lines would take the flag instead.
func TestReaderCommitOperatorsCall(t *testing.T) {
	t.Parallel()
	_, m := compileReaderCommits(t, "rule main = e \"!\"\nrule e = #operators {\n    operand xs:item*\n    level { infix left \"+\" }\n}\nrule item = [a-z]", 1)
	if err := program.ValidateModule(m); err != nil {
		t.Fatalf("the compiler's module fails validation: %v", err)
	}
	patched := 0
	for i, r := range m.Rules {
		if m.Strings[r.Name] != "main" {
			continue
		}
		for j := range m.Flows[i].Code {
			in := &m.Flows[i].Code[j]
			if c, ok := in.Imm.(bytecode.FlowCallOf); ok && m.Strings[m.Rules[c.Rule].Name] == "e" {
				c.Commit = true
				in.Imm = c
				patched++
			}
		}
	}
	if patched == 0 {
		t.Fatal("main calls no rule e")
	}
	if err := program.ValidateModule(m); err == nil || !strings.Contains(err.Error(), "which has no Flow body") {
		t.Errorf("a committed call of an Operators Rule: error %v", err)
	}
}

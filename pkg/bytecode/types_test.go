package bytecode_test

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/internal/testing/enginetest"
	"syntaxir.dev/sxir/pkg/bytecode"
)

// TestFlowShapesTyped checks that every operation gives the type of each of its destinations and
// arguments, or is one of the polymorphic operations, whose types Flow.Types derives.
func TestFlowShapesTyped(t *testing.T) {
	poly := map[bytecode.FlowOp]bool{
		bytecode.FlowConst: true, bytecode.FlowMove: true,
		bytecode.FlowEq: true, bytecode.FlowNe: true, bytecode.FlowLt: true, bytecode.FlowLe: true,
	}
	for op := range bytecode.FlowOp(255) {
		s, ok := op.Shape()
		if !ok {
			continue
		}
		if s.Poly != poly[op] {
			t.Errorf("%v: Poly = %v", op, s.Poly)
		}
		if s.Poly {
			continue
		}
		if len(s.DstTypes) != s.Dst || len(s.ArgTypes) != s.Args {
			t.Errorf("%v: %d destination and %d argument types for %d destinations and %d arguments", op, len(s.DstTypes), len(s.ArgTypes), s.Dst, s.Args)
		}
		for _, ty := range append(append([]bytecode.FlowType(nil), s.DstTypes...), s.ArgTypes...) {
			if ty == bytecode.FlowTUnset {
				t.Errorf("%v: an unset type", op)
			}
		}
	}
}

// TestEmittedFlowsAreWellTyped checks that every Flow body the compiler emits for the test grammars
// and the grammars of testdata/grammars names distinct destinations in each instruction and reads
// each register as the type that every path leaves in it (Flow.Types), so that the loader accepts
// it, and that the corpus exercises the joins of the
// null value with each handle type a register holds.
func TestEmittedFlowsAreWellTyped(t *testing.T) {
	t.Parallel()
	srcs := map[string]string{}
	for _, c := range codegentest.GenCorpus(t) {
		srcs[c.Name] = c.Src
	}
	paths, err := filepath.Glob("../../testdata/grammars/*/*.sxir")
	if err != nil || len(paths) == 0 {
		t.Fatalf("testdata grammars: %v", err)
	}
	for _, path := range paths {
		b, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		srcs[path] = string(b)
	}
	bodies, nulls := 0, 0
	for name, src := range srcs {
		m := enginetest.MustCompile(t, src).Module()
		for what, f := range moduleFlows(m) {
			bodies++
			for pc, in := range f.Code {
				for i, d := range in.Dst {
					if d >= 0 && slices.Contains(in.Dst[:i], d) {
						t.Errorf("%s: %s: %v at %d names register %d twice", name, what, in.Op, pc, d)
					}
				}
			}
			ty, err := f.Types()
			if err != nil {
				t.Errorf("%s: %s: %v", name, what, err)
				continue
			}
			for _, h := range ty.Holds {
				if h.Has(bytecode.FlowTNull) {
					nulls++
				}
			}
		}
	}
	if nulls == 0 {
		t.Fatalf("no register of %d bodies holds the null value", bodies)
	}
	t.Logf("%d bodies, %d registers holding the null value", bodies, nulls)
}

// TestFlowTypes checks the types that Flow.Types finds: a register that holds the null value on
// one path and a node on another reads as a node, MOVE carries the type of its argument, EQ reads a
// null register as the type of the other argument, and a register reused for another type is fine
// where no path mixes them.
func TestFlowTypes(t *testing.T) {
	c := func(dst int, v any) bytecode.FlowInstr {
		return bytecode.FlowInstr{Op: bytecode.FlowConst, Dst: []int{dst}, Imm: v}
	}
	f := &bytecode.Flow{Regs: 4, Code: []bytecode.FlowInstr{
		0: c(0, nil),
		1: {Op: bytecode.FlowCall, Dst: []int{1, 2}, Imm: bytecode.FlowCallOf{}},
		2: {Op: bytecode.FlowJumpFalse, Args: []int{2}, Target: 4},
		3: {Op: bytecode.FlowMove, Dst: []int{0}, Args: []int{1}},
		4: {Op: bytecode.FlowEq, Dst: []int{2}, Args: []int{0, 1}}, // r0: null or node
		5: {Op: bytecode.FlowStr, Dst: []int{3}, Imm: 0},
		6: {Op: bytecode.FlowEq, Dst: []int{-1}, Args: []int{3, 3}},
		7: {Op: bytecode.FlowPos, Dst: []int{3}}, // r3 reused as an int
		8: {Op: bytecode.FlowReturn, Args: []int{0, 2}},
	}}
	ty, err := f.Types()
	if err != nil {
		t.Fatal(err)
	}
	want := map[int][]bytecode.FlowType{
		3: {bytecode.FlowTNode},
		4: {bytecode.FlowTNode, bytecode.FlowTNode},
		6: {bytecode.FlowTText, bytecode.FlowTText},
		8: {bytecode.FlowTNode, bytecode.FlowTBool},
	}
	for pc, w := range want {
		if got := ty.Args[pc]; !equalTypes(got, w) {
			t.Errorf("arguments of %d: %v, want %v", pc, got, w)
		}
	}
	for pc, a := range ty.Args {
		if a == nil {
			t.Errorf("no argument types of %d, which a path reaches", pc)
		}
	}
	if got := ty.Dst[3]; !equalTypes(got, []bytecode.FlowType{bytecode.FlowTNode}) {
		t.Errorf("destination of MOVE: %v", got)
	}
	if h := ty.Holds[0]; !h.Has(bytecode.FlowTNull) || !h.Has(bytecode.FlowTNode) || h.Has(bytecode.FlowTInt) {
		t.Errorf("register 0 holds %b", h)
	}
	if h := ty.Holds[3]; !h.Has(bytecode.FlowTText) || !h.Has(bytecode.FlowTInt) {
		t.Errorf("register 3 holds %b", h)
	}
}

func equalTypes(a, b []bytecode.FlowType) bool {
	return len(a) == len(b) && strings.Join(typeNames(a), ",") == strings.Join(typeNames(b), ",")
}

func typeNames(ts []bytecode.FlowType) []string {
	out := make([]string, len(ts))
	for i, t := range ts {
		out[i] = t.String()
	}
	return out
}

// TestFlowTypesRejects checks that Flow.Types rejects a body that reads a register as a type that
// some path does not leave in it, and that ValidateModule rejects a module with such a body.
func TestFlowTypesRejects(t *testing.T) {
	c := func(dst int, v any) bytecode.FlowInstr {
		return bytecode.FlowInstr{Op: bytecode.FlowConst, Dst: []int{dst}, Imm: v}
	}
	pos := bytecode.FlowInstr{Op: bytecode.FlowPos, Dst: []int{0}}
	call := bytecode.FlowInstr{Op: bytecode.FlowCall, Dst: []int{0, 1}, Imm: bytecode.FlowCallOf{}}
	ret := bytecode.FlowInstr{Op: bytecode.FlowReturn, Args: []int{0, 1}}
	for _, tc := range []struct {
		name string
		code []bytecode.FlowInstr
		want string
	}{
		{"an int read as a node", []bytecode.FlowInstr{pos, c(1, true), ret}, "RETURN at 2: register 0 holds int, not node"},
		{"an int read as a bool", []bytecode.FlowInstr{call, pos, {Op: bytecode.FlowJumpFalse, Args: []int{0}}, ret}, "register 0 holds int, not bool"},
		{"the null value read as an int", []bytecode.FlowInstr{
			c(0, nil), {Op: bytecode.FlowSetPos, Args: []int{0}}, call, ret,
		}, "register 0 holds null, not int"},
		{"an int on one path and a node on another", []bytecode.FlowInstr{
			c(1, true), pos, {Op: bytecode.FlowJumpFalse, Args: []int{1}, Target: 4}, call, ret,
		}, "RETURN at 4: register 0 holds "},
		{"a mark read as an expectation mark", []bytecode.FlowInstr{
			{Op: bytecode.FlowMark, Dst: []int{2}}, {Op: bytecode.FlowUnisolate, Dst: []int{0, 3}, Args: []int{2}}, call, ret,
		}, "register 2 holds mark, not expmark"},
		{"a node compared with a string", []bytecode.FlowInstr{
			call, {Op: bytecode.FlowStr, Dst: []int{2}, Imm: 0}, {Op: bytecode.FlowEq, Dst: []int{1}, Args: []int{0, 2}}, ret,
		}, "registers 0 and 2 hold node and text, which do not compare"},
		{"an int compared with a bool", []bytecode.FlowInstr{
			call, {Op: bytecode.FlowPos, Dst: []int{2}}, {Op: bytecode.FlowNe, Dst: []int{1}, Args: []int{2, 1}}, ret,
		}, "registers 2 and 1 hold int and bool, which do not compare"},
		{"marks compared", []bytecode.FlowInstr{
			call, {Op: bytecode.FlowMark, Dst: []int{2}}, {Op: bytecode.FlowEq, Dst: []int{1}, Args: []int{2, 2}}, ret,
		}, "registers 2 and 2 hold mark and mark, which do not compare"},
		{"a node ordered", []bytecode.FlowInstr{
			call, {Op: bytecode.FlowLt, Dst: []int{1}, Args: []int{0, 0}}, ret,
		}, "register 0 holds node, not an int or a rune"},
		{"an unset register moved", []bytecode.FlowInstr{
			call, {Op: bytecode.FlowMove, Dst: []int{0}, Args: []int{3}}, ret,
		}, "register 3 holds unset, not a value"},
	} {
		f := &bytecode.Flow{Regs: 4, Code: tc.code}
		if _, err := f.Types(); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: Types() error %v, want %q", tc.name, err, tc.want)
		}
		m := flowModule()
		m.Flows[0] = f
		if err := bytecode.ValidateModule(m, noFieldTypes); err == nil || !strings.Contains(err.Error(), tc.want) && !strings.Contains(err.Error(), "may be read before") {
			t.Errorf("%s: ValidateModule error %v, want %q", tc.name, err, tc.want)
		}
	}
}

// TestFlowNodeMatchFailureWritesNoNode checks that MATCHCLASSNODE and MATCHLITNODE leave at their
// target only the destinations they write when they do not match (FlowOp.TargetWrites): a body that
// reads the position or the node of the match after the jump of a failed match reads registers that
// no path to there wrote, which Flow.Unassigned and Flow.Types find and ValidateModule rejects. The
// same body that reads them after a match is accepted, and so is a body that reads whether the match
// matched after the jump of a failed match.
func TestFlowNodeMatchFailureWritesNoNode(t *testing.T) {
	classNode := bytecode.FlowInstr{Op: bytecode.FlowMatchClassNode, Dst: []int{0, 1, 2, 3, 4}, Target: 2,
		Imm: bytecode.FlowClassNodeOf{Test: bytecode.FlowClassTestOf{Class: 0, Expect: bytecode.FlowExpectOf{Exp: bytecode.FixedExps + 2}}}}
	litNode := bytecode.FlowInstr{Op: bytecode.FlowMatchLitNode, Dst: []int{3, 5, 1, 4}, Target: 2,
		Imm: bytecode.FlowLitNodeOf{Lit: bytecode.FlowLitOf{Str: 0, Exp: bytecode.FixedExps}, Text: 0}}
	for _, c := range []struct {
		name  string
		match bytecode.FlowInstr
		// unset are the registers that the failure edge leaves unwritten and the body reads there.
		unset []int
	}{{"MATCHCLASSNODE", classNode, []int{3, 4}}, {"MATCHLITNODE", litNode, []int{4}}} {
		for _, onFailure := range []bool{true, false} {
			code := []bytecode.FlowInstr{c.match, {Op: bytecode.FlowReturnFail}, {Op: bytecode.FlowSetPos, Args: []int{3}}, {Op: bytecode.FlowReturnOk, Args: []int{4}}}
			if !onFailure {
				// The match continues at the next instruction, which reads its position and node;
				// the failure returns.
				code = []bytecode.FlowInstr{c.match, {Op: bytecode.FlowSetPos, Args: []int{3}}, {Op: bytecode.FlowReturnOk, Args: []int{4}}}
				code[0].Target = 3
				code = append(code, bytecode.FlowInstr{Op: bytecode.FlowReturnFail})
			}
			f := &bytecode.Flow{Regs: 6, Code: code}
			m := flowModule()
			m.Flows[0] = f
			err := bytecode.ValidateModule(m, noFieldTypes)
			if !onFailure {
				if got := f.Unassigned(); len(got) != 0 {
					t.Errorf("%s read after a match: Unassigned() = %v, want none", c.name, got)
				}
				if err != nil {
					t.Errorf("%s read after a match: ValidateModule: %v", c.name, err)
				}
				continue
			}
			if got := f.Unassigned(); !slices.Equal(got, c.unset) {
				t.Errorf("%s read after a failure: Unassigned() = %v, want %v", c.name, got, c.unset)
			}
			if _, err := f.Types(); err == nil || !strings.Contains(err.Error(), "holds unset") {
				t.Errorf("%s read after a failure: Types() error %v, want a read of an unset register", c.name, err)
			}
			if err == nil {
				t.Errorf("%s read after a failure: ValidateModule accepted the body", c.name)
			}
		}
		// The failure edge writes the first destinations, the last of them whether the match
		// matched: a body that reads it after the jump of a failed match is accepted.
		code := []bytecode.FlowInstr{c.match, {Op: bytecode.FlowReturnFail},
			{Op: bytecode.FlowJumpTrue, Args: []int{c.match.Dst[2]}, Target: 3}, {Op: bytecode.FlowReturnFail}}
		f := &bytecode.Flow{Regs: 6, Code: code}
		m := flowModule()
		m.Flows[0] = f
		if got := f.Unassigned(); len(got) != 0 {
			t.Errorf("%s matched flag read after a failure: Unassigned() = %v, want none", c.name, got)
		}
		if _, err := f.Types(); err != nil {
			t.Errorf("%s matched flag read after a failure: Types(): %v", c.name, err)
		}
		if err := bytecode.ValidateModule(m, noFieldTypes); err != nil {
			t.Errorf("%s matched flag read after a failure: ValidateModule: %v", c.name, err)
		}
	}
}

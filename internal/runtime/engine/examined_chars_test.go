package engine

import (
	"testing"

	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/pkg/runtime/input"
)

// TestExaminedCharacterComparisons checks the exact examined end of the call of atom at 0 in each case
// of codegentest.ExaminedChars, as the closure backend reports it.
func TestExaminedCharacterComparisons(t *testing.T) {
	t.Parallel()
	for _, tc := range codegentest.ExaminedChars() {
		t.Run(tc.Name, func(t *testing.T) {
			prog := mustCompile(t, tc.Src())
			unit := input.CodePoints
			if tc.Bytes {
				unit = input.Bytes
			}
			examined, matched, found := 0, false, false
			_, _ = prog.ParseWith("main", tc.Input, ParseOptions{
				Backend: Closure,
				Unit:    unit,
				Trace: func(e TraceEvent) {
					if e.Kind == TraceExit && e.Rule == "atom" && e.Pos == 0 {
						examined, matched, found = e.Examined, e.Matched, true
					}
				},
			})
			if !found {
				t.Fatal("no exit of atom at 0")
			}
			if matched != tc.Matched || examined != tc.Examined {
				t.Errorf("atom@0: matched %v, examined %d; want matched %v, examined %d", matched, examined, tc.Matched, tc.Examined)
			}
		})
	}
}

// TestFlowBodyExaminedCharacterComparisons checks that the Flow bodies of the bytecode VM report the
// examined ends of TestExaminedCharacterComparisons: the guard of a literal (GUARDLIT) compares the
// literal's first character byte by byte, and `$` (ATANCHOR) reads the slot at its position alone.
func TestFlowBodyExaminedCharacterComparisons(t *testing.T) {
	t.Parallel()
	for _, tc := range codegentest.ExaminedChars() {
		t.Run(tc.Name, func(t *testing.T) {
			_, flows, _ := flowProgramsOf(t, tc.Src(), func(string) bool { return true }, nil)
			m, err := flows.src.Module()
			if err != nil {
				t.Fatal(err)
			}
			atom := -1
			for i, r := range m.Rules {
				if m.Strings[r.Name] == "atom" {
					atom = i
				}
			}
			if m.Flows[atom] == nil {
				t.Fatalf("atom has no Flow body:\n%s", m.Disassemble())
			}
			unit := input.CodePoints
			if tc.Bytes {
				unit = input.Bytes
			}
			for _, b := range []Backend{Bytecode, BytecodeIterative} {
				examined, matched, found := 0, false, false
				_, _ = flows.ParseWith("main", tc.Input, ParseOptions{
					Backend: b,
					Unit:    unit,
					Trace: func(e TraceEvent) {
						if e.Kind == TraceExit && e.Rule == "atom" && e.Pos == 0 {
							examined, matched, found = e.Examined, e.Matched, true
						}
					},
				})
				if !found {
					t.Fatalf("%s: no exit of atom at 0", b)
				}
				if matched != tc.Matched || examined != tc.Examined {
					t.Errorf("%s: atom@0: matched %v, examined %d; want matched %v, examined %d", b, matched, examined, tc.Matched, tc.Examined)
				}
			}
		})
	}
}

// TestExaminedTruncatedLeadBeforeASCII pins the examined end of a literal that meets an invalid lead
// before an ASCII byte. In code points each invalid byte is one character (documents.md, Slots), so
// E2 is slot 0 and the literal rejects it: the examined end is 1. In Bytes, E2 matches the first byte
// of "≤" and 82 differs from 89, so the examined end is 2.
func TestExaminedTruncatedLeadBeforeASCII(t *testing.T) {
	t.Parallel()
	prog := mustCompile(t, "rule main = atom\nrule atom = \"≤\"")
	for _, b := range []Backend{Closure, Bytecode, BytecodeIterative} {
		examined, matched, found := 0, false, false
		_, _ = prog.ParseWith("main", "\xe2\x82A", ParseOptions{
			Backend: b,
			Unit:    input.CodePoints,
			Trace: func(e TraceEvent) {
				if e.Kind == TraceExit && e.Rule == "atom" && e.Pos == 0 {
					examined, matched, found = e.Examined, e.Matched, true
				}
			},
		})
		if !found {
			t.Fatalf("%v: no exit of atom at 0", b)
		}
		if matched || examined != 1 {
			t.Errorf("%v: atom@0: matched %v, examined %d; want matched false, examined 1", b, matched, examined)
		}
	}
}

// TestExaminedTruncatedLeadBeforeASCIIBytes is the Bytes twin of TestExaminedTruncatedLeadBeforeASCII:
// the literal examines the bytes E2 and 82 before it differs at 82.
func TestExaminedTruncatedLeadBeforeASCIIBytes(t *testing.T) {
	t.Parallel()
	prog := mustCompile(t, "rule main = atom\nrule atom = \"≤\"")
	for _, b := range []Backend{Closure, Bytecode, BytecodeIterative} {
		examined, matched, found := 0, false, false
		_, _ = prog.ParseWith("main", "\xe2\x82A", ParseOptions{
			Backend: b,
			Unit:    input.Bytes,
			Trace: func(e TraceEvent) {
				if e.Kind == TraceExit && e.Rule == "atom" && e.Pos == 0 {
					examined, matched, found = e.Examined, e.Matched, true
				}
			},
		})
		if !found {
			t.Fatalf("%v: no exit of atom at 0", b)
		}
		if matched || examined != 2 {
			t.Errorf("%v: atom@0: matched %v, examined %d; want matched false, examined 2", b, matched, examined)
		}
	}
}

package engine

import (
	"fmt"
	"io"
	"slices"
	"testing"
	"unsafe"

	"syntaxir.dev/sxir/internal/runtime/state"
	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/pkg/runtime"
	"syntaxir.dev/sxir/pkg/runtime/input"
	"syntaxir.dev/sxir/pkg/runtime/value"
	valueimpl "syntaxir.dev/sxir/pkg/runtime/value/impl"
)

// streamPruneWindow is the number of units that a stream commits between two drops of its memo
// entries, slots and records (Streaming, Memory).
const streamPruneWindow = 1024

// streamCommitState is what a stream holds after a commit: the commit point, the floor of its memo
// (the commit point at which it last dropped its memo entries, slots and records, or 0), the
// memory count, and the number of entries of the memo table that its chunks do not hold
// (unchargedEntries).
type streamCommitState struct {
	commit, floor int
	mem           uint64
	uncharged     int
}

// unchargedEntries returns the number of the entries that the memo table t holds, at its positions
// or retired for reuse, that are not in its chunks, which the memory count charges
// (MemoTable.ChargedBytes): such an entry is held but not counted.
func unchargedEntries(t *state.MemoTable) int {
	in := func(e *state.MemoEntry) bool {
		a := uintptr(unsafe.Pointer(e))
		for _, c := range t.Chunks {
			if len(c) > 0 && a >= uintptr(unsafe.Pointer(&c[0])) && a < uintptr(unsafe.Pointer(&c[0]))+uintptr(len(c))*unsafe.Sizeof(c[0]) {
				return true
			}
		}
		return false
	}
	n := 0
	for _, head := range t.Slots {
		for e := head; e != nil; e = e.Next {
			if !in(e) {
				n++
			}
		}
	}
	for e := t.Free; e != nil; e = e.Next {
		if !in(e) {
			n++
		}
	}
	return n
}

// streamCommitStates runs the stream parse of ParseStreamWith with the options o under a memory
// limit that it does not reach, and returns the state at each delivery, after the commit before
// the element, and the state after the parse, after the commit of the last element.
func streamCommitStates(t *testing.T, prog *Program, r io.Reader, o ParseOptions) (states []streamCommitState, err error) {
	t.Helper()
	o.Limits.Memory = runtime.Unlimited - 1
	active, rule, control, err := prog.admitParse("main", o, optionsFamily(o), true, chunkSource())
	if err != nil {
		t.Fatal(err)
	}
	p := state.NewControlledStreamParser(&active.sharedProgram, r, o.Unit, control)
	p.SetTuning(o.Tune)
	if o.MissingTokens > 0 && active.HasMissing {
		p.StartMissing(o.MissingTokens)
	}
	control.AttachMemory(p)
	p.MaxDepth, _ = state.DepthLimit(o, o.Backend)
	p.StreamID = rule.ID
	p.DiagnosticTail.Limit = o.DiagnosticLimit
	observe := func() {
		states = append(states, streamCommitState{p.TextFloor, p.Memo.Base, control.MemoryUsed(), unchargedEntries(p.Memo)})
	}
	p.Emit = func(*valueimpl.Node) error {
		observe()
		return nil
	}
	p.Descs = active.descs(o.Backend, optionsFamily(o))
	defer func() {
		if x := recover(); x != nil {
			recoverParse(x, active.backend(o.Backend), &err)
		}
	}()
	p.SeedVars()
	_, ok := p.Call(rule, 0)
	observe()
	if !ok || !p.AtEOF() {
		return states, p.SyntaxError()
	}
	if len(p.Recovered) > 0 {
		return states, value.SyntaxErrors(p.RecoveredErrors())
	}
	return states, nil
}

// TestStreamMemoryWindow checks the window of the memory theorem of the streaming proof on the
// memory count of the engine's streams, on every backend and position unit. After each commit, the
// floor of the memo is a commit point fewer than streamPruneWindow units before the commit point, and
// it moved there from at least that many units back (streamWindowProblem). The count follows the
// window: the largest count at the commits of a stream of a repeated line rises by at most
// StreamCountSlack for a stream four times as long, apart from the recovered errors, which a stream
// without a diagnostic limit retains. Each case whose sites keep records (skip-run, run or scan
// sites) counts otherwise without them (Tuning.SkipOff), so the records it checks are held: more with
// a record than without, or less where a scan record stands for memo entries of its rule. At the
// end, every entry that the memo table holds is one that its count charges (unchargedEntries). The
// generators' tests check the window on generated streams (StreamWindowCases).
func TestStreamMemoryWindow(t *testing.T) {
	if !state.BudgetControlsEnabled {
		t.Skip("the memory count is unavailable in the reference build")
	}
	t.Parallel()
	cases := []struct {
		name, src, line string
		// lines is the number of lines of the shorter stream, per the number of elements of a line,
		// and limit the diagnostic limit, 0 for none.
		lines, per, limit int
		// grows says that the count grows with the length of the stream, and records that sites of
		// the grammar keep records (the skip expressions of the recoveries are skip-run sites).
		grows, records bool
		// missing is the missing-token limit, 0 for none.
		missing int
	}{
		{"memo", memoizedStream, "abc,abc\n", 8192, 1, 0, false, false, 0},
		{"left recursion", leftRecursiveStream, "abc,abc\n", 8192, 1, 0, false, false, 0},
		// The lookahead of an element calls num at the start of the next one, past the commit point.
		{"past end", `rule main = item* #stream !.
rule item = n:num ";" &(num ";")?
rule num = d:[0-9]+ {text($d) != ""}
`, "12;", 8192, 1, 0, false, false, 0},
		{"recover limited", `rule main = stmt* #stream !.
rule stmt = ([a-z]+ "=" [0-9]+ ";") #recover(skip=[^;]* ";")
`, "a=1;b;", 8192, 2, 2, false, true, 0},
		{"recover", `rule main = stmt* #stream !.
rule stmt = ([a-z]+ "=" [0-9]+ ";") #recover(skip=[^;]* ";")
`, "a=1;b;", 8192, 2, 0, true, true, 0},
		// The skip expression of the recovery is a skip-run site whose records keep expectations.
		{"skip records limited", `rule main = item* #stream !.
rule item = x / .
rule x = ("b" #recover(skip=(word / [a-z ])*)) "c"
rule word = [a-z]+ !"="
`, "bab abc cxbaa a!c", 512, 16, 2, false, true, 0},
		// list is a run site, which the second alternative walks again from the second word on.
		{"run sites", `rule main = item* #stream !.
rule item = list "x" ";" / word "," list "y" ";"
rule list = (word ",")*
rule word = [a-z]+
`, "ab,cd,ef,gh,ij,kl,mn,op,qr,st,uv,wx,ab,cd,ef,gh,ij,kl,mn,op,qr,st,uv,wx,y;", 512, 1, 0, false, true, 0},
		// ws is a scan site: the second alternative walks the spaces again.
		{"scan sites", `rule main = item* #stream !.
rule item = ws "a" ws ";" / ws "b" ws ";"
rule ws = [ ]*
`, "                                        b;", 2048, 1, 0, false, true, 0},
		// Each line inserts a semicolon, which the path of insertions records until a commit drops it;
		// the diagnostic limit drops the errors of the insertions.
		{"missing", `rule main = item* #stream !.
rule item = [a-z]+ ";" #missing [ \n]*
`, "ab cd;\n", 4096, 2, 2, false, false, 1 << 20},
		// Each step of the growth of e inserts a semicolon, which the seed that the step adopts keeps
		// until the next step replaces it or the growth ends.
		{"missing left recursion", `rule main = line* #stream !.
rule line = e [\n]*
rule e = e "+" [a-z] ";" #missing / [a-z]
`, "a+b+c\n", 4096, 1, 2, false, false, 1 << 20},
		// The seed of the growth of e inserts a semicolon, which every later seed of the growth keeps.
		{"missing seed", `rule main = line* #stream !.
rule line = e [\n]*
rule e = e "+" [a-z] / [a-z] ";" #missing
`, "a+b+c\n", 4096, 1, 2, false, false, 1 << 20},
		// e and f are the leaders of one cycle, so the growth of each at the start of a line runs in
		// the context of the other's: the tables of the contexts keep the steps, with the errors they
		// recovered, and drop them with the growths.
		{"two leaders", `rule main = line* #stream !.
rule line = e [\n]*
rule e = e "+" [n] / f
rule f = f "*" [n] / e "-" [n] / ([n] ";") #recover(skip=[n]?)
`, "n\n", 4096, 1, 2, false, false, 0},
		// The same cycle with the recovery before the alternative that calls e: the result of f at the
		// start of a line reads no seed, so the memo table stores the result that its growth in the
		// context of e's made.
		{"two leaders stored", `rule main = line* #stream !.
rule line = e [\n]*
rule e = e "+" [n] / f
rule f = f "*" [n] / ([n] ";") #recover(skip=[n]?) / e "-" [n]
`, "n\n", 4096, 1, 2, false, false, 0},
		// The same cycle with a missing semicolon in the seed of f: the seeds of the growths of both
		// leaders keep the insertion until the growths replace or drop them.
		{"missing two leaders", `rule main = line* #stream !.
rule line = e [\n]*
rule e = e "+" [n] / f
rule f = f "*" [n] / e "-" [n] / [n] ";" #missing
`, "n\n", 4096, 1, 2, false, false, 1 << 20},
		// Each line stores a result of x that the lookahead in the growth of e evaluated, under the key
		// of the result evaluated outside the lookahead before it, which the store keeps.
		{"kept store", `rule main = line* #stream !.
rule line = x "!" "\n" / e "\n"
rule x = [n] ";" / e "z"
rule e = e "+" [n] / &x x
`, "n;\n", 4096, 1, 0, false, false, 0},
	}
	for _, c := range cases {
		prog := mustCompile(t, c.src)
		for _, b := range []Backend{Closure, Bytecode, BytecodeIterative} {
			for _, unit := range []input.PositionUnit{input.CodePoints, input.Bytes} {
				t.Run(fmt.Sprintf("%s/%s/%s", c.name, b, unit), func(t *testing.T) {
					t.Parallel()
					most := func(n int, tune state.Tuning) uint64 {
						o := ParseOptions{Backend: b, Unit: unit, DiagnosticLimit: c.limit, DiagnosticLimitSet: c.limit > 0, Tune: tune, MissingTokens: c.missing}
						states, err := streamCommitStates(t, prog, &lineReader{line: c.line, n: n}, o)
						if _, ok := err.(value.SyntaxErrors); err != nil && !ok || len(states) != n*c.per+1 {
							t.Fatalf("%d lines: %d commits, error %v", n, len(states), err)
						}
						if problem := streamWindowProblem(states); problem != "" {
							t.Fatalf("%d lines: %s", n, problem)
						}
						if s := states[len(states)-1]; s.uncharged != 0 {
							t.Fatalf("%d lines: the memo table holds %d entries that it does not count", n, s.uncharged)
						}
						var m uint64
						for _, s := range states {
							m = max(m, s.mem)
						}
						return m
					}
					short, long := most(c.lines, state.Tuning{}), most(4*c.lines, state.Tuning{})
					if c.grows != (long > short+codegentest.StreamCountSlack) || long < short {
						t.Errorf("the largest count is %d bytes for %d lines and %d for %d", short, c.lines, long, 4*c.lines)
					}
					if off := most(c.lines, state.Tuning{SkipOff: true}); c.records != (off != short) {
						t.Errorf("the largest count is %d bytes with records and %d without", short, off)
					}
				})
			}
		}
	}
}

// streamWindowProblem returns how the states after the commits of a stream break the window of its
// memo, or "": the floor is a commit point at most the commit point and fewer than streamPruneWindow
// units before it, and it moves only to a commit point at least that many units past it.
func streamWindowProblem(states []streamCommitState) string {
	floor, commits := 0, []int{0}
	for _, s := range states {
		commits = append(commits, s.commit)
		switch {
		case !slices.Contains(commits, s.floor) || s.floor > s.commit:
			return fmt.Sprintf("after the commit at %d, the floor %d is not a commit point so far", s.commit, s.floor)
		case s.commit-s.floor >= streamPruneWindow:
			return fmt.Sprintf("after the commit at %d, the floor %d is a window or more back", s.commit, s.floor)
		case s.floor < floor || s.floor > floor && s.floor-floor < streamPruneWindow:
			return fmt.Sprintf("after the commit at %d, the floor moved from %d to %d", s.commit, floor, s.floor)
		}
		floor = s.floor
	}
	return ""
}

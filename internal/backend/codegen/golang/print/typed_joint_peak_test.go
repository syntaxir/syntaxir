package print_test

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/backend/codegen/golang/typedlower"
	"syntaxir.dev/sxir/internal/testing/childexec"
	"syntaxir.dev/sxir/internal/testing/codegentest"
)

// heldLists is a grammar whose lists have elements of three struct types, so that typed-lowering gathers them on
// three stacks. An input is a line of lists in brackets, each made into its struct before the next begins, or, after
// "!", three lists of one struct, whose elements all wait for the action at its end. After "?" it is a list of string
// nodes, which ends in "." or belongs to a rule that fails there, so that another reads the input without a list. After
// "(" it is nested rules that each make a list of one element, or, without the last ")", rules that fail after theirs.
// After "<" each of these also has a repetition, whose elements are another list of the same type.
const heldLists = `type W = node[string]
type A = { V W }
type B = { V W }
type C = { V W }
type P = { As []A }
type Q = { Bs []B }
type R = { Cs []C }
type All = { As []A; Bs []B; Cs []C }
type Out = { P P; Q Q; R R }
type Names = { Ws []W }
type Text = { V W }
type Nest = { As []A; In *Nest }
type Both = { As []A; Rs []A; In *Both }
type Top ~ Out | All | Names | Text | Nest | Both
@start
rule main Top = v:top $$ => $v
rule top Top = out / all / names / text / nest / both / open
rule out Out = p:pa q:pb r:pc => Out{P: $p, Q: $q, R: $r}
rule pa P = "[" as:a* "]" => P{As: $as.Value}
rule pb Q = "[" bs:b* "]" => Q{Bs: $bs.Value}
rule pc R = "[" cs:c* "]" => R{Cs: $cs.Value}
rule all All = "!" as:a* "," bs:b* "," cs:c* => All{As: $as.Value, Bs: $bs.Value, Cs: $cs.Value}
rule names Names = "?" ws:word* "." => Names{Ws: $ws.Value}
rule text Text = "?" t:letters => Text{V: $t}
rule letters W = ([a-z]*) #atomic
rule nest Nest = "(" v:a n:nest? ")" => Nest{As: list($v), In: $n}
rule both Both = "<" v:a n:both? rs:(r:a)* ">" => Both{As: list($v), Rs: map($rs, (x) => x.$r), In: $n}
rule open Text = ("(" / "<") t:marks => Text{V: $t}
rule marks W = ([a-z(<]*) #atomic
rule a A = w:word => A{V: $w}
rule b B = w:word => B{V: $w}
rule c C = w:word => C{V: $w}
rule word W = ([a-z]) #atomic`

// joinList is a grammar whose list has elements of a join, which take 16 bytes on the stack of the runtime and on
// the typed stack alike.
const joinList = `type W = node[string]
type A = { V W }
type D = { V W }
type J ~ A | D
type Out = { Js []J }
@start
rule main Out = js:j* $$ => Out{Js: $js.Value}
rule j J = a / d
rule a A = w:word => A{V: $w}
rule d D = w:digit => D{V: $w}
rule word W = ([a-z]) #atomic
rule digit W = ([0-9]) #atomic`

// heldBytesMethod matches the method that gives the memory count what the typed stacks of a parser hold.
var heldBytesMethod = regexp.MustCompile(`(func \(a \*tslabs\) HeldBytes\(\) uint64 \{\s*return )[^\n]*?(\s*\}\n)`)

// TestTypedStacksCountTogether checks that the memory count of a generated parser holds the stacks of typed-lowering
// at the most bytes that they have held at one moment. The least Memory of a parse, less that of the same parser
// whose storage reports no stacks, is what the count holds for them:
//
//   - lists of n, m and k elements that are made one after another: the longest, at the 8 bytes of a pointer to a
//     struct for each element;
//   - three lists that wait for one action: all n+m+k elements;
//   - a list of n string nodes, whose rule makes it or fails after them: all, at the 16 bytes of two offsets and a
//     cell;
//   - n nested rules that each make a list of one struct: one element, since each waits in a register until its action,
//     and none if the rules fail before their actions, also beside a repetition that makes another list of the type.
//
// The stop of a parse at a limit is compared with the setting off, on a list whose elements have one size on both.
// The count of the library is reduced to these stacks there, so that nothing else moves a stop.
func TestTypedStacksCountTogether(t *testing.T) {
	t.Parallel()
	codegentest.NeedsBudgetControls(t)
	if testing.Short() {
		t.Skip("builds generated code")
	}
	for _, failure := range heldFailures(t, func(_, src string) string { return src }) {
		t.Error(failure)
	}
}

// heldFailures runs heldListsTest and heldStopTest with a copy of the library that patch has changed, and returns the
// output of each that fails.
func heldFailures(t *testing.T, patch func(name, src string) string) (failures []string) {
	t.Helper()
	generate := func(src, pkg string, on int) []byte {
		t.Helper()
		g, err := parseTest(src)
		if err != nil {
			t.Fatal(err)
		}
		code, err := codegentest.GenerateCode(t, g, common.GenOptions{Package: pkg, Types: true, Opt: map[string]int{typedlower.TypedLowering: on}})
		if err != nil {
			t.Fatal(err)
		}
		return code
	}
	run := func(lib, test string, files map[string][]byte) {
		t.Helper()
		dir := t.TempDir()
		files["go.mod"], files["held_test.go"] = []byte(codegentest.GoModAt("held", lib)), []byte(test)
		for name, text := range files {
			path := filepath.Join(dir, filepath.FromSlash(name))
			if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, text, 0o644); err != nil {
				t.Fatal(err)
			}
		}
		cmd := childexec.Command("go", "test", "-count=1", ".")
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), codegentest.GoFlagsEnv, "GOTOOLCHAIN=local")
		if out, err := cmd.CombinedOutput(); err != nil {
			failures = append(failures, fmt.Sprintf("%v\n%s", err, out))
		}
	}

	code := generate(heldLists, "held", 1)
	if n := len(regexp.MustCompile(`Stack\.CutHeld\(p, `).FindAll(code, -1)); n == 0 || !heldBytesMethod.Match(code) {
		t.Fatalf("%d cuts of a stack record what is held", n)
	}
	silent := heldBytesMethod.ReplaceAll(bytes.Replace(code, []byte("package held\n"), []byte("package silent\n"), 1), []byte("${1}0$2"))
	run(codegentest.LibCopyWith(t, patch, nil), heldListsTest, map[string][]byte{"held/parser.go": code, "silent/parser.go": silent})

	applied := false
	lib := codegentest.LibCopyWith(t, func(name, src string) string {
		src = patch(name, src)
		if name != "budget_memory.go" {
			return src
		}
		const check = "\tif used := c.memoryUsed(); used > c.limits.Memory {\n"
		if strings.Count(src, check) != 1 {
			t.Fatal("budget_memory.go has no single check of the count")
		}
		applied = true
		return strings.Replace(src, check, "\tused := c.heldForTest()\n\tif used > c.limits.Memory {\n", 1)
	}, map[string]string{"zz_held.go": `package libgo

// HeldChecks are the position and the count of each check of the memory limit.
var HeldChecks [][2]int

// heldForTest returns and records what the count holds for the stacks that hold elements: the count of the parser less
// that of the parser without them. A check before the parse begins has no parser, and holds nothing.
func (c *BudgetControl) heldForTest() uint64 {
	if c.memT == nil {
		return 0
	}
	rest := *c.memT
	rest.holder, rest.KidStack, rest.tpeaks.kids = nil, nil, 0
	used := c.memT.heldBytes() - rest.heldBytes()
	HeldChecks = append(HeldChecks, [2]int{c.memT.Pos, int(used)})
	return used
}
`})
	if !applied {
		t.Fatal("the library has no file budget_memory.go")
	}
	run(lib, heldStopTest, map[string][]byte{"off/parser.go": generate(joinList, "off", 0), "on/parser.go": generate(joinList, "on", 1)})
	return failures
}

const heldListsTest = `package held_test

import (
	"strings"
	"testing"

	"held/held"
	"held/silent"
	sxirruntime "syntaxir.dev/sxir/pkg/runtime"
)

// least returns the least Memory limit in which a parse of in succeeds.
func least(t *testing.T, parse func(string, ...sxirruntime.ParseOption) error, in string) uint64 {
	lo, hi := uint64(0), uint64(1)<<40
	for hi-lo > 1 {
		mid := lo + (hi-lo)/2
		if parse(in, sxirruntime.WithLimits(sxirruntime.Limits{Compute: sxirruntime.Unlimited, Memory: mid})) == nil {
			hi = mid
		} else {
			lo = mid
		}
	}
	if hi == 1<<40 {
		t.Fatalf("%q does not parse", in)
	}
	return hi
}

func TestHeld(t *testing.T) {
	x := func(n int) string { return strings.Repeat("a", n) }
	for _, l := range [][3]int{{1, 1, 1}, {300, 0, 0}, {300, 300, 300}, {500, 20, 700}, {900, 400, 30}, {10, 2000, 10}} {
		for _, c := range []struct {
			in   string
			held int
		}{
			{"[" + x(l[0]) + "][" + x(l[1]) + "][" + x(l[2]) + "]", 8 * max(l[0], l[1], l[2])},
			{"!" + x(l[0]) + "," + x(l[1]) + "," + x(l[2]), 8 * (l[0] + l[1] + l[2])},
			{"?" + x(l[0]) + ".", 16 * l[0]},
			{"?" + x(l[0]), 16 * l[0]},
			{strings.Repeat("(a", max(l[0], 1)) + strings.Repeat(")", max(l[0], 1)), 8},
			{strings.Repeat("(a", max(l[0], 1)), 0},
			{strings.Repeat("<a", max(l[0], 1)) + strings.Repeat(">", max(l[0], 1)), 8},
			{strings.Repeat("<a", max(l[0], 1)), 0},
		} {
			with := least(t, func(s string, o ...sxirruntime.ParseOption) error { _, err := held.ParseValue(s, o...); return err }, c.in)
			without := least(t, func(s string, o ...sxirruntime.ParseOption) error { _, err := silent.ParseValue(s, o...); return err }, c.in)
			if want := uint64(c.held); with-without != want {
				t.Errorf("lists of %v, input %.1q: the count holds %d bytes for the stacks, want %d", l, c.in, with-without, want)
			}
		}
	}
}
`

const heldStopTest = `package held_test

import (
	"slices"
	"strings"
	"testing"

	"held/off"
	"held/on"
	sxirruntime "syntaxir.dev/sxir/pkg/runtime"
	lib "syntaxir.dev/sxir/pkg/runtime/libgo"
)

func TestStops(t *testing.T) {
	const n = 20000
	in := strings.Repeat("a1", n/2)
	stops := func(parse func(string, ...sxirruntime.ParseOption) error, limit uint64) ([][2]int, error) {
		lib.HeldChecks = nil
		err := parse(in, sxirruntime.WithLimits(sxirruntime.Limits{Compute: sxirruntime.Unlimited, Memory: limit}))
		return slices.Clone(lib.HeldChecks), err
	}
	parseOff := func(s string, o ...sxirruntime.ParseOption) error { _, err := off.ParseValue(s, o...); return err }
	parseOn := func(s string, o ...sxirruntime.ParseOption) error { _, err := on.ParseValue(s, o...); return err }
	for _, limit := range []uint64{16, 1000, 16 * n / 2, 16*n - 1, 16 * n} {
		a, errA := stops(parseOff, limit)
		b, errB := stops(parseOn, limit)
		if (errA == nil) != (errB == nil) || (errB == nil) != (limit == 16*n) {
			t.Fatalf("limit %d: %v with the setting off, %v with it on", limit, errA, errB)
		}
		if len(a) == 0 || !slices.Equal(a, b) {
			t.Fatalf("limit %d: the checks differ: %d with the setting off, the last %v, and %d with it on, the last %v", limit, len(a), a[max(len(a)-1, 0):], len(b), b[max(len(b)-1, 0):])
		}
	}
}
`

// memoryBytesMethod matches the method that gives the memory count the chunks of a parser.
var memoryBytesMethod = regexp.MustCompile(`func \(a \*tslabs\) MemoryBytes\(\) uint64 \{\s*return ([^\n]*)`)

// TestTypedStacksWithoutLimits checks that a parser without budget controls, which counts no memory, cuts its stacks
// without a record and has no method for the count, and that the count of a parser with them holds the stacks once: in
// HeldBytes, and not among the chunks as well.
func TestTypedStacksWithoutLimits(t *testing.T) {
	t.Parallel()
	g, err := parseTest(heldLists)
	if err != nil {
		t.Fatal(err)
	}
	for _, limits := range []bool{false, true} {
		t.Run(fmt.Sprintf("limits=%v", limits), func(t *testing.T) {
			if limits {
				codegentest.NeedsBudgetControls(t)
			} else {
				codegentest.PinOrdinary(t)
			}
			code, err := codegentest.GenerateCode(t, g, common.GenOptions{Package: "p", Types: true, Opt: map[string]int{typedlower.TypedLowering: 1}})
			if err != nil {
				t.Fatal(err)
			}
			for text, want := range map[string]bool{"Stack.CutHeld(p, ": limits, "Stack.Cut(": !limits, ") HeldBytes() uint64": limits, "Stack.MemoryBytes()": limits} {
				if got := bytes.Contains(code, []byte(text)); got != want {
					t.Errorf("the parser contains %q: %v", text, got)
				}
			}
			if m := memoryBytesMethod.FindSubmatch(code); m == nil || bytes.Contains(m[1], []byte("Stack.")) {
				t.Errorf("the method MemoryBytes is missing or counts stacks: %s", m)
			}
		})
	}
}

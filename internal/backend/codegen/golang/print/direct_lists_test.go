package print_test

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/driver/entry"
	"syntaxir.dev/sxir/internal/frontend/check"
	"syntaxir.dev/sxir/internal/middleend/corepass"
	"syntaxir.dev/sxir/internal/pass"
	"syntaxir.dev/sxir/internal/runtime/engine"
	"syntaxir.dev/sxir/internal/testing/childexec"
	"syntaxir.dev/sxir/internal/testing/codegentest"
	sxirinput "syntaxir.dev/sxir/pkg/runtime/input"
	"syntaxir.dev/sxir/pkg/runtime/value"
)

// directLists are the options that hold lists on the working stack.
func directLists() common.GenOptions {
	return common.GenOptions{Opt: map[string]int{"direct-lists": 1}}
}

// TestDirectLists compares generated Go parsers that hold lists on the working stack with the engine:
// results, errors and units, on the grammars that have such lists (codegentest.HeldListCases) and those of
// the frames that stay live across calls. On the grammars whose actions take lists as they are
// (codegentest.SameListCases) it compares them with the VM built with the same setting, since an action
// that takes one list twice gives one node where a copy gives two; opttest compares that VM with the
// default build.
func TestDirectLists(t *testing.T) {
	t.Parallel()
	codegentest.NeedsBudgetControls(t)
	cases := slices.Concat(codegentest.HeldListCases(), codegentest.FrameLiveCases())
	for _, m := range codegentest.GeneratedParsersUnitsMismatches(t, "go", cases, directLists(), nil) {
		t.Error(m)
	}
	for _, m := range codegentest.GeneratedParsersUnitsMismatchesWithReference(t, "go", codegentest.SameListCases(), directLists(), directListsVM) {
		t.Error(m)
	}
}

// directListsVM compiles src for the bytecode VM with direct-lists on, as enginetest.Reference does for
// the default build.
func directListsVM(t *testing.T, src string, opts check.Options) codegentest.ReferenceParse {
	t.Helper()
	g, err := parseTest(src)
	if err != nil {
		t.Fatal(err)
	}
	on, err := pass.Settings{}.With(corepass.PassDirectLists, 1)
	if err != nil {
		t.Fatal(err)
	}
	prog, err := entry.Compile(g, entry.Options{Compile: opts, Settings: on})
	if err != nil {
		t.Fatal(err)
	}
	return func(in string, bytes, recognize bool, missing int, units *uint64) (value.Node, error) {
		unit := sxirinput.CodePoints
		if bytes {
			unit = sxirinput.Bytes
		}
		return prog.ParseWith("main", in, engine.ParseOptions{Backend: engine.Bytecode, Unit: unit, Recognize: recognize, Expectations: true, MissingTokens: missing, ComputeReport: units})
	}
}

// takenTwiceMain parses with the Node parser and with the typed parser of codegentest.ListTakenTwice. It
// prints whether both places of the list hold one node, and whether the typed lists are equal and remain so
// for a caller that appends to the first and writes to what it gets.
const takenTwiceMain = `package main

import (
	"fmt"
	"reflect"

	"codegentest/g"
)

func main() {
	for _, in := range []string{"", "a", "abc"} {
		n, err := g.Parse(in)
		if err != nil {
			panic(err)
		}
		v, err := g.ParseValue(in)
		if err != nil {
			panic(err)
		}
		p := reflect.ValueOf(v)
		for p.Kind() != reflect.Struct {
			p = p.Elem()
		}
		l, r := p.FieldByName("Left"), p.FieldByName("Right")
		equal := l.Len() == len(in) && reflect.DeepEqual(l.Interface(), r.Interface())
		more := reflect.Append(l, reflect.Zero(l.Type().Elem()))
		more.Index(0).Set(reflect.Zero(l.Type().Elem()))
		apart := r.Cap() == r.Len() && l.Cap() == l.Len()
		for i := range r.Len() {
			apart = apart && !r.Index(i).IsZero() && !l.Index(i).IsZero()
		}
		fmt.Println(n.Field("Left") == n.Field("Right"), n.Field("Left").Len(), equal, apart)
	}
}
`

// TestDirectListsTakenTwice is the engines' TestDirectListsTakenTwice (opttest) for the generated Go parser:
// its Node parser gives one node in both places with the setting on. The typed parser gives equal lists, and
// neither shows what a caller appends to the other.
func TestDirectListsTakenTwice(t *testing.T) {
	t.Parallel()
	codegentest.PinOrdinary(t)
	if testing.Short() {
		t.Skip("builds a generated parser")
	}
	for _, c := range []struct {
		name string
		opts common.GenOptions
		want string
	}{
		{"on", directLists(), "false 0 true true\ntrue 1 true true\ntrue 3 true true\n"},
		{"off", common.GenOptions{}, "false 0 true true\nfalse 1 true true\nfalse 3 true true\n"},
	} {
		g, err := parseTest(codegentest.ListTakenTwice)
		if err != nil {
			t.Fatal(err)
		}
		c.opts.Package, c.opts.Start, c.opts.Types = "g", "main", true
		code, err := codegentest.GenerateCode(t, g, c.opts)
		if err != nil {
			t.Fatal(err)
		}
		dir := t.TempDir()
		if err := os.Mkdir(filepath.Join(dir, "g"), 0o755); err != nil {
			t.Fatal(err)
		}
		for name, data := range map[string]string{"go.mod": codegentest.GoMod("codegentest"), "main.go": takenTwiceMain, "g/parser.go": string(code)} {
			if err := os.WriteFile(filepath.Join(dir, name), []byte(data), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		cmd := childexec.Command("go", "run", ".")
		cmd.Dir = dir
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("%s: %v\n%s", c.name, err, out)
		}
		if string(out) != c.want {
			t.Errorf("%s: got\n%swant\n%s", c.name, out, c.want)
		}
	}
}

// TestDirectListsPoisoned does so against the library that fills a dropped list with a node that no
// parse builds, and checks that a parse fails there when the end of a call drops its lists before the
// action has read them, or does not drop them.
func TestDirectListsPoisoned(t *testing.T) {
	t.Parallel()
	if testing.Short() {
		t.Skip("builds generated code")
	}
	codegentest.EachMode(t, func(t *testing.T) {
		lib := codegentest.LibFramePoison(t, nil)
		for _, m := range codegentest.GeneratedParsersMismatchesWithLib(t, "go", lib, codegentest.HeldListCases(), directLists(), nil) {
			t.Error(m)
		}
		const drop, body = "\tp.DropHeld(held)\n", "\tp.Frame, p.Cut = prevFrame, prevCut\n\tp.Trail = cutStack(&p.peaks.trail, p.Trail, trail)\n\tif ok {\n\t\tv = p.Finish(r, f, v, start)\n"
		early := codegentest.LibFramePoison(t, func(name, src string) string {
			if name != "lib.go" {
				return src
			}
			if strings.Count(src, drop) != 1 || strings.Count(src, body) != 1 {
				t.Fatal("lib.go has another end of invoke")
			}
			return strings.Replace(strings.Replace(src, drop, "", 1), body, drop+body, 1)
		})
		if len(codegentest.GeneratedParsersMismatchesWithLib(t, "go", early, codegentest.HeldListCases()[:1], directLists(), nil)) == 0 {
			t.Error("a call that drops its lists before the action reads them passes")
		}
		never := codegentest.LibFramePoison(t, func(name, src string) string {
			if name != "lib.go" {
				return src
			}
			if strings.Count(src, drop) != 1 {
				t.Fatal("lib.go has another end of invoke")
			}
			return strings.Replace(src, drop, "\t_ = held\n", 1)
		})
		// The elements that a call leaves on the stack are also elements of the lists around it, so a result
		// can grow exponentially in the nesting: the inputs nest two lists.
		nested := codegentest.HeldListCases()[0]
		nested.Inputs = []string{"(a)", "(a,b)", "(a,(b,c),d)", "((a,b),(c))"}
		if len(codegentest.GeneratedParsersMismatchesWithLib(t, "go", never, []codegentest.Case{nested}, directLists(), nil)) == 0 {
			t.Error("a call that leaves its lists held passes")
		}
	})
}

// TestDirectListsTables checks which tables hold lists: that of the Node parses of a parser without
// Documents.
func TestDirectListsTables(t *testing.T) {
	t.Parallel()
	codegentest.PinOrdinary(t)
	g, err := parseTest(codegentest.HeldListCases()[0].Src)
	if err != nil {
		t.Fatal(err)
	}
	hold := []byte(".HoldKids(")
	for _, c := range []struct {
		name string
		set  func(o *common.GenOptions)
		want bool
	}{
		{"direct-lists", func(*common.GenOptions) {}, true},
		{"default", func(o *common.GenOptions) { o.Opt = nil }, false},
		{"without concat-fusion", func(o *common.GenOptions) { o.NoOpt = []string{"concat-fusion"} }, true},
		{"Documents", func(o *common.GenOptions) { o.Document = true }, false},
	} {
		o := directLists()
		o.Package, o.Start = "g", "main"
		c.set(&o)
		code, err := codegentest.GenerateCode(t, g, o)
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		if got := bytes.Contains(code, hold); got != c.want {
			t.Errorf("%s: the parser holds lists: %t, want %t", c.name, got, c.want)
		}
	}
}

// heldBody matches the start of a printed function, and heldCall a use of the name of one.
var (
	heldBody = regexp.MustCompile(`(?m)^func (\w+)\(p \*(\w+\.)?(\w+)[,)]`)
	heldCall = `\b%s\(p\b`
)

// TestDirectListsEndInInvoke checks where the lists that a printed function holds are dropped. A function that
// holds them returns from several places and leaves them to the end of its call, which only the library's
// invoke performs (DropHeld), so it has to be the body of a rule in the rule table: a function that the
// printer calls itself, in the invocation that it prints for a rule without captures or as a flat rule,
// would leave its lists held.
func TestDirectListsEndInInvoke(t *testing.T) {
	t.Parallel()
	codegentest.PinOrdinary(t)
	for _, c := range codegentest.HeldListCases() {
		g, err := parseTest(c.Src)
		if err != nil {
			t.Fatal(err)
		}
		o := directLists()
		o.Package, o.Start = "g", "main"
		code, err := codegentest.GenerateCode(t, g, o)
		if err != nil {
			t.Fatalf("%s: %v", c.Name, err)
		}
		text, holds := string(code), 0
		starts := heldBody.FindAllStringSubmatchIndex(text, -1)
		for i, at := range starts {
			end := len(text)
			if i+1 < len(starts) {
				end = starts[i+1][0]
			}
			if !strings.Contains(text[at[0]:end], ".HoldKids(") {
				continue
			}
			holds++
			name, recv := text[at[2]:at[3]], text[at[6]:at[7]]
			if recv != "Parser" {
				t.Errorf("%s: %s holds lists on a %s", c.Name, name, recv)
			}
			if !strings.Contains(text, "].Body = "+name+"\n") {
				t.Errorf("%s: %s holds lists and is not the body of a rule", c.Name, name)
			}
			if n := len(regexp.MustCompile(fmt.Sprintf(heldCall, name)).FindAllString(text, -1)); n != 1 {
				t.Errorf("%s: %s holds lists and the parser calls it itself", c.Name, name)
			}
		}
		if holds == 0 {
			t.Errorf("%s: no function holds lists", c.Name)
		}
	}
}

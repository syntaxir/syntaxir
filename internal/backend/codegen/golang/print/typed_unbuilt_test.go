package print_test

import (
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/backend/codegen/golang/typedlower"
	"syntaxir.dev/sxir/internal/testing/childexec"
	"syntaxir.dev/sxir/internal/testing/codegentest"
)

// failedPushes has a rule, dotted, that pushes a word on the scratch stack of its list and then fails where no dot
// follows, and a rule, plain, that reads the same word again.
const failedPushes = `type F = node[string]
type D = { Parts []F }
@start
rule main D = d:(dotted / plain) $$ => $d
rule dotted D = first:word rest:("." w:word)+ => D{Parts: concat(list($first), map($rest, (x) => x.$w))}
rule plain D = first:word rest:("," w:word)* => D{Parts: concat(list($first), map($rest, (x) => x.$w))}
rule word F = ([a-zé😁]+) #atomic`

// failedJoinPushes is failedPushes with lists of a held join of a struct type and the string node type.
const failedJoinPushes = `type F = node[string]
type A = { X F }
type V ~ A | F
type D = { Parts []V }
@start
rule main D = d:(dotted / plain) $$ => $d
rule dotted D = first:val rest:("." w:val)+ => D{Parts: concat(list($first), map($rest, (x) => x.$w))}
rule plain D = first:val rest:("," w:val)* => D{Parts: concat(list($first), map($rest, (x) => x.$w))}
rule val V = a / word
rule a A = "(" x:word ")" => A{X: $x}
rule word F = ([a-zé😁]+) #atomic`

// failedRanges is failedPushes with a rule, words, that leaves the elements of its list on the stack and returns their
// range to dotted, which fails after it.
const failedRanges = `type F = node[string]
type D = { Parts []F }
@start
rule main D = d:(dotted / plain) $$ => $d
rule dotted D = ws:words "." => D{Parts: $ws}
rule plain D = first:word rest:("," w:word)* => D{Parts: concat(list($first), map($rest, (x) => x.$w))}
rule words []F = first:word rest:("," w:word)* => concat(list($first), map($rest, (x) => x.$w))
rule word F = ([a-zé😁]+) #atomic`

// failedHits is failedPushes with a memoized rule for the elements and a third rule, starred, that fails as dotted
// does. The first call of a memoized rule at a position stores nothing and the second stores its value, so plain, the
// third, pushes the match cell of the word that starred read before it failed.
const failedHits = `type F = node[string]
type D = { Parts []F }
@start
rule main D = d:(dotted / starred / plain) $$ => $d
rule dotted D = first:item rest:("." w:item)+ => D{Parts: concat(list($first), map($rest, (x) => x.$w))}
rule starred D = first:item rest:("*" w:item)+ => D{Parts: concat(list($first), map($rest, (x) => x.$w))}
rule plain D = first:item rest:("," w:item)* => D{Parts: concat(list($first), map($rest, (x) => x.$w))}
rule item = w:word => $w
rule word F = ([a-zé😁]+) #atomic`

// failedDynamic is failedPushes with a left-recursive rule for the elements, which keeps its value in the dynamic form,
// so a push takes the match cell from a value of the runtime.
const failedDynamic = `type F = node[string]
type D = { Parts []F }
@start
rule main D = d:(dotted / plain) $$ => $d
rule dotted D = first:word rest:("." w:word)+ => D{Parts: concat(list($first), map($rest, (x) => x.$w))}
rule plain D = first:word rest:("," w:word)* => D{Parts: concat(list($first), map($rest, (x) => x.$w))}
rule word F = (word [a-zé😁] / [a-zé😁]) #atomic`

// TestTypedUnbuiltElements checks that a parse makes the string nodes that its result reaches and no other, although
// a rule fails after it pushed one, on string input and on both kinds of reader input: a node left behind would stay
// in a chunk that the result keeps alive. A push that makes a node is caught. In a list of a held join the push still
// makes the node, so the node of a failed rule is left behind there; the test holds the number of those too.
//
// A push of a value of the runtime takes the match cell only if it is of the node type of the list. The type checker
// proves that it is, so no input gives another one, and the test calls the function of the push with such a cell.
func TestTypedUnbuiltElements(t *testing.T) {
	t.Parallel()
	codegentest.PinOrdinary(t)
	if testing.Short() {
		t.Skip("builds generated code")
	}
	alloc := regexp.MustCompile(`(func \(a \*tslabs\) TAllocMatch\(\) \*\w+\.TNode\[string\] \{\n)`)
	push := regexp.MustCompile(`Stack\.Push\((tstrElem\{.*\})\)`)
	// A rule that returns the range of its elements.
	rangeRule := regexp.MustCompile(`(?m)^func \w+\(.*\(\w+\.StackRange, bool\)`)
	// The return of the match cell of a memo entry.
	cellHit := regexp.MustCompile(`return tstr\{c: v\.\(\*\w+\.TMatch\)\}, true`)
	// The function that takes the match cell from a value of the runtime, with its check, and a push that calls it.
	elemOf := regexp.MustCompile(`(func tstrElemOf\(v any, typ uint16\) tstrElem \{\n\tif c, _ := v\.\(\*(\w+\.TMatch)\); c != nil) && \(typ == 0 \|\| c\.Nt == typ\)`)
	elemPush := regexp.MustCompile(`Stack\.Push\(tstrElemOf\(\w+, (\w+\.\w+\[\d+\]|\w+\[\d+\])\)\)`)
	for _, c := range []struct {
		name, src string
		on        int
		// left is the number of nodes that the failed rule leaves behind for each input.
		left string
		// atPush makes the parser build a node at each push, and anyType makes a push take a cell of any node type.
		atPush, anyType bool
		// caught is a part of what the test of a broken parser reports, "" for a parser that must pass.
		caught string
		// ranges, hits and dynamic report that a rule returns the range of its elements, that every parse must hit
		// the memo, and that the elements are values of the runtime.
		ranges, hits, dynamic bool
	}{
		{name: "off", src: failedPushes, on: 0, left: "0"},
		{name: "on", src: failedPushes, on: 1, left: "0"},
		{name: "on, a node made at the push", src: failedPushes, on: 1, left: "0", atPush: true, caught: "string nodes made"},
		{name: "on, a held join", src: failedJoinPushes, on: 1, left: "1"},
		{name: "on, a range that a failed rule was given", src: failedRanges, on: 1, left: "0", ranges: true},
		{name: "on, a range, a node made at the push", src: failedRanges, on: 1, left: "0", ranges: true, atPush: true, caught: "string nodes made"},
		{name: "on, a memo hit", src: failedHits, on: 1, left: "0", hits: true},
		{name: "on, a memo hit, a node made at the push", src: failedHits, on: 1, left: "0", hits: true, atPush: true, caught: "string nodes made"},
		{name: "on, values of the runtime", src: failedDynamic, on: 1, left: "0", dynamic: true},
		{name: "on, values of the runtime of any node type", src: failedDynamic, on: 1, left: "0", dynamic: true, anyType: true, caught: "a cell of another node type"},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			g, err := parseTest(c.src)
			if err != nil {
				t.Fatal(err)
			}
			code, err := codegentest.GenerateCode(t, g, common.GenOptions{Package: "unbuilt", Start: "main", Types: true, Opt: map[string]int{typedlower.TypedLowering: c.on}})
			if err != nil {
				t.Fatal(err)
			}
			if c.ranges && !rangeRule.Match(code) {
				t.Fatal("no rule returns the range of its elements")
			}
			text := alloc.ReplaceAllString(string(code), "${1}\tnodesMade++\n")
			if text == string(code) {
				t.Fatal("the parser has no function that makes the string nodes")
			}
			if c.atPush {
				built := push.ReplaceAllString(text, "Stack.Push(func() tstrElem { p.Ext.(*tslabs).TAllocMatch(); return $1 }())")
				if built == text {
					t.Fatal("no push keeps an element without its node")
				}
				text = built
			}
			if c.hits {
				counted := cellHit.ReplaceAllString(text, "memoHits++\n\t\t\t$0")
				if counted == text {
					t.Fatal("no call takes the match cell of a memo entry")
				}
				text = counted
			}
			elemFault := "\nfunc elemFault() string { return \"\" }\n"
			if c.dynamic {
				of, id := elemOf.FindStringSubmatch(text), elemPush.FindStringSubmatch(text)
				if of == nil || id == nil {
					t.Fatal("no push takes a value of the runtime and checks its node type")
				}
				elemFault = strings.NewReplacer("CELL", of[2], "TYPE", id[1]).Replace(typedElemFault)
				if c.anyType {
					text = elemOf.ReplaceAllString(text, "$1")
				}
			}
			text += elemFault
			dir := t.TempDir()
			for name, s := range map[string]string{"parser.go": text, "unbuilt_test.go": strings.NewReplacer("LEFT", c.left, "HITS", strconv.FormatBool(c.hits)).Replace(typedUnbuiltTest), "go.mod": codegentest.GoMod("unbuilt")} {
				if err := os.WriteFile(filepath.Join(dir, name), []byte(s), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			cmd := childexec.Command("go", "test", "-count=1", ".")
			cmd.Dir = dir
			cmd.Env = append(os.Environ(), "GOTOOLCHAIN=local", codegentest.GoFlagsEnv)
			out, err := cmd.CombinedOutput()
			switch {
			case c.caught != "" && (err == nil || !strings.Contains(string(out), c.caught)):
				t.Errorf("the parser is not caught: %v\n%s", err, out)
			case c.caught == "" && err != nil:
				t.Errorf("%v\n%s", err, out)
			}
		})
	}
}

// typedElemFault calls the function that takes the match cell from a value of the runtime with a cell of the type of
// the push and with one of another type.
const typedElemFault = `
func elemFault() string {
	if e := tstrElemOf(&CELL{Nt: TYPE}, TYPE); e.c == nil {
		return "a push drops a cell of its node type"
	}
	if e := tstrElemOf(&CELL{Nt: TYPE + 1}, TYPE); e.c != nil || e.start >= 0 {
		return "a push takes a cell of another node type"
	}
	return ""
}
`

const typedUnbuiltTest = `package unbuilt

import (
	"reflect"
	"strings"
	"testing"
)

// nodesMade counts the string nodes that the parser makes, and memoHits the match cells that memo hits hand out.
var nodesMade, memoHits int

func TestElements(t *testing.T) {
	if f := elemFault(); f != "" {
		t.Error(f)
	}
}

// reach adds the string nodes that v reaches to seen.
func reach(v reflect.Value, seen map[uintptr]bool) {
	switch v.Kind() {
	case reflect.Interface:
		reach(v.Elem(), seen)
	case reflect.Pointer:
		if v.IsNil() {
			return
		}
		if x := v.Elem(); x.Kind() == reflect.Struct && x.FieldByName("Value").IsValid() {
			seen[v.Pointer()] = true
		} else {
			reach(x, seen)
		}
	case reflect.Struct:
		for i := range v.NumField() {
			reach(v.Field(i), seen)
		}
	case reflect.Slice:
		for i := range v.Len() {
			reach(v.Index(i), seen)
		}
	}
}

func TestNodes(t *testing.T) {
	for _, in := range []string{"ab", "ab,c", "é,😁,ab"} {
		for name, parse := range map[string]func() (any, error){
			"string":    func() (any, error) { return ParseValue(in) },
			"reader":    func() (any, error) { return ParseValueReader(strings.NewReader(in)) },
			"reader at": func() (any, error) { return ParseValueReaderAt(strings.NewReader(in), int64(len(in))) },
		} {
			nodesMade, memoHits = 0, 0
			v, err := parse()
			if err != nil {
				t.Fatal(err)
			}
			if HITS && memoHits == 0 {
				t.Errorf("%s, %q: no call hits the memo", name, in)
			}
			seen := map[uintptr]bool{}
			reach(reflect.ValueOf(v), seen)
			if want := strings.Count(in, ",") + 1; len(seen) != want {
				t.Fatalf("%s, %q: the result reaches %d string nodes, want %d", name, in, len(seen), want)
			}
			if want := len(seen) + LEFT; nodesMade != want {
				t.Errorf("%s, %q: %d string nodes made, want %d", name, in, nodesMade, want)
			}
		}
	}
}
`

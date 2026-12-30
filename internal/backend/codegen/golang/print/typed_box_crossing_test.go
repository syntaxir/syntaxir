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

// failedBoxes is a grammar whose Operators Rule val returns a value of the runtime: the box of an L, whose list is
// a suffix of the list that the run site of lst shares, or a string node. The rule open takes it into a register of
// the join V and makes a D of it, and marked fails after that where no ";" follows, so plain matches the item.
var failedBoxes = codegentest.Case{Name: "boxes that a failed rule takes", Src: `type W = node[string]
type L = { Xs []W }
type V ~ L | W
type D = { X V }
type Out = { Ds []D }
@start
rule main Out = ds:(d:item)* $$ => Out{Ds: map($ds, (x) => x.$d)}
rule item D = marked / plain
rule marked D = d:open ";" => $d
rule open D = v:val => D{X: $v}
rule plain D = w:word => D{X: $w}
rule val V = #operators {
  operand atom
  level { postfix "." => $lhs }
}
rule atom V = lst / word
rule lst L = xs:word+ => L{Xs: $xs.Value}
rule word W = ([a-z]) #atomic`, Inputs: []string{"", "a", "abc", "a;", "ab;cd", "ab.;c..;d", "a;b;", ";", "ab-", "ab;;"}}

// memoizedBox is a grammar whose memoized rule val answers the three alternatives of item from one evaluation, so
// that one box crosses into the registers of three rules, and the struct of the last holds it in two fields.
var memoizedBox = codegentest.Case{Name: "a memoized box that three rules take", Src: `type W = node[string]
type L = { Xs []W }
type V ~ L | W
type D = { X V; Y V }
type Out = { Ds []D }
@start
rule main Out = ds:(d:item)* $$ => Out{Ds: map($ds, (x) => x.$d)}
rule item D = bang / ask / semi / plain
rule bang D = v:val "!" => D{X: $v, Y: $v}
rule ask D = v:val "?" => D{X: $v, Y: $v}
rule semi D = v:val ";" => D{X: $v, Y: $v}
rule plain D = w:word => D{X: $w, Y: $w}
rule val V = #operators {
  operand atom
  level { postfix "." => $lhs }
}
rule atom V = lst / word / group
rule lst L = xs:word+ => L{Xs: $xs.Value}
rule group V = "(" v:val ")" => $v
rule word W = ([a-z]) #atomic`, Inputs: []string{"", "a", "a;", "abc;", "abc?de!f", "(abc);", "((a).)?", "(ab)", "ab.!c", ";", "(a;", "ab-"}}

var (
	// filledStruct matches the head of the method that fills the struct of a box.
	filledStruct = regexp.MustCompile(`\) TFill\(s any\) \{\n`)
	// copiedElement matches the head of the loop of a function that makes a list of the result.
	copiedElement = regexp.MustCompile(`(?s)(func tl\d+\(a \*tslabs, v any\).*?\tfor i, c := range n\.Kids \{\n)`)
	// takenBox matches the case of a conversion that gives a box itself.
	takenBox = regexp.MustCompile(`(case \*tbox_(\w+):\n\t\treturn )x\n`)
	// crossedValue matches the conversion of a value that a register of a join takes during a parse.
	crossedValue = regexp.MustCompile(`tjoin_V\{v: tv\d+\(p\.Ext\.\(\*tslabs\), `)
)

// TestTypedLoweringBoxCrossing counts the structs that the conversion of a result fills and the list elements that
// it copies, for values of boxes that dynamic rules hand to rules lowered by typed-lowering. A rule that takes a box
// may fail, so the box stays a box in its register: with the setting on, a parse fills and copies what the result
// holds, as with the setting off, in the same compute units.
//
// On n characters a, failedBoxes gives n structs D that hold a string node each. The result makes those and Out,
// n+1 structs, and the list Ds of n elements. At position i, marked makes an L of the n-i characters left and fails.
// A crossing that publishes the struct would fill these n structs too and copy n + (n-1) + ... + 1 elements more.
//
// On n characters a and ";", memoizedBox gives one D that holds one L in two fields: 3 structs, the list Ds of 1
// element, and the list of the L, which is copied once, n elements.
func TestTypedLoweringBoxCrossing(t *testing.T) {
	t.Parallel()
	codegentest.NeedsBudgetControls(t)
	if testing.Short() {
		t.Skip("builds generated code")
	}
	dir := t.TempDir()
	write := func(name string, text []byte) {
		t.Helper()
		path := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, text, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("go.mod", []byte(codegentest.GoMod("boxcrossing")))
	for i, c := range []codegentest.Case{failedBoxes, memoizedBox} {
		g, err := parseTest(c.Src)
		if err != nil {
			t.Fatal(err)
		}
		for _, f := range []struct {
			pkg string
			on  int
			// publish puts the conversion of the result back at the crossing.
			publish bool
		}{{"off", 0, false}, {"on", 1, false}, {"published", 1, true}} {
			code, err := codegentest.GenerateCode(t, g, common.GenOptions{Package: f.pkg, Types: true, Opt: map[string]int{typedlower.TypedLowering: f.on}})
			if err != nil {
				t.Fatal(err)
			}
			if f.on == 1 && (!crossedValue.Match(code) || !takenBox.Match(code)) {
				t.Fatalf("%s: no register of the join takes a box", c.Name)
			}
			if f.publish {
				code = takenBox.ReplaceAll(code, []byte("${1}tpub_$2(a, x)\n"))
			}
			if !filledStruct.Match(code) || !copiedElement.Match(code) {
				t.Fatalf("%s, %s: nothing to count", c.Name, f.pkg)
			}
			code = filledStruct.ReplaceAll(code, []byte("$0\tFilled++\n"))
			code = copiedElement.ReplaceAll(code, []byte("$1\t\tCopied++\n"))
			write(fmt.Sprintf("c%d/%s/parser.go", i, f.pkg), append(code, "\n// Filled and Copied count the steps of the conversions.\nvar Filled, Copied int\n"...))
		}
		write(fmt.Sprintf("c%d/count_test.go", i), []byte(strings.NewReplacer("CASE", fmt.Sprint("c", i), "FAILED", fmt.Sprint(i == 0)).Replace(boxCrossingTest)))
	}
	cmd := childexec.Command("go", "test", "-count=1", "./...")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), codegentest.GoFlagsEnv, "GOTOOLCHAIN=local")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
}

const boxCrossingTest = `package count

import (
	"strings"
	"testing"

	"boxcrossing/CASE/off"
	"boxcrossing/CASE/on"
	"boxcrossing/CASE/published"
	sxirruntime "syntaxir.dev/sxir/pkg/runtime"
)

type parser func(string, ...sxirruntime.ParseOption) error

// least returns the least Memory limit in which a parse of in succeeds.
func least(t *testing.T, parse parser, in string) uint64 {
	lo, hi := uint64(0), uint64(1)<<40
	for hi-lo > 1 {
		mid := lo + (hi-lo)/2
		if parse(in, sxirruntime.WithLimits(sxirruntime.Limits{Compute: sxirruntime.Unlimited, Memory: mid})) == nil {
			hi = mid
		} else {
			lo = mid
		}
	}
	return hi
}

func TestCount(t *testing.T) {
	const failed = FAILED
	parsers := []struct {
		name           string
		parse          parser
		filled, copied *int
	}{
		{"off", func(s string, o ...sxirruntime.ParseOption) error { _, err := off.ParseValue(s, o...); return err }, &off.Filled, &off.Copied},
		{"on", func(s string, o ...sxirruntime.ParseOption) error { _, err := on.ParseValue(s, o...); return err }, &on.Filled, &on.Copied},
		{"published", func(s string, o ...sxirruntime.ParseOption) error { _, err := published.ParseValue(s, o...); return err }, &published.Filled, &published.Copied},
	}
	for _, n := range []int{100, 200, 400, 800} {
		in, filled, copied := strings.Repeat("a", n), n+1, n
		if !failed {
			in, filled, copied = in+";", 3, n+1
		}
		var units, memory [3]uint64
		for i, p := range parsers {
			*p.filled, *p.copied = 0, 0
			if err := p.parse(in, sxirruntime.WithComputeReport(&units[i])); err != nil {
				t.Fatal(err)
			}
			wantFilled, wantCopied := filled, copied
			if failed && p.name == "published" {
				wantFilled, wantCopied = filled+n, copied+n*(n+1)/2
			}
			if *p.filled != wantFilled || *p.copied != wantCopied {
				t.Errorf("n %d, %s: %d structs filled and %d elements copied, want %d and %d", n, p.name, *p.filled, *p.copied, wantFilled, wantCopied)
			}
			memory[i] = least(t, p.parse, in)
		}
		if units[1] != units[0] {
			t.Errorf("n %d: %d units with the setting on, %d with it off", n, units[1], units[0])
		}
		// Each working stack counts at its own peak, and the setting puts the n elements of Ds on a stack of their
		// own, so on may count them, 16 bytes each, beside the elements that the stack of the runtime held before.
		if most := memory[0] + 16*uint64(n); memory[1] > most {
			t.Errorf("n %d: the least Memory is %d with the setting on, want at most %d", n, memory[1], most)
		}
		// The published lists have 8 bytes for each of their n(n+1)/2 elements, in chunks of which one may be open.
		if more := uint64(4 * n * (n - 1)); failed && memory[2] < memory[1]+more/2 {
			t.Errorf("n %d: the least Memory is %d with published structs and %d without", n, memory[2], memory[1])
		}
	}
}
`

// TestTypedLoweringLeavesDocuments checks that typed-lowering changes nothing in a parser with Documents, whose memo
// keeps the values of its calls over parses and edits: no register there takes a box from the runtime.
func TestTypedLoweringLeavesDocuments(t *testing.T) {
	t.Parallel()
	codegentest.EachMode(t, func(t *testing.T) {
		for _, c := range []codegentest.Case{failedBoxes, memoizedBox} {
			g, err := parseTest(c.Src)
			if err != nil {
				t.Fatal(err)
			}
			for _, document := range []bool{false, true} {
				var code [2][]byte
				for on := range code {
					code[on], err = codegentest.GenerateCode(t, g, common.GenOptions{Package: "p", Types: true, Document: document, Opt: map[string]int{typedlower.TypedLowering: on}})
					if err != nil {
						t.Fatal(err)
					}
				}
				if same := bytes.Equal(code[0], code[1]); same != document {
					t.Errorf("%s, with Documents %v: the setting leaves the parser as it is: %v", c.Name, document, same)
				}
			}
		}
	})
}

package print_test

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/bench/textcompare"
	"syntaxir.dev/sxir/internal/testing/childexec"
	"syntaxir.dev/sxir/internal/testing/codegentest"
)

// TestGeneratedTextFieldComparisons checks that generated parsers give the same results for
// comparisons of string fields with and without budget controls, in the node and typed libraries,
// and that the typed library's unboxed comparisons need the steps of comparisons that box the
// strings: the least step limit that each parse succeeds with is the same.
func TestGeneratedTextFieldComparisons(t *testing.T) {
	t.Parallel()
	codegentest.NeedsBudgetControls(t)
	if testing.Short() {
		t.Skip("builds generated consumers")
	}
	g, err := parseTest(textcompare.Grammar)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte(codegentest.GoMod("comparefixture")), 0644); err != nil {
		t.Fatal(err)
	}
	inputs := fmt.Sprintf("%#v", textcompare.Inputs)
	pkg := func(convert, boxed bool) string { return fmt.Sprintf("compare_%v_%v", convert, boxed) }
	for _, convert := range []bool{false, true} {
		for _, boxed := range []bool{false, true} {
			code, err := codegentest.GenerateCode(t, g, common.GenOptions{Package: pkg(convert, boxed), Start: "main", Types: true, NoOpt: slices.Concat(codegentest.ConvertIf(convert), codegentest.NoOptIf(boxed, "field-compare"))})
			if err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(dir, pkg(convert, boxed))
			if err := os.Mkdir(path, 0755); err != nil {
				t.Fatal(err)
			}
			consumer := strings.NewReplacer("PACKAGE", pkg(convert, boxed), "INPUTS", inputs).Replace(generatedTextCompareConsumer)
			for name, data := range map[string][]byte{"parser.go": code, "compare_test.go": []byte(consumer)} {
				if err := os.WriteFile(filepath.Join(path, name), data, 0644); err != nil {
					t.Fatal(err)
				}
			}
		}
	}
	cmd := childexec.Command("go", "test", "-count=1", "./...")
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("generated text comparisons: %v\n%s", err, out)
	}
	for _, convert := range []bool{false, true} {
		got, err := os.ReadFile(filepath.Join(dir, pkg(convert, false), "steps.txt"))
		if err != nil {
			t.Fatal(err)
		}
		want, err := os.ReadFile(filepath.Join(dir, pkg(convert, true), "steps.txt"))
		if err != nil {
			t.Fatal(err)
		}
		if string(got) != string(want) {
			t.Errorf("convert=%t: steps\n%s\nwant\n%s", convert, got, want)
		}
	}
}

const generatedTextCompareConsumer = `package PACKAGE
import("encoding/json";"errors";"fmt";"os";"strings";"testing")
func show(v any, err error) string {b,_:=json.Marshal(v);return fmt.Sprintf("%s %v",b,err)}
func least(f func(...ParseOption)(any,error)) uint64 {
 lo,hi:=uint64(1),uint64(1<<20)
 for lo<hi {mid:=lo+(hi-lo)/2;if _,err:=f(WithLimits(Limits{Compute:mid}));errors.Is(err,ErrLimit){lo=mid+1}else{hi=mid}}
 return lo
}
func TestComparisons(t *testing.T){
 limits:=WithLimits(Limits{Compute: 1<<40})
 var steps strings.Builder
 for _,in:=range INPUTS{
  for _,unit:=range []PositionUnit{CodePoints,Bytes}{
   if got,want:=show(Parse(in,WithUnit(unit),limits)),show(Parse(in,WithUnit(unit)));got!=want{t.Errorf("Parse %q: %s, want %s",in,got,want)}
   if got,want:=show(ParseValue(in,WithUnit(unit),limits)),show(ParseValue(in,WithUnit(unit)));got!=want{t.Errorf("ParseValue %q: %s, want %s",in,got,want)}
   node:=least(func(o ...ParseOption)(any,error){return Parse(in,append(o,WithUnit(unit))...)})
   ast:=least(func(o ...ParseOption)(any,error){return ParseValue(in,append(o,WithUnit(unit))...)})
   fmt.Fprintf(&steps,"%q %d: %d %d\n",in,unit,node,ast)
  }
 }
 if err:=os.WriteFile("steps.txt",[]byte(steps.String()),0644);err!=nil{t.Fatal(err)}
}
`

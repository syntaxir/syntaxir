package print_test

import (
	"bytes"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/testing/codegentest"
)

// directLists are the options that hold lists on the working stack.
func directLists() common.GenOptions {
	return common.GenOptions{Opt: map[string]int{"direct-lists": 1}}
}

// TestDirectLists compares generated Go parsers that hold lists on the working stack with the engine:
// results, errors and units, on the grammars that hold lists (codegentest.HeldListCases) and those of the
// frames that stay live across calls.
func TestDirectLists(t *testing.T) {
	t.Parallel()
	codegentest.NeedsBudgetControls(t)
	cases := append(codegentest.HeldListCases(), codegentest.FrameLiveCases()...)
	for _, m := range codegentest.GeneratedParsersUnitsMismatches(t, "go", cases, directLists(), nil) {
		t.Error(m)
	}
}

// TestDirectListsPoisoned does so against the library that fills a dropped list with a node that no
// parse builds, and checks that a parse fails there when the end of a call drops its lists before the
// action has read them.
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
		{"without concat-fusion", func(o *common.GenOptions) { o.NoOpt = []string{"concat-fusion"} }, false},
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

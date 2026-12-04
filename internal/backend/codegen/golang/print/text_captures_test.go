package print_test

import (
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	gobackend "syntaxir.dev/sxir/internal/backend/codegen/golang"
	"syntaxir.dev/sxir/internal/frontend/parser"
	"syntaxir.dev/sxir/internal/testing/codegentest"
)

// TestTextCapturesUnits compares the generated Go parsers, Node and typed, with the engine of the
// default settings on codegentest.TextCaptures, generated with the setting text-captures on and off:
// results, expectations and compute units. Only with the setting on does the typed parser call the
// twins of the rules that text captures call and hold the ranges of their matches in variables,
// restored where it backtracks; the engine keeps every node.
func TestTextCapturesUnits(t *testing.T) {
	t.Parallel()
	codegentest.NeedsBudgetControls(t)
	goBin := filepath.Join(runtime.GOROOT(), "bin", "go")
	cases := []codegentest.Case{{Name: "text captures", Src: codegentest.TextCaptures, Inputs: codegentest.TextCaptureInputs}}
	for _, v := range []struct {
		name string
		opts common.GenOptions
	}{{"on", common.GenOptions{}}, {"off", common.GenOptions{NoOpt: []string{gobackend.TextCaptures}}}} {
		t.Run(v.name, func(t *testing.T) {
			t.Parallel()
			for _, m := range codegentest.GeneratedParsersUnitsMismatches(t, goBin, cases, v.opts, nil) {
				t.Error(m)
			}
		})
	}
}

// TestTextCapturesBisection checks that text-captures is decided once per text slot of the typed
// tables, in the order of the rules and of the slots in each body, each decision labeled by the
// slot's rule and name, and that a bisection limit after the last of them gives a typed parser that
// reads more ranges as text than one before the first, which builds the nodes of the captures.
func TestTextCapturesBisection(t *testing.T) {
	t.Parallel()
	codegentest.PinOrdinary(t)
	g, err := parser.Parse(codegentest.TextCaptures)
	if err != nil {
		t.Fatal(err)
	}
	decisions := regexp.MustCompile(`opt-bisect: (\d+) (run|skip) go-tables/text-captures \[\w+/([\w$/]+)\]`)
	generate := func(limit int) (string, []string, []int) {
		var log strings.Builder
		code, err := codegentest.GenerateCode(t, g, common.GenOptions{Package: "p", Types: true, TypedOnly: true, Debug: common.Debug{OptBisectLimit: &limit, Output: &log}})
		if err != nil {
			t.Fatal(err)
		}
		var asked []string
		var nums []int
		for _, m := range decisions.FindAllStringSubmatch(log.String(), -1) {
			n, _ := strconv.Atoi(m[1])
			if (n <= limit) != (m[2] == "run") {
				t.Errorf("limit %d: %s", limit, m[0])
			}
			asked, nums = append(asked, m[3]), append(nums, n)
		}
		return string(code), asked, nums
	}
	_, asked, nums := generate(1 << 20)
	if want := []string{"el/$n", "el/$c", "attr/$k", "attr/$q", "attr/$u", "attr/$t", "pair/$l", "dual/$d"}; !slices.Equal(asked, want) {
		t.Fatalf("the decisions %v, want one per text slot in the order of the rules and their bodies %v", asked, want)
	}
	before, _, _ := generate(nums[0] - 1)
	after, _, _ := generate(nums[len(nums)-1])
	if b, a := strings.Count(before, "p.Text("), strings.Count(after, "p.Text("); a <= b {
		t.Errorf("the parser of a bisection limit after every decision of text-captures reads %d ranges as text, and one before them %d", a, b)
	}
}

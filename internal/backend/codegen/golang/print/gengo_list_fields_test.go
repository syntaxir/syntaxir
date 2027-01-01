package print_test

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	gopass "syntaxir.dev/sxir/internal/backend/codegen/golang/pass"
	"syntaxir.dev/sxir/internal/testing/childexec"
	"syntaxir.dev/sxir/internal/testing/codegentest"
)

// listFieldsOff turns go-list-fields off.
var listFieldsOff = []string{gopass.PassListFields}

// dynamicLists returns opts with typed-lowering off. It gathers a list of a struct on a typed stack before
// go-list-fields can give its elements to the constructor, so the code of go-list-fields is that of a parser without it.
func dynamicLists(opts common.GenOptions) common.GenOptions {
	opts.Opt = typedLoweringOff
	return opts
}

// listFieldsCharge matches the charge that go-list-fields leaves for the elements of a list it gives to a
// constructor, before they are taken, and the call of that constructor.
var listFieldsCharge = regexp.MustCompile(`c\.P\.UnitsSized\(len\(c\.P\.KidStack\) - (tm\d+)\)\n(\s*tk\d+ := c\.P\.Kids\((tm\d+)\)\n\s*tv\d+ := tmk_e[0-9a-f]+_\w+\()`)

// elemsFieldConv matches the conversion of a field from elements in a constructor tmk_eM_T, and steppedElemsFieldConv
// such a conversion after the step of its list.
var (
	elemsFieldConv        = regexp.MustCompile(`\tv\.\w+ = convList\d+e\(a, f\d+\)\n`)
	steppedElemsFieldConv = regexp.MustCompile(`\ta\.spend\(\)\n\tv\.\w+ = convList\d+e\(a, f\d+\)\n`)
)

// TestTypedListFields compares the typed Go parsers of codegentest.ListFieldsCases with the engine, values and
// compute units, with go-list-fields on and off, each with typed-lowering on and off. In the long tier, a parser
// that drops the charge the pass leaves for the elements must be caught.
func TestTypedListFields(t *testing.T) {
	t.Parallel()
	codegentest.NeedsBudgetControls(t)
	goBin := "go"
	for _, opts := range []common.GenOptions{{}, {NoOpt: listFieldsOff}, dynamicLists(common.GenOptions{}), dynamicLists(common.GenOptions{NoOpt: listFieldsOff})} {
		for _, m := range codegentest.GeneratedParsersUnitsMismatches(t, goBin, codegentest.ListFieldsCases, opts, nil) {
			t.Errorf("go-list-fields off %v, typed-lowering off %v: %s", len(opts.NoOpt) > 0, opts.Opt != nil, m)
		}
	}
	if !codegentest.Long() {
		return
	}
	dropped := 0
	mutate := func(b []byte) []byte {
		out := listFieldsCharge.ReplaceAllString(string(b), "$2")
		if out != string(b) {
			dropped++
		}
		return []byte(out)
	}
	if len(codegentest.GeneratedParsersUnitsMismatches(t, goBin, codegentest.ListFieldsCases, dynamicLists(common.GenOptions{}), mutate)) == 0 || dropped == 0 {
		t.Errorf("a parser without the charge of the elements (%d parsers changed) agrees with the engine", dropped)
	}
}

// TestTypedListFieldsShape checks the code that go-list-fields leaves in a parser that counts logical units: a final
// struct whose list fields keep no range takes their elements (tmk_eM_T), charged where they are taken, and a field
// whose range an action reads gets the list value made of its elements; a struct that is not its rule's result keeps
// its list. Off, nothing of it is printed, and a parser that the pass does not change is the same byte for byte
// with the pass on and off.
func TestTypedListFieldsShape(t *testing.T) {
	t.Parallel()
	codegentest.NeedsBudgetControls(t)
	testTypedListFieldsShape(t, true)
}

// TestTypedListFieldsShapeUncounted is TestTypedListFieldsShape for a parser without logical units, where the
// pass charges nothing.
func TestTypedListFieldsShapeUncounted(t *testing.T) {
	t.Parallel()
	codegentest.PinOrdinary(t)
	testTypedListFieldsShape(t, false)
}

func testTypedListFieldsShape(t *testing.T, logical bool) {
	gen := func(t *testing.T, src string, opts common.GenOptions) string {
		t.Helper()
		g, err := parseTest(src)
		if err != nil {
			t.Fatal(err)
		}
		opts = dynamicLists(opts)
		opts.Package, opts.Start, opts.Types = "lists", "main", true
		code, err := codegentest.GenerateCode(t, g, opts)
		if err != nil {
			t.Fatal(err)
		}
		return string(code)
	}
	artifacts := regexp.MustCompile(`tmk_e[0-9a-f]+_\w+\(|func convList\d+e\(`)
	for _, c := range codegentest.ListFieldsCases {
		on := gen(t, c.Src, common.GenOptions{})
		off := gen(t, c.Src, common.GenOptions{NoOpt: listFieldsOff})
		if !artifacts.MatchString(on) {
			t.Fatalf("%s: no constructor takes the elements of a list", c.Name)
		}
		if artifacts.MatchString(off) {
			t.Errorf("%s: go-list-fields off prints constructors or converters of elements", c.Name)
		}
		if got := len(listFieldsCharge.FindAllString(on, -1)); logical != (got > 0) {
			t.Errorf("%s: %d charges of the elements before a constructor that takes them", c.Name, got)
		}
		if !logical && strings.Contains(on, "UnitsSized(len(c.P.KidStack)") {
			t.Errorf("%s: a parser without logical units charges the elements", c.Name)
		}
		// A field converted from elements takes the step of its list, which the converter from the list value took.
		if all, stepped := len(elemsFieldConv.FindAllString(on, -1)), len(steppedElemsFieldConv.FindAllString(on, -1)); all != stepped {
			t.Errorf("%s: %d of %d fields converted from elements take no step for their list", c.Name, all-stepped, all)
		}
	}
	on := gen(t, codegentest.ListFieldsCases[0].Src, common.GenOptions{})
	// Doc reads Items, whose range Wrap takes: Items gets the list value, Tags (field 1) the elements.
	if !strings.Contains(on, "tmk_e2_Doc(c, any(c.P.ActionHull(c, false, ") {
		t.Errorf("the field whose range is read does not get the list value of its elements, or the other field is not converted from them")
	}
	inner := gen(t, codegentest.ListFieldsCases[2].Src, common.GenOptions{})
	if !strings.Contains(inner, "tmk_In(c, false, ") || !strings.Contains(inner, "tmk_e2_Out(c, ") {
		t.Errorf("the inner struct does not keep its list, or the final one does not take its elements")
	}
	for _, c := range codegentest.GeneratedTypesCases(t) {
		on := gen(t, c.Src, common.GenOptions{})
		if artifacts.MatchString(on) {
			continue
		}
		if off := gen(t, c.Src, common.GenOptions{NoOpt: listFieldsOff}); on != off {
			t.Errorf("%s: go-list-fields changes a parser that has no field it gives elements", c.Name)
		}
	}
}

// listFieldsLimitConsumer checks, for each input and unit, that the parsers with go-list-fields on (ON) and off
// (OFF) take the same smallest compute limit under which ParseValue succeeds, succeed under it, and fail one
// unit below it with the same LimitError, and fail alike at the limits below.
const listFieldsLimitConsumer = `package main_test

import (
	"errors"
	"fmt"
	"testing"

	off "codegentest/OFF"
	on "codegentest/ON"
)

func reportOn(err error) string {
	var le *on.LimitError
	if errors.As(err, &le) && le.Kind == on.LimitCompute {
		return fmt.Sprintf("%d/%d", le.Used, le.Requested)
	}
	if err != nil {
		return "error"
	}
	return "ok"
}

func reportOff(err error) string {
	var le *off.LimitError
	if errors.As(err, &le) && le.Kind == off.LimitCompute {
		return fmt.Sprintf("%d/%d", le.Used, le.Requested)
	}
	if err != nil {
		return "error"
	}
	return "ok"
}

func least(run func(uint64) string) uint64 {
	hi := uint64(16)
	for run(hi) != "ok" {
		if hi >= 1<<40 {
			return 0
		}
		hi *= 2
	}
	lo := uint64(0)
	for hi-lo > 1 {
		mid := lo + (hi-lo)/2
		if run(mid) == "ok" {
			hi = mid
		} else {
			lo = mid
		}
	}
	return hi
}

func TestLimitBoundary(t *testing.T) {
	units := []struct {
		on  on.PositionUnit
		off off.PositionUnit
	}{{on.CodePoints, off.CodePoints}, {on.Bytes, off.Bytes}}
	for _, unit := range units {
		for i, in := range INPUTS {
			runOn := func(l uint64) string {
				_, err := on.ParseValue(in, on.WithUnit(unit.on), on.WithLimits(on.Limits{Compute: l}))
				return reportOn(err)
			}
			runOff := func(l uint64) string {
				_, err := off.ParseValue(in, off.WithUnit(unit.off), off.WithLimits(off.Limits{Compute: l}))
				return reportOff(err)
			}
			u := least(runOff)
			if u == 0 {
				continue
			}
			if got := least(runOn); got != u {
				t.Errorf("%v input %d: the least limit is %d with go-list-fields, %d without", unit.on, i, got, u)
				continue
			}
			if a, b := runOn(u), runOff(u); a != "ok" || b != "ok" {
				t.Errorf("%v input %d: at the limit %d: %s with go-list-fields, %s without", unit.on, i, u, a, b)
			}
			if a, b := runOn(u-1), runOff(u-1); a != b || a == "ok" || a == "error" {
				t.Errorf("%v input %d: one unit below the limit %d: %s with go-list-fields, %s without", unit.on, i, u, a, b)
			}
			for l := uint64(1); l < u; l += 1 + u/40 {
				if a, b := runOn(l), runOff(l); a != b {
					t.Errorf("%v input %d: at the limit %d: %s with go-list-fields, %s without", unit.on, i, l, a, b)
				}
			}
		}
	}
}
`

// TestTypedListFieldsLimitBoundary checks that go-list-fields charges the units of the hulls it removes at the
// points where the hulls charged them: for each input of codegentest.ListFieldsCases, the parsers with the pass on
// and off succeed at the same least compute limit and fail one unit below it with the same LimitError.
func TestTypedListFieldsLimitBoundary(t *testing.T) {
	t.Parallel()
	codegentest.NeedsBudgetControls(t)
	if testing.Short() {
		t.Skip("builds generated typed consumers")
	}
	limitBoundary(t, "go-list-fields", codegentest.ListFieldsCases, dynamicLists(common.GenOptions{}), dynamicLists(common.GenOptions{NoOpt: listFieldsOff}))
}

// limitBoundary checks with listFieldsLimitConsumer that the typed parsers of the cases generated with the options
// on and off, which differ in the setting name, have the same least compute limits and fail alike below them.
func limitBoundary(t *testing.T, name string, cases []codegentest.Case, on, off common.GenOptions) {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte(codegentest.GoMod("codegentest")), 0o644); err != nil {
		t.Fatal(err)
	}
	var pkgs []string
	for k, c := range cases {
		g, err := parseTest(c.Src)
		if err != nil {
			t.Fatal(err)
		}
		var in []string
		for _, s := range c.Inputs {
			in = append(in, fmt.Sprintf("%q", s))
		}
		names := map[bool]string{}
		for _, enabled := range []bool{true, false} {
			pkg := fmt.Sprintf("lists%d_%v", k, enabled)
			opts := off
			if enabled {
				opts = on
			}
			opts.Start, opts.Types = "main", true
			codegentest.GeneratePackage(t, dir, pkg, g, opts)
			names[enabled] = pkg
		}
		test := fmt.Sprintf("limits%d", k)
		consumer := strings.NewReplacer("go-list-fields", name, "ON", names[true], "OFF", names[false], "INPUTS", "[]string{"+strings.Join(in, ",")+"}").Replace(listFieldsLimitConsumer)
		if err := os.MkdirAll(filepath.Join(dir, test), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, test, "limits_test.go"), []byte(consumer), 0o644); err != nil {
			t.Fatal(err)
		}
		pkgs = append(pkgs, "./"+test)
	}
	cmd := childexec.Command("go", append([]string{"test", "-count=1"}, pkgs...)...)
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("limit boundary: %v\n%s", err, codegentest.Clip(string(out), 0))
	}
}

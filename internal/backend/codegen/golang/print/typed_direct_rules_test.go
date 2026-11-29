package print_test

import (
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/frontend/parser"
	"syntaxir.dev/sxir/internal/testing/codegentest"
)

// typedDirectRulesSource has three start rules whose every value has a Go type of its own, so that
// each is a site of typed-direct-rules: the default start rule, which ParseValue and ParseRuleValue
// enter, and two that only ParseRuleValue enters.
const typedDirectRulesSource = `@start(default)
rule main = item+ $$
@start
rule item = "a"
@start
rule pair = "(" item item ")"
`

// typedRoutes returns the route of each typed entry point of a generated parser: "direct" or
// "convert" for ParseValue and for each case of ParseRuleValue, by the name of its rule.
func typedRoutes(t *testing.T, code []byte) map[string]string {
	t.Helper()
	src := string(code)
	routes := map[string]string{"ParseValue": "convert"}
	if strings.Contains(src, "// It builds the values directly, without the nodes Parse returns.\nfunc ParseValue(") {
		routes["ParseValue"] = "direct"
	}
	for _, m := range regexp.MustCompile(`\tcase "(\w+)"(?:, "")?:\n\t\t(.*)\n`).FindAllStringSubmatch(src[strings.Index(src, "func ParseRuleValue("):], -1) {
		route := "convert"
		if strings.Contains(m[2], "&tslabs{}") {
			route = "direct"
		}
		routes[m[1]] = route
	}
	if len(routes) != 4 {
		t.Fatalf("the entry points of the parser: %v", routes)
	}
	return routes
}

// TestTypedDirectRulesOffConverts checks that typed-direct-rules off generates the parser that
// converts every typed result (common.GenOptions.ConvertTypes), byte for byte, in each typed form of
// a parser, and that on it builds the values of each start rule directly.
func TestTypedDirectRulesOffConverts(t *testing.T) {
	t.Parallel()
	codegentest.PinOrdinary(t)
	g, err := parser.Parse(typedDirectRulesSource)
	if err != nil {
		t.Fatal(err)
	}
	for _, base := range []common.GenOptions{
		{Package: "p", Types: true},
		{Package: "p", Types: true, TypedOnly: true},
		{Package: "p", Types: true, Document: true},
		{Package: "p", Types: true, Recognize: true, Observability: true},
	} {
		gen := func(o common.GenOptions) []byte {
			t.Helper()
			code, err := codegentest.GenerateCode(t, g, o)
			if err != nil {
				t.Fatal(err)
			}
			return code
		}
		off, conv := base, base
		off.NoOpt = []string{"typed-direct-rules"}
		conv.ConvertTypes = true
		on, offCode, convCode := gen(base), gen(off), gen(conv)
		if string(offCode) != string(convCode) {
			t.Errorf("%+v: the setting off differs from the parser that converts every typed result", base)
		}
		for name, route := range typedRoutes(t, on) {
			if route != "direct" {
				t.Errorf("%+v: %s converts with the setting on", base, name)
			}
		}
		for name, route := range typedRoutes(t, offCode) {
			if route != "convert" {
				t.Errorf("%+v: %s builds directly with the setting off", base, name)
			}
		}
	}
}

// TestTypedDirectRulesBisection checks that typed-direct-rules is decided once per typed rule that an
// entry point enters, in the order of the entry points, each decision labeled by its rule, and that
// a bisection limit between them turns off the later rules only: ParseValue and the ParseRuleValue
// case of the default start rule share one decision.
func TestTypedDirectRulesBisection(t *testing.T) {
	t.Parallel()
	codegentest.PinOrdinary(t)
	g, err := parser.Parse(typedDirectRulesSource)
	if err != nil {
		t.Fatal(err)
	}
	decisions := regexp.MustCompile(`opt-bisect: (\d+) (run|skip) go-tables/typed-direct-rules \[program/(\w+)\]`)
	for limit, want := range []map[string]string{
		{"ParseValue": "convert", "main": "convert", "item": "convert", "pair": "convert"},
		{"ParseValue": "direct", "main": "direct", "item": "convert", "pair": "convert"},
		{"ParseValue": "direct", "main": "direct", "item": "direct", "pair": "convert"},
		{"ParseValue": "direct", "main": "direct", "item": "direct", "pair": "direct"},
	} {
		var log strings.Builder
		code, err := codegentest.GenerateCode(t, g, common.GenOptions{Package: "p", Types: true, Debug: common.Debug{OptBisectLimit: &limit, Output: &log}})
		if err != nil {
			t.Fatal(err)
		}
		var asked []string
		for _, m := range decisions.FindAllStringSubmatch(log.String(), -1) {
			verdict := "skip"
			n := len(asked) + 1
			if n <= limit {
				verdict = "run"
			}
			if m[1] != strconv.Itoa(n) || m[2] != verdict {
				t.Errorf("limit %d: %s", limit, m[0])
			}
			asked = append(asked, m[3])
		}
		if !slices.Equal(asked, []string{"main", "item", "pair"}) {
			t.Errorf("limit %d: the decisions %v, want one per start rule in order:\n%s", limit, asked, log.String())
		}
		if got := typedRoutes(t, code); !maps.Equal(got, want) {
			t.Errorf("limit %d: routes %v, want %v", limit, got, want)
		}
	}
}

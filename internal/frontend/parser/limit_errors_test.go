package parser

import (
	"context"
	"errors"
	"testing"

	"syntaxir.dev/sxir/internal/frontend/parser/sxirparser"
	"syntaxir.dev/sxir/pkg/runtime"
)

// TestLimitErrorIsReported checks that a source whose parse stops at a limit has an error that names the
// limit, from Parse and from the partial parse, and not an empty result that reads as a source without
// errors.
func TestLimitErrorIsReported(t *testing.T) {
	const src = "rule a = \"x\"\nrule b = \"\\q\"\n"
	for name, limits := range map[string]sxirparser.Limits{
		"memory": {Memory: 1, Compute: sxirparser.Unlimited},
		"input":  {Input: 1, Memory: sxirparser.Unlimited, Compute: sxirparser.Unlimited},
	} {
		t.Run(name, func(t *testing.T) {
			opt := sxirparser.WithLimits(limits)
			check := func(err error) {
				t.Helper()
				var limit *runtime.LimitError
				if !errors.Is(err, runtime.ErrLimit) || !errors.As(err, &limit) {
					t.Fatalf("the error does not wrap the limit: %v", err)
				}
				var list ErrorList
				if !errors.As(err, &list) || len(list) != 2 || list[0].Msg != limit.Error() || list[0].Pos.Line != 1 {
					t.Fatalf("errors %v, want the limit and then the invalid escape", err)
				}
			}
			g, err := parse(src, opt)
			if g != nil {
				t.Error("Parse returned a grammar")
			}
			check(err)
			g, list, err := parsePartial(context.Background(), src, opt)
			if g == nil || err != nil {
				t.Fatalf("partial parse: grammar %v, error %v", g, err)
			}
			check(list)
		})
	}
	// A source with syntax errors only wraps no limit.
	if _, err := Parse("rule a = )\n"); err == nil || errors.Is(err, runtime.ErrLimit) {
		t.Errorf("syntax error: %v", err)
	}
}

package main

import (
	"context"
	"strings"
	"testing"
)

const records = `@start
rule main = record* #stream $$
rule record = k:word "\n"
rule word = [a-zé]+ #atomic
`

func TestLimits(t *testing.T) {
	input := strings.Repeat("a=1;", 200)
	for _, tc := range []struct {
		kind           string
		grammar, input string
		limits         limitsRequest
	}{
		{"compute", pairs, input, limitsRequest{Compute: 50}},
		{"memory", pairs, input, limitsRequest{Memory: 1}},
		{"input", pairs, input, limitsRequest{Input: 3}},
		// The depth limit counts nested calls of a recursive rule.
		{"depth", "@start\nrule list = \"[\" list? \"]\"\n", "[[[[]]]]", limitsRequest{Depth: 2}},
	} {
		r := call[parseResult](t, "parse", parseRequest{Grammar: tc.grammar, Input: tc.input, Limits: tc.limits})
		if r.Matched || r.Limit == nil || r.Limit.Kind != tc.kind || r.Error == "" {
			t.Errorf("%s: %+v limit %+v", tc.kind, r.Error, r.Limit)
		}
	}
}

func TestTrace(t *testing.T) {
	req := traceRequest{parseRequest: parseRequest{Grammar: pairs, Input: "a=1;b=2"}}
	all := call[traceResult](t, "trace", req)
	if !all.Matched || all.Truncated || all.Events == 0 || !strings.HasPrefix(all.Text, "main 1:1") || all.JSON == "" {
		t.Fatalf("%+v", all)
	}
	req.Rules, req.ShowDepth = []string{"key"}, 1
	keys := call[traceResult](t, "trace", req)
	for line := range strings.Lines(keys.Text) {
		if !strings.HasPrefix(line, "key ") {
			t.Errorf("rule key: %q", line)
		}
	}
	if keys.Events == 0 {
		t.Errorf("rule key: %+v", keys)
	}
	req.Rules, req.ShowDepth, req.MaxEvents = nil, 0, 3
	short := call[traceResult](t, "trace", req)
	if !short.Truncated || short.Events != 3 || strings.Count(short.Text, "\n") > 3 || short.JSON != all.JSON {
		t.Errorf("truncated: %+v", short)
	}
}

func TestProfile(t *testing.T) {
	r := call[profileResult](t, "profile", parseRequest{Grammar: pairs, Input: "a=1;b=2"})
	if !r.Matched || r.Profile == nil || r.Profile.Calls == 0 || !strings.Contains(r.Text, "self%") || !strings.Contains(r.Text, "What to look at:") {
		t.Fatalf("%+v", r)
	}
}

func TestStream(t *testing.T) {
	input := "é\nbb\nccc\n"
	for _, unit := range []string{"codepoints", "bytes"} {
		r := call[streamResult](t, "stream", streamRequest{parseRequest: parseRequest{Grammar: records, Input: input, Unit: unit}, ChunkSize: 2})
		if !r.Matched || r.Error != "" || len(r.Errors) != 0 || r.Count != 3 || len(r.Elements) != 3 {
			t.Fatalf("%s: %+v", unit, r)
		}
		// Each element is delivered when the input up to its end has been read, not at the end.
		first, last := r.Elements[0].Read, r.Elements[2].Read
		if first >= last {
			t.Errorf("%s: read %d, %d", unit, first, last)
		}
	}
	bad := call[streamResult](t, "stream", streamRequest{parseRequest: parseRequest{Grammar: records, Input: "a\n1\n"}})
	if bad.Matched || bad.Count != 1 || len(bad.Errors) == 0 {
		t.Errorf("syntax error: %+v", bad)
	}
	none := call[streamResult](t, "stream", streamRequest{parseRequest: parseRequest{Grammar: pairs, Input: "a=1"}})
	if none.Error == "" {
		t.Errorf("grammar without #stream: %+v", none)
	}
}

func TestDocument(t *testing.T) {
	defer func() { document = nil }()
	input := strings.Repeat("a=1;", 50)
	open := call[documentResult](t, "documentOpen", parseRequest{Grammar: pairs, Input: input})
	if !open.Matched || open.Stats == nil || open.Stats.Evaluated == 0 {
		t.Fatalf("open: %+v", open)
	}
	edited := call[documentResult](t, "documentEdit", editRequest{Start: 2, End: 3, Text: "7"})
	want := call[parseResult](t, "parse", parseRequest{Grammar: pairs, Input: "a=7;" + input[4:]})
	if edited.JSON != want.JSON || edited.Stats == nil || edited.Stats.Reused == 0 || edited.Stats.Evaluated >= open.Stats.Evaluated {
		t.Errorf("edit: stats %+v, open %+v", edited.Stats, open.Stats)
	}
	for method, req := range map[string]any{
		"documentEdit":  editRequest{Start: -1},
		"documentClose": nil,
	} {
		_ = call[map[string]any](t, method, req)
	}
	closed := call[map[string]any](t, "documentEdit", editRequest{})
	if closed["error"] != "no document is open" {
		t.Errorf("closed: %v", closed)
	}
}

func TestCancel(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	// The first check of an elapsed interval yields, and the caller cancels while it does.
	yielding := newYieldContext(ctx, cancel)
	yielding.next = yielding.next.Add(-yieldInterval)
	req := []byte(`{"grammar":"@start\nrule main = \"a\"*","input":"` + strings.Repeat("a", 100) + `"}`)
	resp := string(handle(yielding, "parse", req))
	if !strings.Contains(resp, `"cancelled":true`) {
		t.Errorf("%s", resp)
	}
}

// countedContext is canceled from its after+1st check on.
type countedContext struct {
	context.Context
	checks, after int
}

func (c *countedContext) Err() error {
	if c.checks++; c.checks > c.after {
		return context.Canceled
	}
	return nil
}

// A cancel that arrives during a later of the timed runs cancels the request: the timings of the
// runs that did not finish would not be those of a parse.
func TestCancelDuringLaterRun(t *testing.T) {
	req := parseRequest{Grammar: pairs, Input: strings.Repeat("a=1;", 2000)}
	once := &countedContext{Context: t.Context(), after: 1 << 30}
	if res := runParse(once, req); !res.Matched || once.checks == 0 {
		t.Fatalf("matched %v after %d checks", res.Matched, once.checks)
	}
	req.Runs = 3
	res := runParse(&countedContext{Context: t.Context(), after: once.checks}, req)
	if !res.Cancelled || res.Matched || res.JSON != "" || res.Runs != 0 {
		t.Errorf("cancelled %v, matched %v, runs %d", res.Cancelled, res.Matched, res.Runs)
	}
}

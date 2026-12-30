package pipe

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/pass"
)

// The tests of the settings and decisions of splits (Split.Params, Split.Patterns, SplitCtx.Value,
// SplitCtx.Allow), which follow the rules of the decisions of passes.

const splitParam = "t-split-param"

// tableSite is a site of splitParam: one table, which names itself.
type tableSite string

func (s tableSite) SiteLabel() string { return string(s) }

// decidingSplit splits a program into its tables and marks each table at which the decision of
// splitParam applies with a "!"; again names a table whose site Join asks about a second time.
func decidingSplit(name, again string) *Split[*prog, table, *mod, *mods] {
	return RegisterSplit(progIR, tableIR, modIR, modsIR, &Split[*prog, table, *mod, *mods]{Name: name,
		Labels: []string{"a", "b", "c"}, Params: []string{splitParam}, Patterns: []string{splitParam},
		Parts: func(c SplitCtx, p *prog) ([]table, []string, error) {
			var ts []table
			for _, n := range p.tables {
				if c.Value(splitParam) != 0 && c.Allow(splitParam, tableSite(n)) {
					n += "!"
				}
				ts = append(ts, table{n})
			}
			return ts, p.tables, nil
		},
		Join: func(c SplitCtx, p *prog, ms []*mod) (*mods, error) {
			if again != "" {
				c.Allow(splitParam, tableSite(again))
			}
			return &mods{names: p.tables, list: ms}, nil
		}})
}

var (
	decidingTables = decidingSplit("t-deciding-tables", "")
	reaskingTables = decidingSplit("t-reasking-tables", "b")

	// unregisteredTables reads a parameter that the registry does not know.
	unregisteredTables = RegisterSplit(progIR, tableIR, modIR, modsIR, &Split[*prog, table, *mod, *mods]{Name: "t-unregistered-tables",
		Labels: []string{"a"}, Params: []string{"t-no-such-flag"},
		Parts: func(_ SplitCtx, p *prog) ([]table, []string, error) { return []table{{"a"}}, []string{"a"}, nil },
		Join:  func(_ SplitCtx, p *prog, ms []*mod) (*mods, error) { return &mods{names: []string{"a"}, list: ms}, nil }})

	// undeclaredParam reads and asks about what it does not declare.
	undeclaredParam = RegisterSplit(progIR, tableIR, modIR, modsIR, &Split[*prog, table, *mod, *mods]{Name: "t-undeclared-param",
		Labels: []string{"a"},
		Parts: func(c SplitCtx, p *prog) ([]table, []string, error) {
			c.Value(splitParam)
			return []table{{"a"}}, []string{"a"}, nil
		},
		Join: func(_ SplitCtx, p *prog, ms []*mod) (*mods, error) { return &mods{names: []string{"a"}, list: ms}, nil }})
)

func init() {
	pass.Register(pass.Flag{Name: splitParam, Kind: pass.KindCorePass, Doc: "A parameter of the tests of splits.", Default: 1})
}

func decidingPipe(s *Split[*prog, table, *mod, *mods]) Pipeline[*prog, *mods] {
	return Each(s, Then(Of(build), Seq(modIR, upper)))
}

// TestSplitAllowNumbersDecisions checks that each decision of a split is a run of its own: numbered
// with the passes, labeled by its site, vetoed by an observer (bisection) and skipped as the
// parameter off, and that the setting off asks nothing.
func TestSplitAllowNumbersDecisions(t *testing.T) {
	in := &prog{tables: []string{"a", "b"}}
	rec := &recorder{veto: func(e Event) bool { return e.Seq == 2 }}
	out, err := run(t, &Run{Observers: []Observer{rec}}, decidingPipe(decidingTables), in)
	if err != nil {
		t.Fatal(err)
	}
	if got := out.String(); !strings.Contains(got, "a!1: X") || !strings.Contains(got, "b1: X") || strings.Contains(got, "b!") {
		t.Errorf("output %q", got)
	}
	want := []string{
		"1 t-deciding-tables/t-split-param [a] ran=true changed=false",
		"2 t-deciding-tables/t-split-param [b] ran=false changed=false",
		"0 t-build [a] ran=true changed=true",
		"3 t-upper [a] ran=true changed=true",
	}
	if !reflect.DeepEqual(rec.lines[:4], want) {
		t.Errorf("events:\n%s\nwant first\n%s", strings.Join(rec.lines, "\n"), strings.Join(want, "\n"))
	}
	// The bisection observer of the driver vetoes every number above its limit: the decisions of a
	// split are numbered with the runs of the passes, so a limit between them stops at the split.
	limit := &recorder{veto: func(e Event) bool { return e.Seq > 1 }}
	out, err = run(t, &Run{Observers: []Observer{limit}}, decidingPipe(decidingTables), in)
	if err != nil {
		t.Fatal(err)
	}
	if got := out.String(); !strings.Contains(got, "a!1: x") || !strings.Contains(got, "b1: x") {
		t.Errorf("output under the limit 1 %q", got)
	}
	rec = &recorder{}
	out, err = run(t, &Run{Settings: settings(t, splitParam), Observers: []Observer{rec}}, decidingPipe(decidingTables), in)
	if err != nil || strings.Contains(out.String(), "!") {
		t.Errorf("the setting off applies the pattern: %v %v", out, err)
	}
	if strings.Contains(strings.Join(rec.lines, "\n"), "t-split-param") {
		t.Errorf("a parameter that is off decides its pattern:\n%s", strings.Join(rec.lines, "\n"))
	}
	if _, err := (pass.Settings{}).Without("t-deciding-tables"); err == nil {
		t.Error("the split is a flag")
	}
}

// TestSplitAllowAsksEachSiteOnce checks that an observed run stops a split that asks about one site
// of a pattern twice on one unit, Parts and Join together, and that a split that asks about each
// site once runs.
func TestSplitAllowAsksEachSiteOnce(t *testing.T) {
	in := &prog{tables: []string{"a", "b"}}
	r := &Run{Observers: []Observer{&recorder{}}}
	ask := func(s *Split[*prog, table, *mod, *mods]) (panicked any, err error) {
		defer func() { panicked = recover() }()
		_, err = run(t, r, decidingPipe(s), in)
		return nil, err
	}
	if panicked, err := ask(decidingTables); err != nil || panicked != nil {
		t.Fatalf("each site once: %v %v", err, panicked)
	}
	if panicked, _ := ask(reaskingTables); !strings.Contains(fmt.Sprint(panicked), "split t-reasking-tables asks about the site b of the pattern t-split-param twice") {
		t.Errorf("a site asked twice: %v", panicked)
	}
}

// stopKey is the key of the function that ends a context, in the context itself.
type stopKey struct{}

// cancelledSplit is a split whose Parts or Join, as in says, ends the context of the run
// (SplitCtx.Context) and unwinds with its error, as work that polls the context does.
func cancelledSplit(name, in string) *Split[*prog, table, *mod, *mods] {
	unwind := func(c SplitCtx) {
		c.Context().Value(stopKey{}).(context.CancelFunc)()
		panic(c.Context().Err())
	}
	return RegisterSplit(progIR, tableIR, modIR, modsIR, &Split[*prog, table, *mod, *mods]{Name: name,
		Labels: []string{"a"},
		Parts: func(c SplitCtx, p *prog) ([]table, []string, error) {
			if in == "Parts" {
				unwind(c)
			}
			return []table{{"a"}}, []string{"a"}, nil
		},
		Join: func(c SplitCtx, p *prog, ms []*mod) (*mods, error) {
			if in == "Join" {
				unwind(c)
			}
			return &mods{names: []string{"a"}, list: ms}, nil
		}})
}

var cancelledSplits = map[string]*Split[*prog, table, *mod, *mods]{
	"Parts": cancelledSplit("t-cancelled-parts", "Parts"),
	"Join":  cancelledSplit("t-cancelled-join", "Join"),
}

// TestSplitCancellation checks that a panic of a split's Parts or Join is the failure that
// Run.Recover makes of it, naming the split, as a panic of a pass is, and that it goes on without
// Run.Recover.
func TestSplitCancellation(t *testing.T) {
	cancellable := func() context.Context {
		ctx, stop := context.WithCancel(context.Background())
		t.Cleanup(stop)
		return context.WithValue(ctx, stopKey{}, stop)
	}
	in := &prog{tables: []string{"a"}}
	for where, s := range cancelledSplits {
		p := Each(s, Then(Of(build), Seq(modIR)))
		_, err := Execute(cancellable(), &Run{Recover: func(x any) error { return x.(error) }}, p, in)
		var se *StepError
		if !errors.As(err, &se) || se.Step != "each "+s.Name || !errors.Is(err, context.Canceled) {
			t.Errorf("%s: %v, want the cancellation of the split", where, err)
		}
		func() {
			defer func() {
				if x := recover(); x != context.Canceled {
					t.Errorf("%s: without Recover, recover() = %v", where, x)
				}
			}()
			Execute(cancellable(), &Run{}, p, in)
		}()
	}
}

// TestSplitDeclaresItsParameters checks that the check refuses a split whose parameter the registry
// does not know before any step runs, and that reading an undeclared parameter or asking about an
// undeclared pattern panics.
func TestSplitDeclaresItsParameters(t *testing.T) {
	builds = 0
	if _, err := run(t, &Run{}, Each(unregisteredTables, Then(Of(build), Seq(modIR))), &prog{tables: []string{"a"}}); err == nil || !strings.Contains(err.Error(), "split t-unregistered-tables reads the flag t-no-such-flag, which is not registered") {
		t.Errorf("an unregistered parameter: %v", err)
	}
	if builds != 0 {
		t.Error("a step ran before the check")
	}
	var panicked any
	func() {
		defer func() { panicked = recover() }()
		run(t, &Run{}, Each(undeclaredParam, Then(Of(build), Seq(modIR))), &prog{tables: []string{"a"}})
	}()
	if !strings.Contains(fmt.Sprint(panicked), "split t-undeclared-param reads the undeclared parameter t-split-param") {
		t.Errorf("an undeclared parameter: %v", panicked)
	}
	c := SplitCtx{split: splits["t-undeclared-param"]}
	func() {
		defer func() { panicked = recover() }()
		c.Allow(splitParam, nil)
	}()
	if !strings.Contains(fmt.Sprint(panicked), "split t-undeclared-param asks about the undeclared pattern t-split-param") {
		t.Errorf("an undeclared pattern: %v", panicked)
	}
}

// TestSplitDecisionsInStatsAndText checks that the statistics count the decisions of a split on a
// line of its own, and that the pipeline text lists its patterns, round-trips them and refuses a
// list that differs from the declaration.
func TestSplitDecisionsInStatsAndText(t *testing.T) {
	in := &prog{tables: []string{"a", "b", "c"}}
	veto := &recorder{veto: func(e Event) bool { return e.Step.Pattern && e.Seq == 2 }}
	st := NewStats()
	if _, err := run(t, &Run{Observers: []Observer{veto, st}}, decidingPipe(decidingTables), in); err != nil {
		t.Fatal(err)
	}
	got, ok := st.Instance("", "t-deciding-tables")
	want := InstanceStats{Instance: "t-deciding-tables", Split: true, Patterns: []PatternDecisions{{splitParam, Decisions{Applied: 2, Skipped: 1}}}}
	if !ok || !reflect.DeepEqual(got, want) {
		t.Errorf("stats %+v, want %+v", got, want)
	}
	if first := st.Instances()[0]; first.Instance != "t-deciding-tables" {
		t.Errorf("the split is not first: %+v", st.Instances())
	}
	p := decidingPipe(decidingTables)
	text := Describe(p).String()
	if !strings.Contains(text, "each t-deciding-tables[t-split-param] {\n") {
		t.Fatalf("text:\n%s", text)
	}
	d, err := Parse(text)
	if err != nil {
		t.Fatal(err)
	}
	if d.String() != text {
		t.Errorf("the text does not round-trip:\n%s", d.String())
	}
	if _, err := Resolve(d, p); err != nil {
		t.Errorf("resolve: %v", err)
	}
	for _, bad := range []string{"each t-deciding-tables {", "each t-deciding-tables[t-other] {"} {
		d, err := Parse(strings.Replace(text, "each t-deciding-tables[t-split-param] {", bad, 1))
		if err != nil {
			t.Fatal(err)
		}
		if _, err := Resolve(d, p); err == nil || !strings.Contains(err.Error(), "split t-deciding-tables lists the patterns") {
			t.Errorf("%s: %v", bad, err)
		}
	}
}

// TestSharedReplaysSplitDecisions checks that a Shared block around a split replays its decisions as
// the run without sharing makes them, and keys its result by the settings of the split.
func TestSharedReplaysSplitDecisions(t *testing.T) {
	body := Shared(wholeKey, decidingPipe(decidingTables))
	p := Fork(B("go", body), B("ts", body))
	in := &prog{tables: []string{"a", "b"}}
	shared, alone := NewStats(), NewStats()
	if _, err := run(t, &Run{Observers: []Observer{shared}}, p, in); err != nil {
		t.Fatal(err)
	}
	if _, err := run(t, &Run{Observers: []Observer{alone}, NoShare: true}, p, in); err != nil {
		t.Fatal(err)
	}
	if a, b := shared.Instances(), alone.Instances(); !reflect.DeepEqual(a, b) {
		t.Errorf("with sharing\n%+v,\nwithout\n%+v", a, b)
	}
	rs := &runner{r: &Run{}}
	off := &runner{r: &Run{Settings: settings(t, splitParam)}}
	x := body.n.(*sharedNode)
	e := &env{features: map[FeatureID]any{}}
	if rs.sharedKey(x, in, e, false) == off.sharedKey(x, in, e, false) {
		t.Error("the key of the shared block ignores the setting of the split")
	}
}

package print_test

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/runtime/engine"
	"syntaxir.dev/sxir/internal/testing/childexec"
	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/internal/testing/enginetest"
	sxirinput "syntaxir.dev/sxir/pkg/runtime/input"
	"syntaxir.dev/sxir/pkg/runtime/instrument"
	"syntaxir.dev/sxir/pkg/runtime/value"
)

func TestGeneratedGoProfile(t *testing.T) {
	t.Parallel()
	codegentest.NeedsBudgetControls(t)
	if testing.Short() {
		t.Skip("builds standalone generated profiling consumers")
	}
	dir := t.TempDir()
	write := func(name string, data []byte) {
		t.Helper()
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, data, 0644); err != nil {
			t.Fatal(err)
		}
	}
	write("go.mod", []byte(codegentest.GoMod("profilefixture")))
	for _, f := range []struct{ name, grammar, input, checks string }{
		{"plain", "type N = { Text string }\nrule main N = t:(part part) #atomic => N{Text: text($t)}\nrule part = \"a\"", "aa", `if s.Entered!=3||s.Calls!=3||s.Evals!=3||s.Skipped!=0{t.Fatal(s)};for _,r:=range s.Rules{if r.Rule=="part"&&(r.Calls!=2||r.Consumed!=2){t.Fatal(r)}}`},
		{"dispatch", "rule main = first / second\nrule first = \"a\"\nrule second = \"b\"", "b", `if s.Skipped!=1||s.Entered!=2{t.Fatal(s)};for _,r:=range s.Rules{if r.Rule=="first"&&(r.Calls!=0||r.Skipped!=1||len(r.SkipReasons)!=1||r.SkipReasons[0].Reason!="first-character"){t.Fatal(r)}}`},
		{"memo", "type N = { Text string }\nrule main = &part &part &part part\nrule part N = t:(letter) #atomic => N{Text: text($t)}\nrule letter = \"a\"", "a", `if s.MemoHits==0{t.Fatal("missing memo",s)}`},
		{"leftrec", "rule main = expr\nrule expr = expr \"a\" / \"a\"", "aaa", `if s.Evals<=s.Calls-s.MemoHits{t.Fatal("missing growth",s)}`},
		{"nocontext", "rule main = e \"!\" / w \"?\"\nrule e = e \"+\" w / w \"#\" / w\nrule w = l+\nrule l = [a-z]", "a?", `for _,r:=range s.Rules{if r.Rule=="w"&&(r.Evals!=2||r.MemoHits!=3){t.Fatal("off-cycle call in a growth",r)}}`},
		{"operators", "rule main = level(expr, product) \"+\" expr\nrule num = [0-9]+\nrule expr = #operators {operand num;level sum {infix left \"+\"};level product {infix left \"*\"}}", "1+2*3", ``},
		{"recover", "rule main = (first / second) #recover(skip=\"!\")\nrule first = \"a\"\nrule second = \"b\"", "!", `if s.Skipped!=2{t.Fatal(s)}`},
		{"unicode", "type N = { Text string }\nrule main N = t:(part part) #atomic => N{Text: text($t)}\nrule part = \"é\"", "éé", `for _,r:=range s.Rules{if r.Rule=="main"{n:=2;if unit==Bytes{n=4};if r.Consumed!=n{t.Fatal(r)}}}`},
		{"collision", "type Profile = { Text string }\ntype ProfileSnapshot = { Text string }\ntype RuleProfile = { Text string }\ntype Location = { Text string }\ntype CallSite = { Text string }\ntype SkipReason = { Text string }\ntype SkipReasonCount = { Text string }\ntype WithProfile = { Text string }\nrule main Profile = t:(part) #atomic => Profile{Text: text($t)}\nrule part WithProfile = t:(\"a\") #atomic => WithProfile{Text: text($t)}", "a", ``},
	} {
		if !codegentest.Sampled(f.name) {
			continue
		}
		g, err := parseTest(f.grammar)
		if err != nil {
			t.Fatal(f.name, err)
		}
		for _, route := range []string{"node", "direct", "convert"} {
			pkg := f.name + "_" + route
			opts := common.GenOptions{Package: pkg, Start: "main", Recognize: true, Observability: true, Types: route != "node", NoOpt: codegentest.ConvertIf(route == "convert")}
			codegentest.GeneratePackageIn(t, dir, "profilefixture", pkg, g, opts)
			typed := ""
			if opts.Types {
				typed = `operations=append(operations,func(opts ...ParseOption)(any,error){return ParseValue(INPUT,opts...)},func(opts ...ParseOption)(any,error){return ParseRuleValue("main",INPUT,opts...)})`
			}
			typed = strings.ReplaceAll(typed, "INPUT", fmt.Sprintf("%q", f.input))
			consumer := strings.NewReplacer("PACKAGE", pkg, "INPUT", fmt.Sprintf("%q", f.input), "CHECKS", f.checks, "TYPED", typed, "PLAIN", fmt.Sprint(f.name == "plain")).Replace(generatedProfileConsumer)
			write(pkg+"/profile_test.go", []byte(consumer))
			if f.name == "plain" {
				write(pkg+"/alloc_test.go", []byte(strings.ReplaceAll(generatedProfileAllocs, "PACKAGE", pkg)))
			}
		}
	}
	cmd := childexec.Command("go", "test", "-p", "4", "-race", "-count=1", "./...")
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("generated profiles: %v\n%s", err, out)
	}
	// The race detector drops pooled parsers at random, so allocations are counted without it.
	if codegentest.Sampled("plain") {
		cmd = childexec.Command("go", "test", "-count=1", "-run", "^TestProfileAllocs$", "./plain_node", "./plain_direct", "./plain_convert")
		cmd.Dir = dir
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("generated profile allocations: %v\n%s", err, out)
		}
	}
}

// generatedProfileAllocs checks that a profiled parse reuses the buffers of the profile's recorder:
// after the first, it allocates no more than a traced parse and its recorder.
const generatedProfileAllocs = `//go:build !race

package PACKAGE

import sxirruntime "syntaxir.dev/sxir/pkg/runtime"
import sxirinstrument "syntaxir.dev/sxir/pkg/runtime/instrument"
import "testing"
func TestProfileAllocs(t *testing.T){
 for _,unit:=range []PositionUnit{CodePoints,Bytes}{for op,parse:=range []func(...ParseOption){func(opts ...ParseOption){Parse("aa",opts...)},func(opts ...ParseOption){ParseRule("main","aa",opts...)},func(opts ...ParseOption){Recognize("aa",opts...)}}{
  var pr sxirinstrument.Profile;parse(WithUnit(unit),sxirruntime.WithProfile(&pr))
  profiled:=testing.AllocsPerRun(20,func(){parse(WithUnit(unit),sxirruntime.WithProfile(&pr))})
  traced:=testing.AllocsPerRun(20,func(){parse(WithUnit(unit),sxirruntime.WithTrace(func(sxirinstrument.TraceEvent){}))})
  if profiled>traced+1{t.Fatal("a profiled parse allocates more than its recorder over a traced one",op,unit,profiled,traced)}
 }}
}
`

// generatedProfileConsumer checks the profile of every operation against its events. In the plain
// fixture it also checks that the time of trace functions is not counted, with a bound that holds at
// any machine load: the profile's times lie within the parse, less the sleeps measured inside the
// trace function, so they are at most the parse's wall time less those sleeps.
const generatedProfileConsumer = `package PACKAGE

import sxirruntime "syntaxir.dev/sxir/pkg/runtime"
import sxirinstrument "syntaxir.dev/sxir/pkg/runtime/instrument"
import sxirvalue "syntaxir.dev/sxir/pkg/runtime/value"
import("context";"encoding/json";"fmt";"reflect";"sync";"testing";"time")
// sameValue reports whether two results are the same value: by sxirvalue.Equal for nodes, which
// reflect.DeepEqual does not compare across parses, and by reflect.DeepEqual otherwise.
func sameValue(a,b any)bool{if x,ok:=a.(sxirvalue.Node);ok{y,ok:=b.(sxirvalue.Node);return ok&&sxirvalue.Equal(x,y)};return reflect.DeepEqual(a,b)}
func TestProfile(t *testing.T){
 operations:=[]func(...ParseOption)(any,error){func(opts ...ParseOption)(any,error){return Parse(INPUT,opts...)},func(opts ...ParseOption)(any,error){return ParseRule("main",INPUT,opts...)},func(opts ...ParseOption)(any,error){return nil,Recognize(INPUT,opts...)}}
 TYPED
 for _,unit:=range []PositionUnit{CodePoints,Bytes}{for op,parse:=range operations{
  var pr sxirinstrument.Profile;var events []sxirinstrument.TraceEvent
  got,err:=parse(WithUnit(unit),sxirruntime.WithProfile(&pr),sxirruntime.WithTrace(func(e sxirinstrument.TraceEvent){events=append(events,e)}));expected,base:=parse(WithUnit(unit));if !sameValue(got,expected){t.Fatal("profile changed value")}
  if fmt.Sprint(err)!=fmt.Sprint(base){t.Fatal("error changed",err,base)}
  s:=pr.Snapshot();checkProfile(t,s,events)
  if op<2{CHECKS}
  if s.Parses!=1||s.Time<=0{t.Fatal(s)}
  bytes1,_:=json.Marshal(s);bytes2,_:=json.Marshal(pr.Snapshot());if string(bytes1)!=string(bytes2){t.Fatal("unstable snapshot")}
  if len(s.Rules)>0{s.Rules[0].Rule="mutated";if len(s.Rules[0].SkipReasons)>0{s.Rules[0].SkipReasons[0].Count=999}}
  if b,_:=json.Marshal(pr.Snapshot());string(b)!=string(bytes1){t.Fatal("snapshot aliases sink")}
  before:=pr.Snapshot();parse(WithUnit(unit),sxirruntime.WithProfile(&pr),sxirruntime.WithTrace(func(sxirinstrument.TraceEvent){t.Fatal("filtered event")}),sxirruntime.WithTraceFilter("absent"),sxirruntime.WithTraceMaxDepth(1));after:=pr.Snapshot()
  if after.Parses!=2||after.Calls!=2*before.Calls||after.Evals!=2*before.Evals||after.Skipped!=2*before.Skipped{t.Fatal("filter affected profile",before,after)}
  for i,r:=range after.Rules{if r.Repeats!=2*before.Rules[i].Repeats||r.MaxEvals!=before.Rules[i].MaxEvals{t.Fatal("history crossed invocation",r,before.Rules[i])}}
  saved:=pr.Snapshot();parse(sxirruntime.WithProfile(nil));if !reflect.DeepEqual(saved,pr.Snapshot()){t.Fatal("sink retained")}
  var reentrant sxirinstrument.Profile;once:=false;parse(sxirruntime.WithProfile(&reentrant),sxirruntime.WithTrace(func(sxirinstrument.TraceEvent){if !once{once=true;parse(sxirruntime.WithProfile(&reentrant))}}));re:=reentrant.Snapshot();if re.Parses!=2||re.Calls!=2*before.Calls{t.Fatal("reentrant state",re,before)}
  var aborted sxirinstrument.Profile;marker:=new(int);func(){defer func(){if recover()!=marker{t.Fatal("panic identity")}}();parse(sxirruntime.WithProfile(&aborted),sxirruntime.WithTrace(func(sxirinstrument.TraceEvent){panic(marker)}));t.Fatal("missing panic")}();a:=aborted.Snapshot();if a.Parses!=1||a.Entered!=1||a.Calls!=0||a.Evals!=0||a.Time!=0{t.Fatal("fabricated completion",a)}
  parse(sxirruntime.WithProfile(&aborted));a=aborted.Snapshot();if a.Parses!=2||a.Calls!=before.Calls||a.Entered!=before.Entered+1{t.Fatal("abort poisoned next parse",a)}
  var exitPanic sxirinstrument.Profile;func(){defer func(){if recover()!=marker{t.Fatal("exit panic identity")}}();parse(sxirruntime.WithProfile(&exitPanic),sxirruntime.WithTrace(func(e sxirinstrument.TraceEvent){if e.Kind==sxirinstrument.TraceExit{panic(marker)}}));t.Fatal("missing exit panic")}();if x:=exitPanic.Snapshot();x.Calls!=1{t.Fatal("exit panic lost completed call",x)}
  if PLAIN&&op==0{var timed sxirinstrument.Profile;var slept time.Duration;start:=time.Now();parse(sxirruntime.WithProfile(&timed),sxirruntime.WithTrace(func(e sxirinstrument.TraceEvent){if e.Rule=="part"{s:=time.Now();time.Sleep(time.Millisecond);slept+=time.Since(s)}}));limit:=time.Since(start)-slept;if slept<4*time.Millisecond{t.Fatal("trace function not called for every event of part",slept)};ts:=timed.Snapshot();if ts.Time>limit{t.Fatal("trace function time counted",ts.Time,limit)};for _,r:=range ts.Rules{if r.Time>limit||r.SelfTime>limit{t.Fatal("trace function time counted in a rule",r,limit)}}}
  ctx,cancel:=context.WithCancel(context.Background());cancel();var canceled sxirinstrument.Profile;parse(sxirruntime.WithProfile(&canceled),WithContext(ctx));if canceled.Snapshot().Entered!=0{t.Fatal("canceled call entered")}
  var wg sync.WaitGroup;for range 4{wg.Go(func(){var p sxirinstrument.Profile;parse(sxirruntime.WithProfile(&p));if p.Snapshot().Parses!=1{t.Error("concurrent isolation")}})};wg.Wait()
 }}
 var rejected sxirinstrument.Profile;_,rejectedError:=Parse("\x00",sxirruntime.WithProfile(&rejected));if rejectedError==nil{t.Fatal("invalid input accepted")};failedRoot:=false;for _,r:=range rejected.Snapshot().Rules{if r.Rule=="main"&&r.Failed==1{failedRoot=true}};if !failedRoot{t.Fatal("failed root unrecorded",rejected.Snapshot())}
 var nilProfile *sxirinstrument.Profile;if len(nilProfile.Snapshot().Rules)!=0{t.Fatal("nil snapshot")}
}
` + generatedProfileCheck

const generatedProfileCheck = `
func checkProfile(t *testing.T,s ProfileSnapshot,events []TraceEvent){
 t.Helper();entered,calls,evals,memo,skips:=0,0,0,0,0
 rows:=map[string][]TraceEvent{};for _,e:=range events{rows[e.Rule]=append(rows[e.Rule],e);switch e.Kind{case TraceEnter:entered++;case TraceExit:calls++;evals+=e.Evals;if e.Memo{memo++};case TraceSkipped:skips++}}
 if s.Entered!=entered||s.Calls!=calls||s.Evals!=evals||s.MemoHits!=memo||s.Skipped!=skips{t.Fatal("event totals",s,events)}
 rootExamined:=0;for _,e:=range events{if e.ReusedElements!=0{t.Fatal("generated parsers resume no repetitions",e)};if e.Kind==TraceExit&&e.Depth==1{rootExamined+=e.Examined-e.Pos}};if s.Examined!=rootExamined||s.ReusedElements!=0{t.Fatal("root totals",s,rootExamined)}
 if len(s.Hints())==0&&s.Calls>0{t.Fatal("no hints",s)}
 if len(s.Rules)!=len(rows){t.Fatal("row count",s)}
 for i,r:=range s.Rules{if i>0&&s.Rules[i-1].Rule>=r.Rule{t.Fatal("ordering",s)};n,m,f,c,ev,mm,sk:=0,0,0,0,0,0,0;for _,e:=range rows[r.Rule]{switch e.Kind{case TraceEnter:n++;case TraceSkipped:sk++;case TraceExit:c++;ev+=e.Evals;if e.Memo{mm++};if e.Matched{m++;f+=e.End-e.Pos}}};if r.Entered!=n||r.Calls!=c||r.Matched!=m||r.Failed!=c-m||r.Consumed!=f||r.Evals!=ev||r.MemoHits!=mm||r.Skipped!=sk{t.Fatal("row counters",r,rows[r.Rule])};x,w:=0,0;for _,e:=range rows[r.Rule]{if e.Kind!=TraceExit{continue};if e.Examined<e.Pos||e.Matched&&e.Examined<e.End{t.Fatal("examined end before the call or its match",e)};x+=e.Examined-e.Pos;if !e.Matched&&!e.Memo{w+=e.Examined-e.Pos}};if r.Examined!=x||r.Wasted!=w{t.Fatal("examined range",r,x,w)};if r.Time<0||r.SelfTime<0||r.Time<r.SelfTime{t.Fatal("time accounting",r)}}
}
`

// streamProfileConsumer parses the stream of each case in both units and prints the evaluations and the repeats of
// each rule.
const streamProfileConsumer = `package main

import (
	"fmt"
	"strings"

	"streamprofile/p"

	sxirruntime "syntaxir.dev/sxir/pkg/runtime"
	sxirinput "syntaxir.dev/sxir/pkg/runtime/input"
	sxirinstrument "syntaxir.dev/sxir/pkg/runtime/instrument"
)

func main() {
	for _, in := range []string{INPUTS} {
		for _, unit := range []sxirinput.PositionUnit{sxirinput.Bytes, sxirinput.CodePoints} {
			var prof sxirinstrument.Profile
			if err := p.ParseStream(strings.NewReader(in), func(p.Node) error { return nil }, sxirruntime.WithUnit(unit), sxirruntime.WithProfile(&prof)); err != nil {
				panic(err)
			}
			for _, r := range prof.Snapshot().Rules {
				fmt.Print(r.Rule, " ", r.Evals, "/", r.Repeats, " ")
			}
			fmt.Println()
		}
	}
}
`

// TestGeneratedStreamProfileMatchesEngine checks that the profile of a generated Go stream counts the repeats that
// the engine counts, also where a position in code points is not a byte offset: a lookahead evaluates rules past the
// commit point, whose counts must stay when the stream forgets those before it.
func TestGeneratedStreamProfileMatchesEngine(t *testing.T) {
	t.Parallel()
	codegentest.NeedsBudgetControls(t)
	const src = `@start
rule main = item* #stream $$
rule item = &(e+ "$") x / "a" / "$" / "あ" / [\u{FFFD}]
rule x = e
rule e = "a" / "あ" / [\u{FFFD}]
`
	g, err := parseTest(src)
	if err != nil {
		t.Fatal(err)
	}
	prog, err := enginetest.Compile(g, "main")
	if err != nil {
		t.Fatal(err)
	}
	inputs := []string{strings.Repeat("a", 3000) + "$", strings.Repeat("あ", 3000) + "$", strings.Repeat("aあ", 1500) + "$",
		// Invalid UTF-8: a byte of no sequence, and sequences cut after two of three and three of four bytes.
		strings.Repeat("\xff", 3000) + "$", strings.Repeat("a\xe3\x81", 1500) + "$", strings.Repeat("あ\xf0\x9f\x98", 1500) + "$"}
	var want, quoted []string
	for _, in := range inputs {
		quoted = append(quoted, strconv.Quote(in))
		for _, unit := range []sxirinput.PositionUnit{sxirinput.Bytes, sxirinput.CodePoints} {
			var lines []string
			for _, b := range []engine.Backend{engine.Closure, engine.Bytecode} {
				var prof instrument.Profile
				if err := prog.ParseStream(strings.NewReader(in), func(value.Node) error { return nil }, engine.WithBackend(b), engine.WithUnit(unit), engine.WithProfile(&prof)); err != nil {
					t.Fatal(err)
				}
				line := ""
				for _, r := range prof.Snapshot().Rules {
					line += fmt.Sprint(r.Rule, " ", r.Evals, "/", r.Repeats, " ")
				}
				lines = append(lines, line)
			}
			if lines[0] != lines[1] {
				t.Errorf("the closures count %s and the bytecode %s", lines[0], lines[1])
			}
			want = append(want, lines[0])
		}
	}
	dir := t.TempDir()
	codegentest.GeneratePackageIn(t, dir, "streamprofile", "p", g, common.GenOptions{Start: "main", Stream: true, Observability: true})
	for name, content := range map[string]string{
		"go.mod":  codegentest.GoMod("streamprofile"),
		"main.go": strings.Replace(streamProfileConsumer, "INPUTS", strings.Join(quoted, ", "), 1),
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	cmd := childexec.Command("go", "run", ".")
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("go run: %v\n%s", err, out)
	}
	got := strings.Split(strings.TrimSuffix(string(out), "\n"), "\n")
	if !slices.Equal(got, want) {
		t.Errorf("rule evaluations/repeats of the generated streams:\n%s\nof the engine:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	if !strings.Contains(want[0], "e 17996/14994 ") {
		t.Errorf("the lookahead repeats fewer evaluations than the test needs: %s", want[0])
	}
}

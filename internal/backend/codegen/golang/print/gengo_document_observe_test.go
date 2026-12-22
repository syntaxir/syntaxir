package print_test

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/testing/childexec"
	"syntaxir.dev/sxir/internal/testing/codegentest"
)

func TestGeneratedDocumentObservation(t *testing.T) {
	t.Parallel()
	codegentest.NeedsBudgetControls(t)
	if testing.Short() {
		t.Skip("builds standalone generated Document observation consumers")
	}
	dir := t.TempDir()
	write := func(name, data string) {
		t.Helper()
		p := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(p), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(data), 0644); err != nil {
			t.Fatal(err)
		}
	}
	// The library reports the teardown of each invocation and the examined end of each memo entry it
	// keeps or reuses to hooks that the consumers set.
	write("go.mod", codegentest.GoModAt("documentobserve", observedLib(t)))
	for _, f := range []struct{ name, grammar, input string }{
		{"plain", "type W = { Text string }\nrule main W = t:(part part part) #atomic => W{Text: text($t)}\nrule part W = t:([a-b]) #atomic => W{Text: text($t)}", "aaa"},
		{"list", "type W = { Text string }\nrule main []W = p:part+ => $p.Value\nrule part W = t:([a-b]) #atomic => W{Text: text($t)}", "aaa"},
		{"predicate", "type W = { Text string }\nvar x int\nrule main W = {x:=1} &part p:part {x==1} => $p\nrule part W = t:([a-z]) #atomic => W{Text: text($t)}", "a"},
		{"framed", "type W = { Text string }\ntype N = { Value W }\nrule main N = p:part => N{Value:$p}\nrule part W = t:([a-z]+) #atomic => W{Text: text($t)}", "abc"},
		{"memo", "type W = { Text string }\nrule main W = &part &part &part p:part => $p\nrule part W = t:(letter) #atomic => W{Text: text($t)}\nrule letter = \"a\"", "a"},
		{"leftrec", "type W = { Text string }\nrule main W = t:(expr) #atomic => W{Text: text($t)}\nrule expr W = t:(expr \"a\" / \"a\") #atomic => W{Text: text($t)}", "aaa"},
		{"dispatch", "type W = { Text string }\nrule main W = t:(first / second) #atomic => W{Text: text($t)}\nrule first W = t:(\"a\") #atomic => W{Text: text($t)}\nrule second W = t:(\"b\") #atomic => W{Text: text($t)}", "b"},
		{"recover", "type W = { Text string }\nrule main W = t:((first / second) #recover(skip=\"!\")) #atomic => W{Text: text($t)}\nrule first W = t:(\"a\") #atomic => W{Text: text($t)}\nrule second W = t:(\"b\") #atomic => W{Text: text($t)}", "!"},
		{"operators", "type W = { Text string }\ntype B = { Left Expr; Right Expr }\ntype Expr ~ W | B\nrule main Expr = l:level(expr, product) \"+\" r:expr => B{Left:$l,Right:$r}\nrule expr Expr = #operators {operand num;level sum {infix left \"+\" => B{Left:$lhs,Right:$rhs}};level product {infix left \"*\" => B{Left:$lhs,Right:$rhs}}}\nrule num W = t:([0-9]+) #atomic => W{Text: text($t)}", "1+2*3"},
		{"unicode", "type W = { Text string }\nrule main W = t:(part part part) #atomic => W{Text: text($t)}\nrule part W = t:(\"é\") #atomic => W{Text: text($t)}", "ééé"},
		{"integer", "type N = { Value int }\nrule main N = part => N{Value:7}\nrule part = \"a\"", "a"},
		{"boolean", "type N = { Value bool }\nrule main N = part => N{Value:true}\nrule part = \"a\"", "a"},
		{"string", "type N = { Value string }\nrule main N = part => N{Value:\"hello\"}\nrule part = \"a\"", "a"},
		{"nilvalue", "type W = { Text string }\nrule main *W = part => nil\nrule part W = t:(\"a\") #atomic => W{Text: text($t)}", "a"},
		// The start rule examines the whole input before calling part, whose own
		// examined end stays near its match.
		{"lookahead", "type W = { Text string }\nrule main W = &\"abcd\" p:part \"bcd\" => $p\nrule part W = t:(\"a\") #atomic => W{Text: text($t)}", "abcd"},
		// inner's memo result depends on its lookahead, which nothing after part reads again.
		{"innerlookahead", "type W = { Text string }\nrule main W = p:inner \"bcd\" => $p\nrule inner W = &\"abcd\" p:part => $p\nrule part W = t:(\"a\") #atomic => W{Text: text($t)}", "abcd"},
	} {
		if !codegentest.Sampled(f.name) {
			continue
		}
		g, err := parseTest(f.grammar)
		if err != nil {
			t.Fatal(f.name, err)
		}
		for _, route := range []string{"node", "direct", "convert"} {
			name := f.name + "_" + route
			options := common.GenOptions{Package: "reference", Start: "main", Document: true, Types: route != "node", Recognize: true, NoOpt: codegentest.ConvertIf(route == "convert")}
			ref, err := codegentest.GenerateCode(t, g, options)
			if err != nil {
				t.Fatal(name, err)
			}
			write(name+"/reference/parser.go", string(ref))
			options.Package = name
			options.Observability = true
			code, err := codegentest.GenerateCode(t, g, options)
			if err != nil {
				t.Fatal(name, err)
			}
			again, err := codegentest.GenerateCode(t, g, options)
			if err != nil || string(code) != string(again) {
				t.Fatal(name, "nondeterministic source", err)
			}
			write(name+"/parser.go", string(code))
			typed := ""
			if route != "node" {
				typed = `routes=append(routes,func(d *Document,opts ...ParseOption)(any,error){return d.ParseValue(opts...) });referenceRoutes=append(referenceRoutes,func(d *reference.Document)(any,error){return d.ParseValue()})`
			}
			consumer := strings.NewReplacer("PACKAGE", name, "INPUT", fmt.Sprintf("%q", f.input), "TYPED", typed, "PLAIN", fmt.Sprint(f.name == "plain"), "LOOKAHEAD", fmt.Sprint(f.name == "lookahead")).Replace(generatedDocumentObservationConsumer)
			if route == "node" {
				// Without typed values the generated NewDocument returns runtime.Document, an interface.
				consumer = strings.NewReplacer("*Document", "Document", "*reference.Document", "reference.Document").Replace(consumer)
			}
			write(name+"/observation_test.go", consumer+generatedProfileCheck)
		}
	}
	cmd := childexec.Command("go", "test", "-p", "4", "-race", "-count=1", "./...")
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("generated Document observation: %v\n%s", err, out)
	}
}

const generatedDocumentObservationConsumer = `package PACKAGE

import sxirrt "syntaxir.dev/sxir/pkg/runtime/libgo"
import sxirruntime "syntaxir.dev/sxir/pkg/runtime"
import sxirinstrument "syntaxir.dev/sxir/pkg/runtime/instrument"

import(
 "context"
 "encoding/json"
 "errors"
 "reflect"
 "sync"
 "testing"
 "unicode/utf8"
 reference "documentobserve/PACKAGE/reference"
)
var documentParserProbes []*sxirrt.X_observation
var documentProbeMu sync.Mutex
// examinedHook receives the examined end kept by each new memo entry, or reused by a memo hit, just before the call's exit.
var examinedHook func(rule string,pos,level,examined int,hit bool)
func init(){sxirrt.ProbeHook=recordDocumentProbe;sxirrt.ExaminedHook=recordExamined}
func recordExamined(rule string,pos,level,examined int,hit bool){if examinedHook!=nil{examinedHook(rule,pos,level,examined,hit)}}
type keptExamined struct{at int;event sxirinstrument.TraceEvent}
// checkExamined requires each exit that recorded a memo entry to report the entry's examined end.
var checkedExamined int
// wantExamined is the examined end an exit reports for a stored one: exactly the stored end, for a call that
// records an entry and for a hit alike.
func wantExamined(e sxirinstrument.TraceEvent,stored int)int{return stored}
func checkExamined(t *testing.T,events []sxirinstrument.TraceEvent,kept []keptExamined){t.Helper();checkedExamined+=len(kept);for _,k:=range kept{if k.at>=len(events){t.Fatal("examined end without exit",k)};e:=events[k.at];if e.Kind!=sxirinstrument.TraceExit||e.Rule!=k.event.Rule||e.Pos!=k.event.Pos||e.Level!=k.event.Level||e.Memo!=k.event.Memo||e.Examined!=wantExamined(e,k.event.Examined){t.Fatal("reported examined end differs from the kept one",e,k)}}}
func recordDocumentProbe(o *sxirrt.X_observation){documentProbeMu.Lock();defer documentProbeMu.Unlock();documentParserProbes=append(documentParserProbes,o)}
func released(t *testing.T){t.Helper();documentProbeMu.Lock();defer documentProbeMu.Unlock();for _,o:=range documentParserProbes{if o!=nil&&(o.X_trace!=nil||o.X_profiles!=nil||o.X_rules!=nil||len(o.X_stack)!=0){t.Fatal("observer references retained",o)}};documentParserProbes=nil}
func documentEqual(t *testing.T,a,b any){t.Helper();x,err:=json.Marshal(a);if err!=nil{t.Fatal(err)};y,err:=json.Marshal(b);if err!=nil{t.Fatal(err)};if string(x)!=string(y){t.Fatalf("value/diagnostic mismatch\n%s\n%s",x,y)}}
func scalarProfile(s sxirinstrument.ProfileSnapshot)sxirinstrument.ProfileSnapshot{s.Time=0;for i:=range s.Rules{s.Rules[i].Time=0;s.Rules[i].SelfTime=0};return s}
func eventStats(t *testing.T,d *Document,pr *sxirinstrument.Profile,events []sxirinstrument.TraceEvent){t.Helper();s:=pr.Snapshot();checkProfile(t,s,events);if st:=d.Stats();s.Parses!=1||st.Evaluated!=s.Evals||st.MemoHits!=s.MemoHits||st.ResumedElements!=s.ReusedElements{t.Fatal("Document stats differ from actual calls",d.Stats(),s,events)}}
func testInput()string{return INPUT}
func TestDocumentCalls(t *testing.T){
 routes:=[]func(*Document,...ParseOption)(any,error){func(d *Document,opts ...ParseOption)(any,error){return d.Parse(opts...)}}
 referenceRoutes:=[]func(*reference.Document)(any,error){func(d *reference.Document)(any,error){return d.Parse()}}
 TYPED
 for i,parse:=range routes{for _,unit:=range []PositionUnit{CodePoints,Bytes}{
  source:=testInput();d,err:=NewDocument(source,WithUnit(unit));if err!=nil{t.Fatal(err)};ref,err:=reference.NewDocument(source,reference.WithUnit(reference.PositionUnit(unit)));if err!=nil{t.Fatal(err)}
  run:=func(warm bool){t.Helper();var profile sxirinstrument.Profile;var events []sxirinstrument.TraceEvent;var kept []keptExamined;examinedHook=func(rule string,pos,level,examined int,hit bool){kept=append(kept,keptExamined{len(events),sxirinstrument.TraceEvent{Rule:rule,Pos:pos,Level:level,Examined:examined,Memo:hit}})};v,gotErr:=parse(d,sxirruntime.WithProfile(&profile),sxirruntime.WithTrace(func(e sxirinstrument.TraceEvent){events=append(events,e)}));examinedHook=nil;checkExamined(t,events,kept);if LOOKAHEAD{for _,e:=range events{if e.Kind==sxirinstrument.TraceExit&&e.Rule=="part"&&!e.Memo&&e.Examined>e.Pos+2{t.Fatal("call examined end includes its caller's lookahead",e)}}};want,wantErr:=referenceRoutes[i](ref);documentEqual(t,v,want);documentEqual(t,gotErr,wantErr);eventStats(t,d,&profile,events);if warm&&(len(events)!=2||events[1].Kind!=sxirinstrument.TraceExit||!events[1].Memo||events[1].Evals!=0||profile.Snapshot().Calls!=1){t.Fatal("warm parse replayed old calls",events,profile.Snapshot())};released(t)}
  run(false);run(true)
  _,size:=utf8.DecodeLastRuneInString(source);start,end:=utf8.RuneCountInString(source)-1,utf8.RuneCountInString(source);if unit==Bytes{start,end=len(source)-size,len(source)}
  if err:=d.Edit(start,end,source[len(source)-size:]);err!=nil{t.Fatal(err)};if err:=ref.Edit(start,end,source[len(source)-size:]);err!=nil{t.Fatal(err)}
  run(false);if PLAIN&&d.Stats().Reused==0{t.Fatal("unchanged prefix not reused")};run(true)
  for _,text:=range []string{"\x00",source}{n:=utf8.RuneCountInString(d.Text());if unit==Bytes{n=len(d.Text())};if err:=d.Edit(0,n,text);err!=nil{t.Fatal(err)};if err:=ref.Edit(0,n,text);err!=nil{t.Fatal(err)};run(false);run(true)}
  var warmProfile sxirinstrument.Profile;var warmEvents []sxirinstrument.TraceEvent;parse(d,sxirruntime.WithProfile(&warmProfile),sxirruntime.WithTrace(func(e sxirinstrument.TraceEvent){warmEvents=append(warmEvents,e)}),WithLimits(Limits{Compute:100000}));eventStats(t,d,&warmProfile,warmEvents)
  for _,marker:=range []any{new(int),sxirrt.X_fatal{errors.New("private fatal")},sxirrt.X_evalError{"private eval"},sxirrt.X_contextPanic{new(int)},sxirrt.X_tracePanic{new(int)}}{
  for _,controlled:=range []bool{false,true}{for _,kind:=range []sxirinstrument.TraceKind{sxirinstrument.TraceEnter,sxirinstrument.TraceExit}{
   var interrupted sxirinstrument.Profile;opts:=[]ParseOption{sxirruntime.WithProfile(&interrupted),sxirruntime.WithTrace(func(e sxirinstrument.TraceEvent){if e.Kind==kind{panic(marker)}})};if controlled{opts=append(opts,WithLimits(Limits{Compute:100000}))}
   func(){defer func(){if recover()!=marker{t.Fatal("callback panic changed")}}();parse(d,opts...);t.Fatal("callback did not panic")}();a:=interrupted.Snapshot();if a.Entered!=1||kind==sxirinstrument.TraceEnter&&a.Calls!=0||kind==sxirinstrument.TraceExit&&a.Calls!=1{t.Fatal("aborted counters",a)};released(t)
   var retry sxirinstrument.Profile;var events []sxirinstrument.TraceEvent;parse(d,sxirruntime.WithProfile(&retry),sxirruntime.WithTrace(func(e sxirinstrument.TraceEvent){events=append(events,e)}));eventStats(t,d,&retry,events);if events[len(events)-1].Memo{t.Fatal("panic retained root memo",events)}
  }}}
  ctx,cancel:=context.WithCancel(context.Background());v,err:=parse(d,WithContext(ctx),sxirruntime.WithTrace(func(e sxirinstrument.TraceEvent){if e.Kind==sxirinstrument.TraceEnter{cancel()}}));if v!=nil&&!reflect.ValueOf(v).IsZero()||!errors.Is(err,context.Canceled){t.Fatal("cancellation result",v,err)};released(t)
  var retry sxirinstrument.Profile;var events []sxirinstrument.TraceEvent;parse(d,sxirruntime.WithProfile(&retry),sxirruntime.WithTrace(func(e sxirinstrument.TraceEvent){events=append(events,e)}));eventStats(t,d,&retry,events);if events[len(events)-1].Memo{t.Fatal("cancel retained root memo",events)}
  before:=d.Stats();ctx,cancel=context.WithCancel(context.Background());cancel();parse(d,WithContext(ctx),sxirruntime.WithTrace(func(sxirinstrument.TraceEvent){t.Fatal("pre-canceled event")}));if d.Stats()!=before{t.Fatal("pre-admission canceled invocation changed stats")}
  released(t)
  length:=utf8.RuneCountInString(d.Text());if unit==Bytes{length=len(d.Text())};if err:=d.Edit(0,length,d.Text());err!=nil{t.Fatal(err)}
  v,err=parse(d,WithLimits(Limits{Compute:1}),sxirruntime.WithTrace(func(sxirinstrument.TraceEvent){}));var interrupted *LimitError;if v!=nil&&!reflect.ValueOf(v).IsZero()||!errors.As(err,&interrupted)||interrupted.Kind!=LimitCompute{t.Fatal("budget result",v,err)};released(t)
  retry=sxirinstrument.Profile{};events=nil;parse(d,sxirruntime.WithProfile(&retry),sxirruntime.WithTrace(func(e sxirinstrument.TraceEvent){events=append(events,e)}));eventStats(t,d,&retry,events);if events[len(events)-1].Memo{t.Fatal("budget interruption retained root memo",events)};released(t)
 }}
 if checkedExamined==0{t.Fatal("no memo examined end checked")}
}
// Observation must not change which results a Document keeps across edits.
func TestDocumentObservationKeepsReuse(t *testing.T){
 routes:=[]func(*Document,...ParseOption)(any,error){func(d *Document,opts ...ParseOption)(any,error){return d.Parse(opts...)}}
 referenceRoutes:=[]func(*reference.Document)(any,error){func(d *reference.Document)(any,error){return d.Parse()}}
 TYPED
 _=referenceRoutes
 for _,parse:=range routes{for _,unit:=range []PositionUnit{CodePoints,Bytes}{
  source:=testInput();observed,err:=NewDocument(source,WithUnit(unit));if err!=nil{t.Fatal(err)};plain,err:=NewDocument(source,WithUnit(unit));if err!=nil{t.Fatal(err)}
  step:=func(){t.Helper();var profile sxirinstrument.Profile;a,errA:=parse(observed,sxirruntime.WithProfile(&profile),sxirruntime.WithTrace(func(sxirinstrument.TraceEvent){}));b,errB:=parse(plain);documentEqual(t,a,b);documentEqual(t,errA,errB);if observed.Stats()!=plain.Stats(){t.Fatal("observation changed reuse",observed.Stats(),plain.Stats())}}
  step()
  var positions []int;for i:=range source{positions=append(positions,i)};positions=append(positions,len(source))
  for j,k:=range positions{if unit==CodePoints{k=j};if err:=observed.Edit(k,k,"");err!=nil{t.Fatal(err)};if err:=plain.Edit(k,k,"");err!=nil{t.Fatal(err)};step()}
 }}
 released(t)
}
func TestDocumentDefaultsAndIsolation(t *testing.T){
 var defaults sxirinstrument.Profile;var defaultEvents []sxirinstrument.TraceEvent;d,err:=NewDocument(testInput(),sxirruntime.WithProfile(&defaults),sxirruntime.WithTrace(func(e sxirinstrument.TraceEvent){defaultEvents=append(defaultEvents,e)}));if err!=nil{t.Fatal(err)}
 if defaults.Snapshot().Parses!=0||len(defaultEvents)!=0{t.Fatal("construction emitted calls")};d.Parse();if defaults.Snapshot().Parses!=1{t.Fatal("default profile unused")};n:=len(defaultEvents)
 // The options of a Parse add to the defaults, for that Parse only; nil options are ignored.
 var extra sxirinstrument.Profile;extraEvents:=0;d.Parse(sxirruntime.WithProfile(nil),sxirruntime.WithTrace(nil),sxirruntime.WithProfile(&extra),sxirruntime.WithTrace(func(sxirinstrument.TraceEvent){extraEvents++}))
 if defaults.Snapshot().Parses!=2||extra.Snapshot().Parses!=1||extraEvents==0||len(defaultEvents)-n!=extraEvents{t.Fatalf("invocation options do not add to the defaults: %d default parses, %d added, %d events, %d added",defaults.Snapshot().Parses,extra.Snapshot().Parses,len(defaultEvents)-n,extraEvents)}
 n,added:=len(defaultEvents),extraEvents;d.Parse();if defaults.Snapshot().Parses!=3||len(defaultEvents)<=n||extra.Snapshot().Parses!=1||extraEvents!=added{t.Fatal("invocation options kept as defaults")};released(t)
 makeDoc:=func()*Document{d,err:=NewDocument(testInput());if err!=nil{t.Fatal(err)};return d}
 var unfiltered sxirinstrument.Profile;makeDoc().Parse(sxirruntime.WithProfile(&unfiltered));for _,opts:=range [][]ParseOption{{sxirruntime.WithTraceFilter("unknown")},{sxirruntime.WithTraceMaxDepth(1)},{sxirruntime.WithTraceFilter("main")}}{var filtered sxirinstrument.Profile;opts=append(opts,sxirruntime.WithProfile(&filtered),sxirruntime.WithTrace(func(sxirinstrument.TraceEvent){}));makeDoc().Parse(opts...);if !reflect.DeepEqual(scalarProfile(unfiltered.Snapshot()),scalarProfile(filtered.Snapshot())){t.Fatal("profile depends on trace filter")}};released(t)
 var nested sxirinstrument.Profile;entered:=false;makeDoc().Parse(sxirruntime.WithProfile(&nested),sxirruntime.WithTrace(func(sxirinstrument.TraceEvent){if !entered{entered=true;other:=makeDoc();other.Parse(sxirruntime.WithProfile(&nested));Parse(testInput(),sxirruntime.WithProfile(&nested))}}));if nested.Snapshot().Parses!=3{t.Fatal("independent reentry lost")};released(t)
}
// A trace filter or depth limit given to one Parse replaces the Document's default for that Parse only.
// Each Parse follows an Edit of the whole text, so that it makes every call again.
func TestDocumentTraceSelection(t *testing.T){
 for _,unit:=range []PositionUnit{CodePoints,Bytes}{
  var events []sxirinstrument.TraceEvent;record:=sxirruntime.WithTrace(func(e sxirinstrument.TraceEvent){events=append(events,e)})
  full:=func(d *Document,opts ...ParseOption)[]sxirinstrument.TraceEvent{t.Helper();n:=len(d.Text());if unit==CodePoints{n=utf8.RuneCountInString(d.Text())};if err:=d.Edit(0,n,testInput());err!=nil{t.Fatal(err)};events=nil;d.Parse(opts...);return events}
  ref,err:=NewDocument(testInput(),WithUnit(unit),record);if err!=nil{t.Fatal(err)}
  d,err:=NewDocument(testInput(),WithUnit(unit),record,sxirruntime.WithTraceFilter("main"),sxirruntime.WithTraceMaxDepth(1));if err!=nil{t.Fatal(err)}
  top:=func(all []sxirinstrument.TraceEvent)(out []sxirinstrument.TraceEvent){for _,e:=range all{if e.Depth==1{out=append(out,e)}};return}
  for i,step:=range []struct{opts []ParseOption;want func([]sxirinstrument.TraceEvent)[]sxirinstrument.TraceEvent}{
   {nil,top},
   {[]ParseOption{sxirruntime.WithTraceFilter("no such rule")},func([]sxirinstrument.TraceEvent)[]sxirinstrument.TraceEvent{return nil}},
   {nil,top},
   {[]ParseOption{sxirruntime.WithTraceMaxDepth(0)},func(all []sxirinstrument.TraceEvent)[]sxirinstrument.TraceEvent{return all}},
   {nil,top},
  }{
   all:=full(ref);if len(top(all))==0||len(top(all))==len(all){t.Fatal("no call below the start rule",all)}
   got,want:=full(d,step.opts...),step.want(all)
   if len(got)!=len(want)||len(want)!=0&&!reflect.DeepEqual(got,want){t.Fatalf("Parse %d selected\n%v\nwant\n%v",i+1,got,want)}
  }
 }
 released(t)
}
func TestDocumentReentryRejected(t *testing.T){
 routes:=[]func(*Document,...ParseOption)(any,error){func(d *Document,opts ...ParseOption)(any,error){return d.Parse(opts...)}}
 referenceRoutes:=[]func(*reference.Document)(any,error){func(d *reference.Document)(any,error){return d.Parse()}}
 TYPED
 ref,err:=reference.NewDocument(testInput());if err!=nil{t.Fatal(err)}
 for i,parse:=range routes{
  for _,kind:=range []sxirinstrument.TraceKind{sxirinstrument.TraceEnter,sxirinstrument.TraceExit}{
  d,err:=NewDocument(testInput());if err!=nil{t.Fatal(err)}
  fresh,err:=NewDocument(testInput());if err!=nil{t.Fatal(err)};parse(fresh)
  var inner []error;text:=d.Text()
  v,gotErr:=parse(d,sxirruntime.WithTrace(func(e sxirinstrument.TraceEvent){if e.Kind!=kind||len(inner)!=0{return};for _,again:=range routes{_,err:=again(d);inner=append(inner,err);_,err=again(d,WithLimits(Limits{Depth: Unlimited}));inner=append(inner,err)};inner=append(inner,d.Edit(0,0,"x"))}))
  if len(inner)!=2*len(routes)+1{t.Fatal("callback did not run")}
  for _,err:=range inner{if !errors.Is(err,ErrDocumentBusy){t.Fatal("same-Document reentry was not rejected",err)}}
  want,wantErr:=referenceRoutes[i](ref);documentEqual(t,v,want);documentEqual(t,gotErr,wantErr)
  if d.Text()!=text{t.Fatal("rejected edit changed the text")}
  if d.Stats()!=fresh.Stats(){t.Fatal("rejected calls changed statistics",d.Stats(),fresh.Stats())}
  for j,again:=range routes{v,err:=again(d);want,wantErr:=referenceRoutes[j](ref);documentEqual(t,v,want);documentEqual(t,err,wantErr)}
  if err:=d.Edit(0,0,"");err!=nil{t.Fatal("edit after parse",err)}
  func(){defer func(){recover()}();parse(d,sxirruntime.WithTrace(func(sxirinstrument.TraceEvent){panic("stop")}))}()
  if _,err:=parse(d);errors.Is(err,ErrDocumentBusy){t.Fatal("callback panic left the Document busy")}
  if err:=d.Edit(0,0,"");err!=nil{t.Fatal(err)};parse(d,WithLimits(Limits{Compute:1}))
  if _,err:=parse(d);errors.Is(err,ErrDocumentBusy){t.Fatal("budget interruption left the Document busy")}
  }
 }
 released(t)
}
func TestDocumentConcurrentIsolation(t *testing.T){var wg sync.WaitGroup;for range 4{wg.Go(func(){d,err:=NewDocument(testInput());if err!=nil{t.Error(err);return};var profile sxirinstrument.Profile;d.Parse(sxirruntime.WithProfile(&profile));d.Parse(sxirruntime.WithProfile(&profile));if profile.Snapshot().Parses!=2{t.Error("independent profile not accumulated")}})};wg.Wait();released(t)}
`

// observedLib returns a copy of the library that calls ProbeHook when an invocation starts
// observing and ExaminedHook with the examined end each memo entry keeps or reuses. The entries hold
// offsets, and the hook reports them as positions, as the exit event of the trace does.
func observedLib(t *testing.T) string {
	t.Helper()
	replace := func(src, old, new string, count int) string {
		if strings.Count(src, old) != count {
			t.Fatalf("runtime anchor changed: %q", old)
		}
		return strings.ReplaceAll(src, old, new)
	}
	patch, check := codegentest.GoLibPatch(t, func(name, src string) string {
		switch name {
		case "document.go", "typed_document.go":
			// The probe sees the observation that the parse and its budget control hold, between its
			// creation and the release that must clear it (released).
			const release = "\n\tdefer p.releaseObservation()"
			return replace(src, release, "\n\tif ProbeHook != nil {\n\t\tProbeHook(p.Observation)\n\t}"+release, 1)
		case "call_exec.go":
			// The printed calls name the stored entry entry and the reused entry e.
			// The node store records the examined input in a Document and in an observed parse from
			// scratch alike; the hook keeps the Document's. The typed store is the one of the Document
			// call, the only typed call that records a positional rule's entry as pinned. Each store is
			// printed twice: in the call and in the skip of a call by a failure summary (skipMemoized,
			// skipTypedDocument), which stores the entry that the call would store.
			stores := []string{"if p.Document != nil {\n\t\t\t\t\tentry.examined, entry.from, entry.pinned = uint32(p.docExamined), int32(p.docLow), false\n",
				"\t\t\tentry.examined, entry.from, entry.pinned = uint32(p.docExamined), int32(p.docLow), false\n\t\t\tif r.Positional"}
			// The node runtime's hit is the one that moves the entry in a Document (documentMove); the typed
			// runtime's is the one that moves its value (typedMove).
			hits := []string{"p.documentMove(e)) && !p.insertsRule(r) {\n\t\tp.Observation.memoHit()\n\t\tif p.track {\n\t\t\t", "typedMove(e) && !p.insertsRule(r.Rule) {\n\t\tp.Observation.memoHit()\n\t\t"}
			keep := "ExaminedHook(r.Name, p.position(start), min, p.position(p.docExamined), false); "
			for _, old := range stores {
				at := strings.Index(old, "entry.")
				src = replace(src, old, old[:at]+keep+old[at:], 2)
			}
			for _, before := range hits {
				old := before + "p.documentTouch(int(e.examined))\n"
				src = replace(src, old, old+"ExaminedHook(r.Name, p.position(start), min, p.position(int(e.examined)), true)\n", 1)
			}
		}
		return src
	})
	hooks := map[string]string{"zz_hooks.go": `package libgo

var ProbeHook func(*observation)
var ExaminedHook = func(rule string, pos, level, examined int, hit bool) {}
`}
	lib := codegentest.LibCopyWith(t, patch, hooks)
	check()
	return lib
}

package print_test

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen"
	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/testing/childexec"
	"syntaxir.dev/sxir/internal/testing/codegentest"
)

func TestGeneratedGoBudgetControls(t *testing.T) {
	t.Parallel()
	codegentest.NeedsBudgetControls(t)
	if testing.Short() {
		t.Skip("builds generated budget-control consumers")
	}
	g, err := parseTest(`type Word = { Text string }

rule main Word = t:("a"* "é") #atomic => Word{Text: text($t)}

rule recovering Word = t:(("a"* "é") #recover(skip="?")) #atomic => Word{Text: text($t)}

rule predicate Word = t:(!("a"* "é") "a"* "b") #atomic => Word{Text: text($t)}`)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte(codegentest.GoMod("workfixture")), 0644); err != nil {
		t.Fatal(err)
	}
	for _, convert := range []bool{false, true} {
		pkg := fmt.Sprintf("budget_%v", convert)
		code, err := codegentest.GenerateCode(t, g, common.GenOptions{Package: pkg, Start: "main", Types: true, Recognize: true, NoOpt: codegentest.ConvertIf(convert)})
		if err != nil {
			t.Fatal(err)
		}
		path := filepath.Join(dir, pkg)
		if err := os.Mkdir(path, 0755); err != nil {
			t.Fatal(err)
		}
		fixture := strings.ReplaceAll(generatedGoBudgetConsumer, "PACKAGE", pkg)
		for name, data := range map[string][]byte{"parser.go": code, "budget_test.go": []byte(fixture)} {
			if err := os.WriteFile(filepath.Join(path, name), data, 0644); err != nil {
				t.Fatal(err)
			}
		}
	}
	cmd := childexec.Command("go", "test", "-count=1", "./...")
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("generated budget controls: %v\n%s", err, out)
	}
}

const generatedGoBudgetConsumer = `package PACKAGE

import sxirrt "syntaxir.dev/sxir/pkg/runtime/libgo"
import sxirruntime "syntaxir.dev/sxir/pkg/runtime"
import("context";"errors";"fmt";"reflect";"strings";"sync";"testing";"time")

type invocation struct{name string; call func(string,...ParseOption)(any,error)}
func routes() []invocation {return []invocation{
 {"Node",func(s string,o ...ParseOption)(any,error){v,e:=Parse(s,o...);return v,e}},
 {"named Node",func(s string,o ...ParseOption)(any,error){v,e:=ParseRule("main",s,o...);return v,e}},
 {"Value",func(s string,o ...ParseOption)(any,error){v,e:=ParseValue(s,o...);return v,e}},
 {"named value",func(s string,o ...ParseOption)(any,error){return ParseRuleValue("main",s,o...)}},
 {"recognize",func(s string,o ...ParseOption)(any,error){return nil,Recognize(s,o...)}},
}}
func isZero(v any) bool{return v==nil || reflect.ValueOf(v).IsZero()}
func TestControls(t *testing.T){
 ctx,cancel:=context.WithCancel(context.Background());cancel()
 expired,stop:=context.WithDeadline(context.Background(),time.Unix(0,0));defer stop()
 input:=strings.Repeat("a",300)+"é"
 for _,r:=range routes(){for _,unit:=range []PositionUnit{CodePoints,Bytes}{t.Run(r.name+string(rune('0'+unit)),func(t *testing.T){
  calls:=0;option:=func(o *sxirruntime.ParseOptions){calls++;o.Unit=unit}
  v,err:=r.call(input,option)
  if err!=nil || calls!=1 {t.Fatalf("baseline callbacks=%d err=%v",calls,err)}
  before:=v
  for _,c:=range []context.Context{ctx,expired}{
   v,err=r.call(input,option,WithContext(c));if !isZero(v) || !errors.Is(err,c.Err()){t.Fatalf("pre-cancel value=%v err=%v",v,err)}
  }
  for range 1{
   limit:=func(n uint64) ParseOption {return WithLimits(Limits{Compute:n})}
   lo,hi:=uint64(1),uint64(1<<20)
   if _,err=r.call(input,WithUnit(unit),limit(hi));err!=nil{t.Fatal(err)}
   for lo<hi {mid:=lo+(hi-lo)/2;_,e:=r.call(input,WithUnit(unit),limit(mid));if e==nil{hi=mid}else if errors.Is(e,ErrLimit){lo=mid+1}else{t.Fatal(e)}}
   if lo<=1 {t.Fatal("spend not charged")}
   v,err=r.call(input,WithUnit(unit),limit(lo));if err!=nil{t.Fatalf("exact ceiling=%d: %v",lo,err)}
   v,err=r.call(input,WithUnit(unit),limit(lo-1));var exhausted *LimitError
   if !isZero(v) || !errors.As(err,&exhausted) || !errors.Is(err,ErrLimit){t.Fatalf("one short value=%v err=%v",v,err)}
   // The check that stops the parse reports the units counted, past the limit by at most K + B
   // (spec/runtime/parsing.md, Checks and Interruptions), and requests nothing.
   if exhausted.Limit!=lo-1 || exhausted.Requested!=0 || exhausted.Used<=exhausted.Limit || exhausted.Used-exhausted.Limit>4096+4096 {t.Fatalf("check metadata: %+v",exhausted)}
   if exhausted.Kind!=LimitCompute {t.Fatalf("wrong counter: %+v",exhausted)}
  }
  if _,err=r.call(input,option,WithLimits(Limits{}),WithContext(nil));err!=nil{t.Fatal("retry",err)}
  _=before
 })}}
}
// MaxInput bounds the input in the position unit for every entry point: zero and Unlimited set no
// bound, an input of exactly MaxInput units parses, and a longer one fails with the LimitInput kind
// and its length, before any parsing.
func TestMaxInput(t *testing.T){
 input:=strings.Repeat("a",300)+"é"
 for _,r:=range routes(){for _,unit:=range []PositionUnit{CodePoints,Bytes}{t.Run(r.name+string(rune('0'+unit)),func(t *testing.T){
  n:=uint64(301);if unit==Bytes{n=302}
  for _,max:=range []uint64{0,Unlimited,n,n+1}{
   if _,err:=r.call(input,WithUnit(unit),WithLimits(Limits{Input:max}));err!=nil{t.Fatalf("MaxInput %d: %v",max,err)}
  }
  v,err:=r.call(input,WithUnit(unit),WithLimits(Limits{Input:n-1}));var le *LimitError
  if !isZero(v) || !errors.As(err,&le) || !errors.Is(err,ErrLimit){t.Fatalf("one over: value=%v err=%v",v,err)}
  if le.Kind!=LimitInput || le.Limit!=n-1 || le.Requested!=n || le.Used!=0 {t.Fatalf("metadata: %+v",le)}
  if want:=fmt.Sprintf("parse input limit exceeded: limit %d, length %d",n-1,n);err.Error()!=want{t.Fatalf("text %q, want %q",err.Error(),want)}
  ctx,cancel:=context.WithCancel(context.Background());cancel()
  if _,err=r.call(input,WithUnit(unit),WithContext(ctx),WithLimits(Limits{Input:1}));!errors.Is(err,ErrLimit){t.Fatalf("checked before the context: %v",err)}
 })}}
}
func TestValidationAndOptions(t *testing.T){
 ctx,cancel:=context.WithCancel(context.Background());cancel()
 for _,r:=range routes(){
  _,err:=r.call("?",WithContext(ctx),WithLimits(Limits{Depth: Unlimited}));if err==nil || !strings.Contains(err.Error(),"unlimited depth"){t.Fatalf("configuration precedence: %v",err)}
  sentinel:=new(int)
  func(){defer func(){if got:=recover();got!=sentinel{t.Fatalf("option panic %v",got)}}();r.call("?",func(*sxirruntime.ParseOptions){panic(sentinel)})}()
 }
 for _,call:=range []func()error{func()error{_,e:=ParseRule("missing","?",WithContext(ctx));return e},func()error{_,e:=ParseRuleValue("missing","?",WithContext(ctx));return e}} {
  err:=call();if err==nil || errors.Is(err,context.Canceled) {t.Fatalf("name validation: %v",err)}
 }
 for _,r:=range routes(){
  calls:=0
  option:=func(o *sxirruntime.ParseOptions){calls++;o.Limits=Limits{Compute:100000}}
  _,err:=r.call("é",WithContext(ctx),WithContext(context.Background()),WithLimits(Limits{Compute:1}),option)
  if err!=nil || calls!=1 {t.Fatalf("last effective options: %v, callbacks %d",err,calls)}
 }
}
type panicContext struct{context.Context;value any;calls,after int}
func(c *panicContext)Done() <-chan struct{}{return make(chan struct{})}
func(c *panicContext)Err()error{c.calls++;if c.calls>=c.after{panic(c.value)};return nil}
func TestPanicAndReuse(t *testing.T){
 for _,r:=range routes(){for _,after:=range []int{1,3,6}{
  marker:=new(int);ctx:=&panicContext{Context:context.Background(),value:marker,after:after}
  func(){defer func(){if got:=recover();got!=marker{t.Fatalf("%s context panic after %d: %v",r.name,after,got)}}();r.call(strings.Repeat("a",10000)+"é",WithContext(ctx))}()
  before:=ctx.calls
  if _,err:=r.call("é");err!=nil{t.Fatal(err)}
  if ctx.calls!=before{t.Fatal("context retained across pooled retry")}
 }}
}
func TestFatalNotRecovered(t *testing.T){
 input:=strings.Repeat("a",10000)+"b"
 for _,name:=range []string{"recovering","predicate"}{for _,ast:=range []bool{false,true}{
  var v any;var err error
  if ast{v,err=ParseRuleValue(name,input,WithUnit(Bytes),WithLimits(Limits{Compute:40}))}else{v,err=ParseRule(name,input,WithUnit(Bytes),WithLimits(Limits{Compute:40}))}
  if !isZero(v)||!errors.Is(err,ErrLimit){t.Fatalf("%s ast=%v swallowed interruption value=%v err=%v",name,ast,v,err)}
 }}
}
// counting returns a parser that counts logical compute units under the compute limit limit (none for
// zero), as a parse with limit controls does.
func counting(p *sxirrt.Parser,limit uint64)*sxirrt.Parser{p.X_startUnits(sxirrt.X_parseOptions{X_controls:true,X_unitsLimit:limit});return p}
func TestStringAndMalformedTextBudget(t *testing.T){
 text:=strings.Repeat("a",300)+"é"
 // A comparison counts the bytes of the shorter string, and a concatenation the bytes of the string it
 // builds (spec/runtime/parsing.md, Compute Units).
 p:=counting(&sxirrt.Parser{},0)
 for op,want:=range map[int]any{sxirrt.OpEq:true,sxirrt.OpNe:false,sxirrt.OpLt:false,sxirrt.OpLe:true,sxirrt.OpGt:false,sxirrt.OpGe:true,sxirrt.OpAdd:text+text}{
  got,f:=p.ActionBinary(op,text,strings.Clone(text))
  if f!=nil || !reflect.DeepEqual(got,want){t.Fatalf("string op %d: %v (failure %v) want %v",op,got,f,want)}
 }
 if want:=uint64(6*len(text)+2*len(text));p.Units!=want{t.Fatalf("string operations counted %d units, not %d",p.Units,want)}
 // The check after the sized event stops the parse past a limit.
 for _,invoke:=range []func(*sxirrt.Parser){
  func(p *sxirrt.Parser){p.ActionBinary(sxirrt.OpEq,text,strings.Clone(text))},
  func(p *sxirrt.Parser){p.ActionBinary(sxirrt.OpAdd,text,text)},
  func(p *sxirrt.Parser){p.X_unitLen(text)},
 }{
  p:=counting(&sxirrt.Parser{},127)
  func(){defer func(){f,ok:=recover().(sxirrt.X_fatal);if !ok || !errors.Is(f.X_err,ErrLimit){t.Fatal("string units not checked",f)}}();invoke(p)}()
 }
 // Measuring a text in position units counts its bytes, in either position unit.
 p=counting(&sxirrt.Parser{},0)
 if p.X_unitLen(text)!=301 || p.Units!=uint64(len(text)){t.Fatalf("unit length counted %d units, not %d",p.Units,len(text))}
 // Preparing a malformed source and slicing its texts count nothing: preparing the input is linear
 // once, and the Input limit bounds it.
 malformed:=strings.Repeat("\xff",300)
 p=counting(&sxirrt.Parser{},1)
 p.X_setSource(malformed,CodePoints)
 if got:=p.Text(0,300);got!=strings.Repeat("\ufffd",300){t.Fatal("normalized text mismatch")}
 if got:=p.Text(1,299);got!=strings.Repeat("\ufffd",298){t.Fatal("normalized substring mismatch")}
 if p.Units!=0{t.Fatalf("the text of a normalized source counted %d units",p.Units)}
}

func TestFailureDiagnosticsBounded(t *testing.T){
 input:="?"+strings.Repeat("\n",6000)
 for _,r:=range routes(){for _,steps:=range []bool{false,true}{
  limits:=Limits{Compute:128};if steps{limits=Limits{Compute:128}}
  v,err:=r.call(input,WithUnit(Bytes),WithLimits(limits))
  // The line and column of the error are resolved when the caller reads it, outside the parse,
  // and count no compute unit (spec/runtime/parsing.md, Compute Units).
  var syntax *SyntaxError
  if !isZero(v) || !errors.As(err,&syntax) || errors.Is(err,ErrLimit) || syntax.Line!=1{t.Errorf("%s steps=%v early-failure diagnosis counted units: %v %v",r.name,steps,v,err)}
  if _,err=r.call("é");err!=nil{t.Fatal("retry after diagnostic interruption",err)}
 }}
}
func TestLineDiagnosticsCountNothing(t *testing.T){
 // The line and column of an error are resolved outside the parse and count nothing, under any limit.
 for _,unit:=range []PositionUnit{Bytes,CodePoints}{
  input:=strings.Repeat("é\n",300)
  p:=&sxirrt.Parser{};p.X_setSource(input,unit)
  counting(p,1)
  e:=p.MakeError(p.X_n-1,nil)
  if e.Line!=300 || e.Col!=map[PositionUnit]int{Bytes:3,CodePoints:2}[unit]{t.Fatal("line coordinate changed",e)}
  if p.Units!=0{t.Errorf("the line of an error counted %d units",p.Units)}
 }
}

func TestConcurrentLimits(t *testing.T){
 var wg sync.WaitGroup
 for worker:=0;worker<8;worker++{wg.Go(func(){for repeat:=0;repeat<8;repeat++{for _,r:=range routes(){
  if _,err:=r.call("é",WithLimits(Limits{Compute:10000}));err!=nil{t.Error(err)}
  if _,err:=r.call(strings.Repeat("a",1000)+"é",WithLimits(Limits{Compute:3}));!errors.Is(err,ErrLimit){t.Errorf("independent limit: %v",err)}
 }}})};wg.Wait()
}
`

func TestGeneratedGoConversionBudget(t *testing.T) {
	t.Parallel()
	codegentest.NeedsBudgetControls(t)
	if testing.Short() {
		t.Skip("builds generated conversion consumers")
	}
	g, err := parseTest(`type Leaf = { Text string }

type Branch = {
    Leaves []Leaf
}

rule main = xs:(x:leaf)+ => Branch{Leaves: map($xs, (x) => x.$x)}

rule leaf Leaf = t:("é") #atomic => Leaf{Text: text($t)}`)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte(codegentest.GoMod("codegentest")), 0644); err != nil {
		t.Fatal(err)
	}
	pkg := "conversion"
	codegentest.GeneratePackage(t, dir, pkg, g, common.GenOptions{Start: "main", Types: true, NoOpt: codegentest.ConvertIf(true)})
	fixture := strings.ReplaceAll(generatedGoConversionConsumer, "PACKAGE", pkg)
	if err := os.WriteFile(filepath.Join(dir, pkg, "conversion_test.go"), []byte(fixture), 0644); err != nil {
		t.Fatal(err)
	}
	cmd := childexec.Command("go", "test", "-count=1", "./...")
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("generated conversion spend: %v\n%s", err, out)
	}
}

const generatedGoConversionConsumer = `package PACKAGE

import sxirrt "syntaxir.dev/sxir/pkg/runtime/libgo"
import sxirvalue "syntaxir.dev/sxir/pkg/runtime/value"
import("context";"errors";"math";"reflect";"strings";"testing";"codegentest/PACKAGE/types")
// leastLimit returns the least compute limit under which parse does not stop with a compute limit.
func leastLimit(t *testing.T,parse func(...ParseOption)error)uint64{
 t.Helper()
 limited:=func(n uint64)bool{err:=parse(WithLimits(Limits{Compute:n}));if err!=nil && !errors.Is(err,ErrLimit){t.Fatal(err)};return err!=nil}
 hi:=uint64(1);for limited(hi){hi*=2}
 lo:=uint64(1);for lo<hi{mid:=lo+(hi-lo)/2;if limited(mid){lo=mid+1}else{hi=mid}}
 return lo
}
func TestConversionVisits(t *testing.T){
 h,err:=Parse(strings.Repeat("é",100));if err!=nil{t.Fatal(err)}
 n,_:=sxirvalue.StoredOf(h)
 // Converting a result under a memory limit observes it and builds the same values.
 for _,c:=range []*sxirrt.BudgetControl{nil,sxirrt.X_newBudgetControl(Limits{Memory:math.MaxInt64})}{
  a:=astConv{control:c};v:=a.toTypeBranch(n)
  if v==nil || len(v.Leaves)!=100{t.Fatal("conversion failed")}
 }
 // It observes the context of the parse every 256 steps: converting 100 leaves takes 202 (the branch,
 // its list, and each list edge and leaf), which reach no observation, and 200 leaves take 402, which
 // reach one.
 ctx,cancel:=context.WithCancel(context.Background());cancel()
 c,done:=sxirrt.X_conversionControl(ctx,nil)
 (&astConv{control:c}).toTypeBranch(n)
 done()
 h,err=Parse(strings.Repeat("é",200));if err!=nil{t.Fatal(err)}
 n,_=sxirvalue.StoredOf(h)
 c,done=sxirrt.X_conversionControl(ctx,nil);defer done()
 func(){defer func(){f,ok:=recover().(sxirrt.X_fatal);if !ok || !errors.Is(f.X_err,context.Canceled){t.Fatalf("conversion poll: %+v",f)}}();(&astConv{control:c}).toTypeBranch(n)}()
}
func TestParseConversionSharesCounter(t *testing.T){
 input:=strings.Repeat("é",100)
 // Converting the result counts no unit (spec/runtime/parsing.md, Compute Units): ParseValue needs the
 // least limit that Parse needs.
 node:=leastLimit(t,func(o ...ParseOption)error{_,e:=Parse(input,o...);return e})
 value:=leastLimit(t,func(o ...ParseOption)error{_,e:=ParseValue(input,o...);return e})
 if node<=1 || value!=node{t.Fatalf("ParseValue needs %d units, Parse %d",value,node)}
 o:=sxirrt.X_parseOptions{X_expectations: true, X_controls: true, X_maxDepth:sxirGrammar.X_maxDepth,X_limits:Limits{Compute:node}}
 retained,err:=sxirrt.RunParseConverted(rules[0],input,o,func(n *sxirrt.StoredNode,c *sxirrt.BudgetControl,parseErr error)*types.Branch{return (&astConv{control:c}).toTypeBranch(n)})
 if err!=nil || retained==nil{t.Fatal(err)}
 snapshot:=*retained.Leaves[0]
 for _,limit:=range []uint64{node-1,node}{
  o.X_limits.Compute=limit
  got,err:=sxirrt.RunParseConverted(rules[0],input,o,func(n *sxirrt.StoredNode,c *sxirrt.BudgetControl,parseErr error)*types.Branch{return (&astConv{control:c}).toTypeBranch(n)})
  if limit==node {if err!=nil || len(got.Leaves)!=100{t.Fatal("exact parse ceiling",err)}}else if got!=nil || !errors.Is(err,ErrLimit){t.Fatalf("result leaked at %d: %v %v",limit,got,err)}
 }
 if !reflect.DeepEqual(*retained.Leaves[0],snapshot){t.Fatal("earlier result was overwritten")}
 // Cancellation raised inside conversion is surfaced at the same outer boundary.
 ctx,cancel:=context.WithCancel(context.Background());o.SetContext(ctx);o.X_limits=Limits{}
 v,err:=sxirrt.RunParseConverted(rules[0],input,o,func(n *sxirrt.StoredNode,c *sxirrt.BudgetControl,parseErr error)*types.Branch{cancel();c.Check();return (&astConv{control:c}).toTypeBranch(n)})
 if v!=nil || !errors.Is(err,context.Canceled){t.Fatalf("conversion cancellation: %v %v",v,err)}
 if _,err:=ParseValue(input);err!=nil{t.Fatal("retry",err)}
}
`

func TestGeneratedGoBudgetControlNameCollisions(t *testing.T) {
	t.Parallel()
	if testing.Short() {
		t.Skip("builds generated public-name collision consumers")
	}
	g, err := parseTest(`type Limits = { Text string }

type Limits_ = { Text string }

type LimitError = {
    Value Limits
}

type LimitKind ~ Limits

type WithContext ~ Limits

type WithLimits ~ Limits

type ErrLimit ~ Limits

type LimitCompute ~ Limits

type LimitInput ~ Limits

rule main Limits = t:("é") #atomic => Limits{Text: text($t)}`)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte(codegentest.GoMod("budgetcollision")), 0644); err != nil {
		t.Fatal(err)
	}
	for _, convert := range []bool{false, true} {
		pkg := fmt.Sprintf("collision_%v", convert)
		opts := common.GenOptions{Package: pkg, Module: "budgetcollision/" + pkg, Lib: common.LibImport, Start: "main", Types: true, NoOpt: codegentest.ConvertIf(convert)}
		files, err := codegentest.Generate(t, g, opts)
		if err != nil {
			t.Fatal(err)
		}
		again, err := codegentest.Generate(t, g, opts)
		if err != nil || !slices.EqualFunc(files, again, func(a, b common.GeneratedFile) bool {
			return a.Path == b.Path && string(a.Content) == string(b.Content)
		}) {
			t.Fatal("unstable generation")
		}
		fixture := strings.ReplaceAll(generatedGoBudgetCollisionConsumer, "PACKAGE", pkg)
		files = append(files, common.GeneratedFile{Path: "consumer_test.go", Content: []byte(fixture)})
		for _, f := range files {
			path := filepath.Join(dir, pkg, filepath.FromSlash(f.Path))
			if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, f.Content, 0644); err != nil {
				t.Fatal(err)
			}
		}
	}
	cmd := childexec.Command("go", "test", "-count=1", "./...")
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("budget-control name collision: %v\n%s", err, out)
	}
}

const generatedGoBudgetCollisionConsumer = `package PACKAGE_test
import("context";"errors";"testing";p "budgetcollision/PACKAGE";g "budgetcollision/PACKAGE/types")
func TestPublicNames(t *testing.T){
 var parse func(string,...p.ParseOption)(*g.Limits,error)=p.ParseValue
 v,err:=parse("é",p.WithContext(context.Background()),p.WithLimits(p.Limits{Compute:1000}),p.WithUnit(p.Bytes))
 if err!=nil || v.Text!="é" || v.End!=2{t.Fatal(v,err)}
 var second *g.Limits_=&g.Limits_{}
 var box *g.LimitError=&g.LimitError{Value:v}
 var kind g.LimitKind=v
 var ctx g.WithContext=v
 var limits g.WithLimits=v
 var sentinel g.ErrLimit=v
 var spend g.LimitCompute=v
 var length g.LimitInput=v
 _,_,_,_,_,_,_,_=second,box,kind,ctx,limits,sentinel,spend,length
 _,err=parse("é",p.WithLimits(p.Limits{Compute:1}))
 var exhausted *p.LimitError
 if !errors.Is(err,p.ErrLimit) || !errors.As(err,&exhausted){t.Fatal(err)}
 var counter p.LimitKind=exhausted.Kind
 if counter!=p.LimitCompute{t.Fatal(counter)}
}
`

func TestGeneratedGoNilBudgetPublication(t *testing.T) {
	t.Parallel()
	codegentest.NeedsBudgetControls(t)
	if testing.Short() {
		t.Skip("builds typed nil publication consumer")
	}
	g, err := parseTest(`type Word = { Text string }

type Maybe ~ *Word

rule main Maybe = x:letter? => $x

rule letter Word = t:("é") #atomic => Word{Text: text($t)}`)
	if err != nil {
		t.Fatal(err)
	}
	// Every feature (used-features off): the consumer replaces the start rule with code that records
	// recovered errors, which the grammar has none of.
	code, err := codegentest.GenerateCode(t, g, common.GenOptions{Package: "nilpublication", Start: "main", Types: true, NoOpt: []string{codegen.UsedFeatures}})
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	for name, data := range map[string][]byte{"go.mod": []byte(codegentest.GoMod("nilpublication")), "parser.go": code, "nil_test.go": []byte(generatedGoNilPublicationConsumer)} {
		if err := os.WriteFile(filepath.Join(dir, name), data, 0644); err != nil {
			t.Fatal(err)
		}
	}
	cmd := childexec.Command("go", "test", "-count=1", "./...")
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("typed nil publication: %v\n%s", err, out)
	}
}

const generatedGoNilPublicationConsumer = `package nilpublication

import sxirrt "syntaxir.dev/sxir/pkg/runtime/libgo"
import("context";"errors";"reflect";"testing")
func TestNilPublication(t *testing.T){
 original:=trules[0].Entry;defer func(){trules[0].Entry=original}()
 for _,named:=range []bool{false,true}{for _,ok:=range []bool{false,true}{
  ctx,cancel:=context.WithCancel(context.Background())
  // Cancel exactly at the last execution operation, with no guessed poll count.
  trules[0].Entry=func(p *sxirrt.TParser)(any,bool){cancel();return nil,ok}
  var v any;var err error
  if named{v,err=ParseRuleValue("main","",WithContext(ctx))}else{v,err=ParseValue("",WithContext(ctx))}
  if (v!=nil && !reflect.ValueOf(v).IsZero()) || !errors.Is(err,context.Canceled){t.Errorf("named=%v successful=%v value=%v err=%v",named,ok,v,err)}
 }}
 for _,named:=range []bool{false,true}{
  ctx,cancel:=context.WithCancel(context.Background())
  established:=&LimitError{Kind:LimitCompute,Limit:1,Used:1,Requested:1}
  trules[0].Entry=func(p *sxirrt.TParser)(any,bool){cancel();panic(sxirrt.X_fatal{X_err:established})}
  var err error
  if named{_,err=ParseRuleValue("main","",WithContext(ctx))}else{_,err=ParseValue("",WithContext(ctx))}
  if err!=established{t.Fatalf("established fatal was masked: %v",err)}
 }
 trules[0].Entry=original
 if v,err:=ParseValue("");v!=nil || err!=nil{t.Fatalf("nil success retry: %v %v",v,err)}
 if v,err:=ParseValue("é");v==nil || v.Text!="é" || err!=nil{t.Fatalf("value retry: %v %v",v,err)}
}

// clonePhaseContext is cancelled, or panics with marker, once the start rule has recorded its errors:
// publishing them counts no compute unit, so the check at the end of the parse is what observes it.
type clonePhaseContext struct{context.Context;entered bool;marker any;calls int}
func(c *clonePhaseContext)Done()<-chan struct{}{return make(chan struct{})}
func(c *clonePhaseContext)Err()error{
 c.calls++
 if c.entered {if c.marker!=nil{panic(c.marker)};return context.Canceled}
 return nil
}
func TestRecoveredNilClonePublication(t *testing.T){
 original:=trules[0].Entry;defer func(){trules[0].Entry=original}()
 recovered:=make([]*SyntaxError,300)
 for i:=range recovered{recovered[i]=&SyntaxError{Line:i+1,Col:1}}
 for _,named:=range []bool{false,true}{for _,panicMode:=range []bool{false,true}{
  ctx:=&clonePhaseContext{Context:context.Background()};if panicMode{ctx.marker=new(int)}
  trules[0].Entry=func(p *sxirrt.TParser)(any,bool){ctx.entered=true;for _,e:=range recovered{p.PushRecovered(e)};return nil,true}
  call:=func()(any,error){if named{return ParseRuleValue("main","",WithContext(ctx))};return ParseValue("",WithContext(ctx))}
  if panicMode{func(){defer func(){if got:=recover();got!=ctx.marker{t.Errorf("clone panic missed or changed: %T",got)}}();call()}()}else{
   v,err:=call()
   if (v!=nil && !reflect.ValueOf(v).IsZero()) || !errors.Is(err,context.Canceled){t.Errorf("nil clone cancellation missed named=%v: value=%T error=%T",named,v,err)}
  }
  before:=ctx.calls;trules[0].Entry=original
  if v,err:=ParseValue("");v!=nil || err!=nil{t.Fatal("nil retry after clone interruption",err)}
  if v,err:=ParseValue("é");v==nil || err!=nil{t.Fatal("value retry after clone interruption",err)}
  if ctx.calls!=before{t.Fatal("clone context retained by parser")}
 }}
}

`

func TestGeneratedGoLegacyNilControls(t *testing.T) {
	t.Parallel()
	codegentest.NeedsBudgetControls(t)
	if testing.Short() {
		t.Skip("builds configured legacy nil consumers")
	}
	g, err := parseTest(`type Word = { Text string }

rule main _ = x:leaf? => $x

rule leaf Word = t:("é") #atomic => Word{Text: text($t)}`)
	if err != nil {
		t.Fatal(err)
	}
	code, err := codegentest.GenerateCode(t, g, common.GenOptions{Package: "legacynil", Start: "main", Types: true})
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	for name, data := range map[string][]byte{"go.mod": []byte(codegentest.GoMod("legacynil")), "parser.go": code, "nil_test.go": []byte(generatedGoLegacyNilConsumer)} {
		if err := os.WriteFile(filepath.Join(dir, name), data, 0644); err != nil {
			t.Fatal(err)
		}
	}
	cmd := childexec.Command("go", "test", "-count=1", "./...")
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("legacy nil controls: %v\n%s", err, out)
	}
}

const generatedGoLegacyNilConsumer = `package legacynil
import("context";"errors";"testing")
type ownedErrorContext struct{context.Context;err error}
func(c *ownedErrorContext)Done()<-chan struct{}{return make(chan struct{})}
func(c *ownedErrorContext)Err()error{return c.err}
func TestLegacyAndInterruptedNil(t *testing.T){
 for _,input:=range []string{"","?"}{
  got,err:=ParseValue(input)
  if got!=nil{t.Fatalf("absent value is not nil: %T %v",got,got)}
  if (err==nil)!=(input==""){t.Fatal("legacy syntax failure",err)}
  got,err=ParseRuleValue("main",input)
  if got!=nil || (err==nil)!=(input==""){t.Fatalf("named zero result changed: %T %v %v",got,got,err)}
 }
 got,err:=ParseValue("",WithLimits(Limits{Depth: Unlimited}))
 if err==nil || got!=nil{t.Fatalf("ordinary option error mapping: %T %v %v",got,got,err)}
 ctx,cancel:=context.WithCancel(context.Background());cancel()
 owned:=errors.New("caller-owned context interruption")
 for _,r:=range []func(string,...ParseOption)(any,error){ParseValue,func(s string,o ...ParseOption)(any,error){return ParseRuleValue("main",s,o...)}}{
  for _,row:=range []struct{option ParseOption;want error}{
   {WithContext(ctx),context.Canceled},
   {WithContext(&ownedErrorContext{Context:context.Background(),err:owned}),owned},
   {WithLimits(Limits{Compute:1}),ErrLimit},
  }{
   got,err:=r("é",row.option)
   if got!=nil || !errors.Is(err,row.want){t.Fatalf("interruption converted nil: %T %v %v",got,got,err)}
  }
 }
 if got,err:=ParseValue("é");err!=nil || got==nil{t.Fatal("retry",got,err)}
}
`

func TestGeneratedGoConfiguredNilOrdinaryErrors(t *testing.T) {
	t.Parallel()
	codegentest.NeedsBudgetControls(t)
	if testing.Short() {
		t.Skip("builds configured nil error consumers")
	}
	for _, tc := range []struct{ name, source, input, option string }{
		{"action", `type A = { N int }
rule main _ = "x" => A{N: 1 / 0}`, "x", "Depth: 100000"},
		{"depth", `rule main _ = recurse
rule recurse = "a" recurse?`, "aa", "Depth: 1"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			g, err := parseTest(tc.source)
			if err != nil {
				t.Fatal(err)
			}
			code, err := codegentest.GenerateCode(t, g, common.GenOptions{Package: "ordinarynil", Start: "main", Types: true})
			if err != nil {
				t.Fatal(err)
			}
			consumer := strings.NewReplacer("INPUT", fmt.Sprintf("%q", tc.input), "OPTION", tc.option).Replace(generatedGoOrdinaryNilErrorConsumer)
			dir := t.TempDir()
			for name, data := range map[string][]byte{"go.mod": []byte(codegentest.GoMod("ordinarynil")), "parser.go": code, "nil_test.go": []byte(consumer)} {
				if err := os.WriteFile(filepath.Join(dir, name), data, 0644); err != nil {
					t.Fatal(err)
				}
			}
			cmd := childexec.Command("go", "test", "-count=1", "./...")
			cmd.Dir = dir
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("ordinary nil errors: %v\n%s", err, out)
			}
		})
	}
}

const generatedGoOrdinaryNilErrorConsumer = `package ordinarynil
import("context";"testing")
func TestOrdinaryNilMapping(t *testing.T){
 for _,unit:=range []PositionUnit{CodePoints,Bytes}{
  for _,extra:=range [][]ParseOption{nil,{WithContext(context.Background())},{WithLimits(Limits{Compute: 1000000, OPTION})}}{
   opts:=append([]ParseOption{WithUnit(unit),WithLimits(Limits{OPTION})},extra...)
   got,err:=ParseValue(INPUT,opts...)
   if err==nil || got!=nil{t.Fatalf("ordinary error returned a value: %T %v %v",got,got,err)}
  }
 }
}
`

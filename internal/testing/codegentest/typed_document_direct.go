package codegentest

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/testing/childexec"
	"syntaxir.dev/sxir/internal/testing/compiletest"
)

// DirectTypedDocument builds typed Document parsers generated with the options extra, which
// may set private generator options, and checks them against parsers that convert Node values.
func DirectTypedDocument(t *testing.T, extra common.GenOptions) {
	NeedsBudgetControls(t)
	if testing.Short() {
		t.Skip("builds standalone generated parsers")
	}
	dir := t.TempDir()
	write := func(name, text string) {
		t.Helper()
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0644); err != nil {
			t.Fatal(err)
		}
	}
	write("go.mod", GoMod("directtypeddocument"))
	for i, c := range []struct {
		grammar string
		inputs  []string
	}{
		{`type Token = { Text string }
rule main []Token = xs:token* => $xs.Value
rule token Token = t:([aé😀]) #atomic => Token{Text: text($t)}`, []string{"", "aaé😀", "b", "a\xff"}},
		{`type Token = { Text string }
rule main Token = t:token [bc]? => $t
rule token Token = t:("a" &"b" / "a") #atomic => Token{Text: text($t)}`, []string{"ab", "ac", "a", "ad"}},
		{`type Token = { Text string }
rule main Token | error = t:(token #recover(skip=[^;]+ ";")) => $t
rule token Token = t:("a;" @error(message="expected token")) #atomic => Token{Text: text($t)}`, []string{"a;", "?;", "??;", "?"}},
		{`type Token = { Text string }
rule main Token = t:("a" !.) #atomic => Token{Text: text($t)}`, []string{"a", "ab", ""}},
		{`type Token = { Text string }
type Count = { N int }
var x int
rule main Count = {x := 0} token* => Count{N: x}
rule token Token = t:({x < 2} "a" {x := x+1}) #atomic => Token{Text: text($t)}`, []string{"", "a", "aa", "aaa"}},
		{`type Token = { Text string }
rule main Token = t:(main "+" atom / atom) #atomic => Token{Text: text($t)}
rule atom Token = t:([aé😀]) #atomic => Token{Text: text($t)}`, []string{"a", "a+a", "é+a+😀", "a+", "+a"}},
		{`type Atom = { Text string }
type Sum = { L Expr; R Expr }
type Expr ~ Atom | Sum
rule main Expr = #operators {
 operand atom
 operand "(" x:main ")" => $x
 level add { infix left "+" => Sum{L: $lhs, R: $rhs} }
}
rule atom Atom = t:([aé😀]) #atomic => Atom{Text: text($t)}`, []string{"a", "a+a", "(a+a)+é", "a+", "(a"}},
		{`type Token = { Text string }
rule main Token = expression
rule expression Token = #operators {
 operand atom
}
rule atom Token = t:([aé😀]) #atomic => Token{Text: text($t)}`, []string{"a", "é", "😀", "", "aa"}},
		{`type Token = { Text string }
rule main *Token = token?
rule token Token = t:("é") #atomic => Token{Text: text($t)}`, []string{"", "é", "a"}},
		{`type Text = { S string }
rule main Text = v1:[aé😀]* #atomic => Text{S: text($v1)}`, []string{"", "aé😀", "b", "\xff"}},
		// A keyed run (#397): its records share the list of their walk, so an edit before the run moves
		// the values of the records that a reparse reuses. The values keep the spans of a parse from scratch.
		{`var v string
var w string
var k string
rule main = h:head { k := text($h) } ";" s* $$
rule head = [a-z]* #atomic
rule s = { w := "1" } c "!" / { w := "2" } c "?" / [xy][xy]
rule c = { w != "" } { v := k } ({ v != "" } [xy] { v := "" } / { v == "" } [xy][xy])*`, []string{"ab;xyxy", "aaa;xyxyxyxyxyxyxyxyxyxyxyxyxyxyxyxyxyxyxyxyxyxyxy", "a;xx!yy?xy", "a;xxxx"}},
	} {
		pkg := fmt.Sprintf("case%d", i)
		g, err := compiletest.Parse(c.grammar)
		if err != nil {
			t.Fatalf("%s: %v", pkg, err)
		}
		opts := extra
		opts.Package, opts.Start, opts.Types, opts.Document = pkg, "main", true, true
		code, err := GenerateCode(t, g, opts)
		if err != nil {
			t.Fatalf("%s: %v", pkg, err)
		}
		if !strings.Contains(string(code), "return rt.TypedDocumentParse(") {
			t.Fatalf("%s uses conversion instead of direct matching", pkg)
		}
		write(pkg+"/parser.go", string(code))
		reference, err := GenerateCode(t, g, common.GenOptions{Package: "reference", Start: "main", Types: true, Document: true, NoOpt: ConvertIf(true)})
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(reference), "return rt.TypedDocumentParse(") {
			t.Fatal("reference contains direct matching")
		}
		write(pkg+"/reference/parser.go", string(reference))
		test := strings.ReplaceAll(DirectTypedDocumentTests, "PACKAGE", pkg)
		test = strings.ReplaceAll(test, "INPUTS", fmt.Sprintf("%#v", c.inputs))
		// A keyed run has records that a reparse reuses after an edit before them: the check of
		// TestKeyedRunShiftedReuse inserts text at the run and requires the reuse it makes.
		shifted := ""
		if strings.Contains(c.grammar, "{ k := text($h) }") {
			shifted = DirectTypedDocumentShifted
		}
		test = strings.ReplaceAll(test, "SHIFTED", shifted)
		write(pkg+"/parser_test.go", test)
	}
	cmd := childexec.Command("go", "test", "./...")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GOTOOLCHAIN=local", GoFlagsEnv)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("direct typed Document: %v\n%s", err, out)
	}
}

const DirectTypedDocumentTests = `package PACKAGE
import (
	sxirrt "syntaxir.dev/sxir/pkg/runtime/libgo"
 "context"
 "encoding/json"
 "errors"
 "math/rand"
 "reflect"
 "strings"
 "testing"
 "unicode/utf8"
 reference "directtypeddocument/PACKAGE/reference"
)
var inputs=INPUTS
func jsonValue(t *testing.T,v any)string {t.Helper();b,err:=json.Marshal(v);if err!=nil{t.Fatal(err)};return string(b)}
func errorValue(err error)string {if err==nil{return ""};return err.Error()}
func assertDirect(t *testing.T,d *Document,unit PositionUnit){
 t.Helper()
 got,gotErr:=d.ParseValue()
 want,wantErr:=ParseValue(d.Text(),WithUnit(unit))
 if !reflect.DeepEqual(got,want)||!reflect.DeepEqual(gotErr,wantErr){t.Fatalf("unit %v input %q: Document %#v / %#v; batch %#v / %#v",unit,d.Text(),got,gotErr,want,wantErr)}
 ref,refErr:=reference.ParseValue(d.Text(),reference.WithUnit(reference.PositionUnit(unit)))
 if jsonValue(t,got)!=jsonValue(t,ref)||errorValue(gotErr)!=errorValue(refErr){t.Fatalf("unit %v input %q differs from conversion: %s / %s; %v / %v",unit,d.Text(),jsonValue(t,got),jsonValue(t,ref),gotErr,refErr)}
 if _,ok:=d.doc.State.X_typedMemo.(*sxirrt.X_typedDocumentState);!ok{t.Fatal("direct typed cache not retained")}
}
func TestEditsAndReuse(t *testing.T){
 for _,unit:=range []PositionUnit{CodePoints,Bytes}{
  for _,input:=range inputs{
   d,err:=NewDocument(input,WithUnit(unit));if err!=nil{t.Fatal(err)}
   assertDirect(t,d,unit)
   assertDirect(t,d,unit)
   if d.Stats().Reused==0{t.Fatal("warm parse did not reuse root")}
   // Node and typed memo tables may coexist but must not share mutable values.
   _,_=d.Parse()
   assertDirect(t,d,unit)
   rng:=rand.New(rand.NewSource(901))
   for i:=0;i<35;i++{
    boundaries:=[]int{0};for off:=range d.Text(){if off>0{boundaries=append(boundaries,off)}};if len(d.Text())>0{boundaries=append(boundaries,len(d.Text()))}
    left:=rng.Intn(len(boundaries));right:=left+rng.Intn(len(boundaries)-left)
    start,end:=boundaries[left],boundaries[right]
    if unit==CodePoints{start=utf8.RuneCountInString(d.Text()[:start]);end=utf8.RuneCountInString(d.Text()[:end])}
    insert:=[]string{"","a","b","é","😀","+",";","\xff"}[rng.Intn(8)]
    if err:=d.Edit(start,end,insert);err!=nil{t.Fatal(err)}
    assertDirect(t,d,unit)
   }
  }
 }
}
// The work of a typed Document parse on its pending edits and entries is no event: the least Compute limit
// of a reparse does not depend on how many edits the memo entries are behind by.
func TestTypedDocumentWorkIsNoEvent(t *testing.T){
 for _,unit:=range []PositionUnit{CodePoints,Bytes}{
  least:=func(k int)uint64{
   passes:=func(n uint64)bool{
    d,err:=NewDocument(inputs[1],WithUnit(unit));if err!=nil{t.Fatal(err)}
    if _,err:=d.ParseValue();err!=nil&&!errors.Is(err,ErrLimit){_=err}
    for i:=0;i<k;i++{
     if err:=d.Edit(0,0,"a");err!=nil{t.Fatal(err)}
     if err:=d.Edit(0,1,"");err!=nil{t.Fatal(err)}
    }
    _,err=d.ParseValue(WithLimits(Limits{Compute:n}))
    if err!=nil&&!errors.Is(err,ErrLimit){_=err}
    return !errors.Is(err,ErrLimit)
   }
   lo,hi:=uint64(0),uint64(1)
   for !passes(hi){lo,hi=hi,hi*2;if hi>1<<30{t.Fatal("no limit passes")}}
   for hi-lo>1{mid:=(lo+hi)/2;if passes(mid){hi=mid}else{lo=mid}}
   return hi
  }
  one,many:=least(1),least(40)
  if one!=many{t.Fatalf("unit %v: the least limit of a reparse is %d after 1 edit pair and %d after 40: Document work counted",unit,one,many)}
 }
}
type admissionPanicContext struct {context.Context; token any; donePanic bool; done chan struct{}}
func(c *admissionPanicContext)Done()<-chan struct{}{if c.donePanic{panic(c.token)};return c.done}
func(c *admissionPanicContext)Err()error{panic(c.token)}
func TestControlsAndInvalidOptions(t *testing.T){
 for _,unit:=range []PositionUnit{CodePoints,Bytes}{
  d,err:=NewDocument(inputs[0],WithUnit(unit));if err!=nil{t.Fatal(err)}
  assertDirect(t,d,unit)
  assertDirect(t,d,unit)
  before,old:=d.Stats(),d.doc.State.X_typedMemo
  if before.Evaluated!=0||before.Reused!=1{t.Fatal("root was not warm",before)}
  unchanged:=func(){t.Helper();if d.doc.State.X_typedMemo!=old||d.Stats()!=before{t.Fatal("pre-admission failure changed cache or stats",d.Stats())}}
  reused:=func(){t.Helper();assertDirect(t,d,unit);if d.Stats()!=before{t.Fatal("valid cache was not reused after pre-admission failure",d.Stats())}}
  if _,err:=d.ParseValue(WithLimits(Limits{Depth: Unlimited}));err==nil{t.Fatal("invalid depth accepted")};unchanged();reused()
  if _,err:=d.ParseValue(WithUnit(PositionUnit(1-int(unit))));err==nil{t.Fatal("unit change accepted")};unchanged();reused()
  if err:=d.Edit(-1,0,"");err==nil{t.Fatal("invalid edit accepted")};unchanged();reused()
  ctx,cancel:=context.WithCancel(context.Background());cancel()
  if _,err:=d.ParseValue(WithContext(ctx));!errors.Is(err,context.Canceled){t.Fatalf("pre-admission cancellation: %v",err)};unchanged();reused()
  for _,donePanic:=range []bool{false,true}{
   token:=new(int);ctx:=&admissionPanicContext{Context:context.Background(),token:token,donePanic:donePanic,done:make(chan struct{})}
   func(){defer func(){if recover()!=token{t.Fatal("context panic identity changed")}}();d.ParseValue(WithContext(ctx));t.Fatal("context did not panic")}()
   unchanged();reused()
  }
  // Reusing the warm root may fit in one unit, so an edit makes the parse evaluate the root again.
  if err:=d.Edit(0,0,"a");err!=nil{t.Fatal(err)}
  if _,err:=d.ParseValue(WithLimits(Limits{Compute:1}));!errors.Is(err,ErrLimit)||d.doc.State.X_typedMemo!=nil{t.Fatalf("compute limit cleanup: %v",err)}
  assertDirect(t,d,unit)
 }
}
func poisonValue(v reflect.Value,seen map[uintptr]bool){
 if !v.IsValid(){return}
 switch v.Kind(){
 case reflect.Interface:if !v.IsNil(){poisonValue(v.Elem(),seen)}
 case reflect.Pointer:
  if v.IsNil()||seen[v.Pointer()]{return};seen[v.Pointer()]=true;poisonValue(v.Elem(),seen)
 case reflect.Struct:for i:=0;i<v.NumField();i++{poisonValue(v.Field(i),seen)}
 case reflect.Slice:
  for i:=0;i<v.Len();i++{poisonValue(v.Index(i),seen);if v.Index(i).CanSet(){v.Index(i).SetZero()}}
 case reflect.String:if v.CanSet(){v.SetString("caller mutation")}
 case reflect.Int:if v.CanSet(){v.SetInt(-999)}
 case reflect.Bool:if v.CanSet(){v.SetBool(!v.Bool())}
 }
}
// TestReturnedValuesAreReadOnlyShared pins the contract that results are shared, read-only values,
// as Node values are: a caller that mutates a result may change what later parses return (see
// TestSharedResultMutationIsVisibleLater in the shared contract tests), so this test does not
// require the Document to stay correct after such a mutation. It requires what the contract
// promises: CloneValue returns a copy that mutating the result cannot reach.
func TestReturnedValuesAreReadOnlyShared(t *testing.T){
 for _,input:=range inputs{
  d,err:=NewDocument(input);if err!=nil{t.Fatal(err)}
  value,_:=d.ParseValue()
  want,_:=ParseValue(d.Text(),WithUnit(CodePoints))
  detached:=CloneValue(value)
  poisonValue(reflect.ValueOf(value),make(map[uintptr]bool))
  if !reflect.DeepEqual(detached,want){t.Fatalf("input %q: CloneValue changed when the result was mutated",input)}
 }
}
type syntaxErrorContext struct {context.Context; polls int; err error; done chan struct{}}
func(c *syntaxErrorContext)Done()<-chan struct{}{return c.done}
func(c *syntaxErrorContext)Err()error{c.polls++;if c.polls==2{return c.err};return nil}
func TestInterruptionWithSyntaxErrorPayload(t *testing.T){
 for _,failure:=range []error{&SyntaxError{Messages:[]string{"context failure"}},SyntaxErrors{&SyntaxError{Messages:[]string{"context failures"}}}}{
  d,err:=NewDocument(inputs[0]);if err!=nil{t.Fatal(err)}
  assertDirect(t,d,CodePoints)
  ctx:=&syntaxErrorContext{Context:context.Background(),err:failure,done:make(chan struct{})}
  _,err=d.ParseValue(WithContext(ctx))
  if errorValue(err)!=errorValue(failure)||d.doc.State.X_typedMemo!=nil{t.Fatalf("interrupted cache retained: %v",err)}
  assertDirect(t,d,CodePoints)
 }
}
func TestReturnedDiagnosticsAreOwned(t *testing.T){
 for _,input:=range inputs{
  d,err:=NewDocument(input);if err!=nil{t.Fatal(err)}
  _,err=d.ParseValue()
  switch e:=err.(type){
  case SyntaxErrors:
   for _,item:=range e{item.Expected=[]string{"mutated"};item.Messages=[]string{"mutated"}}
   clear(e)
  case *SyntaxError:e.Expected=[]string{"mutated"};e.Messages=[]string{"mutated"}
  }
  _,err=d.ParseValue()
  if err!=nil&&strings.Contains(err.Error(),"mutated"){t.Fatal("caller mutation changed memo diagnostics")}
  assertDirect(t,d,CodePoints)
 }
}
SHIFTED
`

// DirectTypedDocumentShifted is the check of a keyed run's reuse after a shift (SHIFTED in
// DirectTypedDocumentTests): text inserted at the run moves the records that come after it, and the reparse
// must reuse some of them (Stats.Reused) and evaluate fewer rules than a parse from scratch, with the same
// values, spans included, as assertDirect requires. The typed Document counts its moves by a shift
// (X_shiftedMoves), which must grow: that names the shifted reuse.
const DirectTypedDocumentShifted = `
func TestKeyedRunShiftedReuse(t *testing.T){
 for _,unit:=range []PositionUnit{CodePoints,Bytes}{
  for _,input:=range inputs{
   at:=strings.IndexByte(input,';')+1
   d,err:=NewDocument(input,WithUnit(unit));if err!=nil{t.Fatal(err)}
   assertDirect(t,d,unit)
   moves:=func()int{return d.doc.State.X_typedMemo.(*sxirrt.X_typedDocumentState).X_shiftedMoves}
   before:=moves()
   if err:=d.Edit(at,at,"zz");err!=nil{t.Fatal(err)}
   assertDirect(t,d,unit)
   if moves()<=before{t.Fatalf("unit %v input %q: the reparse moved no typed value by a shift, so it reused no shifted record",unit,d.Text())}
   fresh,err:=NewDocument(d.Text(),WithUnit(unit));if err!=nil{t.Fatal(err)}
   if _,err:=fresh.ParseValue();err!=nil{_=err}
   if d.Stats().Reused==0{t.Fatalf("unit %v input %q: the reparse reused nothing after the insert (stats %+v)",unit,d.Text(),d.Stats())}
   if d.Stats().Evaluated>=fresh.Stats().Evaluated{t.Fatalf("unit %v input %q: the reparse evaluated %d rules, a parse from scratch %d",unit,d.Text(),d.Stats().Evaluated,fresh.Stats().Evaluated)}
  }
 }
}
`

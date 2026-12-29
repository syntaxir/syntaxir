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
	"syntaxir.dev/sxir/internal/testing/viewcheck"
)

// TypedDocumentViews builds typed Document parsers generated with the options extra, which may set
// private generator options, and checks the views that their Documents return against parses from
// scratch (viewcheck), MaterializeValue against those values and against parsers that convert Node
// values, after seeded random edits, and the controls of Document.ParseValue.
func TypedDocumentViews(t *testing.T, extra common.GenOptions) {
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
	write("viewcheck/viewcheck.go", viewcheck.Source("viewcheck"))
	for i, c := range []struct {
		grammar string
		inputs  []string
		// directGap marks a grammar whose batch ParseValue takes the direct path, which gives an
		// unnamed node member of an open join (node[_]) another Go type than the conversion of
		// the result that the view and MaterializeValue follow. Its view and MaterializeValue are
		// compared with the batch value as JSON only, and with the converting reference in full.
		directGap bool
	}{
		{`type Token = { Text string }
rule main []Token = xs:token* => $xs.Value
rule token Token = t:([aé😀]) #atomic => Token{Text: text($t)}`, []string{"", "aaé😀", "b", "a\xff"}, false},
		{`type Token = { Text string }
rule main Token = t:token [bc]? => $t
rule token Token = t:("a" &"b" / "a") #atomic => Token{Text: text($t)}`, []string{"ab", "ac", "a", "ad"}, false},
		{`type Token = { Text string }
rule main Token | error = t:(token #recover(skip=[^;]+ ";")) => $t
rule token Token = t:("a;" @error(message="expected token")) #atomic => Token{Text: text($t)}`, []string{"a;", "?;", "??;", "?"}, false},
		{`type Token = { Text string }
rule main Token = t:("a" !.) #atomic => Token{Text: text($t)}`, []string{"a", "ab", ""}, false},
		{`type Token = { Text string }
type Count = { N int }
var x int
rule main Count = {x := 0} token* => Count{N: x}
rule token Token = t:({x < 2} "a" {x := x+1}) #atomic => Token{Text: text($t)}`, []string{"", "a", "aa", "aaa"}, false},
		{`type Token = { Text string }
rule main Token = t:(main "+" atom / atom) #atomic => Token{Text: text($t)}
rule atom Token = t:([aé😀]) #atomic => Token{Text: text($t)}`, []string{"a", "a+a", "é+a+😀", "a+", "+a"}, false},
		{`type Atom = { Text string }
type Sum = { L Expr; R Expr }
type Expr ~ Atom | Sum
rule main Expr = #operators {
 operand atom
 operand "(" x:main ")" => $x
 level add { infix left "+" => Sum{L: $lhs, R: $rhs} }
}
rule atom Atom = t:([aé😀]) #atomic => Atom{Text: text($t)}`, []string{"a", "a+a", "(a+a)+é", "a+", "(a"}, false},
		{`type Token = { Text string }
rule main Token = expression
rule expression Token = #operators {
 operand atom
}
rule atom Token = t:([aé😀]) #atomic => Token{Text: text($t)}`, []string{"a", "é", "😀", "", "aa"}, false},
		{`type Token = { Text string }
rule main *Token = token?
rule token Token = t:("é") #atomic => Token{Text: text($t)}`, []string{"", "é", "a"}, false},
		{`type Text = { S string }
rule main Text = v1:[aé😀]* #atomic => Text{S: text($v1)}`, []string{"", "aé😀", "b", "\xff"}, false},
		{JoinMemberGrammar, JoinMemberInputs, true},
		// Node types of tuples and lists, tuples with a scalar, optional scalars in fields and lists,
		// a field of any value, an optional tuple, and fields named Node and Node_, whose methods are
		// Node__ and Node_.
		{`type Id = node[string]
type P = node[(node[string], node[string])]
type Row = { Name Id; Pair P; T (Id, int); Maybe *int; MS *string; Opts []*int; Anyv _; Ln node[[]Id]; Tup node[(node[string], Id)]; Tp *(Id, int); Node Id; Node_ string }
rule main []Row = rs:row* => $rs.Value
rule row Row = n:id ":" p:pair "," o:num? s:word? os:opt* "(" l:ids ")" tp:tup q:otp? ";" => Row{Name: $n, Pair: $p, T: ($n, len($n)), Maybe: $o, MS: $s, Opts: $os.Value, Anyv: $p, Ln: $l, Tup: $tp, Tp: $q, Node: $n, Node_: text($n)}
rule num int = "#" d:[0-9]+ #atomic => len($d)
rule word string = "@" d:[a-z]+ #atomic => text($d)
rule id Id = t:[a-z]+ #atomic => Id{$t}
rule pair P = t:([a-z] [a-z]) => P{$t}
rule opt *int = "!" x:num? => $x
rule ids = xs:id* => $xs
rule tup = t:([a-z] id) => $t
rule otp (Id, int) = "?" n:id => ($n, 2)`, []string{"", "ab:cd,(a)xe;", "ab:cd,#12@x!#3!(ab)xe?q;ef:gh,()yz;", "ab:cd,(a)xe?;"}, false},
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
		if !strings.Contains(string(code), "func MaterializeValue(") {
			t.Fatalf("%s: the typed Document has no views", pkg)
		}
		write(pkg+"/parser.go", string(code))
		reference, err := GenerateCode(t, g, common.GenOptions{Package: "reference", Start: "main", Types: true, Document: true, NoOpt: ConvertIf(true)})
		if err != nil {
			t.Fatal(err)
		}
		write(pkg+"/reference/parser.go", string(reference))
		test := strings.ReplaceAll(TypedDocumentViewTests, "PACKAGE", pkg)
		test = strings.ReplaceAll(test, "INPUTS", fmt.Sprintf("%#v", c.inputs))
		test = strings.ReplaceAll(test, "DIRECTGAP", fmt.Sprint(c.directGap))
		write(pkg+"/parser_test.go", test)
	}
	cmd := childexec.Command("go", "test", "./...")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GOTOOLCHAIN=local", GoFlagsEnv)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("direct typed Document: %v\n%s", err, out)
	}
}

// TypedDocumentViewTests is the test file of each package that TypedDocumentViews builds.
const TypedDocumentViewTests = `package PACKAGE
import (
 "context"
 "encoding/json"
 "errors"
 "math/rand"
 "reflect"
 "strings"
 "testing"
 "unicode/utf8"
 reference "directtypeddocument/PACKAGE/reference"
 "directtypeddocument/viewcheck"
)
var inputs=INPUTS
// directGap marks the known gap of the direct path of batch ParseValue (TypedDocumentViews).
const directGap=DIRECTGAP
func jsonValue(t *testing.T,v any)string {t.Helper();b,err:=json.Marshal(v);if err!=nil{t.Fatal(err)};return string(b)}
func errorValue(err error)string {if err==nil{return ""};return err.Error()}
// result is a view that a Document returned and the value of a parse of its text from scratch.
type result struct{text string;view any;want any}
// assertView parses the Document and compares the view with a parse from scratch, MaterializeValue
// with that value and with the value of the parser that converts Node values.
func assertView(t *testing.T,d *Document,unit PositionUnit)result{
 t.Helper()
 got,gotErr:=d.ParseValue()
 want,wantErr:=ParseValue(d.Text(),WithUnit(unit))
 if !reflect.DeepEqual(gotErr,wantErr){t.Fatalf("unit %v input %q: Document error %#v; batch %#v",unit,d.Text(),gotErr,wantErr)}
 m:=MaterializeValue(got)
 if !directGap{
  if err:=viewcheck.Check(got,want);err!=nil{t.Fatalf("unit %v input %q: %v",unit,d.Text(),err)}
  if !reflect.DeepEqual(m,want){t.Fatalf("unit %v input %q: MaterializeValue %#v; batch %#v",unit,d.Text(),m,want)}
 }else if jsonValue(t,m)!=jsonValue(t,want){t.Fatalf("unit %v input %q: MaterializeValue %s; batch %s",unit,d.Text(),jsonValue(t,m),jsonValue(t,want))}
 ref,refErr:=reference.ParseValue(d.Text(),reference.WithUnit(reference.PositionUnit(unit)))
 if err:=viewcheck.Check(got,ref);err!=nil{t.Fatalf("unit %v input %q: the view differs from conversion: %v",unit,d.Text(),err)}
 if !viewcheck.Equal(m,ref){t.Fatalf("unit %v input %q: MaterializeValue %#v; conversion %#v",unit,d.Text(),m,ref)}
 if jsonValue(t,m)!=jsonValue(t,ref)||errorValue(gotErr)!=errorValue(refErr){t.Fatalf("unit %v input %q differs from conversion: %s / %s; %v / %v",unit,d.Text(),jsonValue(t,m),jsonValue(t,ref),gotErr,refErr)}
 if directGap{return result{d.Text(),got,ref}}
 return result{d.Text(),got,want}
}
// recheck compares the views of earlier results with their values, which later edits and parses
// do not change.
func recheck(t *testing.T,earlier []result){
 t.Helper()
 for i,r:=range earlier{if err:=viewcheck.Check(r.view,r.want);err!=nil{t.Fatalf("earlier result %d of %q: %v",i,r.text,err)}}
}
func TestEditsAndReuse(t *testing.T){
 for _,unit:=range []PositionUnit{CodePoints,Bytes}{
  for _,input:=range inputs{
   d,err:=NewDocument(input,WithUnit(unit));if err!=nil{t.Fatal(err)}
   earlier:=[]result{assertView(t,d,unit)}
   earlier=append(earlier,assertView(t,d,unit))
   if d.Stats().Reused==0{t.Fatal("warm parse did not reuse root")}
   _,_=d.Parse()
   earlier=append(earlier,assertView(t,d,unit))
   rng:=rand.New(rand.NewSource(901))
   for i:=0;i<35;i++{
    boundaries:=[]int{0};for off:=range d.Text(){if off>0{boundaries=append(boundaries,off)}};if len(d.Text())>0{boundaries=append(boundaries,len(d.Text()))}
    left:=rng.Intn(len(boundaries));right:=left+rng.Intn(len(boundaries)-left)
    start,end:=boundaries[left],boundaries[right]
    if unit==CodePoints{start=utf8.RuneCountInString(d.Text()[:start]);end=utf8.RuneCountInString(d.Text()[:end])}
    insert:=[]string{"","a","b","é","😀","+",";","\xff"}[rng.Intn(8)]
    if err:=d.Edit(start,end,insert);err!=nil{t.Fatal(err)}
    earlier=append(earlier,assertView(t,d,unit))
    recheck(t,earlier)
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
  assertView(t,d,unit)
  assertView(t,d,unit)
  before,cache:=d.Stats(),d.CacheStats()
  if before.Evaluated!=0||before.Reused!=1{t.Fatal("root was not warm",before)}
  unchanged:=func(){t.Helper();if d.CacheStats()!=cache||d.Stats()!=before{t.Fatal("pre-admission failure changed cache or stats",d.Stats(),d.CacheStats())}}
  reused:=func(){t.Helper();assertView(t,d,unit);if d.Stats()!=before{t.Fatal("valid cache was not reused after pre-admission failure",d.Stats())}}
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
  if v,err:=d.ParseValue(WithLimits(Limits{Compute:1}));!errors.Is(err,ErrLimit)||!reflect.ValueOf(v).IsZero(){t.Fatalf("compute limit: %v, view %#v",err,v)}
  assertView(t,d,unit)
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
// TestMaterializedValuesAreOwned pins that MaterializeValue returns a value that shares nothing
// with the Document: mutating it changes neither the view, a later MaterializeValue nor a later
// parse.
func TestMaterializedValuesAreOwned(t *testing.T){
 for _,input:=range inputs{
  d,err:=NewDocument(input);if err!=nil{t.Fatal(err)}
  view,_:=d.ParseValue()
  var want any
  if directGap{want,_=reference.ParseValue(d.Text())}else{want,_=ParseValue(d.Text(),WithUnit(CodePoints))}
  poisonValue(reflect.ValueOf(MaterializeValue(view)),make(map[uintptr]bool))
  if got:=MaterializeValue(view);!viewcheck.Equal(got,want){t.Fatalf("input %q: MaterializeValue changed when an earlier one was mutated",input)}
  if err:=viewcheck.Check(view,want);err!=nil{t.Fatalf("input %q: the view changed when a materialized value was mutated: %v",input,err)}
  assertView(t,d,CodePoints)
 }
}
type syntaxErrorContext struct {context.Context; polls int; err error; done chan struct{}}
func(c *syntaxErrorContext)Done()<-chan struct{}{return c.done}
func(c *syntaxErrorContext)Err()error{c.polls++;if c.polls==2{return c.err};return nil}
func TestInterruptionWithSyntaxErrorPayload(t *testing.T){
 for _,failure:=range []error{&SyntaxError{Messages:[]string{"context failure"}},SyntaxErrors{&SyntaxError{Messages:[]string{"context failures"}}}}{
  d,err:=NewDocument(inputs[0]);if err!=nil{t.Fatal(err)}
  assertView(t,d,CodePoints)
  ctx:=&syntaxErrorContext{Context:context.Background(),err:failure,done:make(chan struct{})}
  _,err=d.ParseValue(WithContext(ctx))
  if errorValue(err)!=errorValue(failure){t.Fatalf("interrupted parse: %v",err)}
  assertView(t,d,CodePoints)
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
  assertView(t,d,CodePoints)
 }
}
`

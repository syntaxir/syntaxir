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

func TestGeneratedGoDiagnosticBudget(t *testing.T) {
	t.Parallel()
	codegentest.NeedsBudgetControls(t)
	if testing.Short() {
		t.Skip("builds generated diagnostic-control consumers")
	}
	g, err := parseTest(`type Word = { Text string }

rule main Word = t:(letter #recover(skip="!")) #atomic => Word{Text: text($t)}

rule letter Word = t:("z" / "a" / "é") #atomic => Word{Text: text($t)}`)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte(codegentest.GoMod("diagnosticfixture")), 0644); err != nil {
		t.Fatal(err)
	}
	for _, convert := range []bool{false, true} {
		pkg := fmt.Sprintf("diagnostic_%v", convert)
		code, err := codegentest.GenerateCode(t, g, common.GenOptions{Package: pkg, Start: "main", Types: true, NoOpt: codegentest.ConvertIf(convert)})
		if err != nil {
			t.Fatal(err)
		}
		path := filepath.Join(dir, pkg)
		if err := os.Mkdir(path, 0755); err != nil {
			t.Fatal(err)
		}
		fixture := strings.NewReplacer("PACKAGE", pkg).Replace(generatedGoDiagnosticConsumer)
		for name, data := range map[string][]byte{"parser.go": code, "diagnostic_test.go": []byte(fixture)} {
			if err := os.WriteFile(filepath.Join(path, name), data, 0644); err != nil {
				t.Fatal(err)
			}
		}
	}
	cmd := childexec.Command("go", "test", "-count=1", "./...")
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("generated diagnostic accounting: %v\n%s", err, out)
	}
}

const generatedGoDiagnosticConsumer = `package PACKAGE

import sxirrt "syntaxir.dev/sxir/pkg/runtime/libgo"
import("errors";"fmt";"reflect";"slices";"strings";"testing")
// diagnosticParser returns a parser that counts logical compute units under the compute limit limit.
func diagnosticParser(limit uint64)*sxirrt.Parser{p:=&sxirrt.Parser{};p.X_startUnits(sxirrt.X_parseOptions{X_controls:true,X_unitsLimit:limit});return p}
func catchFatal(t *testing.T,f func())(err error){t.Helper();defer func(){if v:=recover();v!=nil{fatal,ok:=v.(sxirrt.X_fatal);if !ok{panic(v)};err=fatal.X_err}}();f();return nil}
func TestDiagnosticTextParityAndBudget(t *testing.T){
 maxInt:=int(^uint(0)>>1)
 rows:=[]*SyntaxError{
  {Line:1,Col:1},
  {Line:0,Col:0,Messages:[]string{""},Expected:[]string{"ignored"}},
  {Line:-1,Col:-2,Messages:[]string{"","two","","é\xff"}},
  {Line:maxInt,Col:-maxInt-1,Expected:[]string{"","x","","é","\xff"}},
  {Line:99,Col:101,Messages:[]string{strings.Repeat("λ\xff",180)}},
  {Line:2,Col:3,Expected:make([]string,320)},
  {Line:4,Col:5,Expected:[]string{"end of input","\"a\"","\"b\"","\"c\"","\"d\"","\"e\"","\"f\"","\"g\"","[0-9]","[x-z]"}},
  {Line:4,Col:5,Expected:[]string{"end of input","\"a\"","\"b\"","\"c\"","\"d\"","\"e\"","\"f\"","\"g\"","\"h\"","[0-9]","[x-z]"}},
 }
 for i,e:=range rows{t.Run(fmt.Sprint(i),func(t *testing.T){
  // The text of an error is resolved when the caller reads it, outside the parse: it counts nothing
  // and makes no check, under a limit of one unit and a canceled context alike.
  want:=e.Error()
  p:=diagnosticParser(1)
  var retained string
  if err:=catchFatal(t,func(){retained=e.Error()});err!=nil || retained!=want || p.Units!=0{t.Fatal("message parity",retained,want,err,p.Units)}
  if (&SyntaxError{Line:1,Col:2,Messages:[]string{"other"}}).Error()!="1:2: other" || retained!=want || e.Error()!=want{t.Fatal("retained message overwritten")}
 })}
}
func TestDiagnosticSortingAndSnapshots(t *testing.T){
 // Sorting expectations takes no parser; keeping and merging them and listing recovered errors count nothing (spec/runtime/
 // parsing.md, Compute Units): each runs whole under a limit of one unit.
 for _,n:=range []int{0,1,2,3,7,8,9,127,128,129,511}{
  values:=make([]string,n)
  for i:=range values{values[i]=[]string{"","é","\xff","z","\xc3\xff",strings.Repeat("p",300),"\"a\"","[a]","\"\xff","[é"}[(n-i)%10]+strings.Repeat("p",(n-i)%3)}
  kind:=func(s string)int{if s!=""{switch s[0]{case '"':return 1;case '[':return 2}};return 0}
  want:=slices.Clone(values);slices.SortFunc(want,func(a,b string)int{if d:=kind(a)-kind(b);d!=0{return d};return strings.Compare(a,b)})
  sxirrt.X_sortExpectedEntries(values)
  if !slices.Equal(values,want){t.Fatalf("sort length %d changed",n)}
 }
 ids:=make([]sxirrt.ExpID,320);for i:=range ids{ids[i]=sxirrt.ExpID(i)}
 p:=diagnosticParser(1)
 kept:=p.Keep(ids);before:=slices.Clone(kept)
 if err:=catchFatal(t,func(){p.Keep(ids)});err!=nil || p.Units!=0{t.Fatal("snapshot equality counted",err,p.Units)}
 if !slices.Equal(kept,before){t.Fatal("snapshot overwritten")}
 p=diagnosticParser(1)
 if err:=catchFatal(t,func(){p.MergeExpected(0,ids);p.MergeExpected(0,ids)});err!=nil || p.Units!=0{t.Fatal("merged expectations counted",err,p.Units)}
 p=diagnosticParser(1)
 for range 320{p.PushRecovered(&SyntaxError{})}
 if err:=catchFatal(t,func(){p.X_recSince(0)});err!=nil || p.Units!=0{t.Fatal("recovered error lists counted",err,p.Units)}
}
func TestRecoveredPublicDiagnostics(t *testing.T){
 for _,unit:=range []PositionUnit{Bytes,CodePoints}{
  retained,err:=Parse("!",WithUnit(unit));var recovered SyntaxErrors
  if !errors.As(err,&recovered)||len(recovered)!=1{t.Fatal("baseline recovery",retained,err)}
  expected:=[]string{"\"a\"","\"z\"","\"é\""}
  if !slices.Equal(recovered[0].Expected,expected){t.Fatalf("recovery sorting changed: %v",recovered[0].Expected)}
  before:=retained.String();message:=err.Error();diagnostic:=*recovered[0]
  for _,ast:=range []bool{false,true}{
   call:=func(steps uint64)(any,error){o:=[]ParseOption{WithUnit(unit),WithLimits(Limits{Compute:steps})};if ast{v,e:=ParseValue("!",o...);return v,e};v,e:=Parse("!",o...);return v,e}
   lo,hi:=uint64(1),uint64(100000)
   for lo<hi{mid:=lo+(hi-lo)/2;_,e:=call(mid);if errors.Is(e,ErrLimit){lo=mid+1}else if errors.As(e,&recovered){hi=mid}else{t.Fatal("unexpected diagnostic outcome",e)}}
   _,err:=call(lo);if !errors.As(err,&recovered){t.Fatal("exact recovery limit",err)}
   v,err:=call(lo-1)
   if (v!=nil && !reflect.ValueOf(v).IsZero()) || !errors.Is(err,ErrLimit){t.Fatal("partial recovery published",v,err)}
  }
  if retained.String()!=before || message!=diagnostic.Error() || !slices.Equal(diagnostic.Expected,expected){t.Fatal("retained recovery changed")}
  if n,err:=Parse("é",WithUnit(unit));err!=nil||!n.IsValid(){t.Fatal("valid retry",n,err)}
 }
}
`

// TestGeneratedGoRecoveryMessageBudget checks that a recovered error with a long message keeps its message
// and, under a small compute limit, counts nothing for it: the values of recovered errors and their
// messages are no event of the compute units (spec/runtime/parsing.md, Compute Units).
func TestGeneratedGoRecoveryMessageBudget(t *testing.T) {
	t.Parallel()
	codegentest.NeedsBudgetControls(t)
	if testing.Short() {
		t.Skip("builds generated long recovery-message consumers")
	}
	message := strings.Repeat("details λ; ", 512)
	g, err := parseTest(fmt.Sprintf(`type Text ~ node[string] | error
type Doc = { Text Text }
 rule main Doc = x:(("z" @error(message=%q)) #recover(skip="!")) => Doc{Text: $x}`, message))
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte(codegentest.GoMod("recoverytext")), 0644); err != nil {
		t.Fatal(err)
	}
	for _, convert := range []bool{false, true} {
		pkg := fmt.Sprintf("text_%v", convert)
		code, err := codegentest.GenerateCode(t, g, common.GenOptions{Package: pkg, Start: "main", Types: true, Recognize: true, NoOpt: codegentest.ConvertIf(convert)})
		if err != nil {
			t.Fatal(err)
		}
		path := filepath.Join(dir, pkg)
		if err := os.Mkdir(path, 0755); err != nil {
			t.Fatal(err)
		}
		fixture := strings.NewReplacer("PACKAGE", pkg, "LONG_MESSAGE", fmt.Sprintf("%q", message)).Replace(generatedGoRecoveryTextConsumer)
		for name, data := range map[string][]byte{"parser.go": code, "text_test.go": []byte(fixture)} {
			if err := os.WriteFile(filepath.Join(path, name), data, 0644); err != nil {
				t.Fatal(err)
			}
		}
	}
	cmd := childexec.Command("go", "test", "-count=1", "./...")
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("generated long recovery message: %v\n%s", err, out)
	}
}

const generatedGoRecoveryTextConsumer = `package PACKAGE
import("errors";"reflect";"testing")
func TestLongRecoveredMessage(t *testing.T){
 message:=LONG_MESSAGE
 for _,unit:=range []PositionUnit{Bytes,CodePoints}{
  retained,err:=Parse("!",WithUnit(unit));var recovered SyntaxErrors
  if !errors.As(err,&recovered)||len(recovered)!=1 || len(recovered[0].Messages)!=1 || recovered[0].Messages[0]!=message{t.Fatal("recovery label changed",err)}
  want:=recovered[0].Error();captured:=retained.Field("Text");if !captured.IsValid() || captured.Kind()!=KindError || captured.Text()!=want{t.Fatalf("recovered message changed: %v",retained)}
  for _,ast:=range []bool{false,true}{
   var v any
   opts:=[]ParseOption{WithUnit(unit),WithLimits(Limits{Compute:256})}
   if ast{v,err=ParseValue("!",opts...)}else{v,err=Parse("!",opts...)}
   // The value of a recovered error, with its message, is built by the parse rather than an action:
   // it counts no compute unit, however long the message.
   if v==nil || reflect.ValueOf(v).IsZero() || !errors.As(err,&recovered){t.Fatalf("AST=%v long diagnostic copy counted: value=%T error=%v",ast,v,err)}
  }
  err=Recognize("!",WithUnit(unit),WithLimits(Limits{Compute:256}))
  if !errors.As(err,&recovered){t.Fatal("recognizer counted the message",err)}
  if captured.Text()!=want{t.Fatal("retained message overwritten")}
  if _,err:=ParseValue("!",WithUnit(unit),WithLimits(Limits{Compute:100000}));!errors.As(err,&recovered){t.Fatal("generous recovery retry",err)}
 }
}
`

// TestGeneratedGoRecoveredErrorsLinear measures two grammars whose results hold the recovered
// errors of every item after them: a right-recursive rule whose memo entry at each item holds those
// of the rest, and a left-recursive leader whose seed at each step holds those of the items before.
// Shared lists keep the work of each item constant, where copies made it grow with the input. Taking
// the entries of a stored result counts no compute unit, so the Compute of a parse does not show
// copies: the bytes that a parse allocates do. Four times the items must cost less than five times
// the Compute and allocate less than five times the bytes; TestGeneratedGoRecoveredErrorsCopiesFail
// is the negative control of the bytes.
func TestGeneratedGoRecoveredErrorsLinear(t *testing.T) {
	t.Parallel()
	codegentest.NeedsBudgetControls(t)
	if testing.Short() {
		t.Skip("builds generated consumers")
	}
	cmd := childexec.Command("go", "test", "-count=1", "./...")
	cmd.Dir = writeRecoveredLinear(t, codegentest.LibCopy())
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("generated recovered-error Compute: %v\n%s", err, out)
	}
}

// writeRecoveredLinear writes the module of TestGeneratedGoRecoveredErrorsLinear, with a package
// for each grammar, against the copy of the library in lib, and returns its directory.
func writeRecoveredLinear(t *testing.T, lib string) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte(codegentest.GoModAt("recoveredlinear", lib)), 0644); err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct {
		pkg, src, input string
		n               int
	}{
		{"right", `rule main = s $$

rule s = item s "!" / item s / item

rule item = ("a" ";") #recover(skip=[^;]* ";")`, `strings.Repeat("b;", n)`, 250},
		{"left", `rule main = e $$

rule e = e "," item / item

rule item = ("a" ";") #recover(skip=[^;]* ";")`, `strings.TrimSuffix(strings.Repeat("b;,", n), ",")`, 500},
	} {
		g, err := parseTest(tt.src)
		if err != nil {
			t.Fatal(err)
		}
		code, err := codegentest.GenerateCode(t, g, common.GenOptions{Package: tt.pkg, Start: "main"})
		if err != nil {
			t.Fatal(err)
		}
		path := filepath.Join(dir, tt.pkg)
		if err := os.Mkdir(path, 0755); err != nil {
			t.Fatal(err)
		}
		fixture := strings.NewReplacer("PACKAGE", tt.pkg, "INPUT", tt.input, "ITEMS", fmt.Sprint(tt.n)).Replace(generatedGoRecoveredLinearConsumer)
		for name, data := range map[string][]byte{"parser.go": code, "linear_test.go": []byte(fixture)} {
			if err := os.WriteFile(filepath.Join(path, name), data, 0644); err != nil {
				t.Fatal(err)
			}
		}
	}
	return dir
}

const generatedGoRecoveredLinearConsumer = `package PACKAGE

import ("errors";"runtime";"strings";"testing")
func input(n int) string { return INPUT }
func minimum(t *testing.T, s string) uint64 {
 fits := func(n uint64) bool { _, err := Parse(s, WithLimits(Limits{Compute: n})); var le *LimitError; return !errors.As(err, &le) }
 lo, hi := uint64(0), uint64(1)
 for !fits(hi) { lo, hi = hi, hi*2; if hi > 1<<30 { t.Fatal("no finite budget") } }
 for lo+1 < hi { mid := (lo + hi) / 2; if fits(mid) { hi = mid } else { lo = mid } }
 return hi
}
func allocated(s string) uint64 {
 var before, after runtime.MemStats
 runtime.GC(); runtime.ReadMemStats(&before)
 Parse(s)
 runtime.ReadMemStats(&after)
 return after.TotalAlloc - before.TotalAlloc
}
func TestLinear(t *testing.T) {
 n := ITEMS
 _, err := Parse(input(4 * n))
 var se SyntaxErrors
 if !errors.As(err, &se) || len(se) != 4*n { t.Fatalf("every item recovers: %v", err) }
 small, large := minimum(t, input(n)), minimum(t, input(4*n))
 if large >= 5*small { t.Fatalf("Compute grows faster than the input: %d for %d items, %d for %d", small, n, large, 4*n) }
 small, large = allocated(input(n)), allocated(input(4*n))
 if large >= 5*small { t.Fatalf("allocation grows faster than the input: %d bytes for %d items, %d for %d", small, n, large, 4*n) }
}
`

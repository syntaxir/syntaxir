package libgo_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"testing"

	"syntaxir.dev/sxir/internal/testing/childexec"
	"syntaxir.dev/sxir/internal/testing/codegentest"
)

// hotInline lists the methods and functions that generated parsers call on their hot paths. A
// generated parser calls them across the package boundary, so they only cost a few instructions
// if the compiler can inline them; the test fails when a change to the library or core makes one of them
// too costly to inline. Each entry is as the compiler names it.
var hotInline = []string{
	"(*Parser).At",
	"(*Parser).AtEnd",
	"(*Parser).AtEndOrdinary",
	"(*Parser).AtLineStartOrdinary",
	"(*Parser).DropKids",
	"(*Parser).Enter",
	"(*Parser).Expect",
	// The test of a memoized rule's call for a deferred memoization, before the record of first calls.
	"(*Parser).FirstCall",
	"(*Parser).LiteralText",
	"(*Parser).Mark",
	"(*Parser).HasChar",
	// The list of a node's children, taken off the stack of gathered values at the end of a list.
	"(*Parser).Kids",
	"(*Parser).NewBranch",
	"(*Parser).NewBranchOrdinary",
	"(*Parser).NewNode",
	"(*Parser).NewNodeElems",
	"(*Parser).NewNodeOrdinary",
	"(*Parser).NewTerminal",
	"(*Parser).NewTerminalOrdinary",
	"(*Parser).Nodes",
	"(*Parser).PushRecovered",
	"(*Parser).Restore",
	"(*Parser).SetCapture",
	// The read of an ASCII character in place, which the library's hot reads call before PeekOrdinary.
	"(*Parser).asciiAt",
	// The stores of a memoized result, whose common cases change no side record.
	"(*memoSide).setExps",
	"(*memoSide).setPresentSet",
	"(*memoSide).setRecs",
	"(*memoSide).setVgen",
	// The library builds the sequence nodes of repetitions through it, as generated code does through
	// its twin NewNodeElems.
	"(*Parser).buildNodeElems",
	// Generated parsers unbox every argument of an action through them.
	"UnboxNode",
	"UnboxValue",
	// The stored node of valueimpl, which a generated parser builds and reads.
	"(*Node).End",
	"(*Node).Rule",
	"(*Node).Start",
	"(*Node).Type",
	"(*TMatch).TFresh",
	"(*TMatch).TKids",
	"(*TMatch).TSetSpan",
	"(*TMatch).TSpan",
	"(*TMatch).TSetFresh",
	"(*TMatch).TStruct",
	"(*TMatch).TText",
	"(*TParser).ClassFast",
	// The value of a scope, which for a scope that takes its one element as it is is the result.
	"(*TParser).ScopeValue",
}

// outOfLine lists the methods that the bodies of generated parsers call and that the compiler does
// not inline, most of them because their work is a call by design. The list is the record of the
// calls that a generated parser pays for, and TestGeneratedCallsInline holds it exact: a method that
// stops being inlined fails the test until it is fixed or entered here, and so does an entry that
// is inlined again or that no parser calls. Each entry is as the compiler names it.
var outOfLine = []string{
	"(*Parser).AttachCaptures",
	"(*Parser).Bind",
	"(*Parser).Call",
	"(*Parser).EmitStream",
	"(*Parser).Finish",
	"(*Parser).HasCharOrdinary",
	"(*Parser).InvokePlain",
	"(*Parser).Keep",
	"(*Parser).KeyUnits",
	"(*Parser).LeftAnswer",
	// The match of a literal through the library, which reads a stream, records the expectation and
	// builds the node. A body that reads its literals in place reaches it only as their fallback.
	"(*Parser).MatchLiteral",
	"(*Parser).MatchLiteralLogical",
	"(*Parser).MatchLiteralOrdinary",
	"(*Parser).MergeExpected",
	"(*Parser).NewErrorNode",
	"(*Parser).OperatorsRuleBuild",
	"(*Parser).Peek",
	"(*Parser).PeekOrdinary",
	"(*Parser).PollUnits",
	"(*Parser).Predicate",
	"(*Parser).Reset",
	"(*Parser).ResumeEnd",
	"(*Parser).ResumeNext",
	"(*Parser).ResumeStart",
	"(*Parser).ScanEnd",
	"(*Parser).ScanKids",
	"(*Parser).ScanReach",
	"(*Parser).ScopeValue",
	"(*Parser).ShapeCapture",
	"(*Parser).ShapeSingle",
	"(*Parser).SkipEnd",
	"(*Parser).SkipHit",
	"(*Parser).SkipKids",
	"(*Parser).SkipRunUnits",
	"(*Parser).SkipVisit",
	"(*Parser).StepCall",
	"(*Parser).StreamStart",
	"(*Parser).Text",
	"(*TParser).AttachCaptures",
	"(*TParser).Bind",
	"(*TParser).Call",
	"(*TParser).CallMemo",
	"(*TParser).DocumentCall",
	"(*TParser).Finish",
	"(*TParser).InvokePlain",
	"(*TParser).Kids",
	"(*TParser).LeftAnswer",
	"(*TParser).MatchLiteralOrdinary",
	"(*TParser).NewMatch",
	"(*TParser).NewMatchOrdinary",
	"(*TParser).NewNode",
	"(*TParser).NewNodeOrdinary",
	"(*TParser).NewTError",
	"(*TParser).OperatorsRuleBuild",
	"(*TParser).Predicate",
	"(*TParser).Reset",
	"(*TParser).ResumeBegin",
	"(*TParser).ResumeEnd",
	"(*TParser).ResumeNext",
	"(*TParser).ResumeStart",
	"(*TParser).ScanKids",
	"(*TParser).ShapeCapture",
	"(*TParser).ShapeSingle",
	"(*TParser).SkipKids",
	"(*TParser).SkipValue",
	"(*TParser).TConvertResult",
	"(*TParser).TConvertResultOwned",
}

// inlineDecisions builds the library and the stored node of valueimpl and returns the compiler's
// inlining decisions.
func inlineDecisions(t *testing.T) []byte {
	t.Helper()
	if testing.Short() {
		t.Skip("runs the compiler")
	}
	cmd := childexec.Command("go", "build", "-gcflags=-m=2", ".", "../value/impl")
	cmd.Dir = filepath.Join(codegentest.ModuleRoot(), "pkg", "runtime", "libgo")
	cmd.Env = append(os.Environ(), "GOFLAGS="+os.Getenv("GOFLAGS"))
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("go build: %v\n%s", err, out)
	}
	return out
}

// inlineReport runs the compiler on the library and the stored node of valueimpl, and returns the
// functions that it reports it can inline and those that it reports it cannot.
func inlineReport(t *testing.T) (can, cannot map[string]bool) {
	t.Helper()
	out := inlineDecisions(t)
	can, cannot = map[string]bool{}, map[string]bool{}
	for _, m := range regexp.MustCompile(`can inline (\S+) with cost`).FindAllSubmatch(out, -1) {
		can[string(m[1])] = true
	}
	for _, m := range regexp.MustCompile(`cannot inline (\S+): `).FindAllSubmatch(out, -1) {
		cannot[string(m[1])] = true
	}
	return can, cannot
}

func TestHotPathHooksInline(t *testing.T) {
	if testing.Short() {
		t.Skip("runs the compiler")
	}
	can, _ := inlineReport(t)
	for _, name := range hotInline {
		if !can[name] {
			t.Errorf("%s can no longer be inlined", name)
		}
	}
}

// generatedParsers are the checked-in generated parsers whose calls TestGeneratedCallsInline reads,
// from the module root.
var generatedParsers = []string{
	"internal/bench/parsers/*/parser.go",
	"internal/frontend/parser/sxirparser/parser.go",
	"spec/language/internal/classretry/parser.go",
}

// parserCall matches a call of an exported method on the parser of a generated body. A typed body
// also calls methods of the Parser that its parser embeds, by naming it: the first group is then
// not empty.
var parserCall = regexp.MustCompile(`\bp\.(Parser\.)?([A-Z]\w*)\(`)

// parserReceivers are the receivers that a method called on the parser of a generated body has: the
// two parsers and the state that both embed. embeddedReceivers are those of a method called on the
// Parser that a typed parser embeds.
var (
	parserReceivers   = []string{"(*Parser).", "(*TParser).", "(*core)."}
	embeddedReceivers = []string{"(*Parser).", "(*core)."}
)

// TestGeneratedCallsInline checks every method that the checked-in generated parsers call on their
// parser or on the Parser that it embeds: the compiler inlines it, on each parser that the call can
// reach, or outOfLine names it.
func TestGeneratedCallsInline(t *testing.T) {
	if testing.Short() {
		t.Skip("runs the compiler")
	}
	can, cannot := inlineReport(t)
	// called holds the receivers that each called method can have.
	called := map[string][]string{}
	for _, pattern := range generatedParsers {
		files, err := filepath.Glob(filepath.Join(codegentest.ModuleRoot(), filepath.FromSlash(pattern)))
		if err != nil || len(files) == 0 {
			t.Fatalf("no generated parser matches %s (%v)", pattern, err)
		}
		for _, file := range files {
			src, err := os.ReadFile(file)
			if err != nil {
				t.Fatal(err)
			}
			for _, m := range parserCall.FindAllSubmatch(src, -1) {
				name, receivers := string(m[2]), parserReceivers
				if len(m[1]) > 0 {
					receivers = embeddedReceivers
				}
				for _, recv := range receivers {
					if !slices.Contains(called[name], recv) {
						called[name] = append(called[name], recv)
					}
				}
			}
		}
	}
	paid := map[string]bool{}
	for name, receivers := range called {
		known := false
		for _, recv := range receivers {
			switch q := recv + name; {
			case can[q]:
				known = true
			case cannot[q]:
				known = true
				paid[q] = true
				if !slices.Contains(outOfLine, q) {
					t.Errorf("generated parsers call %s, which the compiler does not inline and outOfLine does not name", q)
				}
			}
		}
		if !known {
			t.Errorf("generated parsers call %s, which the compiler reports for no parser", name)
		}
	}
	for _, q := range outOfLine {
		if !paid[q] {
			t.Errorf("outOfLine names %s, which the compiler inlines or no generated parser calls", q)
		}
	}
}

// TestLiteralPrefixInlines checks that the literal matches that a parser calls for the literals it
// does not print in place inline the in-place prefix test, whose first-byte comparison is what makes
// their in-place path cheap.
func TestLiteralPrefixInlines(t *testing.T) {
	out := inlineDecisions(t)
	calls := map[string][]int{} // file name, lines of inlined calls of the prefix test
	for _, m := range regexp.MustCompile(`(?m)^\S*?([^/\s]+\.go):(\d+):\d+: inlining call to \(\*Parser\)\.hasLiteralPrefix$`).FindAllSubmatch(out, -1) {
		line, _ := strconv.Atoi(string(m[2]))
		calls[string(m[1])] = append(calls[string(m[1])], line)
	}
	dir := filepath.Join(codegentest.ModuleRoot(), "pkg", "runtime", "libgo")
	for _, c := range []struct{ file, fn string }{{"lib.go", "MatchLiteral"}, {"units.go", "MatchLiteralLogical"}} {
		fset := token.NewFileSet()
		f, err := parser.ParseFile(fset, filepath.Join(dir, c.file), nil, parser.SkipObjectResolution)
		if err != nil {
			t.Fatal(err)
		}
		var decl *ast.FuncDecl
		for _, d := range f.Decls {
			if fd, ok := d.(*ast.FuncDecl); ok && fd.Recv != nil && fd.Name.Name == c.fn {
				decl = fd
			}
		}
		if decl == nil {
			t.Fatalf("%s declares no method %s", c.file, c.fn)
		}
		from, to := fset.Position(decl.Pos()).Line, fset.Position(decl.End()).Line
		inlined := false
		for _, line := range calls[c.file] {
			inlined = inlined || from <= line && line <= to
		}
		if !inlined {
			t.Errorf("%s no longer inlines (*Parser).hasLiteralPrefix", c.fn)
		}
	}
}

package libgo_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"regexp"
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
	// The calls of action code that a generated parser reaches through the parser of a context or of
	// a typed parser: the count of the units of a sized value, the comparison of two texts, and the
	// read of an item of a list.
	"(*Parser).TextEqual",
	"(*Parser).UnitsSized",
	"(*TParser).ActionItemAt",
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

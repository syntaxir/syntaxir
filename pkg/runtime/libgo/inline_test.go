package libgo_test

import (
	"os"
	"path/filepath"
	"regexp"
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
	"(*Parser).LiteralText",
	"(*Parser).Mark",
	"(*Parser).HasChar",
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
	// The guard of an alternative on its first character, an ASCII character compared in place.
	"(*Parser).HasByteOrdinary",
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
}

func TestHotPathHooksInline(t *testing.T) {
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
	can := map[string]bool{}
	for _, m := range regexp.MustCompile(`can inline (\S+) with cost`).FindAllSubmatch(out, -1) {
		can[string(m[1])] = true
	}
	for _, name := range hotInline {
		if !can[name] {
			t.Errorf("%s can no longer be inlined", name)
		}
	}
}

package print_test

import (
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/testing/childexec"
	"syntaxir.dev/sxir/internal/testing/codegentest"
)

// outOfLine lists the methods that the bodies of generated parsers call and that the compiler does
// not inline, most of them because their work is a call by design. The list is the record of the
// calls that a generated parser pays for. TestGeneratedCallsInline holds the calls of its fixture
// parsers to it: a method that stops being inlined fails the test until it is fixed or entered here,
// and so does an entry that the compiler inlines again. The list covers the calls of the fixtures
// and of the other generated parsers; an entry no fixture calls is not checked. Each entry is as
// the compiler names it.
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

// inlinedSite matches a call site that the compiler inlines, in the output of -gcflags=-m=2 of the
// generated packages. The name is as the compiler writes it, with its package qualifier.
var inlinedSite = regexp.MustCompile(`inlining call to (\S+)`)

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

// callFixtures are the corpus grammars whose parsers TestGeneratedCallsInline generates, typed and
// untyped: their calls cover the methods of the library that generated bodies call on their hot
// paths.
var callFixtures = []string{"grammars/json"}

// compilerName is the name of a function or method as the compiler writes it in its inlining
// report, without the package qualifier, which outOfLine and the library's report do not carry.
func compilerName(name string) string {
	if i := strings.Index(name, "(*"); i >= 0 {
		return name[i:]
	}
	if i := strings.LastIndex(name, "."); i >= 0 {
		return name[i+1:]
	}
	return name
}

// TestGeneratedCallsInline generates the parsers of callFixtures typed and untyped, and checks every
// method that they call on their parser or on the Parser that it embeds: the compiler inlines it on
// each call site that reaches it, or outOfLine names it. An entry of outOfLine that the compiler
// inlines in these parsers is stale.
func TestGeneratedCallsInline(t *testing.T) {
	if testing.Short() {
		t.Skip("builds generated code")
	}
	goBin := filepath.Join(runtime.GOROOT(), "bin", "go")
	if _, err := os.Stat(goBin); err != nil {
		t.Skip("go command not found")
	}
	// The check reads the ordinary form of the default output, which the budget controls do not change.
	codegentest.PinOrdinary(t)
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte(codegentest.GoMod("codegentest")), 0o644); err != nil {
		t.Fatal(err)
	}
	var pkgs []string
	for _, c := range codegentest.CorpusWithParsers(t) {
		if !slices.Contains(callFixtures, c.Name) {
			continue
		}
		g := mustParse(c.Src)
		for _, typed := range []bool{false, true} {
			pkg := strings.ReplaceAll(c.Name, "/", "_")
			if typed {
				pkg += "_typed"
			}
			codegentest.GeneratePackage(t, dir, pkg, g, common.GenOptions{Types: typed, Recognize: true})
			pkgs = append(pkgs, "./"+pkg)
		}
	}
	if len(pkgs) == 0 {
		t.Fatalf("the corpus has none of %v", callFixtures)
	}
	cmd := childexec.Command(goBin, append([]string{"build", "-gcflags=-m=2"}, pkgs...)...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), codegentest.GoFlagsEnv, "GOTOOLCHAIN=local")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("go build: %v\n%s", err, out)
	}
	inlined := map[string]bool{}
	for _, m := range inlinedSite.FindAllSubmatch(out, -1) {
		inlined[compilerName(string(m[1]))] = true
	}
	// called holds the receivers that each called method can have.
	called := map[string][]string{}
	for _, pkg := range pkgs {
		src, err := os.ReadFile(filepath.Join(dir, pkg, "parser.go"))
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
	for name, receivers := range called {
		ok := false
		for _, recv := range receivers {
			q := recv + name
			if inlined[q] || slices.Contains(outOfLine, q) {
				ok = true
			}
		}
		if !ok {
			t.Errorf("generated parsers call %s, which the compiler does not inline and outOfLine does not name", name)
		}
	}
	for _, q := range outOfLine {
		if inlined[q] {
			t.Errorf("outOfLine names %s, which the compiler inlines in the generated parsers", q)
		}
	}
}

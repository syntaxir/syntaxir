package print_test

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"hash"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/backend/codegen/golang/print"
	"syntaxir.dev/sxir/internal/testing/childexec"
	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/internal/testing/mutanttest"
)

// streamCases are the grammars with a #stream repetition of the generated-code tests, and the checked-in
// grammars that have one.
func streamCases(t *testing.T) []codegentest.Case {
	t.Helper()
	cases := append([]codegentest.Case(nil), streamCorpus...)
	for _, c := range codegentest.GenCorpus(t) {
		if strings.Contains(c.Src, "#stream") {
			cases = append(cases, c)
		}
	}
	for _, name := range []string{"csv"} {
		src, err := os.ReadFile(filepath.Join("..", "..", "..", "..", "..", "testdata", "grammars", name, name+".sxir"))
		if err != nil {
			t.Fatal(err)
		}
		c := codegentest.Case{Name: name, Src: string(src), Inputs: []string{"", "\ufeffa,b\r\n", "a,\"x\"\"y\"\n\n", "a,\"unterminated", "a\rb\r\n"}}
		files, _ := filepath.Glob(filepath.Join("..", "..", "..", "..", "..", "testdata", "grammars", name, "*.txt"))
		for _, f := range files {
			in, err := os.ReadFile(f)
			if err != nil {
				t.Fatal(err)
			}
			if len(in) <= 3<<10 {
				c.Inputs = append(c.Inputs, string(in))
			}
		}
		cases = append(cases, c)
	}
	return cases
}

// streamForms are the builds that the stream tests run: ordinary, with budget controls, and observable.
var streamForms = []struct {
	name              string
	controls, observe bool
}{{"ordinary", false, false}, {"controls", true, false}, {"observability", false, true}, {"observability+controls", true, true}}

// TestFlowStreamBodyIsBatchBody generates ParseStream with the stream body of the start rule printed from
// Flow IR and checks the form of the body, in every form: with the statements of the stream removed (the
// start of the stream before the repetition, and the delivery of each element in place of gathering it) and
// the methods it calls expanded, it is the text of the rule's batch body. The batch bodies are the ones
// the Node-table tests check, and the tests that run the parsers compare the behavior with the engine.
func TestFlowStreamBodyIsBatchBody(t *testing.T) {
	t.Parallel()
	codegentest.EachMode(t, testFlowStreamBodyIsBatchBody)
}

func testFlowStreamBodyIsBatchBody(t *testing.T) {
	flowN := 0
	var flowed []string
	var cur string
	gh := &print.Hooks{}
	codegentest.SetGenHooks(t, gh)
	gh.StreamRoute = func(table string, r *common.Rule) { flowN++; flowed = append(flowed, cur) }
	for _, form := range streamForms {
		for _, c := range streamCases(t) {
			t.Run(c.Name+"/"+form.name, func(t *testing.T) {
				g, err := parseTest(c.Src)
				if err != nil {
					t.Fatal(err)
				}
				cur = c.Name + "/" + form.name
				before := flowN
				code, err := codegentest.GenerateCode(t, g, common.GenOptions{Package: "x", Start: "main", Stream: true, SourceInfo: true, NoLimitControls: !form.controls, Observability: form.observe})
				if err != nil {
					if strings.Contains(err.Error(), "needs a #stream repetition") {
						t.Skip("the #stream of the grammar is not at the top of the start rule")
					}
					t.Fatal(err)
				}
				if flowN == before {
					return // a start rule that is not printed from Flow IR
				}
				src := string(code)
				stream, batch := bodyClosure(t, src, streamBodyRef), bodyClosure(t, src, batchBodyRef)
				if err := streamPlacement(src); err != nil {
					t.Errorf("the stream statements are misplaced: %v", err)
				}
				stripped := streamStatements.ReplaceAllString(stream, "")
				if stripped == stream {
					t.Fatal("the stream body has no stream statement")
				}
				if stripped != batch {
					t.Errorf("without its stream statements, the stream body differs from the batch body:\n%s", firstLineDifference(stripped, batch))
				}
				if form.observe {
					// The traced copy of the stream body is the traced copy of the batch body in the same way.
					stream, batch := bodyClosure(t, src, tracedStreamBodyRef), bodyClosure(t, src, tracedBatchBodyRef)
					if stripped := streamStatements.ReplaceAllString(stream, ""); stripped == stream {
						t.Error("the traced stream body has no stream statement")
					} else if stripped != batch {
						t.Errorf("without its stream statements, the traced stream body differs from the traced batch body:\n%s", firstLineDifference(stripped, batch))
					}
				}
			})
		}
	}
	gh.StreamRoute = nil
	if flowN == 0 {
		t.Fatal("no stream body is printed from Flow IR: the test exercises nothing")
	}
	t.Logf("%d stream bodies from Flow IR", flowN)
	// Every start rule prints from Flow IR (otherwise the generation fails): a body with a recovery uses the
	// framed body of any other rule, and the stream repetition delivers the elements.
	for _, want := range []string{"recovery in the start rule", "stream element recovery"} {
		if !slices.ContainsFunc(flowed, func(f string) bool { return strings.HasPrefix(f, want+"/") }) {
			t.Errorf("the start rule of %q is expected to print from Flow IR, but did not", want)
		}
	}
}

// firstLineDifference describes the first line at which a and b differ.
func firstLineDifference(a, b string) string {
	al, bl := strings.Split(a, "\n"), strings.Split(b, "\n")
	for i := 0; i < len(al) && i < len(bl); i++ {
		if al[i] != bl[i] {
			return fmt.Sprintf("line %d:\n stream %s\n batch  %s", i+1, al[i], bl[i])
		}
	}
	return fmt.Sprintf("lengths %d and %d lines", len(al), len(bl))
}

var (
	// The stream copy runs no deep form: its body is set together with a nil Deep.
	streamBodyRef = regexp.MustCompile(`(?m)^\tstreamRule\.Body, streamRule\.Deep = (e\d+), nil$`)
	batchBodyRef  = regexp.MustCompile(`(?m)^\trules\[\d+\]\.Body = (e\d+)$`)
	// The traced copies, in a build with observability.
	tracedStreamBodyRef = regexp.MustCompile(`(?m)^\tstreamRuleTraced\.Body = (e\d+)$`)
	tracedBatchBodyRef  = regexp.MustCompile(`(?m)^\trulesTraced\[\d+\]\.Body = (e\d+)$`)
	streamMethodRe      = regexp.MustCompile(`(?ms)^func (e\d+)\(p \*rt\.Parser(?:, _ int)?\) \(\*rt\.StoredNode, bool\) \{\n.*?^\}\n`)
	methodRefRe         = regexp.MustCompile(`\be\d+\b`)
	scopeVarRe          = regexp.MustCompile(`\bscope\d+\b`)
	// streamStatements are the statements that the stream repetition adds to the batch body.
	// The resumable form of a batch body, and the test of the stream before a stream statement in it.
	deepStepRe       = regexp.MustCompile(`(?ms)^func \(fr_ \*deepFrame\d+\) Step\(p \*rt\.Parser\) bool \{\n.*?^\}\n`)
	deepStreamTest   = regexp.MustCompile(`^\t+if !p\.StreamsIn\(\d+, (?:true|false)\) \{$`)
	streamStatements = regexp.MustCompile(`(?m)^\t+if p\.StreamsIn\(\d+, (?:true|false)\) \{\n(\t+p\.StreamStart\(\)\n|\t+p\.EmitStream\(.*\)\n\t+if p\.Pos == x\d+\.Pos \{\n\t+break\n\t+\}\n\t+continue\n)\t+\}\n`)
)

// bodyClosure returns the text of the method that the first line of the generated code matching ref names,
// with the methods it calls expanded (recursion is cut at the second call).
func bodyClosure(t *testing.T, src string, ref *regexp.Regexp) string {
	t.Helper()
	m := ref.FindStringSubmatch(src)
	if m == nil {
		t.Fatalf("no body line %v in the generated code", ref)
	}
	methods := map[string]string{}
	for _, m := range streamMethodRe.FindAllStringSubmatch(src, -1) {
		methods[m[1]] = m[0]
	}
	var expand func(name string, stack map[string]bool) string
	expand = func(name string, stack map[string]bool) string {
		text, ok := methods[name]
		if !ok || stack[name] {
			return "<" + name + ">"
		}
		stack[name] = true
		defer delete(stack, name)
		lines := strings.SplitN(text, "\n", 2) // the head names the method
		return "{" + methodRefRe.ReplaceAllStringFunc(lines[1], func(n string) string { return expand(n, stack) }) + "}"
	}
	// The package variables of capture names are numbered in the order the methods are printed.
	return scopeVarRe.ReplaceAllString(expand(m[1], map[string]bool{}), "scope")
}

// TestGeneratedFlowStreamMatchesEngine runs the generated ParseStream, with the stream body printed from Flow
// IR, against the engine's ParseStream, in every form: the emitted elements, the
// reader calls made before each, the diagnostics and the final error, for reader chunkings, reader errors,
// callback errors, iterators and both position units (testGeneratedStreams). The route must be taken, so
// that the test cannot pass without exercising it.
func TestGeneratedFlowStreamMatchesEngine(t *testing.T) {
	t.Parallel()
	codegentest.EachMode(t, testGeneratedFlowStreamMatchesEngine)
}

func testGeneratedFlowStreamMatchesEngine(t *testing.T) {
	if testing.Short() {
		t.Skip("builds generated code")
	}
	goBin := filepath.Join(runtime.GOROOT(), "bin", "go")
	if _, err := os.Stat(goBin); err != nil {
		t.Skip("go command not found")
	}
	cases := streamCases(t)
	taken := 0
	gh := &print.Hooks{}
	codegentest.SetGenHooks(t, gh)
	gh.StreamRoute = func(table string, r *common.Rule) { taken++ }
	for _, form := range streamForms {
		t.Run(form.name, func(t *testing.T) {
			before := taken
			testGeneratedStreams(t, goBin, cases, common.GenOptions{NoLimitControls: !form.controls, Observability: form.observe})
			if taken == before {
				t.Errorf("no stream body is printed from Flow IR")
			}
		})
	}
}

// streamProbeMain is the consumer of the generated stream packages: for each input and chunk size it prints
// the number and hash of the trace events, the hash of the profile (without times) and of the emitted
// elements with the number of reader calls before each, and the error.
const streamProbeMain = `package main

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"

	sxirruntime "syntaxir.dev/sxir/pkg/runtime"; sxirinstrument "syntaxir.dev/sxir/pkg/runtime/instrument"
	sxirvalue "syntaxir.dev/sxir/pkg/runtime/value"
IMPORTS)

var entries = []func(io.Reader, func(sxirvalue.Node) error, ...sxirruntime.ParseOption) error{
ENTRIES}

func sum(v any) string {
	b, _ := json.Marshal(v)
	return fmt.Sprintf("%x", sha256.Sum256(b))[:16]
}

type reader struct {
	s     string
	chunk int
	reads *int
}

func (r *reader) Read(b []byte) (int, error) {
	*r.reads++
	if r.s == "" {
		return 0, io.EOF
	}
	n := len(r.s)
	if r.chunk > 0 && n > r.chunk {
		n = r.chunk
	}
	if n > len(b) {
		n = len(b)
	}
	copy(b, r.s[:n])
	r.s = r.s[n:]
	return n, nil
}

func main() {
	var inputs [][]string
	data, _ := os.ReadFile(os.Args[1])
	json.Unmarshal(data, &inputs)
	for i := range inputs {
		for j, in := range inputs[i] {
			for _, chunk := range []int{0, 1, 5} {
				var events []sxirinstrument.TraceEvent
				var elems []any
				reads := 0
				emit := func(n sxirvalue.Node) error { elems = append(elems, [2]any{reads, n}); return nil }
				err := entries[i](&reader{s: in, chunk: chunk, reads: &reads}, emit, sxirruntime.WithTrace(func(e sxirinstrument.TraceEvent) { events = append(events, e) }))
				var prof sxirinstrument.Profile
				reads = 0
				elems2 := 0
				perr := entries[i](&reader{s: in, chunk: chunk, reads: &reads}, func(sxirvalue.Node) error { elems2++; return nil }, sxirruntime.WithProfile(&prof))
				snap := prof.Snapshot()
				snap.Time = 0
				for k := range snap.Rules {
					snap.Rules[k].Time, snap.Rules[k].SelfTime = 0, 0
				}
				fmt.Printf("%d/%d/%d stream events=%d trace=%s profile=%s elems=%d,%s emitted=%d err=%q perr=%q\n", i, j, chunk, len(events), sum(events), sum(snap), len(elems), sum(elems), elems2, fmt.Sprint(err), fmt.Sprint(perr))
				_ = strings.Contains
			}
		}
	}
}
`

var streamProbeLine = regexp.MustCompile(`^(\S+) stream events=(\d+) trace=(\w+) profile=(\w+) elems=(\d+),(\w+) emitted=(\d+) err=(.*) perr=(.*)$`)

// runStreamProbes builds the cases with a stream as the packages f0..fN (the stream body printed from Flow IR,
// mutated by mutate if not nil), and returns the report lines and the cases built (those with a #stream at the
// top of the start rule); the lines of a mutant are nil if its consumer fails.
func runStreamProbes(t *testing.T, cases []codegentest.Case, form struct {
	name              string
	controls, observe bool
}, mutate func([]byte) []byte) (lines []string, kept []codegentest.Case) {
	t.Helper()
	dir := t.TempDir()
	write := func(name, content string) {
		path := filepath.Join(dir, name)
		os.MkdirAll(filepath.Dir(path), 0o755)
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("go.mod", codegentest.GoMod("streamprobe"))
	var inputs [][]string
	for _, c := range cases {
		g, err := parseTest(c.Src)
		if err != nil {
			t.Fatalf("%s: %v", c.Name, err)
		}
		i := len(kept)
		o := common.GenOptions{Package: fmt.Sprintf("f%d", i), Start: "main", Stream: true, SourceInfo: true, NoLimitControls: !form.controls, Observability: form.observe}
		code, err := codegentest.GenerateCode(t, g, o)
		if err != nil {
			if strings.Contains(err.Error(), "needs a #stream repetition") {
				continue
			}
			t.Fatalf("%s: %v", c.Name, err)
		}
		if mutate != nil {
			code = mutate(code)
		}
		write(fmt.Sprintf("f%d/parser.go", i), string(code))
		kept = append(kept, c)
		inputs = append(inputs, c.Inputs)
	}
	var imports, entries strings.Builder
	for i := range kept {
		fmt.Fprintf(&imports, "\tf%d \"streamprobe/f%d\"\n", i, i)
		fmt.Fprintf(&entries, "\tf%d.ParseStream,\n", i)
	}
	write("main.go", strings.NewReplacer("IMPORTS", imports.String(), "ENTRIES", entries.String()).Replace(streamProbeMain))
	data, _ := json.Marshal(inputs)
	write("inputs.json", string(data))
	cmd := childexec.Command(filepath.Join(runtime.GOROOT(), "bin", "go"), "run", ".", "inputs.json")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), codegentest.GoFlagsEnv, "GOTOOLCHAIN=local")
	var stderr strings.Builder
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		if mutate != nil {
			return nil, kept // the mutant breaks the parse: a failure the comparison sees
		}
		t.Fatalf("go run: %v\n%s", err, stderr.String())
	}
	for _, l := range strings.Split(strings.TrimSuffix(string(out), "\n"), "\n") {
		if !streamProbeLine.MatchString(l) {
			t.Fatalf("go run: malformed probe line %q", l)
		}
		lines = append(lines, l)
	}
	return lines, kept
}

// streamReportDiffs returns the ids of the reports of got that differ from those of want, the reports of the
// unmutated build.
func streamReportDiffs(t *testing.T, got, want []string) (differing []string) {
	t.Helper()
	if len(got) != len(want) || len(got) == 0 {
		t.Fatalf("%d reports and %d expected", len(got), len(want))
	}
	events, elems := 0, 0
	for i := range got {
		if got[i] != want[i] {
			differing = append(differing, got[i][:strings.Index(got[i], " ")])
			if len(differing) <= 3 {
				t.Logf("report %d differs:\n got  %s\n want %s", i, got[i], want[i])
			}
		}
		m := streamProbeLine.FindStringSubmatch(want[i])
		var n, e int
		fmt.Sscanf(m[2], "%d", &n)
		fmt.Sscanf(m[5], "%d", &e)
		events, elems = events+n, elems+e
	}
	if events == 0 || elems == 0 {
		t.Fatalf("the reports have %d events and %d elements", events, elems)
	}
	return differing
}

// streamGolden holds, for each form and case, one digest of the reports of all its inputs and reader
// chunkings ("form/case"), with the number of events and elements, and, for each input and chunking whose
// parse or profiled parse ended with an error, the report itself ("form/case | input/chunk"). The elements
// and errors are also compared with the engine's ParseStream (TestGeneratedFlowStreamMatchesEngine); the
// trace events and the profile are frozen here.
const (
	streamGolden       = "testdata/stream.golden"
	streamGoldenHeader = "# Reports of the stream parses with observability, per form and case: the number of inputs, trace events and\n" +
		"# elements and a digest of the reports of all inputs and reader chunkings (trace and profile hashes, elements with the\n" +
		"# reader calls before each, errors); the report of an input that ended with an error is listed under its case.\n" + codegentest.GoldenRules
)

var streamGoldenFile = codegentest.GoldenFile{Path: streamGolden, Header: streamGoldenHeader, CaseOf: codegentest.GoldenCaseBefore}

// streamEntries returns the entries of the golden for the reports of the cases built.
func streamEntries(t *testing.T, form string, lines []string, kept []codegentest.Case) map[string]string {
	t.Helper()
	hashes := make([]hash.Hash, len(kept))
	reports, events, elems := make([]int, len(kept)), make([]int, len(kept)), make([]int, len(kept))
	for i := range hashes {
		hashes[i] = sha256.New()
	}
	// Two cases may have the same name (a case of the generated corpus and one of the stream corpus): the
	// later ones are told apart by their order among those of the name, which adding other cases does not move.
	labels := make([]string, len(kept))
	seen := map[string]int{}
	for i, c := range kept {
		seen[c.Name]++
		labels[i] = c.Name
		if seen[c.Name] > 1 {
			labels[i] = fmt.Sprintf("%s#%d", c.Name, seen[c.Name])
		}
	}
	got := map[string]string{}
	for _, l := range lines {
		id, rest, _ := strings.Cut(l, " ")
		n, tail, _ := strings.Cut(id, "/") // the case number is not part of the digest or the key
		var idx int
		fmt.Sscanf(n, "%d", &idx)
		io.WriteString(hashes[idx], tail+" "+rest+"\n")
		m := streamProbeLine.FindStringSubmatch(l)
		var ev, el int
		fmt.Sscanf(m[2], "%d", &ev)
		fmt.Sscanf(m[5], "%d", &el)
		reports[idx]++
		events[idx], elems[idx] = events[idx]+ev, elems[idx]+el
		if m[8] != `"<nil>"` || m[9] != `"<nil>"` {
			got[fmt.Sprintf("%s/%s | %s", form, labels[idx], tail)] = rest
		}
	}
	for i := range kept {
		key := form + "/" + labels[i]
		if _, dup := got[key]; dup {
			t.Fatalf("two cases under the key %q: case names repeat", key)
		}
		got[key] = fmt.Sprintf("reports=%d events=%d elems=%d %x", reports[i], events[i], elems[i], hashes[i].Sum(nil)[:12])
	}
	return got
}

// TestFlowStreamObservationsMatchGolden checks what a stream parse observes and emits: the trace events, the
// profile, the elements with the reader calls made before each, and the error of the Flow stream body equal
// those of testdata/stream.golden, for each stream grammar, each reader chunking and each form with
// observability. Every report also has events and elements (streamReportDiffs).
func TestFlowStreamObservationsMatchGolden(t *testing.T) {
	t.Parallel()
	codegentest.EachMode(t, testFlowStreamObservationsMatchGolden)
}

func testFlowStreamObservationsMatchGolden(t *testing.T) {
	if testing.Short() {
		t.Skip("builds generated consumers")
	}
	cases := streamCases(t)
	for _, form := range streamForms {
		if !form.observe {
			continue
		}
		t.Run(form.name, func(t *testing.T) {
			lines, kept := runStreamProbes(t, cases, form, nil)
			streamReportDiffs(t, lines, lines) // events and elements exist
			streamGoldenFile.Check(t, form.name+"/", streamEntries(t, form.name, lines, kept))
		})
	}
}

// streamPlacement checks the placement of the stream statements in generated code that has one stream body, and
// its traced copy in a build with observability (each in two variants, ordinary and controlled, in a
// budget-controlled build): each body holds the starts and deliveries of its variants, and each variant has
// exactly one StreamStart and one delivery (EmitStream), the delivery inside a loop and the start outside that
// loop and before it. The comparison with the batch body cannot see where a statement is, as it removes them.
//
// A start rule on a cycle of calls also has a resumable form of its batch body (a Step method of a deep frame),
// which a nested call of the rule runs past the nesting threshold. Its statements are those of the batch body,
// the stream statements included, each under the test of the stream (p.StreamsIn), which fails in a nested
// call; the checks above cover the plain forms, and the stream statements of a resumable form must each be
// under that test.
func streamPlacement(src string) error {
	for _, step := range deepStepRe.FindAllString(src, -1) {
		lines := strings.Split(step, "\n")
		for i, l := range lines {
			if !strings.Contains(l, "p.StreamStart()") && !strings.Contains(l, "p.EmitStream(") {
				continue
			}
			if i < 3 || !deepStreamTest.MatchString(lines[i-3]) || !strings.HasPrefix(strings.TrimSpace(lines[i-2]), "goto l") {
				return fmt.Errorf("a stream statement of a resumable form is not under the test of the stream: %s", strings.TrimSpace(l))
			}
		}
	}
	src = deepStepRe.ReplaceAllString(src, "")
	starts, emits := strings.Count(src, "p.StreamStart()"), strings.Count(src, "p.EmitStream(")
	if starts != emits || starts < 1 || starts > 4 {
		return fmt.Errorf("%d stream starts and %d deliveries, want one of each per variant", starts, emits)
	}
	if n := len(streamStatements.FindAllString(src, -1)); n != 2*starts {
		return fmt.Errorf("%d guarded stream statements, want %d", n, 2*starts)
	}
	var methods []string
	inMethods := 0
	for _, m := range streamMethodRe.FindAllString(src, -1) {
		if strings.Contains(m, "p.EmitStream(") {
			methods = append(methods, m)
			inMethods += strings.Count(m, "p.StreamStart()")
		}
	}
	if len(methods) > 2 || inMethods != starts {
		return fmt.Errorf("the stream statements are in different methods")
	}
	for _, method := range methods {
		if err := streamPlacementIn(method); err != nil {
			return err
		}
	}
	return nil
}

// streamPlacementIn checks the placement of the stream statements in the method of one stream body.
func streamPlacementIn(method string) error {
	starts, emits := strings.Count(method, "p.StreamStart()"), strings.Count(method, "p.EmitStream(")
	if starts != emits || starts > 2 {
		return fmt.Errorf("the stream statements are in different methods")
	}
	lines := strings.Split(method, "\n")
	var startAt, emitAt []int
	for i, l := range lines {
		if strings.Contains(l, "p.EmitStream(") {
			emitAt = append(emitAt, i)
		}
		if strings.Contains(l, "p.StreamStart()") {
			startAt = append(startAt, i)
		}
	}
	for k, emit := range emitAt {
		// The loop that holds the delivery: scan out from it through the enclosing blocks.
		depth, head := 0, -1
		for i := emit - 1; i >= 0 && head < 0; i-- {
			l := strings.TrimSpace(lines[i])
			closes, opens := strings.HasPrefix(l, "}"), strings.HasSuffix(l, "{")
			switch {
			case closes && opens:
			case closes:
				depth++
			case opens:
				if depth > 0 {
					depth--
				} else if strings.HasPrefix(l, "for ") {
					head = i
				}
			}
		}
		if head < 0 {
			return fmt.Errorf("delivery %d is not inside a loop", k)
		}
		if startAt[k] >= head {
			return fmt.Errorf("stream start %d is not before the loop of its delivery", k)
		}
		if k > 0 && startAt[k] < emitAt[k-1] {
			return fmt.Errorf("stream start %d lies before delivery %d", k, k-1)
		}
	}
	return nil
}

// TestFlowStreamPlacementMutants checks that the placement check notices a stream start inside the loop and a
// duplicated delivery, which the comparison with the batch body and the parses do not tell from the
// original.
func TestFlowStreamPlacementMutants(t *testing.T) {
	mutanttest.SkipUnlessChanged(t, mutanttest.Pipeline...)
	t.Parallel()
	codegentest.EachMode(t, func(t *testing.T) {
		g, err := parseTest(streamCorpus[0].Src)
		if err != nil {
			t.Fatal(err)
		}
		code, err := codegentest.GenerateCode(t, g, common.GenOptions{Package: "x", Start: "main", Stream: true, SourceInfo: true})
		if err != nil {
			t.Fatal(err)
		}
		src := string(code)
		if err := streamPlacement(src); err != nil {
			t.Fatalf("the generated code: %v", err)
		}
		startBlock := regexp.MustCompile(`(?m)^\t+if p\.StreamsIn\(\d+, (?:true|false)\) \{\n\t+p\.StreamStart\(\)\n\t+\}\n`)
		emitBlock := regexp.MustCompile(`(?m)^\t+if p\.StreamsIn\(\d+, (?:true|false)\) \{\n\t+p\.EmitStream\(.*\)\n\t+if p\.Pos == x\d+\.Pos \{\n\t+break\n\t+\}\n\t+continue\n\t+\}\n`)
		sb, eb := startBlock.FindString(src), emitBlock.FindString(src)
		if sb == "" || eb == "" {
			t.Fatal("no stream blocks in the generated code")
		}
		for _, m := range []struct{ name, code string }{
			{"start inside the loop", strings.Replace(strings.Replace(src, sb, "", 1), eb, sb+eb, 1)},
			{"duplicated delivery", strings.Replace(src, eb, eb+eb, 1)},
			{"start after the loop", strings.Replace(strings.Replace(src, sb, "", 1), eb, eb+sb, 1)},
		} {
			if err := streamPlacement(m.code); err == nil {
				t.Errorf("%s: the placement check passes", m.name)
			}
		}
	})
}

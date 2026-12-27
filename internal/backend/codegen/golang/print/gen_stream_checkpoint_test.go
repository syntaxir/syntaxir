package print_test

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/frontend/check"
	"syntaxir.dev/sxir/internal/runtime/engine"
	"syntaxir.dev/sxir/internal/testing/childexec"
	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/pkg/runtime/input"
	"syntaxir.dev/sxir/pkg/runtime/value"
)

// checkpointGrammar has a start rule with a #stream repetition whose elements recover, by insertion
// and by #recover. A strict pass of "axb" matches "a" "x" and fails at "b"; a recovery pass that
// resumes after it inserts the ";" of "b", and one that restarts from the beginning of the input
// replaces "a" "x" with "a" and an inserted ";", and fails at "x".
const checkpointGrammar = `type Top = { Items []Item }
type Item = node[string]

@start
rule main Top = xs:item* #stream $$ => Top{Items: $xs.Value}
rule item Item = ("a" ";" #missing / "a" "x" / "b" ";" #missing / ("c" ";") #recover(skip=[^;]* ";")) #atomic
`

// checkpointInputs are the inputs of the comparison: a strict element before an insertion, before
// an error that nothing recovers, and before a #recover, and a #recover before the first element.
var checkpointInputs = []string{"axb", "axq", "axcz;", "cz;b"}

// checkpointResult is what a generated parser returned for an input: the Node value of the batch
// Parse (Batch) and its error, the elements of ParseStream (Stream, with a stream parser) and its
// error, and the elements of the typed batch ParseValue (Typed, with TypedNone when it returns no
// value) and of ParseStreamValue (TypedStream, with a stream parser), with their errors.
type checkpointResult struct {
	Batch          json.RawMessage
	BatchErr       string
	Stream         []json.RawMessage `json:",omitempty"`
	StreamErr      string            `json:",omitempty"`
	Typed          []json.RawMessage
	TypedNone      bool
	TypedErr       string
	TypedErrs      int
	TypedStream    []json.RawMessage `json:",omitempty"`
	TypedStreamErr string            `json:",omitempty"`
	// StreamItems holds, for the engine, the text and the span of each element of its stream
	// parse, in the form of a typed Item, which the typed elements of ParseStreamValue must equal.
	StreamItems []json.RawMessage `json:"-"`
}

// TestGeneratedCheckpointsMatchEngine checks that the recovery pass of a generated parser resumes the
// top call of a start rule with a #stream repetition from the last commit point of its strict pass,
// in every parse of the rule: the batch Parse equals the engine's, ParseStream delivers the engine's
// elements, and the typed ParseValue has the elements of ParseStreamValue, with the error of the
// batch Parse, for a parser generated with ParseStream and for one without it, whose batch parses
// resume as well. ParseStreamValue delivers the elements of the engine's stream parse. A typed
// ParseValue returns a value exactly when ParseStreamValue ends without an error that nothing
// recovers, as a batch parse that fails returns none of the elements that a stream delivers before
// its error; where it fails it returns no value, and only the errors compare. "axcz;" has the typed elements "ax" and "cz;", with
// one error. With a library whose recovery pass restarts from the beginning of the input, each kind
// of parse must differ.
func TestGeneratedCheckpointsMatchEngine(t *testing.T) {
	t.Parallel()
	codegentest.EachMode(t, testGeneratedCheckpointsMatchEngine)
}

func testGeneratedCheckpointsMatchEngine(t *testing.T) {
	if testing.Short() {
		t.Skip("builds generated code")
	}
	goBin := filepath.Join(runtime.GOROOT(), "bin", "go")
	if _, err := os.Stat(goBin); err != nil {
		t.Skip("go command not found")
	}
	got := generatedCheckpointResults(t, goBin, codegentest.LibCopy())
	want := engineCheckpointResults(t)
	kinds := checkpointMismatches(got, want)
	for _, m := range kinds {
		for _, s := range m {
			t.Error(s)
		}
	}
	for _, stream := range []bool{true, false} {
		r := got[checkpointKey(stream, "axcz;")]
		var items []struct{ Value string }
		for _, x := range r.Typed {
			var it struct{ Value string }
			if err := json.Unmarshal(x, &it); err != nil {
				t.Fatal(err)
			}
			items = append(items, it)
		}
		if len(items) != 2 || items[0].Value != "ax" || items[1].Value != "cz;" || r.TypedErrs != 1 {
			t.Errorf("stream=%t: typed ParseValue of \"axcz;\" = %s with %d errors, want [ax cz;] with 1", stream, r.Typed, r.TypedErrs)
		}
	}

	// The mutant restarts every recovery pass from the beginning of the input.
	const resume = "\tif c.ck == nil || c.ck.count == 0 {\n"
	restart := codegentest.LibCopyWith(t, func(name, src string) string {
		if name != "stream_checkpoint.go" {
			return src
		}
		if !strings.Contains(src, resume) {
			t.Fatalf("stream_checkpoint.go does not have %q", resume)
		}
		return strings.Replace(src, resume, "\tif true {\n", 1)
	}, nil)
	mutant := checkpointMismatches(generatedCheckpointResults(t, goBin, restart), want)
	for _, kind := range []string{"batch", "stream", "typed", "typed without ParseStream", "batch without ParseStream"} {
		if len(mutant[kind]) == 0 {
			t.Errorf("a recovery pass that restarts: every %s parse matched", kind)
		}
	}
}

// checkpointKey names the result of the parser generated with ParseStream if stream, and without
// it otherwise, for the input in.
func checkpointKey(stream bool, in string) string { return fmt.Sprintf("%t %q", stream, in) }

// checkpointMismatches describes, by kind of parse, each result in got that differs from want: the
// batch Parse and ParseStream against the engine's, and the typed ParseValue against the elements of
// ParseStreamValue, or, for the parser without it, those of the parser with it, and against the error
// of the batch Parse.
func checkpointMismatches(got map[string]checkpointResult, want map[string]checkpointResult) map[string][]string {
	out := map[string][]string{}
	add := func(kind, in, what string, g, w any) {
		gs, _ := json.Marshal(g)
		ws, _ := json.Marshal(w)
		if string(gs) != string(ws) {
			out[kind] = append(out[kind], fmt.Sprintf("%s %q: %s\n generated %s\n want      %s", kind, in, what, gs, ws))
		}
	}
	for _, in := range checkpointInputs {
		w := want[in]
		s, b := got[checkpointKey(true, in)], got[checkpointKey(false, in)]
		add("batch", in, "Parse", []any{s.Batch, s.BatchErr}, []any{w.Batch, w.BatchErr})
		add("stream", in, "ParseStream", []any{s.Stream, s.StreamErr}, []any{w.Stream, w.StreamErr})
		add("typed", in, "ParseValue against ParseStreamValue", []any{s.Typed, s.TypedErr}, []any{typedWant(s, s.TypedStream), s.BatchErr})
		add("typed stream", in, "ParseStreamValue", []any{s.TypedStream, s.TypedStreamErr}, []any{w.StreamItems, w.StreamErr})
		for _, r := range []struct {
			kind string
			r    checkpointResult
		}{{"typed", s}, {"typed without ParseStream", b}} {
			add(r.kind, in, "ParseValue returns no value", r.r.TypedNone, w.Batch == nil || string(w.Batch) == "null")
		}
		add("batch without ParseStream", in, "Parse", []any{b.Batch, b.BatchErr}, []any{w.Batch, w.BatchErr})
		add("typed without ParseStream", in, "ParseValue against ParseStreamValue", []any{b.Typed, b.TypedErr}, []any{typedWant(b, s.TypedStream), w.BatchErr})
	}
	return out
}

// typedWant returns the elements that the typed ParseValue of r must have: those of ParseStreamValue,
// stream, or none when it returns no value, which the caller checks it must (checkpointMismatches).
func typedWant(r checkpointResult, stream []json.RawMessage) []json.RawMessage {
	if r.TypedNone {
		return nil
	}
	return stream
}

// engineCheckpointResults returns the engine's batch parse and stream parse of each input.
func engineCheckpointResults(t *testing.T) map[string]checkpointResult {
	t.Helper()
	prog := mustCompile(t, checkpointGrammar, check.Options{})
	o := engine.ParseOptions{Expectations: true, Unit: input.CodePoints, MissingTokens: 8}
	out := map[string]checkpointResult{}
	for _, in := range checkpointInputs {
		var r checkpointResult
		n, err := prog.ParseWith("main", in, o)
		r.Batch = marshalNode(t, n)
		r.BatchErr = checkpointErr(err)
		err = prog.ParseStreamWith("main", strings.NewReader(in), func(n value.Node) error {
			r.Stream = append(r.Stream, marshalNode(t, n))
			item, err := json.Marshal(struct {
				Value      string
				Start, End int
			}{n.Text(), n.Start(), n.End()})
			if err != nil {
				t.Fatal(err)
			}
			r.StreamItems = append(r.StreamItems, item)
			return nil
		}, o)
		r.StreamErr = checkpointErr(err)
		out[in] = r
	}
	return out
}

// checkpointErr returns the message of err, or "" for none.
func checkpointErr(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

// marshalNode returns the JSON of the Node n, or null.
func marshalNode(t *testing.T, n value.Node) json.RawMessage {
	t.Helper()
	b, err := json.Marshal(n)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// generatedCheckpointResults generates the parser of checkpointGrammar with ParseStream and without
// it, against the library copy lib, and returns the results of every input (checkpointKey).
func generatedCheckpointResults(t *testing.T, goBin, lib string) map[string]checkpointResult {
	t.Helper()
	dir := t.TempDir()
	write := func(name, content string) {
		path := filepath.Join(dir, name)
		os.MkdirAll(filepath.Dir(path), 0o755)
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("go.mod", codegentest.GoModAt("checkpoints", lib))
	g, err := parseTest(checkpointGrammar)
	if err != nil {
		t.Fatal(err)
	}
	for _, pkg := range []string{"s", "b"} {
		code, err := codegentest.GenerateCode(t, g, common.GenOptions{Package: pkg, Start: "main", Stream: pkg == "s", Types: true, SourceInfo: true})
		if err != nil {
			t.Fatal(err)
		}
		write(pkg+"/parser.go", string(code))
	}
	write("main.go", `package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"

	sxirruntime "syntaxir.dev/sxir/pkg/runtime"
	"syntaxir.dev/sxir/pkg/runtime/value"

	"checkpoints/b"
	"checkpoints/s"
)

type result struct {
	Batch          json.RawMessage
	BatchErr       string
	Stream         []json.RawMessage `+"`json:\",omitempty\"`"+`
	StreamErr      string            `+"`json:\",omitempty\"`"+`
	Typed          []json.RawMessage
	TypedNone      bool
	TypedErr       string
	TypedErrs      int
	TypedStream    []json.RawMessage `+"`json:\",omitempty\"`"+`
	TypedStreamErr string            `+"`json:\",omitempty\"`"+`
}

func js(v any) json.RawMessage {
	b, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	return b
}

func errString(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

func count(err error) int {
	var errs value.SyntaxErrors
	if errors.As(err, &errs) {
		return len(errs)
	}
	if err != nil {
		return 1
	}
	return 0
}

func main() {
	opts := []sxirruntime.ParseOption{sxirruntime.WithMissingTokens(8), sxirruntime.WithExpectations()}
	out := map[string]result{}
	for _, in := range os.Args[1:] {
		var r result
		n, err := s.Parse(in, opts...)
		r.Batch, r.BatchErr = js(n), errString(err)
		err = s.ParseStream(strings.NewReader(in), func(n value.Node) error { r.Stream = append(r.Stream, js(n)); return nil }, opts...)
		r.StreamErr = errString(err)
		v, err := s.ParseValue(in, opts...)
		r.TypedNone = v == nil
		if v != nil {
			for _, x := range v.Items {
				r.Typed = append(r.Typed, js(x))
			}
		}
		r.TypedErr, r.TypedErrs = errString(err), count(err)
		err = s.ParseStreamValue(strings.NewReader(in), func(x s.StreamValue) error { r.TypedStream = append(r.TypedStream, js(x)); return nil }, opts...)
		r.TypedStreamErr = errString(err)
		out[fmt.Sprintf("%t %q", true, in)] = r

		r = result{}
		n, err = b.Parse(in, opts...)
		r.Batch, r.BatchErr = js(n), errString(err)
		w, err := b.ParseValue(in, opts...)
		r.TypedNone = w == nil
		if w != nil {
			for _, x := range w.Items {
				r.Typed = append(r.Typed, js(x))
			}
		}
		r.TypedErr, r.TypedErrs = errString(err), count(err)
		out[fmt.Sprintf("%t %q", false, in)] = r
	}
	fmt.Println(string(js(out)))
}
`)
	cmd := childexec.Command(goBin, append([]string{"run", "."}, checkpointInputs...)...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), codegentest.GoFlagsEnv, "GOTOOLCHAIN=local")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("go run: %v\n%s", err, out)
	}
	var res map[string]checkpointResult
	if err := json.Unmarshal(out, &res); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	return res
}

// checkpointMemoryInput is an input whose recovery pass resumes after many elements, which the
// checkpoint holds for the batch value.
var checkpointMemoryInput = strings.Repeat("ax", 200) + "b"

// checkpointMemory is what a generated parser needs of memory for checkpointMemoryInput: the least
// memory limit under which its batch Parse and its typed ParseValue do not stop at the limit, and
// whether each stops under the limits given to it.
type checkpointMemory struct {
	Least, TypedLeast     uint64
	Stopped, TypedStopped bool
}

// TestGeneratedCheckpointMemoryCounted checks that the memory that the checkpoint of a resuming
// recovery pass keeps of its strict pass stays counted until the parse ends, in the Node and the
// typed parses of a generated parser: under the least memory limit of a library that leaves it out,
// each parse stops at the limit.
func TestGeneratedCheckpointMemoryCounted(t *testing.T) {
	t.Parallel()
	codegentest.NeedsBudgetControls(t)
	if testing.Short() {
		t.Skip("builds generated code")
	}
	goBin := filepath.Join(runtime.GOROOT(), "bin", "go")
	if _, err := os.Stat(goBin); err != nil {
		t.Skip("go command not found")
	}
	charges := []string{"\tc.kept = p.strictKept(c.ck)\n", "\tq.ckpt.kept = saturatingAdd(q.ckpt.kept, n)\n"}
	uncounted := codegentest.LibCopyWith(t, func(name, src string) string {
		if name != "stream_checkpoint.go" {
			return src
		}
		for _, c := range charges {
			if !strings.Contains(src, c) {
				t.Fatalf("stream_checkpoint.go does not have %q", c)
			}
			src = strings.Replace(src, c, "\n", 1)
		}
		return src
	}, nil)
	m := generatedCheckpointMemory(t, goBin, uncounted, checkpointGrammar, checkpointMemoryInput, 0, 0)
	got := generatedCheckpointMemory(t, goBin, codegentest.LibCopy(), checkpointGrammar, checkpointMemoryInput, m.Least, m.TypedLeast)
	if got.Least <= m.Least || !got.Stopped {
		t.Errorf("Parse needs %d bytes, and %d without the checkpoint counted; stopped under %d: %t", got.Least, m.Least, m.Least, got.Stopped)
	}
	if got.TypedLeast <= m.TypedLeast || !got.TypedStopped {
		t.Errorf("ParseValue needs %d bytes, and %d without the checkpoint counted; stopped under %d: %t", got.TypedLeast, m.TypedLeast, m.TypedLeast, got.TypedStopped)
	}
}

// generatedCheckpointMemory generates the parser of grammar, whose start rule is main, against the
// library copy lib and returns what it needs of memory for input, with whether its Parse stops under
// limit and its ParseValue under typed.
func generatedCheckpointMemory(t *testing.T, goBin, lib, grammar, input string, limit, typed uint64) checkpointMemory {
	t.Helper()
	dir := t.TempDir()
	write := func(name, content string) {
		path := filepath.Join(dir, name)
		os.MkdirAll(filepath.Dir(path), 0o755)
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("go.mod", codegentest.GoModAt("checkpoints", lib))
	g, err := parseTest(grammar)
	if err != nil {
		t.Fatal(err)
	}
	code, err := codegentest.GenerateCode(t, g, common.GenOptions{Package: "b", Start: "main", Types: true, SourceInfo: true})
	if err != nil {
		t.Fatal(err)
	}
	write("b/parser.go", string(code))
	write("main.go", `package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strconv"

	sxirruntime "syntaxir.dev/sxir/pkg/runtime"

	"checkpoints/b"
)

func stopped(err error) bool {
	var le *sxirruntime.LimitError
	return errors.As(err, &le) && le.Kind == sxirruntime.LimitMemory
}

func stops(in string, typed bool, limit uint64) bool {
	opts := []sxirruntime.ParseOption{sxirruntime.WithMissingTokens(8), sxirruntime.WithExpectations(), sxirruntime.WithLimits(sxirruntime.Limits{Memory: limit})}
	if typed {
		_, err := b.ParseValue(in, opts...)
		return stopped(err)
	}
	_, err := b.Parse(in, opts...)
	return stopped(err)
}

func least(in string, typed bool) uint64 {
	lo, hi := uint64(1), uint64(1)<<30
	if stops(in, typed, hi) {
		panic("stops under the largest limit")
	}
	for lo < hi {
		mid := lo + (hi-lo)/2
		if stops(in, typed, mid) {
			lo = mid + 1
		} else {
			hi = mid
		}
	}
	return lo
}

func main() {
	in := os.Args[1]
	limit, _ := strconv.ParseUint(os.Args[2], 10, 64)
	typed, _ := strconv.ParseUint(os.Args[3], 10, 64)
	r := map[string]any{"Least": least(in, false), "TypedLeast": least(in, true)}
	if limit > 0 {
		r["Stopped"] = stops(in, false, limit)
	}
	if typed > 0 {
		r["TypedStopped"] = stops(in, true, typed)
	}
	out, err := json.Marshal(r)
	if err != nil {
		panic(err)
	}
	fmt.Println(string(out))
}
`)
	cmd := childexec.Command(goBin, "run", ".", input, fmt.Sprint(limit), fmt.Sprint(typed))
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), codegentest.GoFlagsEnv, "GOTOOLCHAIN=local")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("go run: %v\n%s", err, out)
	}
	var m checkpointMemory
	if err := json.Unmarshal(out, &m); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	return m
}

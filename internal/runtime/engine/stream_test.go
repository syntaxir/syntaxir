package engine

import (
	"errors"
	"fmt"
	"io"
	"runtime"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/runtime/nodes"
	"syntaxir.dev/sxir/internal/runtime/state"
	"syntaxir.dev/sxir/internal/testing/codegentest"
	sxirruntime "syntaxir.dev/sxir/pkg/runtime"
	sxirinput "syntaxir.dev/sxir/pkg/runtime/input"
	"syntaxir.dev/sxir/pkg/runtime/value"
	valueimpl "syntaxir.dev/sxir/pkg/runtime/value/impl"
)

func TestParseStream(t *testing.T) {
	t.Parallel()
	prog := mustCompile(t, codegentest.Records)
	var got []string
	err := prog.ParseStream("main", strings.NewReader("#records\na=1\nbc=22\n"), func(n value.Node) error {
		got = append(got, fmt.Sprintf("%s [%d,%d)", n, nodes.D(nodes.Stored(n)).Start, nodes.D(nodes.Stored(n)).End))
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		`(k:"a" "=" v:"1" "\n")@record [9,13)`,
		`(k:"bc" "=" v:"22" "\n")@record [13,19)`,
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("got\n%s", strings.Join(got, "\n"))
	}
	// An ordinary parse returns the same elements as a list.
	n, err := prog.Parse("main", "#records\na=1\nbc=22\n")
	if err != nil {
		t.Fatal(err)
	}
	if s := n.String(); !strings.Contains(s, `[(k:"a" "=" v:"1" "\n")@record (k:"bc"`) {
		t.Errorf("got %s", s)
	}
}

// TestParseStreamIsIncremental checks that elements are passed for the input received so far,
// before all the input has arrived.
func TestParseStreamIsIncremental(t *testing.T) {
	t.Parallel()
	prog := mustCompile(t, codegentest.Records)
	pr, pw := io.Pipe()
	next := make(chan struct{})
	go func() {
		io.WriteString(pw, "#records\nx=1\n")
		<-next // do not write the rest until "x" is received
		io.WriteString(pw, "y=2\n")
		pw.Close()
	}()
	emitted := make(chan string, 2)
	done := make(chan error)
	go func() {
		done <- prog.ParseStream("main", pr, func(n value.Node) error {
			emitted <- nodes.D(nodes.Stored(n.Field("k"))).Text()
			return nil
		})
	}()
	if k := <-emitted; k != "x" {
		t.Fatalf("got %q", k)
	}
	close(next)
	if k := <-emitted; k != "y" {
		t.Fatalf("got %q", k)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

// TestParseStreamErrorPosition checks that error lines and columns are correct even after input
// has been discarded.
func TestParseStreamErrorPosition(t *testing.T) {
	t.Parallel()
	prog := mustCompile(t, codegentest.Records)
	var b strings.Builder
	b.WriteString("#records\n")
	for i := 0; i < 5000; i++ {
		b.WriteString("abc=123\n")
	}
	b.WriteString("abc=x\n")
	count := 0
	err := prog.ParseStream("main", strings.NewReader(b.String()), func(value.Node) error {
		count++
		return nil
	})
	var se *value.SyntaxError
	if !errors.As(err, &se) || se.Line != 5002 || se.Col != 5 {
		t.Fatalf("got %v", err)
	}
	if count != 5000 {
		t.Errorf("emitted %d", count)
	}
}

func TestParseStreamEmitError(t *testing.T) {
	t.Parallel()
	prog := mustCompile(t, codegentest.Records)
	stop := errors.New("stop")
	count := 0
	err := prog.ParseStream("main", strings.NewReader("#records\na=1\nb=2\n"), func(value.Node) error {
		count++
		return stop
	})
	if err != stop || count != 1 {
		t.Errorf("got %v after %d", err, count)
	}
}

// TestParseStreamDiscardsInput checks that committed input is discarded and the buffer does not
// grow, even for large input.
func TestParseStreamDiscardsInput(t *testing.T) {
	t.Parallel()
	prog := mustCompile(t, codegentest.Records)
	r := &lineReader{header: "#records\n", line: "key=42\n", n: 100000}
	maxBuf := 0
	p := state.NewStreamParser(&prog.sharedProgram, r, sxirinput.CodePoints)
	p.Emit = func(*valueimpl.Node) error {
		maxBuf = max(maxBuf, len(p.In))
		return nil
	}
	main, err := prog.rule(Closure, "main", state.Inlined, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := p.Call(main, 0); !ok {
		t.Fatal(p.SyntaxError())
	}
	if maxBuf > 10000 {
		t.Errorf("buffer grew to %d runes", maxBuf)
	}
	if n := p.Memo.Len(); n > 5000 {
		t.Errorf("memo has %d entries", n)
	}
}

// TestParseStreamMemoryIsBounded checks that the memory reachable during a stream parse does not
// grow with the number of elements emitted, for elements with captures, with actions, and with
// plain CST values, on every backend.
func TestParseStreamMemoryIsBounded(t *testing.T) {
	grammars := map[string]string{
		"records": codegentest.Records,
		"action": `type Pair = { Key node[string]; Value node[string] }
rule main = item* #stream $$
rule item Pair = k:[a-z]+ #atomic "=" v:[0-9]+ #atomic "\n" => Pair{Key: $k, Value: $v}`,
		"lines": `rule main = line* #stream $$
rule line = [a-z0-9=]+ #atomic "\n"`,
		// Each element backtracks into a memoized, variable-reading rule, binds
		// variables and produces nil.
		"memo, variables and nil": `var n int
var last string
rule main = {n := 0} item* #stream $$
rule item = (k:key ":" / k:key {n := n + 1} {last := text($k)} "=") val "\n" => nil
rule key = {n >= 0} word
rule word = [a-z]+ #atomic
rule val = [0-9]+ #atomic`,
	}
	for name, src := range grammars {
		prog := mustCompile(t, src)
		if r := prog.ByName["key"]; r != nil && (!r.Memo || r.Transient || len(r.Vars) == 0) {
			t.Fatalf("%s: key must be memoized, non-transient and read variables", name)
		}
		for _, b := range []Backend{Closure, Bytecode, BytecodeIterative} {
			header := ""
			if name == "records" {
				header = "#records\n"
			}
			const n = 60000
			var at [2]uint64
			count := 0
			err := prog.ParseStreamWith("main", &lineReader{header: header, line: "key=42\n", n: n}, func(value.Node) error {
				count++
				if count == n/3 || count == n {
					var ms runtime.MemStats
					runtime.GC()
					runtime.ReadMemStats(&ms)
					at[count/n] = ms.HeapAlloc
				}
				return nil
			}, ParseOptions{Backend: b})
			if err != nil || count != n {
				t.Fatalf("%s, %v: %d elements, %v", name, b, count, err)
			}
			// Retaining the elements would take tens of megabytes here.
			if grown := int64(at[1]) - int64(at[0]); grown > 4<<20 {
				t.Errorf("%s, %v: reachable memory grew by %d KiB over %d elements", name, b, grown>>10, n-n/3)
			}
		}
	}
}

// TestParseStreamStartActionNotEvaluated checks that a stream parse builds no value of its start
// rule: it does not evaluate the rule's action, which here takes the text of input the stream has
// discarded, reads the list that the stream leaves without the elements it delivered, or fails, and
// it counts none of the action's units. The value of a call of the start rule inside the stream is
// built as in an ordinary parse.
func TestParseStreamStartActionNotEvaluated(t *testing.T) {
	t.Parallel()
	backends := []Backend{Closure, Bytecode, BytecodeIterative}
	// The reference build counts no units and refuses a report, so there the units are 0 and the
	// other checks run alone.
	units := func(prog *Program, in string, emit func(value.Node) error, b Backend) (uint64, error) {
		var u sxirruntime.ComputeReport
		o := ParseOptions{Backend: b}
		if state.BudgetControlsEnabled {
			o.ComputeReport = &u
		}
		err := prog.ParseStreamWith("main", strings.NewReader(in), emit, o)
		return u.Units, err
	}
	count := func(n *int) func(value.Node) error { return func(value.Node) error { *n++; return nil } }
	// The action takes a text and a length, whose units an evaluation would count.
	acted := mustCompile(t, `type T = { H string; N int }
rule main = h:("a" "b") rs:r* #stream "!" => T{H: text($h), N: len($rs)}
rule r = "x" "y"`)
	plain := mustCompile(t, `rule main = h:("a" "b") rs:r* #stream "!"
rule r = "x" "y"`)
	for _, in := range []string{"ab" + strings.Repeat("xy", 5000) + "!", "abxy!", "ab!"} {
		for _, b := range backends {
			for _, emit := range []func(value.Node) error{nil, func(value.Node) error { return nil }} {
				got, err := units(acted, in, emit, b)
				want, werr := units(plain, in, emit, b)
				if err != nil || werr != nil || got != want {
					t.Errorf("%v, %d units with a nil callback %v: %d units, %v; without the action %d units, %v", b, len(in), emit == nil, got, err, want, werr)
				}
			}
		}
	}
	// The action fails at the top call: the ordinary parse fails, the stream does not. The nested
	// call, whose list holds its one element, builds its value.
	failing := mustCompile(t, `rule main = ("(" main ")")? xs:(("a" ";")* #stream) => 10 / (len($xs) - 2)`)
	for _, in := range []string{"a;a;", "(a;)a;a;"} {
		if _, err := failing.Parse("main", in); err == nil || !strings.Contains(err.Error(), "division by zero") {
			t.Errorf("%q: ordinary parse: %v, want division by zero", in, err)
		}
		for _, b := range backends {
			n := 0
			if _, err := units(failing, in, count(&n), b); err != nil || n != 2 {
				t.Errorf("%q on %v: %d elements, %v; want 2", in, b, n, err)
			}
			if _, err := units(failing, in, nil, b); err != nil {
				t.Errorf("%q on %v with a nil callback: %v", in, b, err)
			}
		}
	}
	if _, err := failing.Parse("main", "(a;a;)a;"); err == nil || !strings.Contains(err.Error(), "division by zero") {
		t.Errorf("nested call: ordinary parse: %v, want division by zero", err)
	}
	for _, b := range backends {
		if _, err := units(failing, "(a;a;)a;", count(new(int)), b); err == nil || !strings.Contains(err.Error(), "division by zero") {
			t.Errorf("nested call on %v: %v, want division by zero", b, err)
		}
	}
}

type lineReader struct {
	header, line string
	n            int
	buf          string
}

func (r *lineReader) Read(b []byte) (int, error) {
	if r.buf == "" {
		switch {
		case r.header != "":
			r.buf, r.header = r.header, ""
		case r.n > 0:
			r.buf = r.line
			r.n--
		default:
			return 0, io.EOF
		}
	}
	n := copy(b, r.buf)
	r.buf = r.buf[n:]
	return n, nil
}

func TestStreamCompileErrors(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ src, want string }{
		{`rule main = "a" #stream`, `#stream must be attached to a repetition`},
		{`rule main = ("a"* #stream / "b") "c"`, `#stream is only allowed at the top level of a rule body`},
		{`rule main = "a"* #stream "b"* #stream`, `a rule body can have only one #stream`},
	} {
		t.Run(tc.want, func(t *testing.T) {
			if got := compileError(t, tc.src); !strings.Contains(got, tc.want) {
				t.Errorf("got %s\nwant %s", got, tc.want)
			}
		})
	}
	prog := mustCompile(t, `rule main = "a"*`)
	if err := prog.ParseStream("main", strings.NewReader("a"), func(value.Node) error { return nil }); err == nil || err.Error() != "rule main has no #stream repetition" {
		t.Errorf("got %v", err)
	}
}

// TestStreamDivergentReadsRejected checks that the predicates that run after a #stream repetition
// can read neither a capture that holds the repetition, whose list a stream leaves without the
// elements it hands over, nor the text of a capture made before it, which a stream cuts at the last
// element it delivered; and that the near misses, which read the same in a stream and in an
// ordinary parse or which a stream does not evaluate, compile and give an ordinary parse's outcome.
func TestStreamDivergentReadsRejected(t *testing.T) {
	t.Parallel()
	const held = "holds a #stream repetition and cannot be read after it"
	const cut = "made before a #stream repetition, cannot be taken after it"
	for _, tc := range []struct{ src, want string }{
		{`rule main = h:("h" "h") ("a" ";")* #stream { len(text($h)) == 2 } $$`, "text of capture h, " + cut},
		{`rule main = h:("h" "h") ("a" ";")* #stream { true; text($h) != "" } $$`, "text of capture h, " + cut},
		{`rule main = h:("h" "h") ("a" ";")* #stream { len(map(list($h), (x) => text(x))) == 1 } $$`, "text of capture h, " + cut},
		{`rule main = (h:("h" "h") (("a" ";")* #stream) { text($h) == "hh" }) $$`, "text of capture h, " + cut},
		{"rule main = h:k (\"a\" \";\")* #stream { text($h) != \"\" } $$\nrule k = x:(\"k\" \"k\") => $x", "text of capture h, " + cut},
		{`rule main = h:"h"? ("a" ";")* #stream { text($h) != "" } $$`, "text of capture h, " + cut},
		{`rule main = "h" xs:(("a" ";")* #stream) { len($xs) == 2 } $$`, "capture xs " + held},
		{`rule main = "h" xs:(("a" ";")* #stream) "t" { $xs != nil }`, "capture xs " + held},
	} {
		if got := compileError(t, tc.src); !strings.Contains(got, tc.want) || strings.Contains(got, "\n") {
			t.Errorf("%s:\ngot  %s\nwant %s", tc.src, got, tc.want)
		}
	}
	// #atomic on the way to the repetition needs the input that a stream discards.
	if got := compileError(t, `rule main = (("a" ";")* #stream) #atomic $$`); !strings.Contains(got, "#stream is only allowed at the top level of a rule body") {
		t.Errorf("#atomic around the repetition: got %s", got)
	}
	for _, tc := range []struct {
		src, in string
		want    int
	}{
		// A variable bound before the repetition holds the text.
		{"var v string\nrule main = h:(\"h\" \"h\") { v := text($h) } (\"a\" \";\")* #stream { v == \"hh\" } $$", "hha;a;", 2},
		// Captures made after the repetition, and other reads of captures made before it.
		{`rule main = h:("h" "h") ("a" ";")* #stream t:("t" "t") { text($t) == "tt" } { $h != nil } { len($h) == 2 } { $h.Start == 0 } $$`, "hha;a;tt", 2},
		// An inline action after the repetition sees only its own captures.
		{`rule main = h:("h" "h") ("a" ";")* #stream (x:"z" => text($x)) $$`, "hha;z", 1},
		// The text of a string node made before the repetition, which holds its text, directly or
		// through a rule without an action.
		{"rule main = h:\"#head\\n\" #atomic g:k (\"a\" \";\")* #stream $$ {text($h) == \"#head\\n\"} {text($g) == \"kk\"}\nrule k = (\"k\" \"k\") #atomic", "#head\nkka;a;", 2},
		// An #atomic expression is a string node whatever its body, a sequence, a choice, a call or a
		// predicate: it builds no value of the body and holds the text it matched.
		{"rule main = h:(\"h\" (\"a\" / k) \"h\" { true }) #atomic (\"a\" \";\")* #stream { text($h) == \"hah\" } $$\nrule k = x:\"b\" => $x", "haha;a;", 2},
		// The text of a capture made before the repetition, taken before it.
		{`rule main = h:("h" "h") { text($h) == "hh" } ("a" ";")* #stream $$`, "hha;", 1},
		// The rule's value action, which a stream does not evaluate, reads them all.
		{`rule main = h:("h" "h") ("a" ";")* #stream => text($h)`, "hha;a;", 2},
		{`rule main = all:(xs:("a" ";")* #stream) => len($all)`, "a;a;a;", 3},
		{`rule main = all:(xs:("a" ";")* #stream) => $xs`, "a;", 1},
		// @error, @diagnostic and #ignorecase on the way to the repetition.
		{`rule main = "h" (((("a" ";")* #stream) @error("items")) #ignorecase) @diagnostic(name="list") $$`, "hA;a;", 2},
	} {
		prog := mustCompile(t, tc.src)
		batch, err := prog.Parse("main", tc.in)
		if err != nil || !batch.IsValid() {
			t.Errorf("%s: ordinary parse: %v", tc.src, err)
		}
		for _, backend := range []Backend{Closure, Bytecode, BytecodeIterative} {
			got := 0
			err := prog.ParseStreamWith("main", strings.NewReader(tc.in), func(value.Node) error { got++; return nil }, ParseOptions{Backend: backend})
			if err != nil || got != tc.want {
				t.Errorf("%s on %v: %d elements, %v; want %d", tc.src, backend, got, err, tc.want)
			}
		}
	}
}

// TestStreamLeftRecursionRejected checks that a rule with #stream cannot be on a left-recursion
// cycle: growing the cycle evaluates the rule body again from the same position, which would
// deliver elements again or retract them.
func TestStreamLeftRecursionRejected(t *testing.T) {
	t.Parallel()
	const want = "#stream cannot be used in rule main, which is on a left-recursion cycle; growing the recursion would re-evaluate elements already delivered"
	for _, src := range []string{
		// The cycle passes through the elements.
		"rule main = item* #stream\nrule item = \"a\" \"\\n\" / main",
		// Direct left recursion before the repetition.
		"rule main = main? item* #stream\nrule item = \"a\" \"\\n\"",
		"rule main = (main \"b\")? item* #stream\nrule item = \"a\" \"\\n\"",
		// The stream rule is a member of the cycle, and another rule leads it.
		"rule l = main \"b\" / \"c\"\nrule main = item* #stream\nrule item = \"a\" / l",
		// A capture of the repetition.
		"rule main = items:item* #stream\nrule item = \"a\" / main \"b\"",
		// A left-recursive head that a predicate after the repetition reads.
		`rule main = h:(main "a" / "a" #atomic) "x"* #stream {$h != nil}`,
	} {
		if got := compileError(t, src); !strings.HasSuffix(got, want) || strings.Contains(got, "\n") {
			t.Errorf("%s:\ngot  %s\nwant %s", src, got, want)
		}
	}
}

// TestStreamOutsideLeftRecursion checks the accepted near misses of
// TestStreamLeftRecursionRejected: a stream rule that recurses only after consuming input, and a
// stream rule outside the cycles it calls or that call it, deliver each element once on every
// backend.
func TestStreamOutsideLeftRecursion(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		src, in string
		want    int
	}{
		// Recursion that is not left recursion.
		{"rule main = item* #stream\nrule item = \"(\" main \")\" / \"a\"", "a(aa)a", 3},
		// Left recursion inside each element.
		{"rule main = item* #stream\nrule item = e \";\"\nrule e = e \"+\" \"n\" / \"n\"", "n+n;n;n+n+n;", 3},
		// A left-recursion cycle that calls the stream rule after consuming input.
		{"rule e = e \"+\" t / t\nrule t = \"(\" main \")\" / \"n\"\nrule main = item* #stream\nrule item = e \";\"", "n+n;(n;n+n;)+n;", 2},
	} {
		prog := mustCompile(t, tc.src)
		for _, backend := range []Backend{Closure, Bytecode, BytecodeIterative} {
			got := 0
			err := prog.ParseStreamWith("main", strings.NewReader(tc.in), func(value.Node) error { got++; return nil }, ParseOptions{Backend: backend})
			if err != nil || got != tc.want {
				t.Errorf("%s on %v: %d elements, %v; want %d", tc.src, backend, got, err, tc.want)
			}
		}
	}
}

// TestStreamUnderNestedCaptures checks that #stream may annotate a repetition that a top-level
// item captures through nested captures, and that each element is delivered once on every backend;
// the same captures below the top level are rejected.
func TestStreamUnderNestedCaptures(t *testing.T) {
	t.Parallel()
	prog := mustCompile(t, `rule main = x:(y:item* #stream) $$
rule item = "a" ";"`)
	for _, backend := range []Backend{Closure, Bytecode, BytecodeIterative} {
		got := 0
		err := prog.ParseStreamWith("main", strings.NewReader("a;a;a;"), func(value.Node) error { got++; return nil }, ParseOptions{Backend: backend})
		if err != nil || got != 3 {
			t.Errorf("%v: %d elements, %v; want 3", backend, got, err)
		}
	}
	if _, err := prog.Parse("main", "a;a;"); err != nil {
		t.Errorf("ordinary parse: %v", err)
	}
	const want = `#stream is only allowed at the top level of a rule body`
	if got := compileError(t, `rule main = "b" (x:(y:"a"* #stream))? "c"`); !strings.Contains(got, want) {
		t.Errorf("nested captures below the top: got %s\nwant %s", got, want)
	}
}

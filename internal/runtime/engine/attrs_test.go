package engine

import (
	"errors"
	"strings"
	"testing"

	checkpkg "syntaxir.dev/sxir/internal/frontend/check"
	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/pkg/runtime/value"
)

func TestErrorAttribute(t *testing.T) {
	t.Parallel()
	check(t, `rule main = "hello" / _|_ @error(message="expect 'hello'")`,
		ok("hello", `"hello"@main`),
		fails("bye", `1:1: expect 'hello'`),
	)
	// The message is reported at the farthest position reached within the expression.
	check(t, `rule main = "let" " " name @error(message="expected a name") ";"
rule name = [a-z]+ #atomic [0-9]*`,
		fails("let 1;", `1:5: expected a name`),
		fails("let a", `1:6: syntax error: expected ";", [0-9], [a-z]`),
	)
	// On success, the expectations within the expression remain as usual.
	check(t, `rule main = "a"+ @error(message="as") "b"`,
		fails("aac", `1:3: syntax error: expected "a", "b"`),
	)
}

func TestRecoverAttribute(t *testing.T) {
	t.Parallel()
	prog := mustCompile(t, `rule main = stmt* $$
rule stmt = ([a-z]+ #atomic ";") #recover(skip=[^;]+ ";")`)
	n, err := prog.ParseWith("main", "ab;1x;cd;9;", ParseOptions{Expectations: true})
	if !n.IsValid() {
		t.Fatalf("no tree: %v", err)
	}
	want := `([("ab" ";")@stmt error("1:4: syntax error: expected [a-z]") ("cd" ";")@stmt error("1:10: syntax error: expected [a-z]")])@main`
	if got := n.String(); got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
	// The strict pass's error leads, then the recovered errors. It differs from the first recovered
	// error at the same position, whose expected items lack the end of input, so both are listed
	// (spec/runtime/parsing.md, "Strict-First Recovery").
	var errs value.SyntaxErrors
	if !errors.As(err, &errs) || len(errs) != 3 {
		t.Fatalf("got %v", err)
	}
	if errs[0].Error() != "1:4: syntax error: expected end of input, [a-z]" || errs[1].Line != 1 || errs[1].Col != 4 || errs[2].Col != 10 {
		t.Errorf("positions %v", err)
	}

	// If the recovery pass fails too, here at 1:6, only the strict pass's error is returned.
	_, err = prog.ParseWith("main", "1x;ab", ParseOptions{Expectations: true})
	var se *value.SyntaxError
	if !errors.As(err, &se) || se.Error() != `1:1: syntax error: expected end of input, [a-z]` {
		t.Errorf("got %v", err)
	}
}

// TestRecoverBacktracking checks that recovered errors undone by backtracking are not reported.
func TestRecoverBacktracking(t *testing.T) {
	t.Parallel()
	src := `rule main = item "!" / item "?"
rule item = ("a" #atomic ";") #recover(skip=[^;]+ ";")`
	for _, opts := range []checkpkg.Options{{}, {DisableMemo: true}} {
		prog := mustCompile(t, src, opts)
		n, err := prog.ParseWith("main", "x;?", ParseOptions{Expectations: true})
		if !n.IsValid() {
			t.Fatalf("no tree: %v", err)
		}
		var errs value.SyntaxErrors
		// "x;" is reported only once (no duplicate from the memoized second item).
		if !errors.As(err, &errs) || len(errs) != 1 {
			t.Errorf("memo=%v: got %v", !opts.DisableMemo, err)
		}
	}
}

// TestRecoverInLookahead checks that the lookahead &p0 discards the error it recovers and that the
// call of p0 after it, at the same position, reports the error with its expectations.
func TestRecoverInLookahead(t *testing.T) {
	t.Parallel()
	check(t, `rule main = r1 "ab" / r1 _
rule r1 = &p0 p0
rule p0 = #operators {
    operand "a"
    operand "(" p0 ")"
    level { postfix "!" ";" #recover(skip=[^;]* ";") }
}`,
		ok("a!a;", "error: 1:3: syntax error: expected \";\""),
	)
}

// TestRecoverDiscardedByLookahead checks that the errors recovered inside a lookahead are
// discarded when it ends, whether it matches or not, so that &e and !!e agree, and that a call
// outside the lookahead at the same position reports its own errors.
func TestRecoverDiscardedByLookahead(t *testing.T) {
	t.Parallel()
	const r = "\nrule r = (\"a\" \"b\") #recover(skip=[^qz]+)\nrule t = [a-z]+"
	// The strict pass, where #recover is inert, rejects axq and aq at the lookahead, which records
	// no expected item. The recovery pass recovers inside the lookahead, which keeps no error, so
	// the result leads with the strict pass's error and has no other (spec/runtime/parsing.md,
	// "Recovery Passes").
	for _, look := range []string{"&", "!!"} {
		check(t, "rule main = "+look+"(r \"q\") t $$"+r,
			ok("abq", `(["a" "b" "q"]@t)@main`),
			recovers("axq", `(["a" "x" "q"]@t)@main`, "1:1: syntax error"),
			recovers("aq", `(["a" "q"]@t)@main`, "1:1: syntax error"),
			fails("axz", "1:1: syntax error"),
		)
	}
	// The strict pass accepts axz: r fails without its recovery, so the negative lookahead
	// succeeds, and the recovery pass does not run.
	check(t, "rule main = !(r \"z\") t $$"+r,
		ok("axq", `(["a" "x" "q"]@t)@main`),
		ok("axz", `(["a" "x" "z"]@t)@main`),
	)
	check(t, "rule main = &(r \"q\") r \"q\" $$"+r,
		ok("abq", `(("a" "b")@r "q")@main`),
		fails("axq", `1:2: syntax error: expected "b"`),
	)
}

// TestRecoverDiscardedByOperatorsRuleSkip checks that the errors recovered inside the skip of an
// Operators Rule are discarded when the skip ends. The strict pass rejects "1 x+2", so its error
// is the only one of the recovered result (spec/runtime/parsing.md, "Strict-First Recovery").
func TestRecoverDiscardedByOperatorsRuleSkip(t *testing.T) {
	t.Parallel()
	check(t, `rule main = e $$
rule e = #operators {
    skip (" " "!") #recover(skip=[^0-9+]+)
    operand [0-9]+ #atomic
    level { infix left "+" }
}`,
		ok("1 !+2", `((lhs:"1"@e op:"+" rhs:"2"@e)@e)@main`),
		recovers("1 x+2", `((lhs:"1"@e op:"+" rhs:"2"@e)@e)@main`, `1:2: syntax error: expected end of input, "+", [0-9]`),
		ok("1+2", `((lhs:"1"@e op:"+" rhs:"2"@e)@e)@main`),
	)
}

// TestRecoverWithoutValue checks that #recover on an expression without a value (here a
// lookahead) gives no value after a recovery, on every backend, inside a sequence and as a
// rule body.
func TestRecoverWithoutValue(t *testing.T) {
	t.Parallel()
	for _, src := range []string{
		"rule main = r0 \"b\"\nrule r0 = c0:_ (&\"a\") #recover(skip=[^;]* \";\")",
		"rule main = r0 \"b\"\nrule r0 = (&\"a\") #recover(skip=[^;]* \";\")",
	} {
		prog := mustCompile(t, src)
		for _, b := range []Backend{Closure, Bytecode, BytecodeIterative} {
			n, err := prog.ParseWith("main", "x;b", ParseOptions{Expectations: true, Backend: b})
			var errs value.SyntaxErrors
			if !n.IsValid() || !errors.As(err, &errs) || len(errs) != 1 {
				t.Errorf("%v: got %v, %v\n%s", b, n, err, src)
				continue
			}
			if s := n.String(); strings.Contains(s, "Error") {
				t.Errorf("%v: the recovery made a value: %s", b, s)
			}
		}
		checkBackends(t, prog, "main", "x;b")
	}
}

// TestRecoverWithoutValueAddsNoElement checks that an expression without a value stays without
// one under #recover, whether it matches or recovers: it adds no element to the sequence around
// it, which a predicate sees in the length of the capture, on every backend.
func TestRecoverWithoutValueAddsNoElement(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		src    string
		inputs []string // the expression matches on the first and recovers on the second
	}{
		{"rule main = x:(\"q\" (-\"a\") #recover(skip=\"z\")) {len($x) == 1} $$", []string{"qa", "qz"}},
		{"rule main = x:(\"q\" (!\"a\") #recover(skip=\"a\")) {len($x) == 1} $$", []string{"q", "qa"}},
		{"rule main = x:(\"q\" (-\"a\") #recover(skip=\"z\") #recover(skip=\"y\")) {len($x) == 1} $$", []string{"qa", "qz"}},
		{"rule main = x:(\"q\" ((-\"a\") @error(\"want a\")) #recover(skip=\"z\")) {len($x) == 1} $$", []string{"qa", "qz"}},
	} {
		prog := mustCompile(t, c.src)
		for i, in := range c.inputs {
			for _, b := range []Backend{Closure, Bytecode, BytecodeIterative} {
				n, err := prog.ParseWith("main", in, ParseOptions{Expectations: true, Backend: b})
				// A recovered result leads with the strict pass's error, which is listed once when
				// the recovered error equals it and before it otherwise (spec/runtime/parsing.md,
				// "Recovery Passes"); the recovered error is at the expression, after "q".
				var errs value.SyntaxErrors
				recovered := errors.As(err, &errs) && len(errs) <= 2 && errs[len(errs)-1].Pos == 1
				if !n.IsValid() || (i == 0) != (err == nil) || i == 1 && !recovered {
					t.Errorf("%v, %q: got %v, %v\n%s", b, in, n, err, c.src)
				}
			}
			checkBackends(t, prog, "main", in)
		}
	}
	for _, c := range codegentest.RecoverNoValueCases {
		prog := mustCompile(t, c.Src)
		for _, in := range c.Inputs {
			checkBackends(t, prog, "main", in)
		}
	}
}

// TestRecoverWithValueIsOneElement checks the rule of spec/language/pragmas.md (`#recover`) that a
// recovery of an expression with a value is one element of the sequence around it, also when the
// expression is a sequence or a call of a hidden rule that would splice its elements, whether it
// matches or recovers, on every backend.
func TestRecoverWithValueIsOneElement(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		src    string
		inputs []string // the expression matches on the first and recovers on the second
	}{
		{"rule main = x:(\"q\" (\"a\" \"b\") #recover(skip=\"z\")) {len($x) == 2} $$", []string{"qab", "qz"}},
		{"rule main = x:(\"q\" _r #recover(skip=\"z\")) {len($x) == 2} $$\nrule _r = \"a\" \"b\"", []string{"qab", "qz"}},
	} {
		prog := mustCompile(t, c.src)
		for i, in := range c.inputs {
			for _, b := range []Backend{Closure, Bytecode, BytecodeIterative} {
				n, err := prog.ParseWith("main", in, ParseOptions{Expectations: true, Backend: b})
				// A recovered result leads with the strict pass's error, which is listed once when
				// the recovered error equals it and before it otherwise (spec/runtime/parsing.md,
				// "Recovery Passes"); the recovered error is at the expression, after "q".
				var errs value.SyntaxErrors
				recovered := errors.As(err, &errs) && len(errs) <= 2 && errs[len(errs)-1].Pos == 1
				if !n.IsValid() || (i == 0) != (err == nil) || i == 1 && !recovered {
					t.Errorf("%v, %q: got %v, %v\n%s", b, in, n, err, c.src)
				}
			}
			checkBackends(t, prog, "main", in)
		}
	}
}

// TestRecoverBottomGivesError checks that a recovery of an expression of type _|_ is an error
// value, one element, on every backend, while an expression without a value, also one around _|_,
// stays without one: each grammar's predicate sees the elements in the length of a capture.
func TestRecoverBottomGivesError(t *testing.T) {
	t.Parallel()
	checkRecoverCases(t, codegentest.RecoverBottomCases)
}

// TestRecoveredCapturesUnset checks that a capture inside a recovered expression is nil after the
// recovery, also when it was made before the expression failed, on every backend, while a capture
// of the recovery and a name captured again after it are set (codegentest.RecoveredCaptureCases).
func TestRecoveredCapturesUnset(t *testing.T) {
	t.Parallel()
	checkRecoverCases(t, codegentest.RecoveredCaptureCases)
}

// checkRecoverCases checks that each parse of cases succeeds or fails as the case states, on every
// backend, and that the backends agree.
func checkRecoverCases(t *testing.T, cases []codegentest.RecoverCase) {
	t.Helper()
	for _, c := range cases {
		prog := mustCompile(t, c.Src)
		for i, in := range c.Inputs {
			for _, b := range []Backend{Closure, Bytecode, BytecodeIterative} {
				n, err := prog.ParseWith("main", in, ParseOptions{Expectations: true, Backend: b})
				var errs value.SyntaxErrors
				if got := n.IsValid() && (err == nil || errors.As(err, &errs)); got != c.Accept[i] {
					t.Errorf("%s, %v, %q: got %v, %v; want accepted %v", c.Name, b, in, n, err, c.Accept[i])
				}
			}
			checkBackends(t, prog, "main", in)
		}
	}
}

// TestRecoverInOperatorsRuleOperator checks that errors recovered inside an Operators Rule operator part are also
// reported.
func TestRecoverInOperatorsRuleOperator(t *testing.T) {
	t.Parallel()
	prog := mustCompile(t, `rule main = e $$
rule e = #operators {
    operand [0-9]+ #atomic
    level { postfix "(" [0-9]+ #recover(skip=[^)\n]+) #atomic ")" }
}`)
	n, err := prog.ParseWith("main", "1(x)", ParseOptions{Expectations: true})
	var errs value.SyntaxErrors
	if !n.IsValid() || !errors.As(err, &errs) || len(errs) != 1 || errs[0].Col != 3 {
		t.Errorf("got %v, %v", n, err)
	}
}

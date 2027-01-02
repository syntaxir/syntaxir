package check

import (
	"os"
	"testing"
)

// A value-less lexical rule is the value-free twin of a transient rule
// whose body, and the body of every rule it reaches, has no capture, predicate, inline action,
// #recover, #stream or #missing and calls only rules that can have a twin
// (spec/runtime/parsing.md#evaluations-of-rules). No other twin is one: a twin that builds a value inside
// a capture, or reaches one, and a twin of a rule that ordinary parses memoize; nor is a rule whose value
// is used. Every twin stays memoized as its rule is, so a Document looks a lexical one up at every call.
func TestValueLessLexicalTwins(t *testing.T) {
	t.Parallel()
	prog := mustCompile(t, `@start
rule main = -ws -kw -cap -viacap -pr -viaops -two -two -la -lit x:ws2 -ws2 $$
rule ws = (" " / "//" [^\n]*)*
rule kw = "if" !idc #atomic
rule idc = [a-z]
rule cap = x:"c"
rule viacap = "v" cap
rule pr = "p" { 1 == 1 }
rule viaops = "o" ops
rule ops = #operators {
    operand "x"
    level { prefix "-" }
}
rule two = idc idc
rule la = "a" lb?
rule lb = "b" la? lz
rule lz = y:"z"
rule lit = ("q" / [0-9]+) #ignorecase
rule ws2 = " "*`)
	want := map[string]bool{
		// value-less lexical
		"ws": true, "kw": true, "idc": true, "lit": true, "ws2": true,
		// a capture in the body or in a rule it reaches
		"cap": false, "viacap": false, "lb": false, "lz": false,
		// a predicate; a callee that cannot have a twin
		"pr": false, "viaops": false,
		// memoized by ordinary parses (called at two places, or on a cycle of calls)
		"two": false, "la": false,
	}
	for name, lexical := range want {
		r := prog.ByName[name]
		if r == nil || r.Twin == nil {
			t.Fatalf("rule %s has no twin", name)
		}
		if r.Twin.Lexical != lexical || !r.Twin.Memo {
			t.Errorf("twin of %s (transient %v): Lexical = %v and Memo = %v, want %v and true", name, r.Twin.Transient, r.Twin.Lexical, r.Twin.Memo, lexical)
		}
	}
	// A rule whose value a capture uses is no lexical twin, beside its twin that is one.
	for _, r := range prog.RuleList {
		if r.Lexical {
			t.Errorf("rule %s, which is no twin: Lexical = true", r.Name)
		}
	}
}

// In Minilang the twins of ws, idchar, keyword and the kw_ rules are the value-less lexical rules;
// bool, whose operand line uses its value, has no twin.
func TestValueLessLexicalTwinsMinilang(t *testing.T) {
	t.Parallel()
	src, err := os.ReadFile("../../../examples/minilang/minilang.sxir")
	if err != nil {
		t.Fatal(err)
	}
	prog := mustCompile(t, string(src))
	var lexical []string
	for _, r := range prog.Twins {
		if r.Lexical {
			lexical = append(lexical, r.Name)
		}
	}
	for _, name := range []string{"ws", "idchar", "keyword", "kw_let", "kw_fn", "kw_if", "kw_else", "kw_while", "kw_return"} {
		if r := prog.ByName[name]; r == nil || r.Twin == nil || !r.Twin.Lexical {
			t.Errorf("twin of %s is not lexical or missing; lexical twins: %v", name, lexical)
		}
	}
	if len(lexical) != 9 {
		t.Errorf("lexical twins %v, want the 9 of ws, idchar, keyword and kw_*", lexical)
	}
	if r := prog.ByName["bool"]; r == nil || !r.Memo || r.Twin != nil {
		t.Errorf("bool: want a memoized rule without a twin")
	}
}

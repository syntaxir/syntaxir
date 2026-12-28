package print_test

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/testing/codegentest"
	sxirruntime "syntaxir.dev/sxir/pkg/runtime"
)

// topCallCases are the comparisons of the call that a parse makes of a recursive start rule with a
// #stream repetition (spec/runtime/parsing.md#run-sites), without a missing-token limit, with one and with
// recovery off: the nested calls of the rule leave the run site of the repetition not hot, and turn it hot
// at the default span with records of the positions that the call walks. The last input is invalid. In the
// second grammar the element can insert a token, so the repetition is no run site
// (spec/runtime/parsing.md#run-sites) and every call walks it alike. In the third one no parse recovers, and
// the call of the start rule walks the repetition outside its run site all the same.
func topCallCases() []passCase {
	plain := passMode{"plain", "sxirruntime.WithExpectations()", []sxirruntime.ParseOption{sxirruntime.WithExpectations()}}
	off := passMode{"recovery off", "sxirruntime.WithExpectations(), PKG.WithoutRecovery()",
		[]sxirruntime.ParseOption{sxirruntime.WithExpectations(), sxirruntime.WithoutRecovery()}}
	long := strings.Repeat("a", 200)
	c := func(name, last string) passCase {
		return passCase{name, `@start
rule main = ("a" main "!")? xs:item* #stream $$
rule item = "a" ";"? / ` + last, "main",
			[]string{"a", "aa", long, "aaa;" + long + ";b;aa", long + "b" + long}, []passMode{plain, off, recoveringMode, strictMode}}
	}
	return []passCase{c("top call", `("b" ";") #recover(skip=[^;]* ";")`), c("no run site", `"b" ";" #missing`), c("nothing recovers", `"b" ";"`)}
}

// TestGeneratedTopCallUnits checks that a generated parse counts the units of the engine's where the call
// of a recursive start rule could walk its #stream repetition as a run site, in every entry point, with
// recovery on and off; the engine's test checks that a valid input counts the same units in both. The
// mutant walks the repetition as a run site in the passes that keep no checkpoint.
func TestGeneratedTopCallUnits(t *testing.T) {
	t.Parallel()
	codegentest.NeedsBudgetControls(t)
	if testing.Short() {
		t.Skip("builds generated code")
	}
	goBin := filepath.Join(runtime.GOROOT(), "bin", "go")
	if _, err := os.Stat(goBin); err != nil {
		t.Skip("go command not found")
	}
	for _, m := range generatedPassMismatches(t, goBin, codegentest.LibCopy(), topCallCases()) {
		t.Error(m)
	}
	site := libWith(t, "run site", map[string][2]string{
		"stream_checkpoint.go": {"return p.ckpt.mode != checkpointNone || p.runs == nil }", "return p.ckpt.mode != checkpointNone }"},
	})
	if len(generatedPassMismatches(t, goBin, site, topCallCases())) == 0 {
		t.Error("the mutant that walks the run site with recovery off is not caught")
	}
}

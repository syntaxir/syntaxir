package main

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

const (
	// missingGrammar rejects "name" and accepts it with one inserted ";".
	missingGrammar = "@start\nrule main = \"name\" \";\" #missing $$\n"
	// recoverGrammar rejects "a;b;a;" and recovers from the "b;" of it.
	recoverGrammar = "@start\nrule main = stmt* $$\nrule stmt = (\"a\" \";\") #recover(skip=[^;]* \";\")\n"
)

// The three modes of parse: strict by default for #missing, insertion with -missing-tokens, and
// strict alone with -no-recovery, which takes precedence over -missing-tokens in both orders.
func TestParseRecoveryFlags(t *testing.T) {
	m := writeFile(t, "missing.sxir", missingGrammar)
	r := writeFile(t, "recover.sxir", recoverGrammar)
	for _, tc := range []struct {
		grammar, input string
		flags          []string
		tree           bool
	}{
		{m, "name", nil, false},
		{m, "name", []string{"-missing-tokens", "1"}, true},
		{m, "name", []string{"-missing-tokens", "0"}, false},
		{m, "name", []string{"-no-recovery"}, false},
		{m, "name", []string{"-missing-tokens", "1", "-no-recovery"}, false},
		{m, "name", []string{"-no-recovery", "-missing-tokens", "1"}, false},
		{m, "name", []string{"-missing-tokens", "1", "-no-recovery=false"}, true},
		{r, "a;b;a;", nil, true},
		{r, "a;b;a;", []string{"-no-recovery"}, false},
	} {
		for _, extra := range [][]string{nil, {"-recognize"}} {
			args := slices.Concat([]string{"parse", "-g", tc.grammar, "-i", tc.input, "-f", "sexpr"}, tc.flags, extra)
			out, err := runCLI(t, "", args...)
			// Every input is invalid, so every mode reports its syntax error.
			if err == nil || !strings.Contains(err.Error(), "syntax error") {
				t.Errorf("%v %v: error %v, want a syntax error", tc.flags, extra, err)
			}
			if got := out != ""; extra == nil && got != tc.tree {
				t.Errorf("%v: output %q, want a tree: %t", tc.flags, out, tc.tree)
			}
		}
	}
	// -stream takes the flags too: a strict stream stops at the error.
	s := writeFile(t, "stream.sxir", "@start\nrule main = stmt* #stream $$\nrule stmt = (\"a\" \";\") #recover(skip=[^;]* \";\")\n")
	out, err := runCLI(t, "", "parse", "-g", s, "-i", "a;b;a;", "-stream", "-no-recovery", "-f", "sexpr")
	if err == nil || out != "(\"a\" \";\")\n" {
		t.Errorf("-stream -no-recovery: output %q, error %v", out, err)
	}
}

// trace, profile and explain parse in the three modes.
func TestDebugCommandsRecoveryFlags(t *testing.T) {
	g := writeFile(t, "missing.sxir", missingGrammar)
	for _, tc := range []struct {
		command  string
		inserted string // in the output of a parse that inserts, and of no other
	}{
		{"trace", "matched 1:1-1:5"},
		{"profile", "2 calls"},
		{"explain", "(recovered)"},
	} {
		for _, mode := range []struct {
			flags    []string
			inserted bool
		}{
			{nil, false},
			{[]string{"-missing-tokens", "1"}, true},
			{[]string{"-no-recovery", "-missing-tokens", "1"}, false},
		} {
			args := slices.Concat([]string{tc.command, "-g", g, "-i", "name"}, mode.flags)
			out, err := runCLI(t, "", args...)
			// trace returns the error of the parse; profile and explain print it.
			if tc.command != "trace" && err != nil {
				t.Errorf("%s %v: %v", tc.command, mode.flags, err)
			}
			if got := strings.Contains(out, tc.inserted); got != mode.inserted {
				t.Errorf("%s %v: inserted %t, want %t\n%s", tc.command, mode.flags, got, mode.inserted, out)
			}
		}
	}
}

// The outcomes of the cases of sxir test follow the flags.
func TestTestCommandRecoveryFlags(t *testing.T) {
	writeSuite := func(outcome string) string {
		dir := t.TempDir()
		suite := filepath.Join(dir, "suite.json")
		for name, content := range map[string]string{
			"missing.sxir": missingGrammar,
			"suite.json":   `{"version":1,"grammar":"missing.sxir","cases":[{"name":"c","input":"name","expect":{"outcome":"` + outcome + `"}}]}`,
		} {
			if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		return suite
	}
	for _, tc := range []struct {
		outcome string
		flags   []string
		passes  bool
	}{
		{"rejected", nil, true},
		{"recovered", []string{"-missing-tokens", "1"}, true},
		{"rejected", []string{"-missing-tokens", "1"}, false},
		{"rejected", []string{"-missing-tokens", "1", "-no-recovery"}, true},
	} {
		args := slices.Concat([]string{"test", "-f", writeSuite(tc.outcome), "-backend", "closure"}, tc.flags)
		out, err := runCLI(t, "", args...)
		if (err == nil) != tc.passes {
			t.Errorf("%s %v: error %v, want passing %t\n%s", tc.outcome, tc.flags, err, tc.passes, out)
		}
	}
}

// edit-fuzz parses with the flags, and a replay takes them from the sequence.
func TestEditFuzzRecoveryFlags(t *testing.T) {
	g := writeFile(t, "recover.sxir", recoverGrammar)
	args := []string{"edit-fuzz", "-g", g, "-backend", "closure", "-unit", "codepoints", "-sequences", "20", "-no-recovery"}
	if out, err := runCLI(t, "", args...); err != nil {
		t.Errorf("-no-recovery: %v\n%s", err, out)
	}
	for _, flags := range [][]string{{"-no-recovery"}, {"-missing-tokens", "1"}} {
		_, err := runCLI(t, "", slices.Concat([]string{"edit-fuzz", "-g", g, "-replay", "s.json"}, flags)...)
		if err == nil || !strings.Contains(err.Error(), "-replay does not take "+flags[0]) {
			t.Errorf("-replay %v: %v", flags, err)
		}
	}
}

func TestCommandsRejectNegativeMissingTokens(t *testing.T) {
	g := writeFile(t, "missing.sxir", missingGrammar)
	for _, command := range []string{"parse", "trace", "profile", "explain", "test", "edit-fuzz", "lsp"} {
		for _, value := range []string{"-1", "x"} {
			_, err := runCLI(t, "", command, "-missing-tokens", value, "-g", g)
			if err == nil || !strings.Contains(err.Error(), "missing-tokens") {
				t.Errorf("%s -missing-tokens %s: %v", command, value, err)
			}
		}
	}
}

// sxir lsp reads its recovery flags and ignores what clients add.
func TestLSPArguments(t *testing.T) {
	for _, tc := range []struct{ args, want []string }{
		{[]string{"--stdio", "--clientProcessId=1", "extra"}, nil},
		{[]string{"--stdio", "-missing-tokens", "2", "--no-recovery"}, []string{"-missing-tokens", "2", "--no-recovery"}},
		{[]string{"--missing-tokens=2", "-no-recovery=false", "--x"}, []string{"--missing-tokens=2", "-no-recovery=false"}},
		{[]string{"-no-recovery", "-h"}, []string{"-h"}},
	} {
		got, err := lspArgs(tc.args)
		if err != nil || !slices.Equal(got, tc.want) {
			t.Errorf("%q: %q, %v; want %q", tc.args, got, err, tc.want)
		}
	}
	if _, err := lspArgs([]string{"-missing-tokens"}); err == nil {
		t.Error("-missing-tokens without a value was accepted")
	}
}

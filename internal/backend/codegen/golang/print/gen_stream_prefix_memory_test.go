package print_test

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/testing/childexec"
	"syntaxir.dev/sxir/internal/testing/codegentest"
)

// streamPrefixConsumer parses one input with the streams g0, whose prefix copies the text of its
// header, and g1, whose prefix copies nothing, and prints the difference of their memory counts after
// each commit.
const streamPrefixConsumer = `package main

import (
	"fmt"
	"strings"

	sxirruntime "syntaxir.dev/sxir/pkg/runtime"
	sxirrt "syntaxir.dev/sxir/pkg/runtime/libgo"
	"prefix/g0"
	"prefix/g1"
)

func counts(parse func(string, ...sxirruntime.ParseOption) error, input string) []uint64 {
	var m []uint64
	sxirrt.CommitHook = func(_, _ int, used uint64) { m = append(m, used) }
	if err := parse(input, sxirruntime.WithLimits(sxirruntime.Limits{Memory: 1 << 40})); err != nil {
		panic(err)
	}
	return m
}

func main() {
	input := INPUT
	a := counts(func(s string, o ...sxirruntime.ParseOption) error {
		return g0.ParseStream(strings.NewReader(s), func(g0.Node) error { return nil }, o...)
	}, input)
	b := counts(func(s string, o ...sxirruntime.ParseOption) error {
		return g1.ParseStream(strings.NewReader(s), func(g1.Node) error { return nil }, o...)
	}, input)
	if len(a) != len(b) {
		panic(fmt.Sprint(len(a), " and ", len(b), " commits"))
	}
	for i := range a {
		fmt.Println(int64(a[i]) - int64(b[i]))
	}
}
`

// TestGeneratedStreamPrefixValuesHeld checks on generated Go streams, as TestStreamPrefixValuesHeld
// does on the engine's, that the values the start rule built before its #stream repetition stay
// counted for the whole stream (spec/runtime/streaming.md, Memory): after every commit, the count of a
// stream whose prefix holds a text of n characters exceeds that of the same stream whose prefix copies
// nothing by the n bytes of the text.
func TestGeneratedStreamPrefixValuesHeld(t *testing.T) {
	t.Parallel()
	if bad := streamPrefixGo(t, nil); bad != "" {
		t.Error(bad)
	}
}

// TestGeneratedStreamPrefixValuesHeldMutant is the negative control of
// TestGeneratedStreamPrefixValuesHeld: a library that lets the prefix values go at the first commit
// fails it.
func TestGeneratedStreamPrefixValuesHeldMutant(t *testing.T) {
	t.Parallel()
	const old = "\t\tp.Control.keepPrefix(uint64(len(p.Stream.text.source)))\n"
	edits := 0
	bad := streamPrefixGo(t, func(name, src string) string {
		if n := strings.Count(src, old); n > 0 {
			edits += n
			return strings.ReplaceAll(src, old, "")
		}
		return src
	})
	if edits != 1 {
		t.Fatalf("the library has %d copies of %q, want 1", edits, old)
	}
	if bad == "" {
		t.Fatal("the mutant passes")
	}
	t.Log(bad)
}

// streamPrefixGo runs streamPrefixConsumer against the library with mutate applied and returns the
// first commit after which the difference of the counts is not the bytes of the text, or "".
func streamPrefixGo(t *testing.T, mutate func(name, src string) string) string {
	t.Helper()
	goBin := skipRunsGoBin(t)
	codegentest.NeedsBudgetControls(t)
	const n = 20000
	dir := t.TempDir()
	for i, value := range []string{"text($h)", `""`} {
		src := "rule main = header item* #stream !.\nrule header = h:[a-z]+ \":\" => " + value + "\nrule item = k:[0-9]+ \";\" {text($k) != \"\"}\n"
		g, err := parseTest(src)
		if err != nil {
			t.Fatal(err)
		}
		codegentest.GeneratePackageIn(t, dir, "prefix", "g"+strconv.Itoa(i), g, common.GenOptions{Start: "main", Stream: true})
	}
	input := strconv.Quote(strings.Repeat("x", n) + ":" + strings.Repeat("12;", 3000))
	for name, content := range map[string]string{
		"go.mod":  codegentest.GoModAt("prefix", windowLib(t, mutate)),
		"main.go": strings.Replace(streamPrefixConsumer, "INPUT", input, 1),
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	cmd := childexec.Command(goBin, "run", ".")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), codegentest.GoFlagsEnv, "GOTOOLCHAIN=local")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("go run: %v\n%s", err, out)
	}
	lines := strings.Fields(string(out))
	if len(lines) < 3000 {
		t.Fatalf("%d commits:\n%s", len(lines), out)
	}
	for i, l := range lines {
		if l != strconv.Itoa(n) {
			return fmt.Sprintf("after commit %d the text prefix counts %s bytes more, want the %d of its text", i+1, l, n)
		}
	}
	return ""
}

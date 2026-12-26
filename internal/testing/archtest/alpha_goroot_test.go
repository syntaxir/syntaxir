package archtest

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// TestAlphaParsersTestsGetGOROOT checks that hack/test-alpha-parsers.sh gives the tests of the checkout the
// GOROOT of its go command, without which the corpus tests of a -trimpath build skip, without taking cached
// results, that it runs the site's programs that use the ready-made parsers with the tree's flags, and that it
// fails before the tests when that GOROOT holds no sources.
func TestAlphaParsersTestsGetGOROOT(t *testing.T) {
	needTools(t)
	w := flagTree(t, "-trimpath\n")
	for _, f := range []string{"test-alpha-parsers.sh", "alpha-parsers-common.sh", "build-flags.sh"} {
		copyHackFile(t, w, f)
	}
	write(t, filepath.Join(w, "go.work"), "go 1.27.1\n", 0o644)
	write(t, filepath.Join(w, "testdata", "grammars", "generate.txt"), "", 0o644)
	write(t, filepath.Join(w, "site", "go.mod"), "module site\n", 0o644)
	alpha := t.TempDir()
	write(t, filepath.Join(alpha, "generate.go"), "package alpha\n", 0o644)
	write(t, filepath.Join(alpha, "test.sh"), "#!/bin/sh\necho \"tests: GOROOT=$GOROOT GOFLAGS=$GOFLAGS args=$*\"\n", 0o755)
	bin := t.TempDir()
	write(t, filepath.Join(bin, "go"), "#!/bin/sh\n[ \"$2\" != GOROOT ] || echo \"$FAKE_GOROOT\"\n"+
		"[ \"$1\" != test ] || echo \"site: GOFLAGS=$GOFLAGS SXIR_ALPHA_PARSERS=$SXIR_ALPHA_PARSERS args=$*\"\n", 0o755)
	env := slices.DeleteFunc(repoEnv(), func(kv string) bool {
		return strings.HasPrefix(kv, "GOFLAGS=") || strings.HasPrefix(kv, "GOROOT=")
	})
	for i, kv := range env {
		if p, ok := strings.CutPrefix(kv, "PATH="); ok {
			env[i] = "PATH=" + bin + string(os.PathListSeparator) + p
		}
	}
	root := t.TempDir()
	env = append(env, "SXIR_ALPHA_PARSERS="+alpha, "FAKE_GOROOT="+root)
	script := filepath.Join(w, "hack", "test-alpha-parsers.sh")

	out, err := runIn(t, w, env, "sh", script, "-v")
	if err == nil || !strings.Contains(out, "no standard library sources") || strings.Contains(out, "tests:") || strings.Contains(out, "site:") {
		t.Errorf("a GOROOT without sources: %v\n%s\nwant a failure before the tests", err, out)
	}
	write(t, filepath.Join(root, "src", "go", "parser", "parser.go"), "package parser\n", 0o644)
	out = mustRun(t, w, env, "sh", script, "-v")
	if want := "tests: GOROOT=" + root + " GOFLAGS=-trimpath args=-count=1 -v\n"; !strings.Contains(out, want) {
		t.Errorf("the tests of the checkout ran as\n%s\nwant %q", out, want)
	}
	if want := "site: GOFLAGS=-trimpath SXIR_ALPHA_PARSERS=" + alpha + " args=test -count=1 -run ^TestReadyMadeParserExamples$ .\n"; !strings.Contains(out, want) {
		t.Errorf("the site's programs ran as\n%s\nwant %q", out, want)
	}
}

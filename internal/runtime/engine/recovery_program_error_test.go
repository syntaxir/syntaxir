package engine

import (
	"errors"
	"strings"
	"testing"

	"syntaxir.dev/sxir/pkg/runtime/value"
)

// TestRecoveryProgramErrorEndsParse checks that a parse whose recovery pass has no program, since the
// insertion program does not build, ends with the error of the build on every entry point.
func TestRecoveryProgramErrorEndsParse(t *testing.T) {
	t.Parallel()
	prog := mustCompile(t, "@start\nrule main = item* #stream $$\nrule item = \"a\" \";\" #missing")
	build := errors.New("no insertion program")
	prog.insOnce.Do(func() { prog.insErr = build })
	o := ParseOptions{MissingTokens: 1}
	if err := prog.ParseStreamWith("main", strings.NewReader("a;a"), func(value.Node) error { return nil }, o); err != build {
		t.Errorf("stream: %v", err)
	}
	if _, err := prog.ParseWith("main", "a;a", o); err != build {
		t.Errorf("batch: %v", err)
	}
}

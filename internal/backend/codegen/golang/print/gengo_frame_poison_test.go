package print_test

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/testing/childexec"
	"syntaxir.dev/sxir/internal/testing/codegentest"
)

// TestGeneratedFramesLiveAcrossCalls builds Go Node parsers against a copy of the library whose capture
// frames are poisoned (codegentest.LibFramePoison) and compares them with the engine where frames stay
// live across calls: the carry of an Operators Rule and its failed operator parts, left recursion,
// recovery, actions that read captures after calls, missing tokens and a stream's commits beside the
// calls' own rewinds. A call that gave back a frame still in use would make the parser read a poisoned
// value or panic, which the reuse of the default build can hide.
func TestGeneratedFramesLiveAcrossCalls(t *testing.T) {
	t.Parallel()
	codegentest.EachMode(t, testGeneratedFramesLiveAcrossCalls)
}

func testGeneratedFramesLiveAcrossCalls(t *testing.T) {
	if testing.Short() {
		t.Skip("builds generated code")
	}
	goBin := filepath.Join(runtime.GOROOT(), "bin", "go")
	if _, err := os.Stat(goBin); err != nil {
		t.Skip("go command not found")
	}
	lib := codegentest.LibFramePoison(t, nil)
	t.Run("parses", func(t *testing.T) {
		t.Parallel()
		for _, m := range codegentest.GeneratedParsersMismatchesWithLib(t, goBin, lib, codegentest.FrameLiveCases(), common.GenOptions{Recognize: true}, nil) {
			t.Error(m)
		}
	})
	t.Run("missing tokens", func(t *testing.T) {
		t.Parallel()
		for _, m := range codegentest.GeneratedParsersInsertionMismatchesWithLib(t, goBin, lib, codegentest.FrameLiveMissingCases(), common.GenOptions{}, 3, nil) {
			t.Error(m)
		}
	})
	t.Run("stream", func(t *testing.T) {
		t.Parallel()
		testGeneratedStreamsWithLib(t, goBin, lib, codegentest.FrameLiveStreamCases(), common.GenOptions{})
	})
	// A call that gives its frames back before its value has copied the captures leaves them in the
	// slots until another frame takes the storage, so the default build can still read them; the
	// poisoned library fails at the read. The parse panics, so the program fails rather than printing
	// a result.
	t.Run("a call that gives its frames back early fails", func(t *testing.T) {
		t.Parallel()
		const finish = "\tif ok {\n\t\tv = p.Finish(r, f, v, start)\n\t}\n\tp.Env = prevEnv\n\tp.RewindFrames(frames)\n\treturn v, ok\n"
		early := codegentest.LibFramePoison(t, func(name, src string) string {
			if name != "lib.go" {
				return src
			}
			if n := strings.Count(src, finish); n != 1 {
				t.Errorf("lib.go has %d copies of the end of invoke, not one", n)
			}
			return strings.Replace(src, finish, "\tp.RewindFrames(frames)\n"+strings.Replace(finish, "\tp.RewindFrames(frames)\n", "", 1), 1)
		})
		c := codegentest.FrameLiveCases()[1]
		g, err := parseTest(c.Src)
		if err != nil {
			t.Fatal(err)
		}
		code, err := codegentest.GenerateCode(t, g, common.GenOptions{Package: "g", Start: "main"})
		if err != nil {
			t.Fatal(err)
		}
		dir := t.TempDir()
		for name, data := range map[string]string{
			"go.mod":      codegentest.GoModAt("framepoison", early),
			"g/parser.go": string(code),
			"main.go":     "package main\n\nimport (\n\t\"fmt\"\n\n\t\"framepoison/g\"\n)\n\nfunc main() {\n\tn, err := g.Parse(\"1+2*3\")\n\tfmt.Println(n, err)\n}\n",
		} {
			path := filepath.Join(dir, filepath.FromSlash(name))
			if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, []byte(data), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		cmd := childexec.Command(goBin, "run", ".")
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), codegentest.GoFlagsEnv, "GOTOOLCHAIN=local")
		out, err := cmd.CombinedOutput()
		if err == nil {
			t.Fatalf("the parser built against a library whose calls give their frames back early parsed:\n%s", out)
		}
		if !strings.Contains(string(out), "sxir_frame_poison: a capture frame is used after it was given back") {
			t.Fatalf("the parser failed for another reason than a poisoned frame:\n%s", out)
		}
	})
}

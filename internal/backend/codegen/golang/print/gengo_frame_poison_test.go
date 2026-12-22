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
	framesLiveWithLib(t, goBin, codegentest.LibFramePoison(t, nil))
	// A call that gives its frames back before its value has copied the captures leaves them in the
	// slots until another frame takes the storage, so the default build can still read them; the
	// poisoned library fails at the read. The parse panics, so the program fails rather than printing
	// a result. The plain form of invoke is printed in call_exec.go, once for each mode; its resumable
	// form, which the build sxir_deep_at0 runs for every call, in deep_exec.go.
	const finish = "\tif ok {\n\t\tv = p.Finish(r, f, v, start)\n\t}\n\tp.Env = prevEnv\n\tp.RewindFrames(frames)\n\treturn v, ok\n"
	t.Run("a call that gives its frames back early fails", func(t *testing.T) {
		t.Parallel()
		poisonedRunFails(t, goBin, "call_exec.go", func(t *testing.T, src string) string {
			if strings.Count(src, finish) == 0 {
				t.Fatal("call_exec.go has no end of invoke")
			}
			return strings.ReplaceAll(src, finish, "\tp.RewindFrames(frames)\n"+strings.Replace(finish, "\tp.RewindFrames(frames)\n", "", 1))
		}, "")
	})
	// The resumable form of invoke gives its frames back before it makes the value.
	t.Run("a resumable call that gives its frames back early fails", func(t *testing.T) {
		t.Parallel()
		const end = "\tp.Trail = p.Trail[:trail]\n\tif !ok {\n"
		poisonedRunFails(t, goBin, "deep_exec.go", inStep("deepInvokeFrame", end, "\tp.RewindFrames(frames)\n"+end), deepAt0)
	})
	// A resumable form that resumes without the mark it took at its entry gives back, at its end, the
	// frames of its callers too, which they still use. The resumable form of invokePlain has no early
	// mutant: its value is made from no frame of the call, so giving its frames back before or after the
	// value is made is the same.
	for _, frame := range []string{"deepInvokeFrame", "deepInvokePlainBodyFrame"} {
		t.Run("a resumable call that resumes with a stale mark fails/"+frame, func(t *testing.T) {
			t.Parallel()
			poisonedRunFails(t, goBin, "deep_exec.go", inStep(frame, "\t\tframes = fr_.frames\n", ""), deepAt0)
		})
	}
	// A resumable form that never gives its frames back leaves no frame in use dead, so the poison cannot
	// see it; the memory count does (the case "siblings" of TestGeneratedDeepMemory, which the mutants of
	// TestDeepFormMutants run).
}

// framesLiveWithLib runs the cases of the frames live across calls with the parsers built against the
// library lib.
func framesLiveWithLib(t *testing.T, goBin, lib string) {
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
}

// deepAt0 is the build tag that runs every call of a generated Go parser in its resumable form.
const deepAt0 = "sxir_deep_at0"

// inStep returns an edit of the library file that holds the method Step of the frame type frame: it
// replaces the text old, which must occur once in that method, with new.
func inStep(frame, old, new string) func(*testing.T, string) string {
	return func(t *testing.T, src string) string {
		t.Helper()
		i := strings.Index(src, "func (fr_ *"+frame+") Step(")
		if i < 0 {
			t.Fatalf("no Step of %s", frame)
		}
		j := i + strings.Index(src[i:], "\n}\n")
		step := src[i:j]
		if n := strings.Count(step, old); n != 1 {
			t.Fatalf("the Step of %s has %d copies of %q, not one", frame, n, old)
		}
		return src[:i] + strings.Replace(step, old, new, 1) + src[j:]
	}
}

// poisonedRunFails builds the parser of the case "left recursion growth" of codegentest.FrameLiveCases,
// whose rules with captures are called from rules with captures, against the poisoned library with its
// file changed by edit, runs it on an input in the build with the tags, and checks that the poisoned
// build stops it: at a poisoned frame, or at a rewind to a mark above the frames open (a mark that a
// call's own rewinds have passed).
func poisonedRunFails(t *testing.T, goBin, file string, edit func(*testing.T, string) string, tags string) {
	t.Helper()
	lib := codegentest.LibFramePoison(t, func(name, src string) string {
		if name != file {
			return src
		}
		return edit(t, src)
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
		"go.mod":      codegentest.GoModAt("framepoison", lib),
		"g/parser.go": string(code),
		"main.go":     "package main\n\nimport (\n\t\"fmt\"\n\n\t\"framepoison/g\"\n)\n\nfunc main() {\n\tn, err := g.Parse(\"(1+2)*3\")\n\tfmt.Println(n, err)\n}\n",
	} {
		path := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(data), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	// The tags join those of codegentest.GoFlags, which always names some, rather than replace them.
	goflags := codegentest.GoFlags
	if tags != "" {
		fields := strings.Fields(goflags)
		for i, f := range fields {
			if rest, ok := strings.CutPrefix(f, "-tags="); ok {
				fields[i] = "-tags=" + tags + "," + rest
			} else if rest, ok := strings.CutPrefix(f, "--tags="); ok {
				fields[i] = "--tags=" + tags + "," + rest
			}
		}
		goflags = strings.Join(fields, " ")
	}
	cmd := childexec.Command(goBin, "run", ".")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GOFLAGS="+goflags, "GOTOOLCHAIN=local")
	out, err := cmd.CombinedOutput()
	if err == nil {
		t.Fatalf("the parser built against the changed library parsed:\n%s", out)
	}
	if !strings.Contains(string(out), "sxir_frame_poison: a capture frame") && !strings.Contains(string(out), "sxir_frame_poison: frames rewound to") {
		t.Fatalf("the parser failed for another reason than the poisoned frames:\n%s", out)
	}
}

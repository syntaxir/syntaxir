package archtest

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// copyHackFile copies the script hack/NAME of this module into the scratch tree w.
func copyHackFile(t *testing.T, w, name string) {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(moduleRoot, "hack", name))
	if err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(w, "hack", name), string(b), 0o755)
}

// autoChose reads the levels from the line "gate: auto chose LEVELS (REASON)" of a hack/gate.sh run.
var autoChose = regexp.MustCompile(`(?m)^gate: auto chose ([a-z ]+) \(`)

// TestGateLevelsAgreeWithGateAuto runs, in a scratch repository over changes of different paths, both the classifier
// that the landing train runs (hack/gate-levels.sh --base REV, which .agents/scripts/train.sh runs in its worktree
// for its default levels and for the check before it lands) and hack/gate.sh --dry-run auto, with the same stub of
// the affected-packages computation, and checks that they choose the same levels, and the levels expected: engine
// for the engine, a generator, the runtime or a golden path, or when generation or alpha-parsers is affected, also for a file moved
// out of those paths; code when only packages are affected, and when a path outside the documentation changed that
// affects no package (it fails closed); docs beside either when the documentation changed; docs alone otherwise; and docs and engine when the affected packages cannot be computed.
func TestGateLevelsAgreeWithGateAuto(t *testing.T) {
	needTools(t)
	w := t.TempDir()
	for _, f := range []string{"gate.sh", "gate-levels.sh", "gate-paths.sh"} {
		copyHackFile(t, w, f)
	}
	write(t, filepath.Join(w, "affected.sh"), "#!/bin/sh\n[ -z \"${GATE_TEST_FAIL:-}\" ] || exit 1\nprintf '%b' \"$GATE_TEST_AFFECTED\"\n", 0o755)
	engine := filepath.Join("internal", "runtime", "engine")
	write(t, filepath.Join(w, engine, "old.go"), "package engine\n", 0o644)
	env := append(scriptEnv(t, t.TempDir()), "GATE_AFFECTED_CMD="+filepath.Join(w, "affected.sh"))
	mustRun(t, w, env, "git", "init", "-q", "-b", "main")
	mustRun(t, w, env, "git", "add", ".")
	mustRun(t, w, env, "git", "commit", "-q", "-m", "Seed")
	for _, c := range []struct {
		name, dir, affected, fail string // the change adds the file x in dir, or with dir "mv" moves old.go of the engine to docs/
		want                      string
	}{
		{"engine", "internal/runtime/engine", "p\n", "", "engine"},
		{"generator", "internal/backend/codegen/golang/print", "p\n", "", "engine"},
		{"runtime library", "pkg/runtime/libgo", "p\n", "", "engine"},
		{"codegentest", "internal/testing/codegentest", "p\n", "", "engine"},
		{"generate", "internal/middleend/flowlower", "p\n# generate\n", "", "engine"},
		{"golden check outside the engine paths", "internal/analysis/lint", "p\n", "", "engine"},
		{"golden corpus", "testdata/grammars", "p\n", "", "engine"},
		{"alpha", "testdata/grammars", "# alpha\n", "", "engine"},
		{"code", "internal/lsp", "p\n", "", "code"},
		{"scripts", ".agents/scripts", "p\n", "", "code"},
		{"archtest", "internal/testing/archtest", "p\n", "", "code"},
		{"docs and code", "docs", "p\n", "", "docs code"},
		{"docs", "spec", "", "", "docs"},
		{"no package", ".agents/skills", "", "", "code"},
		{"workflow", ".github/workflows", "", "", "code"},
		{"moved out of the engine", "mv", "", "", "docs engine"},
		{"failed", "internal/lsp", "p\n", "1", "docs engine"},
	} {
		t.Run(c.name, func(t *testing.T) {
			mustRun(t, w, env, "git", "checkout", "-q", "--detach", "main")
			if c.dir == "mv" {
				if err := os.MkdirAll(filepath.Join(w, "docs"), 0o755); err != nil {
					t.Fatal(err)
				}
				mustRun(t, w, env, "git", "mv", filepath.Join(engine, "old.go"), filepath.Join("docs", "old.md"))
			} else {
				write(t, filepath.Join(w, c.dir, "x"), c.name+"\n", 0o644)
				mustRun(t, w, env, "git", "add", ".")
			}
			mustRun(t, w, env, "git", "commit", "-q", "-m", c.name)
			cenv := append(env[:len(env):len(env)], "GATE_TEST_AFFECTED="+c.affected, "GATE_TEST_FAIL="+c.fail)
			levels, err := runIn(t, w, cenv, "bash", "hack/gate-levels.sh", "--base", "main")
			if err != nil {
				t.Fatalf("gate-levels.sh: %v\n%s", err, levels)
			}
			// runIn joins standard output and error: the levels are the last line, after the reason.
			lines := strings.Split(strings.TrimSpace(levels), "\n")
			train := lines[len(lines)-1]
			out, err := runIn(t, w, cenv, "bash", "hack/gate.sh", "--base", "main", "--dry-run", "auto")
			if (err != nil) != (c.fail != "") { // the dry run lists the affected packages and fails with their computation
				t.Fatalf("gate.sh: %v\n%s", err, out)
			}
			m := autoChose.FindStringSubmatch(out)
			if m == nil {
				t.Fatalf("gate.sh printed no choice:\n%s", out)
			}
			if train != m[1] || train != c.want {
				t.Errorf("gate-levels.sh chose %q and gate.sh auto %q, want %q both\n%s\n%s", train, m[1], c.want, levels, out)
			}
		})
	}
}

// TestGateLevelCovers checks hack/gate-levels.sh --covers, which train.sh land asks before it lands: a level covers
// itself, engine covers code and full, all covers full; nothing else covers another level.
func TestGateLevelCovers(t *testing.T) {
	needTools(t)
	w := t.TempDir()
	copyHackFile(t, w, "gate-levels.sh")
	stubGateEnv(t, w)
	copyHackFile(t, w, "gate-paths.sh")
	env := scriptEnv(t, t.TempDir())
	for _, c := range []struct {
		need string
		have []string
		want bool
	}{
		{"docs", []string{"docs"}, true},
		{"docs", []string{"engine", "all"}, false},
		{"code", []string{"code"}, true},
		{"code", []string{"engine"}, true},
		{"code", []string{"docs", "full", "all"}, false},
		{"engine", []string{"docs", "engine"}, true},
		{"engine", []string{"code", "full", "all"}, false},
		{"full", []string{"engine"}, true},
		{"full", []string{"all"}, true},
		{"full", []string{"code"}, false},
		{"all", []string{"engine", "full"}, false},
	} {
		out, err := runIn(t, w, env, "bash", append([]string{"hack/gate-levels.sh", "--covers", c.need}, c.have...)...)
		if got := err == nil; got != c.want {
			t.Errorf("--covers %s %v: %v, want %v\n%s", c.need, c.have, got, c.want, out)
		}
	}
}

// TestTrainUsesTheGateClassifier checks that .agents/scripts/train.sh keeps no classification of its own: its
// default levels and its check before landing come from hack/gate-levels.sh of the train worktree, and it names no
// path class.
func TestTrainUsesTheGateClassifier(t *testing.T) {
	b, err := os.ReadFile(filepath.Join(moduleRoot, ".agents", "scripts", "train.sh"))
	if err != nil {
		t.Fatal(err)
	}
	src := string(b)
	for _, want := range []string{`bash hack/gate-levels.sh --base "$1"`, `bash "$wt/hack/gate-levels.sh" --covers "$l" $have`} {
		if !strings.Contains(src, want) {
			t.Errorf("train.sh does not run %s", want)
		}
	}
	for _, code := range strings.Split(src, "\n") {
		if strings.HasPrefix(strings.TrimSpace(code), "#") {
			continue
		}
		if strings.Contains(code, "internal/") || strings.Contains(code, "GATE_") && strings.Contains(code, "_PATHS") {
			t.Errorf("train.sh classifies paths of its own: %s", code)
		}
	}
}

// TestGateRefusesTrainLevelsOutsideATrain runs hack/gate.sh directly at each level: engine, full and all, named or
// chosen by auto, stop with the lane rule before any step unless SXIR_TRAIN names a train or CI is set, as on GitHub
// Actions; a dry run lists them anywhere.
func TestGateRefusesTrainLevelsOutsideATrain(t *testing.T) {
	needTools(t)
	w := t.TempDir()
	for _, f := range []string{"gate.sh", "gate-levels.sh", "gate-paths.sh"} {
		copyHackFile(t, w, f)
	}
	stubGateEnv(t, w)
	affected := filepath.Join(w, "affected.sh")
	write(t, affected, "#!/bin/sh\necho '# alpha'\n", 0o755)
	// The wrapper of the steps notes that a step ran, and fails it, which ends the gate.
	ran := filepath.Join(t.TempDir(), "ran")
	wrap := filepath.Join(w, "benchlock.sh")
	write(t, wrap, "#!/bin/sh\necho ran >> '"+ran+"'\nexit 1\n", 0o755)
	env := append(scriptEnv(t, t.TempDir()), "GATE_AFFECTED_CMD="+affected, "GATE_STEP_WRAP="+wrap, "GATE_STEP_TAG=t", "CI=")
	mustRun(t, w, env, "git", "init", "-q", "-b", "main")
	mustRun(t, w, env, "git", "add", ".")
	mustRun(t, w, env, "git", "commit", "-q", "-m", "Seed")
	const rule = "runs only in a landing train"
	for _, c := range []struct {
		level, env string
		dry, want  bool // want: the gate refuses the level
	}{
		{"engine", "", false, true}, {"full", "", false, true}, {"all", "", false, true}, {"auto", "", false, true},
		{"code", "", false, false}, {"docs", "", false, false},
		{"engine", "", true, false},
		{"engine", "SXIR_TRAIN=t", false, false}, {"engine", "CI=true", false, false},
	} {
		if err := os.RemoveAll(ran); err != nil {
			t.Fatal(err)
		}
		args := []string{"hack/gate.sh", "--base", "HEAD"}
		if c.dry {
			args = append(args, "--dry-run")
		}
		cenv := env[:len(env):len(env)]
		if c.env != "" {
			cenv = append(cenv, c.env)
		}
		out, err := runIn(t, w, cenv, "bash", append(args, c.level)...)
		_, serr := os.Stat(ran)
		if refused := err != nil && strings.Contains(out, rule); refused != c.want || (serr == nil) == (c.want || c.dry) {
			t.Errorf("gate.sh %s (%s, dry run %v): refused %v, a step ran %v, want refused %v\n%s", c.level, c.env, c.dry, refused, serr == nil, c.want, out)
		}
	}
}

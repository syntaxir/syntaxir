package archtest

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// goldenStub stands in for hack/gate.sh: it passes, or exits with GATE_RC, and writes the base it was given to
// GATE_BASE_LOG when that is set.
const goldenStub = `#!/usr/bin/env bash
sum=
while [ $# -gt 0 ]; do case $1 in --summary) sum=$2; shift 2 ;; --base) [ -z "${GATE_BASE_LOG:-}" ] || echo "$2" > "$GATE_BASE_LOG"; shift 2 ;; *) shift ;; esac; done
[ -z "$sum" ] || printf 'stub\texit 0\t0s\n' > "$sum"
exit "${GATE_RC:-0}"
`

// goldenRepo is a throwaway repository with a bare origin, holding copies of the scripts that the golden check
// runs (ready.sh, run-gate.sh, benchlock.sh, their libraries and the commit checker) and a stub gate. The scripts run
// as they are in this tree; the state directory is the test's own.
type goldenRepo struct {
	t      *testing.T
	env    []string
	state  string
	work   string
	origin string
}

func newGoldenRepo(t *testing.T) *goldenRepo {
	t.Helper()
	needTools(t)
	root, err := filepath.Abs(filepath.Join("..", "..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	tmp := t.TempDir()
	r := &goldenRepo{t: t, state: filepath.Join(tmp, "state"), origin: filepath.Join(tmp, "origin.git"), work: filepath.Join(tmp, "work")}
	r.env = append(scriptEnv(t, r.state), "GIT_AUTHOR_NAME=Test", "GIT_AUTHOR_EMAIL=test@example.invalid",
		"GIT_COMMITTER_NAME=Test", "GIT_COMMITTER_EMAIL=test@example.invalid")
	mustRun(t, tmp, r.env, "git", "init", "-q", "--bare", "-b", "main", r.origin)
	mustRun(t, tmp, r.env, "git", "init", "-q", "-b", "main", r.work)
	for _, f := range []string{"hack/check-commits.sh", "hack/gate-paths.sh", "hack/gate-levels.sh", ".agents/scripts/lib.sh", ".agents/scripts/ready.sh",
		".agents/scripts/run-gate.sh", ".agents/scripts/benchlock.sh", ".agents/scripts/testslot.sh"} {
		b, err := os.ReadFile(filepath.Join(root, f))
		if err != nil {
			t.Fatal(err)
		}
		write(t, filepath.Join(r.work, f), string(b), 0o755)
	}
	write(t, filepath.Join(r.work, "hack", "gate.sh"), goldenStub, 0o755)
	// The affected packages, which ready.sh asks about generated text: AFFECTED_OUT, or one package.
	affected := filepath.Join(tmp, "affected.sh")
	write(t, affected, "#!/bin/sh\necho \"${AFFECTED_OUT:-./x}\"\n", 0o755)
	r.env = append(r.env, "GATE_AFFECTED_CMD="+affected)
	copyMemguardLib(t, r.work)
	write(t, filepath.Join(r.work, "testdata", "grammars", "golang", "hello.txt"), "hello\n", 0o644)
	r.git("add", "-A")
	r.git("commit", "-q", "-m", "Seed the throwaway repository", "-m", "The body that the commit checker requires.")
	r.git("remote", "add", "origin", r.origin)
	r.git("push", "-q", "origin", "main")
	return r
}

func (r *goldenRepo) git(args ...string) string {
	r.t.Helper()
	return strings.TrimSpace(mustRun(r.t, r.work, r.env, "git", args...))
}

func (r *goldenRepo) rev(ref string) string { return r.git("rev-parse", ref) }

// branch creates and checks out name at from (default: the current HEAD).
func (r *goldenRepo) branch(name string, from ...string) {
	r.t.Helper()
	args := append([]string{"checkout", "-q", "-b", name}, from...)
	r.git(args...)
}

// commit stages every change of the worktree and commits it with a body.
func (r *goldenRepo) commit(msg string) {
	r.t.Helper()
	r.git("add", "-A")
	r.git("commit", "-q", "-m", msg, "-m", "The body that the commit checker requires.")
}

func (r *goldenRepo) push(branch string) { r.t.Helper(); r.git("push", "-q", "origin", branch) }

func (r *goldenRepo) writeFile(path, content string) {
	r.t.Helper()
	write(r.t, filepath.Join(r.work, path), content, 0o644)
}

// ready runs ready.sh with the given arguments.
func (r *goldenRepo) ready(args ...string) (string, error) {
	r.t.Helper()
	all := append([]string{filepath.Join(r.work, ".agents", "scripts", "ready.sh")}, args...)
	return runIn(r.t, r.work, r.env, "bash", all...)
}

func (r *goldenRepo) readyOK(args ...string) string {
	r.t.Helper()
	out, err := r.ready(args...)
	if err != nil {
		r.t.Fatalf("ready.sh refused a change that it should accept: %v\n%s", err, out)
	}
	return out
}

func (r *goldenRepo) readyRefused(args ...string) string {
	r.t.Helper()
	out, err := r.ready(args...)
	if err == nil {
		r.t.Fatalf("ready.sh accepted a change that it should refuse:\n%s", out)
	}
	return out
}

// runGate runs run-gate.sh on the worktree with extra environment.
func (r *goldenRepo) runGate(env []string, args ...string) (string, error) {
	r.t.Helper()
	all := append([]string{filepath.Join(r.work, ".agents", "scripts", "run-gate.sh"), "-w", r.work}, args...)
	return runIn(r.t, r.work, append(append([]string{}, r.env...), env...), "bash", all...)
}

// recordPath is the file that sxir_gate_record names for the commit that ref names.
func (r *goldenRepo) recordPath(ref string) string {
	r.t.Helper()
	out := mustRun(r.t, r.work, r.env, "bash", "-c", `. "$0" && sxir_gate_record "$1"`,
		filepath.Join(r.work, ".agents", "scripts", "lib.sh"), r.rev(ref))
	return strings.TrimSpace(out)
}

func (r *goldenRepo) writeRecord(ref, content string) {
	r.t.Helper()
	write(r.t, r.recordPath(ref), content, 0o644)
}

func (r *goldenRepo) mustExist(path string) string {
	r.t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		r.t.Fatalf("expected the record %s: %v", path, err)
	}
	return string(b)
}

func (r *goldenRepo) mustNotExist(path string) {
	r.t.Helper()
	if _, err := os.Stat(path); err == nil {
		r.t.Fatalf("the record %s was written, want none", path)
	}
}

// gatePass writes the record of a passing gate at levels on the checked-out commit, from origin/main.
func (r *goldenRepo) gatePass(levels string) {
	r.t.Helper()
	r.writeRecord("HEAD", "tip="+r.rev("HEAD")+" base="+r.rev("origin/main")+" levels="+levels+" \n")
}

// TestReadyOnAReviewVerdict checks that ready.sh takes a tip without a gate only on a verdict file whose last Verdict:
// line says LAND of that tip, with checks that passed, and for golden paths or generated text with the run that pins
// them; and that the READY line names what it stands on.
func TestReadyOnAReviewVerdict(t *testing.T) {
	r := newGoldenRepo(t)
	r.branch("fix/reviewed")
	r.writeFile("src/x.go", "package x\n")
	r.commit("Add a source")
	r.push("fix/reviewed")
	tip := r.rev("HEAD")
	short := tip[:9]
	verdict := filepath.Join(t.TempDir(), "verdict.md")
	const checks = "go test ./src: exit 0"
	const manifest = "go test -run TestGeneratedOutputManifest ./internal/backend/codegen/common: exit 0"
	refused := func(want, content string, args ...string) {
		t.Helper()
		write(t, verdict, content, 0o644)
		if args == nil {
			args = []string{"Refs #1", checks, verdict}
		}
		if out := r.readyRefused(args...); !strings.Contains(out, want) {
			t.Errorf("the refusal does not say %q:\n%s", want, out)
		}
	}
	land := "# Review\n\nVerdict: LAND " + short + "\n"
	fix := "Verdict: FIX " + short + "\n"
	const unread = "is not 'Verdict: LAND <sha>'"
	refused("no review verdict file is given", land, "Refs #1", checks)
	refused("there is no review verdict file", land, "Refs #1", checks, verdict+".none")
	for _, content := range []string{
		"# APPROVE " + short + "\n", fix, "Verdict: LAND\n", "Verdict: LAND " + short + " once the label is held\n",
		land + "Recheck\n\n" + fix,
		// The last verdict line decides in any written form.
		land + "**Verdict: FIX " + short + "**\n", land + "## Verdict: FIX " + short + "\n", land + "**Verdict**: FIX\n",
		land + "## Verdict\n\nFIX\n",
		land + "Verdict after recheck: FIX\n", land + "The final verdict is FIX.\n", land + "Final verdict: FIX\n", land + "- verdict: fix\n", land + "| Verdict | FIX |\n",
		// A line inside a code block does not count, and an open block would hide what follows.
		"```\nVerdict: LAND " + short + "\n```\n", "~~~~\nVerdict: LAND " + short + "\n~~~\n~~~~\n",
		"Text.\n\n    Verdict: LAND " + short + "\n", land + "```\n" + fix,
	} {
		refused(unread, content)
	}
	refused("not the tip", "Verdict: LAND "+r.rev("origin/main")+"\n")
	for _, bad := range []string{
		"", "tests pass", checks + "; go vet", checks + "; go vet: exit 1", checks + "; go vet: exit status 1",
		checks + "; go vet: exit code 2", checks + "; go vet: exit: 1", "go vet: exit 1, then exit 0",
		"go vet: exit 0 on the second try", "go vet: exit 00",
	} {
		refused("each check ends in 'exit 0'", land, "Refs #1", bad, verdict)
	}
	for _, content := range []string{
		"## Verdict: LAND " + short + "\n", "**Verdict: LAND " + short + "**\n", "**Verdict**: LAND `" + short + "`\n",
		land + "```\n" + fix + "```\n", land + "The verdict above holds.\n",
	} {
		write(t, verdict, content, 0o644)
		r.readyOK("Refs #1", checks+"; TestGateExitStatus: exit 0", verdict)
	}
	if err := os.Remove(filepath.Join(r.state, "landing-train.md")); err != nil {
		t.Fatal(err)
	}
	refused(unread, fix)
	if _, err := os.Stat(filepath.Join(r.state, "landing-train.md")); err == nil {
		t.Fatal("a refused submission wrote the queue file")
	}
	write(t, verdict, "Verdict: FIX "+short+"\nVerdict: LAND "+tip+"\n", 0o644)
	real, err := filepath.EvalSymlinks(verdict)
	if err != nil {
		t.Fatal(err)
	}
	if out := r.readyOK("Refs #1", checks, verdict); !strings.Contains(out, " | "+checks+" | "+real+" | basis: review\n") {
		t.Errorf("the READY line:\n%s", out)
	}
	// A gate and a review are both named.
	r.gatePass("code")
	if out := r.readyOK("Refs #1", checks, verdict); !strings.Contains(out, "| basis: gate code, review\n") {
		t.Errorf("the READY line of a gated and reviewed tip:\n%s", out)
	}

	// The tip moved after the review.
	r.writeFile("src/y.go", "package x\n")
	r.commit("Add another source")
	r.push("fix/reviewed")
	refused("not the tip", land)

	// Generated text, and what cannot be told, need the run that pins it.
	moved := "Verdict: LAND " + r.rev("HEAD") + "\n"
	write(t, verdict, moved, 0o644)
	env := r.env
	r.env = append(append([]string{}, env...), "AFFECTED_OUT=# generate")
	refused("TestGeneratedOutputManifest", moved)
	r.readyOK("Refs #1", checks+"; "+manifest, verdict)
	r.env = env

	// So do golden paths. Only the command that pins them counts, from the start of its check.
	r.writeFile("testdata/grammars/golang/hello.txt", "a golden input\n")
	r.commit("Change a golden input")
	r.push("fix/reviewed")
	golden := "Verdict: LAND " + r.rev("HEAD") + "\n"
	for _, c := range []string{
		checks, "TestGeneratedOutputManifest: exit 0", "skipped " + manifest, "no run-gate.sh code: exit 0",
		"run-gate.sh code not run: exit 0", "run-gate.sh docs: exit 0", "code gate: exit 0",
		"go test -skip TestGeneratedOutputManifest ./internal/backend/codegen/common: exit 0",
		"go test -run TestGeneratedOutputManifest ./src: exit 0", "go test ./internal/backend/codegen/common: exit 0",
		"go test -run TestGeneratedOutputManifest ./internal/backend/codegen/common was not run: exit 0",
	} {
		refused("the command that pins them", golden, "Refs #1", c, verdict)
	}
	for _, c := range []string{
		manifest, checks + "; $Q/testslot.sh go test -count=1 -run '^TestGeneratedOutputManifest$' ./...: exit 0",
		"run-gate.sh code (x.log): exit 0", ".agents/scripts/run-gate.sh -t x docs code: exit 0",
		"hack/gate.sh --base origin/main engine exit 0",
	} {
		if out := r.readyOK("Refs #1", c, verdict); !strings.Contains(out, " golden: testdata/grammars/golang/hello.txt | ") || !strings.Contains(out, "| basis: review\n") {
			t.Errorf("the READY line of a reviewed golden change:\n%s", out)
		}
	}
}

// TestReadyRefusesGoldenChangeWithoutCodeGate checks that ready.sh refuses a branch that changes a golden path
// (hack/gate-paths.sh) until a passing gate that covers code (code or engine) has been recorded for its tip, from a
// base that covers the branch's range since main, that it names the golden paths on the READY line (the train runs
// their long tier, on GitHub Actions), and that run-gate.sh writes that record only after a passing run.
func TestReadyRefusesGoldenChangeWithoutCodeGate(t *testing.T) {
	t.Run("refused without a record, and the message names the gate", func(t *testing.T) {
		r := newGoldenRepo(t)
		r.branch("fix/golden-check")
		r.writeFile("testdata/grammars/golang/hello.txt", "a golden input\n")
		r.commit("Change a golden input")
		r.push("fix/golden-check")
		out := r.readyRefused("Refs #1", "test run: exit 0")
		if !strings.Contains(out, "run-gate.sh -w") || !strings.Contains(out, " code,") {
			t.Fatalf("refusal does not name the gate command:\n%s", out)
		}
	})

	t.Run("a record must name the tip, a base at or before main, and a level that covers it", func(t *testing.T) {
		r := newGoldenRepo(t)
		r.branch("fix/golden-check")
		r.writeFile("testdata/grammars/golang/hello.txt", "a golden input\n")
		r.commit("Change a golden input")
		r.push("fix/golden-check")
		tip := r.rev("HEAD")
		main := r.rev("origin/main")

		r.writeRecord("HEAD", "tip=0000000000000000000000000000000000000000 base="+main+" levels=code \n")
		r.readyRefused("Refs #1", "checks")

		r.writeRecord("HEAD", "tip="+tip+" base="+main+" levels=docs \n")
		r.readyRefused("Refs #1", "checks")

		// The full level runs the long tier only, without fmt, build or vet: it does not cover code.
		r.writeRecord("HEAD", "tip="+tip+" base="+main+" levels=full \n")
		r.readyRefused("Refs #1", "checks")

		// The shape of the bypass: a gate over the empty range from the tip itself.
		r.writeRecord("HEAD", "tip="+tip+" base="+tip+" levels=code \n")
		r.readyRefused("Refs #1", "checks")

		// A record that covers the range from main at the tip, with code (the level a lane runs, with the long-tier
		// tests of the packages it changed) or engine (a train's), is accepted, and the READY line names the golden
		// paths for the train.
		r.writeRecord("HEAD", "tip="+tip+" base="+main+" levels=docs code \n")
		r.readyOK("Refs #1", "checks")
		r.writeRecord("HEAD", "tip="+tip+" base="+main+" levels=engine \n")
		r.readyOK("Refs #1", "checks")
		if line := r.mustExist(filepath.Join(r.state, "landing-train.md")); !strings.Contains(line, "| checks golden: testdata/grammars/golang/hello.txt | ") {
			t.Fatalf("no READY line with the golden paths was appended:\n%s", line)
		}
	})

	t.Run("the READY line marks a list of golden paths that it cuts", func(t *testing.T) {
		r := newGoldenRepo(t)
		r.branch("fix/many")
		add := func(name string) { r.writeFile("testdata/grammars/golang/"+name+".txt", name+"\n") }
		for _, n := range []string{"a", "b", "c"} {
			add(n)
		}
		r.commit("Add three golden inputs")
		r.push("fix/many")
		record := func() {
			r.writeRecord("HEAD", "tip="+r.rev("HEAD")+" base="+r.rev("origin/main")+" levels=code \n")
		}
		const three = "golden: testdata/grammars/golang/a.txt testdata/grammars/golang/b.txt testdata/grammars/golang/c.txt"
		record()
		if out := r.readyOK("Refs #1", "checks"); !strings.Contains(out, three+" | ") {
			t.Errorf("three golden paths:\n%s", out)
		}
		add("d")
		r.commit("Add a fourth golden input")
		r.push("fix/many")
		record()
		if out := r.readyOK("Refs #1", "checks"); !strings.Contains(out, three+" … | ") {
			t.Errorf("four golden paths:\n%s", out)
		}
	})

	t.Run("a gate with -b HEAD code writes a record that ready refuses", func(t *testing.T) {
		r := newGoldenRepo(t)
		r.branch("fix/bypass")
		r.writeFile("testdata/grammars/golang/hello.txt", "a golden input\n")
		r.commit("Change a golden input")
		r.push("fix/bypass")
		if out, err := r.runGate(nil, "-b", "HEAD", "code"); err != nil {
			t.Fatalf("run-gate.sh -b HEAD code: %v\n%s", err, out)
		}
		r.mustExist(r.recordPath("HEAD"))
		r.readyRefused("Refs #1", "checks")
	})

	t.Run("a code gate from main writes a record that ready accepts", func(t *testing.T) {
		r := newGoldenRepo(t)
		r.branch("fix/golden-e2e")
		r.writeFile("testdata/grammars/golang/hello.txt", "a golden input\n")
		r.commit("Change a golden input")
		r.push("fix/golden-e2e")
		tip := r.rev("HEAD")
		main := r.rev("origin/main")
		if out, err := r.runGate(nil, "code"); err != nil {
			t.Fatalf("run-gate.sh code: %v\n%s", err, out)
		}
		got := r.mustExist(r.recordPath("HEAD"))
		if want := "tip=" + tip + " base=" + main + " branch=fix/golden-e2e levels=code \n"; got != want {
			t.Fatalf("record = %q, want %q", got, want)
		}
		r.readyOK("Refs #1", "checks")
	})

	t.Run("after main moves past the branch the gate runs from and records the merge base", func(t *testing.T) {
		r := newGoldenRepo(t)
		fork := r.rev("origin/main")
		r.branch("fix/golden-behind")
		r.writeFile("testdata/grammars/golang/hello.txt", "a golden input\n")
		r.commit("Change a golden input")
		r.push("fix/golden-behind")
		tip := r.rev("HEAD")
		r.git("checkout", "-q", "main")
		r.writeFile("docs/development.md", "text\n")
		r.commit("Move main past the branch")
		r.push("main")
		r.git("fetch", "-q", "origin")
		r.git("checkout", "-q", "fix/golden-behind")
		if r.rev("origin/main") == fork {
			t.Fatal("main did not move")
		}
		log := filepath.Join(t.TempDir(), "base")
		if out, err := r.runGate([]string{"GATE_BASE_LOG=" + log}, "code"); err != nil {
			t.Fatalf("run-gate.sh code: %v\n%s", err, out)
		}
		if got := strings.TrimSpace(r.mustExist(log)); got != fork {
			t.Errorf("the gate ran from base %s, want the merge base %s", got, fork)
		}
		if got, want := r.mustExist(r.recordPath("HEAD")), "tip="+tip+" base="+fork+" branch=fix/golden-behind levels=code \n"; got != want {
			t.Fatalf("record = %q, want %q", got, want)
		}
		r.readyOK("Refs #1", "checks")
	})

	t.Run("a lane cannot run the levels of a train", func(t *testing.T) {
		r := newGoldenRepo(t)
		r.branch("fix/heavy")
		r.writeFile("testdata/grammars/golang/hello.txt", "a golden input\n")
		r.commit("Change a golden input")
		r.push("fix/heavy")
		for _, level := range []string{"engine", "full", "all"} {
			out, err := r.runGate(nil, level)
			if err == nil || !strings.Contains(out, "runs only in a landing train") {
				t.Errorf("run-gate.sh %s outside a train: %v\n%s", level, err, out)
			}
			r.mustNotExist(r.recordPath("HEAD"))
		}
		// train.sh names the train in SXIR_TRAIN.
		if out, err := r.runGate([]string{"SXIR_TRAIN=t"}, "full"); err != nil {
			t.Fatalf("run-gate.sh full in a train: %v\n%s", err, out)
		}
		r.mustExist(r.recordPath("HEAD"))
	})

	t.Run("a failed or memory-stopped gate writes no record", func(t *testing.T) {
		r := newGoldenRepo(t)
		r.branch("fix/failing")
		r.writeFile("testdata/grammars/golang/hello.txt", "a golden input\n")
		r.commit("Change a golden input")
		r.push("fix/failing")
		for _, c := range []struct {
			rc   string
			code int
		}{{"1", 1}, {"76", 76}} {
			out, err := r.runGate([]string{"GATE_RC=" + c.rc}, "docs")
			var ee *exec.ExitError
			if !errors.As(err, &ee) || ee.ExitCode() != c.code {
				t.Fatalf("GATE_RC=%s: run-gate.sh exit %v, want %d\n%s", c.rc, err, c.code, out)
			}
			r.mustNotExist(r.recordPath("HEAD"))
		}
	})

	t.Run("a change outside the golden paths needs a record too", func(t *testing.T) {
		r := newGoldenRepo(t)
		r.branch("fix/docs")
		r.writeFile("docs/development.md", "text\n")
		r.commit("Add a document")
		r.push("fix/docs")
		r.readyRefused("Refs #1", "checks")
		// A change of documentation paths only is covered by a docs gate.
		r.gatePass("docs")
		if out := r.readyOK("Refs #1", "checks"); !strings.Contains(out, " | none | basis: gate docs\n") {
			t.Errorf("the READY line does not record its basis:\n%s", out)
		}
		// Code beside the documentation needs code.
		r.writeFile("src/x.go", "package x\n")
		r.commit("Add a source")
		r.push("fix/docs")
		r.gatePass("docs")
		r.readyRefused("Refs #1", "checks")
		r.gatePass("code")
		r.readyOK("Refs #1", "checks")
	})

	t.Run("a rename out of a golden path is refused", func(t *testing.T) {
		r := newGoldenRepo(t)
		r.branch("fix/rename")
		if err := os.MkdirAll(filepath.Join(r.work, "moved"), 0o755); err != nil {
			t.Fatal(err)
		}
		r.git("mv", "testdata/grammars/golang/hello.txt", "moved/hello.txt")
		r.commit("Move a golden input out of the corpus")
		r.push("fix/rename")
		r.readyRefused("Refs #1", "checks")
	})

	t.Run("a stacked branch cannot hide its parent's golden change", func(t *testing.T) {
		r := newGoldenRepo(t)
		r.branch("fix/parent")
		r.writeFile("testdata/grammars/golang/hello.txt", "a golden input\n")
		r.commit("Change a golden input")
		r.push("fix/parent")
		r.branch("fix/child", "fix/parent")
		r.writeFile("docs/development.md", "text\n")
		r.commit("Add a document")
		r.push("fix/child")
		r.readyRefused("--base", "fix/parent", "Refs #1", "checks")
	})

	t.Run("a record holds for its commit under any branch name, and for no other commit", func(t *testing.T) {
		r := newGoldenRepo(t)
		r.branch("fix/golden")
		r.writeFile("testdata/grammars/golang/hello.txt", "a golden input\n")
		r.commit("Change a golden input")
		r.push("fix/golden")
		if out, err := r.runGate(nil, "code"); err != nil {
			t.Fatalf("run-gate.sh code: %v\n%s", err, out)
		}
		r.branch("fix/golden-r2")
		r.push("fix/golden-r2")
		r.readyOK("Refs #1", "checks")
		r.writeFile("docs/development.md", "text\n")
		r.commit("Add a document")
		r.push("fix/golden-r2")
		r.readyRefused("Refs #1", "checks")
	})

	t.Run("a later run on the commit that fails, under another name, removes the record", func(t *testing.T) {
		r := newGoldenRepo(t)
		r.branch("fix/golden")
		r.writeFile("testdata/grammars/golang/hello.txt", "a golden input\n")
		r.commit("Change a golden input")
		r.push("fix/golden")
		if out, err := r.runGate(nil, "code"); err != nil {
			t.Fatalf("run-gate.sh code: %v\n%s", err, out)
		}
		r.branch("fix/golden-r2")
		r.push("fix/golden-r2")
		if out, err := r.runGate([]string{"GATE_RC=1"}, "code"); err == nil {
			t.Fatalf("the failing gate passed:\n%s", out)
		}
		r.mustNotExist(r.recordPath("HEAD"))
		r.readyRefused("Refs #1", "checks")
	})
}

// TestReadyWithdraw checks ready.sh --withdraw: it appends a WITHDRAWN line for a READY line that is in the queue
// file and not withdrawn, and otherwise refuses and leaves the file as it is.
func TestReadyWithdraw(t *testing.T) {
	r := newGoldenRepo(t)
	r.branch("fix/docs")
	r.writeFile("docs/development.md", "text\n")
	r.commit("Add a document")
	r.push("fix/docs")
	r.gatePass("docs")
	train := filepath.Join(r.state, "landing-train.md")
	r.readyOK("Refs #1", "checks")
	short := r.git("rev-parse", "--short=9", "HEAD")
	full := r.rev("HEAD")
	queued := r.mustExist(train)
	for _, args := range [][]string{
		{"fix/other", short, "reason"},
		{"fix/docs", "0000000", "reason"},
		{"fix/docs", short[:6], "reason"},
		{"fix/docs", short, ""},
		{"fix/docs", short, "two\nlines"},
		{"fix/docs", short},
	} {
		r.readyRefused(append([]string{"--withdraw"}, args...)...)
	}
	if got := r.mustExist(train); got != queued {
		t.Fatalf("a refused withdrawal changed the queue file:\n%s", got)
	}
	r.readyOK("--withdraw", "fix/docs", full, `replaced; see \n of the review`)
	got := r.mustExist(train)
	if !strings.HasPrefix(got, queued+"WITHDRAWN fix/docs "+short+" ") || !strings.HasSuffix(got, ` | replaced; see \n of the review`+"\n") {
		t.Fatalf("the queue file does not end with the WITHDRAWN line:\n%s", got)
	}
	if out := r.readyRefused("--withdraw", "fix/docs", short, "again"); !strings.Contains(out, "withdrawn already") {
		t.Errorf("the second withdrawal:\n%s", out)
	}
	// Submitted again, it can be withdrawn again.
	r.readyOK("Refs #1", "checks")
	r.readyOK("--withdraw", "fix/docs", short[:7], "again")
}

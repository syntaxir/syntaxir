package archtest

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// carryRepo is a scratch repository for hack/gate-carry.py: package a, whose row lists itself and b, package c, which no
// row lists, and package w, whose row has a pattern.
type carryRepo struct {
	t             *testing.T
	w, passes, py string
	env           []string
	base          string
	plan          [][5]string // name, reason to leave out, environment, packages, command
	dirtyAtStart  bool
	levels        string
}

const carryModule = "syntaxir.dev/sxir/"

func newCarryRepo(t *testing.T, py string) *carryRepo {
	t.Helper()
	needTools(t)
	if _, err := runIn(t, t.TempDir(), inheritedEnv(), "python3", "--version"); err != nil {
		t.Skip("python3 is not installed")
	}
	tmp := t.TempDir()
	bin := filepath.Join(tmp, "bin")
	r := &carryRepo{t: t, w: filepath.Join(tmp, "w"), passes: filepath.Join(tmp, "passes"), py: py, levels: "engine"}
	// Stubs of go, node and tsc answer with the versions in variables that are no part of the comparison by name.
	write(t, filepath.Join(bin, "go"), "#!/bin/sh\ncase \"$*\" in *-changed*) [ -z \"$STUB_NOSETTINGS\" ] || exit 1 ;; esac\necho \"go${STUB_GO:-1.27.1} $*\"\n", 0o755)
	write(t, filepath.Join(bin, "node"), "#!/bin/sh\n[ \"$STUB_NODE\" != none ] || exit 1\necho \"${STUB_NODE:-24.0.0}\"\n", 0o755)
	write(t, filepath.Join(bin, "tsc"), "#!/bin/sh\n[ \"$STUB_TSC\" != none ] || exit 1\necho \"Version ${STUB_TSC:-7.0.2}\"\n", 0o755)
	r.env = slices.DeleteFunc(scriptEnv(t, filepath.Join(tmp, "state")), func(kv string) bool { return strings.HasPrefix(kv, "GATE_") })
	for i, kv := range r.env {
		if strings.HasPrefix(kv, "PATH=") {
			r.env[i] = "PATH=" + bin + string(os.PathListSeparator) + strings.TrimPrefix(kv, "PATH=")
		}
	}
	for f, src := range map[string]string{
		"hack/gate-inputs.txt": "# a comment\na a b\nw w *.txt\n", "go.mod": "module syntaxir.dev/sxir\n", "README.md": "x\n", "testdata/g/g.txt": "x\n",
		"a/a.go": "package a\n", "a/a_test.go": "package a\n", "a/testdata/x.golden": "x\n",
		"b/b.go": "package b\n", "b/b_test.go": "package b\n", "b/testdata/x.golden": "x\n",
		"c/c.go": "package c\n", "c/c_test.go": "package c\n", "c/d_test.go": "package c\n", "c/e_test.go": "package c\n", "c/testdata/x.golden": "x\n", "c/testdata/x.txt": "x\n",
		"e/e.go": "package e\n//go:embed testdata/*.html\nvar s string\n", "e/testdata/x.html": "x\n", "e/testdata/y.golden": "y\n",
		"g/g.go": "package g\nvar (\n\t//go:embed testdata/x.html\n\ts string\n)\n", "g/testdata/x.html": "x\n",
		"h/h.go": "package h\n//go:embed testdata/[^y].html\nvar s string\n", "h/testdata/x.html": "x\n",
		"m/go.mod": "module m\n", "m/m.go": "package m\n", "m/m_test.go": "package m\n", "w/w.go": "package w\n",
		"p/q/q.go": "package q\n", "p/q/q_test.go": "package q\n", "p/_x/x_test.go": "package x\n", "n/testdata/x.golden": "x\n",
	} {
		write(t, filepath.Join(r.w, filepath.FromSlash(f)), src, 0o644)
	}
	mustRun(t, r.w, r.env, "git", "init", "-q", "-b", "main")
	r.commit("Seed")
	r.base = r.head()
	r.plan = [][5]string{
		{"fmt", "", "", "", "gofmt"},
		{"long.a", "", "SXIR_MEM_PROCS=1", carryModule + "a", "go test a"},
		{"long.w", "", "", carryModule + "w", "go test w"},
		{"long.c", "", "", carryModule + "c", "go test c"},
		{"long.archtest", "", "", carryModule + "internal/testing/archtest", "go test archtest"},
		{"site", "no change", "", "", ""},
	}
	return r
}

func (r *carryRepo) head() string {
	return strings.TrimSpace(mustRun(r.t, r.w, r.env, "git", "rev-parse", "HEAD"))
}

func (r *carryRepo) commit(msg string) {
	r.t.Helper()
	mustRun(r.t, r.w, r.env, "git", "add", ".")
	mustRun(r.t, r.w, r.env, "git", "commit", "-q", "--allow-empty", "-m", msg)
}

// change commits files, a nil content removing one.
func (r *carryRepo) change(files ...string) {
	r.t.Helper()
	for _, f := range files {
		p := filepath.Join(r.w, filepath.FromSlash(f))
		old, _ := os.ReadFile(p)
		write(r.t, p, string(old)+"// changed\n", 0o644)
	}
	r.commit("Change")
}

func (r *carryRepo) run(args ...string) (string, error) {
	return runIn(r.t, r.w, r.env, "python3", append([]string{"-I", r.py}, args...)...)
}

// start opens a run on HEAD and returns its directory and the carried steps with the runs that they come from.
func (r *carryRepo) start() (string, map[string]string) {
	r.t.Helper()
	var b strings.Builder
	for _, s := range r.plan {
		for _, f := range s {
			b.WriteString(f + "\x00")
		}
	}
	plan := filepath.Join(filepath.Dir(r.w), "plan")
	write(r.t, plan, b.String(), 0o644)
	out, err := r.run("start", "--passes", r.passes, "--plan", plan, "--name", "t", "--base", r.base, "--levels", r.levels)
	if err != nil {
		r.t.Fatalf("start: %v\n%s", err, out)
	}
	dir, carried := "", map[string]string{}
	for line := range strings.Lines(out) {
		line = strings.TrimSuffix(line, "\n")
		if f := strings.Split(line, "\t"); len(f) == 3 {
			carried[f[0]] = f[1]
		} else if strings.HasPrefix(line, r.passes) || strings.Contains(line, "/passes/") && !strings.HasPrefix(line, "gate") {
			dir = line
		}
	}
	if dir == "" {
		r.t.Fatalf("start printed no run:\n%s", out)
	}
	return dir, carried
}

func (r *carryRepo) record(dir, step string, exit int) {
	r.t.Helper()
	if out, err := r.run("record", "--run", dir, "--step", step, "--exit", fmt.Sprint(exit), "--seconds", "1"); err != nil {
		r.t.Fatalf("record: %v\n%s", err, out)
	}
}

// begin marks the start of a step, as the gate does before it runs the step.
func (r *carryRepo) begin(dir, step string) {
	r.t.Helper()
	if out, err := r.run("begin", "--run", dir, "--step", step); err != nil {
		r.t.Fatalf("begin: %v\n%s", err, out)
	}
}

// carryMutants makes TestGateCarryConditions take each condition out of the script too (the long tier).
var carryMutants = false

// TestGateCarryConditions checks each condition of hack/gate-carry.py under which the pass of the step long.a on one
// commit holds for another. In every case the step passes on one commit, one thing changes, and the step must run again
// although everything else is as in the cases that carry. Each case that must run names the part of the script that
// makes it so: with that part taken out, the same case must carry (in the long tier), so that no condition can go
// without a test failing.
func TestGateCarryConditions(t *testing.T) {
	src, err := os.ReadFile(filepath.Join(moduleRoot, "hack", "gate-carry.py"))
	if err != nil {
		t.Fatal(err)
	}
	type mutant struct{ old, new string }
	setenv := func(kv string) func(*carryRepo, string) {
		return func(r *carryRepo, _ string) { r.env = append(r.env, kv) }
	}
	change := func(files ...string) func(*carryRepo, string) {
		return func(r *carryRepo, _ string) { r.change(files...) }
	}
	planned := func(field int, v string) func(*carryRepo, string) {
		return func(r *carryRepo, _ string) { r.plan[1][field] = v }
	}
	undecided := mutant{"if d is None:\n                self.all", "if d is None:\n                continue\n                self.all"}
	step := mutant{`for k in ("command", "packages", "env")`, "for k in ()"}
	env := mutant{"        verdict, d = compare_environments(run[\"environment\"], self.env)\n", "        verdict, d = SAME, None\n"}
	before := func(kv ...string) func(*carryRepo) {
		return func(r *carryRepo) { r.env = append(r.env, kv...) }
	}
	// A second run in which the step fails with the same inputs, whose record is then damaged.
	failed := func(damage func(dir string)) func(*carryRepo, string) {
		return func(r *carryRepo, _ string) {
			r.change("c/c_test.go")
			dir, _ := r.start()
			r.record(dir, "fmt", 0)
			r.record(dir, "long.a", 1)
			damage(dir)
		}
	}
	cut := func(file, text string) func(string) {
		return func(dir string) { write(t, filepath.Join(dir, file), text, 0o600) }
	}
	// The version of a tool is not known in the run.
	unknown := func(tool string) func(string) {
		return func(dir string) {
			p := filepath.Join(dir, "run.json")
			b, err := os.ReadFile(p)
			if err != nil {
				t.Error(err)
			}
			now := regexp.MustCompile(`"`+tool+`": "[^"]*"`).ReplaceAll(b, []byte(`"`+tool+`": null`))
			if string(now) == string(b) {
				t.Errorf("run.json names no %s:\n%s", tool, b)
			}
			write(t, p, string(now), 0o600)
		}
	}
	remove := func(t *testing.T, file string) {
		if err := os.Remove(file); err != nil {
			t.Error(err)
		}
	}
	damaged := mutant{`if self.verdict(name, run)[0] != DIFFERENT:`, "if False:"}
	undecidable := mutant{"elif verdict != DIFFERENT:", "elif verdict == SAME:"}
	unfinished := mutant{`elif name in run["begun"]:`, "elif False:"}
	known := mutant{"    if unknown:\n", "    if False:\n"}
	anywhere := mutant{"    if a.exit == 0:  #", "    if True:  #"}
	for _, c := range []struct {
		name   string
		before func(*carryRepo)               // before the first run
		after  func(r *carryRepo, run string) // between the two
		mutant *mutant                        // nil: the step is carried
	}{
		{"the same commit", nil, nil, nil},
		{"a test file of another package", nil, change("c/c_test.go"), nil},
		{"test data of another package", nil, change("c/testdata/x.golden"), nil},
		{"a new test file", nil, change("c/new_test.go"), nil},
		{"a test file that did not differ from the base", nil, change("c/e_test.go"), nil},
		{"a removed test file", nil, func(r *carryRepo, _ string) {
			mustRun(t, r.w, r.env, "git", "rm", "-q", "c/d_test.go")
			r.commit("Remove")
		}, nil},
		{"a test file of a package below a listed directory", nil, change("p/q/q_test.go"), nil},
		{"variables that only schedule", nil, func(r *carryRepo, _ string) {
			r.env = append(r.env, "SXIR_TRAIN=u", "SXIR_CPU_BUDGET=3", "SXIR_MEM_RESERVE_GB=9", "GATE_STEP_TAG=u", "GATE_REST_PROCS=1", "GOMAXPROCS=2")
		}, nil},
		{"the name of the gate", nil, func(r *carryRepo, _ string) {
			for _, v := range gateNameVariables(t) {
				r.env = append(r.env, v+"=u")
			}
		}, nil},
		{"the poll of the queue", nil, setenv("SXIR_QUEUE_POLL=7"), nil},

		// 1. The same run.
		{"another base", nil, func(r *carryRepo, _ string) {
			r.base = strings.TrimSpace(mustRun(t, r.w, r.env, "git", "commit-tree", "-m", "Other", "main~1^{tree}"))
		}, &mutant{`if run["base"] != self.base:`, "if False:"}},
		{"another command", nil, planned(4, "go test -race a"), &step},
		{"other packages", nil, planned(3, carryModule+"a "+carryModule+"w"), &step},
		{"another step environment", nil, planned(2, "SXIR_MEM_PROCS=2"), &step},
		{"another step", nil, planned(0, "default.a"), &mutant{"", ""}},

		// 2. The same environment.
		{"another Go", nil, setenv("STUB_GO=1.28"), &env},
		{"another Node", nil, setenv("STUB_NODE=25.0.0"), &env},
		{"another system", nil, func(r *carryRepo, run string) {
			p := filepath.Join(run, "run.json")
			b, _ := os.ReadFile(p)
			write(t, p, strings.Replace(string(b), `"system": "`, `"system": "Other `, 1), 0o600)
		}, &env},
		{"an SXIR_ variable", nil, setenv("SXIR_TEST_ORDINARY=1"), &env},
		{"another variable of the queue", nil, setenv("SXIR_QUEUE_OTHER=1"), &env},
		{"a GATE_ variable", nil, setenv("GATE_SHARDS=3"), &env},
		{"a Go variable", nil, setenv("GOEXPERIMENT=x"), &env},
		{"a cgo variable", nil, setenv("CGO_ENABLED=0"), &env},
		{"a SKIP_ variable", nil, setenv("SKIP_NODE=1"), &env},
		{"another tsc", nil, setenv("STUB_TSC=7.1.0"), &env},
		{"no settings of Go", before("STUB_NOSETTINGS=1"), nil, &known},
		{"no Node", before("STUB_NODE=none"), nil, &known},
		{"no tsc", before("STUB_TSC=none"), nil, &known},
		{"no Node whose tests are skipped", before("STUB_NODE=none", "STUB_TSC=none", "SKIP_NODE=1"), nil, nil},
		{"a tree that is not clean", nil, func(r *carryRepo, _ string) { write(t, filepath.Join(r.w, "c", "untracked"), "x\n", 0o644) },
			&mutant{"        elif not clean:\n", "        elif False:\n"}},
		{"a tree that was not clean", func(r *carryRepo) { r.dirtyAtStart = true }, nil, &mutant{`if not run["clean"]:`, "if False:"}},

		// 3. Only decidable changes.
		{"a product file", nil, change("c/c.go"), &undecided},
		{"a script", nil, change("hack/x.sh"), &undecided},
		{"go.mod", nil, change("go.mod"), &undecided},
		{"a document", nil, change("README.md"), &undecided},
		{"test data at the root", nil, change("testdata/g/g.txt"), &undecided},
		{"a test file of another module", nil, change("m/m_test.go"), &mutant{"            return None  # another module", "            pass"}},
		{"a test file in a directory that go ignores", nil, change("p/_x/x_test.go"), &mutant{`if any(p.startswith((".", "_")) for p in parts):`, "if False:"}},
		{"test data of no package", nil, change("n/testdata/x.golden"), &mutant{`    if not any(n.endswith(".go")`, `    if False and not any(n.endswith(".go")`}},
		// Two conditions refuse it: the kind of the changed path, and the link in the tree, which the next case has alone.
		{"a symbolic link", nil, func(r *carryRepo, _ string) {
			if err := os.Symlink("c_test.go", filepath.Join(r.w, "c", "l_test.go")); err != nil {
				t.Fatal(err)
			}
			r.commit("Link")
		}, &mutant{"", ""}},
		{"a symbolic link in both trees", func(r *carryRepo) {
			if err := os.Symlink("../../c/testdata/x.golden", filepath.Join(r.w, "a", "testdata", "l")); err != nil {
				t.Fatal(err)
			}
			r.commit("Link")
		}, change("c/testdata/x.golden"), &mutant{"                if entry.startswith(\"120000 \"):\n                    self.all", "                if False:\n                    self.all"}},
		{"a submodule", nil, func(r *carryRepo, _ string) {
			if err := os.Mkdir(filepath.Join(r.w, "c", "s_test.go"), 0o755); err != nil {
				t.Fatal(err)
			}
			mustRun(t, r.w, r.env, "git", "update-index", "--add", "--cacheinfo", "160000,"+r.base+",c/s_test.go")
			mustRun(t, r.w, r.env, "git", "commit", "-q", "-m", "Submodule")
		}, &mutant{` if set(modes) <= {"000000", "100644", "100755"} else None`, ""}},

		// 4. No input of the step.
		{"its own test file", nil, change("a/a_test.go"), &mutant{"if d in row or any(", "if any("}},
		{"its own test data", nil, change("a/testdata/x.golden"), &mutant{"if d in row or any(", "if any("}},
		{"a test file of a listed package", nil, change("b/b_test.go"), &mutant{"if d in row or any(", "if any("}},
		{"test data of a listed package", nil, change("b/testdata/x.golden"), &mutant{"if d in row or any(", "if any("}},
		{"an embedded file", nil, change("e/testdata/x.html"), &mutant{"if covers(pattern, path):", "if False:"}},
		{"an embedded file of an indented directive", nil, change("g/testdata/x.html"), &mutant{"^[[:space:]]*//go:embed", "^//go:embed"}},
		{"an embedded file of a class", nil, change("h/testdata/x.html"), &mutant{"    if odd is not None:\n", "    if False:\n"}},
		{"a directory that first differs from the base", nil, change("p/q/q_test.go", "c/c_test.go"), nil},
		{"a change that takes back one of the base", func(r *carryRepo) { r.change("c/c_test.go") }, func(r *carryRepo, _ string) {
			write(t, filepath.Join(r.w, "c", "c_test.go"), "package c\n", 0o644)
			r.commit("Take back")
		}, nil},

		// 5. A pass is a record of a step that ran, and the newest one counts.
		{"a failure", func(r *carryRepo) {}, func(r *carryRepo, run string) { r.record(run, "long.a", 1) },
			&mutant{`"passed" if r["exit"] == 0 else "failed"`, `"passed"`}},
		{"a newer failure with the same inputs", nil, func(r *carryRepo, _ string) {
			r.change("c/c_test.go")
			dir, _ := r.start()
			r.record(dir, "long.a", 1)
		}, &mutant{`                return None, "it %s with`, `                continue; return None, "it %s with`}},

		{"a newer failure whose record is cut short", nil, failed(cut("step-long.a.json", "{")), &damaged},
		{"a newer failure whose record cannot be opened", nil, failed(func(dir string) {
			// A directory in its place, since the superuser opens a file of any mode.
			remove(t, filepath.Join(dir, "step-long.a.json"))
			if err := os.Mkdir(filepath.Join(dir, "step-long.a.json"), 0o700); err != nil {
				t.Error(err)
			}
		}), &damaged},
		{"a newer failure beside an empty record", nil, failed(cut("step-fmt.json", "")), &damaged},
		{"a newer failure in a run with an empty run.json", nil, failed(cut("run.json", "")), &damaged},
		{"a newer failure in a run without run.json", nil, failed(func(dir string) { remove(t, filepath.Join(dir, "run.json")) }), &damaged},
		{"a newer failure whose record was not renamed", nil, failed(func(dir string) {
			if err := os.Rename(filepath.Join(dir, "step-long.a.json"), filepath.Join(dir, "tmpabc")); err != nil {
				t.Error(err)
			}
		}), &damaged},
		{"a damaged run with another base", func(r *carryRepo) {
			base := r.base
			r.base = r.head()
			dir, _ := r.start()
			cut("step-long.a.json", "{")(dir)
			r.base = base
		}, nil, nil},
		{"a newer run without a record", nil, func(r *carryRepo, _ string) { r.start() }, nil},
		{"a file of the Finder beside the record", nil, func(r *carryRepo, run string) { write(t, filepath.Join(run, ".DS_Store"), "x", 0o600) }, nil},
		{"a newer failure on a commit that is gone", nil, func(r *carryRepo, _ string) {
			r.change("c/c_test.go")
			dir, _ := r.start()
			r.record(dir, "long.a", 1)
			mustRun(t, r.w, r.env, "git", "reset", "-q", "--hard", "HEAD~1")
			r.change("c/testdata/x.golden")
			mustRun(t, r.w, r.env, "git", "reflog", "expire", "--expire=now", "--all")
			mustRun(t, r.w, r.env, "git", "gc", "-q", "--prune=now")
		}, &undecidable},
		{"a newer failure with an unknown Node", nil, failed(unknown("node")), &undecidable},
		{"a newer failure with an unknown tsc", nil, failed(unknown("tsc")), &undecidable},
		{"a newer failure with unknown settings of Go", nil, failed(unknown("go settings")), &undecidable},
		{"a newer failure beside a product change that was taken back", nil, func(r *carryRepo, _ string) {
			r.change("c/c.go")
			dir, _ := r.start()
			r.record(dir, "long.a", 1)
			mustRun(t, r.w, r.env, "git", "revert", "--no-edit", "HEAD")
		}, &undecidable},
		{"a newer failure with another command", nil, func(r *carryRepo, _ string) {
			r.plan[1][4] = "go test -race a"
			dir, _ := r.start()
			r.record(dir, "long.a", 1)
			r.plan[1][4] = "go test a"
		}, nil},
		{"a newer start without a result", nil, func(r *carryRepo, _ string) {
			r.change("c/c_test.go")
			dir, _ := r.start()
			r.begin(dir, "long.a")
		}, &unfinished},
		{"a newer start with another command", nil, func(r *carryRepo, _ string) {
			r.plan[1][4] = "go test -race a"
			dir, _ := r.start()
			r.begin(dir, "long.a")
			r.plan[1][4] = "go test a"
		}, nil},
		{"an older start without a result", func(r *carryRepo) {
			dir, _ := r.start()
			r.begin(dir, "long.a")
		}, nil, nil},
		{"a newer failure in a tree that changed", nil, func(r *carryRepo, _ string) {
			r.change("c/c_test.go")
			dir, _ := r.start()
			write(t, filepath.Join(r.w, "c", "untracked"), "x\n", 0o644)
			r.run("record", "--run", dir, "--step", "long.a", "--exit", "1", "--seconds", "1")
			os.Remove(filepath.Join(r.w, "c", "untracked"))
		}, &anywhere},
		{"a newer failure on a HEAD that moved", nil, func(r *carryRepo, _ string) {
			r.change("c/c_test.go")
			dir, _ := r.start()
			r.change("c/c_test.go")
			r.run("record", "--run", dir, "--step", "long.a", "--exit", "1", "--seconds", "1")
		}, &anywhere},

		{"the level all", nil, func(r *carryRepo, _ string) { r.levels = "all" }, &mutant{`if "all" in levels:`, "if False:"}},
		{"a plan without the check of the table", nil, func(r *carryRepo, _ string) { r.plan[4][1] = "not affected" },
			&mutant{`elif not any(ARCHTEST in s["packages"] and not s["skipped"] for s in plan.values()):`, "elif False:"}},
	} {
		// The two cases of condition 4 about the base are decided by what the mutant runners see.
		if strings.Contains(c.name, "the base") && c.name != "another base" {
			c.mutant = &mutant{"if (d in under[0]) != (d in under[1]):", "if False:"}
		}
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			carries := func(script string) bool {
				r := newCarryRepo(t, filepath.Join(moduleRoot, "hack", "gate-carry.py"))
				abs, err := filepath.Abs(r.py)
				if err != nil {
					t.Fatal(err)
				}
				r.py = abs
				if script != "" {
					r.py = filepath.Join(t.TempDir(), "gate-carry.py")
					write(t, r.py, script, 0o644)
				}
				// A change of every directory, so that the later ones do not begin to differ from the base; the cases
				// about the base do without it.
				if !strings.Contains(c.name, "the base") {
					r.change("c/c_test.go", "c/testdata/x.txt", "p/q/q_test.go", "a/a_test.go", "b/b_test.go", "e/testdata/y.golden", "n/testdata/x.golden", "a/testdata/x.golden",
						"b/testdata/x.golden", "c/testdata/x.golden", "e/testdata/x.html", "g/testdata/x.html", "h/testdata/x.html", "m/m_test.go", "p/_x/x_test.go", "README.md", "go.mod", "testdata/g/g.txt", "hack/x.sh", "c/c.go",
						"c/d_test.go")
				}
				if c.before != nil {
					c.before(r)
				}
				if r.dirtyAtStart {
					write(t, filepath.Join(r.w, "c", "untracked"), "x\n", 0o644)
				}
				run, carried := r.start()
				if len(carried) != 0 {
					t.Fatalf("the first run carries %v", carried)
				}
				os.Remove(filepath.Join(r.w, "c", "untracked"))
				r.record(run, "long.a", 0)
				if c.after != nil {
					c.after(r, run)
				}
				_, carried = r.start()
				return carried["long.a"] == filepath.Base(run)
			}
			if got, want := carries(""), c.mutant == nil; got != want {
				t.Fatalf("the step is carried: %v, want %v", got, want)
			}
			if carryMutants && c.mutant != nil && c.mutant.old != "" {
				if n := strings.Count(string(src), c.mutant.old); n != 1 {
					t.Fatalf("hack/gate-carry.py has %q %d times, want once", c.mutant.old, n)
				}
				if !carries(strings.Replace(string(src), c.mutant.old, c.mutant.new, 1)) {
					t.Errorf("without %q the step is not carried either: the case does not test it", c.mutant.old)
				}
			}
		})
	}
}

// gateNameVariables returns the variables in which run-gate.sh and train.sh hand a gate its own name. They differ
// between two gates of the same commit, so while gate-carry.py compares one of them, no step is carried to a train of
// another name.
func gateNameVariables(t *testing.T) []string {
	t.Helper()
	var names []string
	for _, script := range []string{"run-gate.sh", "train.sh"} {
		b, err := os.ReadFile(scriptPath(t, script))
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range regexp.MustCompile(`\b((?:SXIR|GATE)_[A-Z_]+)="?[^"\s]*\$\{?(?:tag|name)\b`).FindAllStringSubmatch(string(b), -1) {
			names = append(names, m[1])
		}
	}
	slices.Sort(names)
	names = slices.Compact(names)
	for _, known := range []string{"GATE_STEP_TAG", "SXIR_QUEUE_GATE", "SXIR_TRAIN"} {
		if !slices.Contains(names, known) {
			t.Fatalf("the variables that name a gate: %q, without %s: the scan no longer finds how the scripts set them", names, known)
		}
	}
	return names
}

// TestGateCarryCheckTakesTheNewestRunOfATip checks hack/gate-carry.py check on a tip that was gated twice at the same
// levels, as when a gate is started again: it orders the two runs by the time each started (run.json's started, which the
// marks of the steps must not replace), and the newest decides: a newer failure refuses the landing, a newer pass beside
// an older failure lets it land. A stub of hack/gate.sh writes the plan that the check asks for.
func TestGateCarryCheckTakesTheNewestRunOfATip(t *testing.T) {
	for _, c := range []struct {
		name          string
		first, second int // the exit of long.a in the older and the newer run
		refused       bool
	}{
		{"a newer failure", 0, 1, true},
		{"a newer pass", 1, 0, false},
		{"two passes", 0, 0, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			py, err := filepath.Abs(filepath.Join(moduleRoot, "hack", "gate-carry.py"))
			if err != nil {
				t.Fatal(err)
			}
			r := newCarryRepo(t, py)
			var b strings.Builder
			for _, s := range r.plan {
				for _, f := range s {
					b.WriteString(f + "\x00")
				}
			}
			plan := filepath.Join(filepath.Dir(r.w), "check-plan")
			write(t, plan, b.String(), 0o644)
			write(t, filepath.Join(r.w, "hack", "gate.sh"),
				"while [ $# -gt 0 ]; do [ \"$1\" != --plan ] || cp '"+plan+"' \"$2\"; shift; done\n", 0o755)
			r.commit("Gate")
			var dirs []string
			for _, exit := range []int{c.first, c.second} {
				dir, _ := r.start()
				for _, s := range r.plan {
					if s[1] != "" {
						continue
					}
					r.begin(dir, s[0])
					e := 0
					if s[0] == "long.a" {
						e = exit
					}
					r.record(dir, s[0], e)
				}
				dirs = append(dirs, dir)
			}
			if dirs[0] == dirs[1] {
				t.Fatalf("both gates opened the run %s", dirs[0])
			}
			out, err := r.run("check", "--passes", r.passes, "--repo", r.w, "--tip", r.head(), "--base", r.base, "--levels", r.levels)
			if strings.Contains(out, "Traceback") || strings.Contains(out, "not supported between") {
				t.Fatalf("check fails on two runs of one tip:\n%s", out)
			}
			if c.refused {
				if want := "long.a failed in " + filepath.Base(dirs[1]); err == nil || !strings.Contains(out, want) {
					t.Errorf("check: %v, want refused with %q\n%s", err, want, out)
				}
			} else if err != nil {
				t.Errorf("check: %v, want the newer run to decide\n%s", err, out)
			}
		})
	}
}

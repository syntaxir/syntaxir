#!/usr/bin/env python3
"""Records which gate steps passed on which commit, and decides which of them a later gate need not run again.

hack/gate.sh --passes DIR and .agents/scripts/train.sh land run this; it is not meant to be called by hand.

    gate-carry.py start  --passes DIR --plan FILE --name NAME --base REV --levels "LEVEL..."
        Opens the record of a gate run on HEAD and prints its directory on the first line. Each line after it is
        "STEP<TAB>RUN<TAB>TIP": a step of the plan whose pass in the run RUN, on the commit TIP, holds for HEAD too.
    gate-carry.py begin  --run DIR --step STEP
        Marks that the run starts a step, before it does.
    gate-carry.py record --run DIR --step STEP --exit N --seconds N
        Records the exit status of a step that the run executed. A carried step is never recorded.
    gate-carry.py check  --passes DIR --repo DIR --tip REV --base REV --levels "LEVEL..."
        For the landing: computes the plan of the tip again, with the tip's own hack/gate.sh, and succeeds only when
        each step of it passed in the newest run on the tip or has a pass that holds for the tip. It decides that from
        git and the records of executed steps alone, never from what a gate reported as carried, and prints the
        carried steps as start does.

A pass of a step on the commit T1 holds for the commit T2 when all of these hold; otherwise the step runs:

  1. It is the same run: the same base commit, step name, command, packages and step environment, each taken from the
     plan that the commit's own scripts made. The base counts because the runners of mutants skip by it.
  2. The environment is the same: Go and its settings, Node, tsc, the system, and every variable whose name starts with
     SXIR_, GATE_, GO, CGO_ or SKIP_, except those that only schedule or name a run (SCHEDULING). Both trees were clean.
     A tool whose version is not known decides nothing, except Node and tsc when SKIP_NODE=1 leaves their tests out.
  3. Every path that differs between T1 and T2 is a _test.go file or a file of a package's own testdata directory. Any
     other path, a product file, a script, go.mod, a document or testdata/ at the root, makes every step run. So does a
     symbolic link anywhere in either tree, since a test that reads it reads the file that it points to.
  4. No such path is an input of the step. hack/gate-inputs.txt lists, for a package, the packages whose test files
     and test data its tests read; a package without a row is undecided, and its steps always run, and so do the steps
     that name no package. A path that a go:embed directive covers makes every step run. A path that changes whether
     something below one of its directories differs from the base does too: that is how a runner of mutants decides to
     skip (internal/testing/mutanttest).
  5. There are no chains: a record exists only for a step that ran, and T2 is compared with the commit it ran on.

The newest record with the same inputs decides, so that a failure voids an older pass, and so does a step that started and
has no result: it is still running, or its gate was killed before it could record a failure. A record counts as one with
other inputs only when they are known to differ: another base, command or environment, or a changed path that the table
lists for the step. Where that cannot be decided, because a commit is gone, a version is not known or a path outside the
table changed, a pass is not carried, and a failure or a start without a result makes the step run. A failure is recorded in
any state of the tree, a pass only on the clean commit.

A run that cannot be read in full may hold a failure: no step that it planned carries a pass, unless its inputs are known to
differ, no step at all when its plan cannot be read, and it does not stand for the gate of its tip in a landing. Such a run
counts until a person has read it and moved its directory out of DIR.

The level all carries nothing,
and nothing is carried in a gate that does not run the tests of internal/testing/archtest, which check the table.

The limit of the table: the check reads the paths that the source of the tests states, and a person has read the places
where it states none (internal/testing/archtest/testdata/gate_inputs_reviewed.txt). In a package that has a row, a test
that puts a path together at run time from parts that are no path by themselves, or that gets it from its environment or
from a program, is not seen: whoever adds one adds its inputs to the table by hand.
"""
import argparse, datetime, fnmatch, hashlib, json, os, platform, re, subprocess, sys, tempfile, time

VERSION = 1
MODULE = "syntaxir.dev/sxir/"
TABLE = "hack/gate-inputs.txt"
ARCHTEST = MODULE + "internal/testing/archtest"
COMPARED = re.compile(r"(SXIR_|GATE_|GO|CGO_|SKIP_)")
# The variables that choose when and how fast a step runs, or name its run to the queue, not what it does. The queue's
# are listed by name: another SXIR_QUEUE_ variable counts until someone has judged it.
SCHEDULING = re.compile(
    r"(SXIR_(AGENT_STATE|TRAIN|MEM|MEM_.*|MEMGUARD_.*|CPU|CPU_.*|TIME_.*|LIGHT_.*|POWER_.*|GATE_RESERVE_GB"
    r"|QUEUE_(GATE|POLL)|IN_TESTSLOT|BENCHLOCK|WINDOW_OWNER)|GOMAXPROCS|GOMEMLIMIT"
    r"|GATE_(NICE|STEP_WRAP|STEP_TAG|PARALLEL|REST_PROCS))\Z")


class Unknown(Exception):
    """Something that the decision needs could not be computed: nothing is carried."""


def git(repo, *args, ok=(0,)):
    p = subprocess.run(["git", "-C", repo, *args], stdout=subprocess.PIPE, stderr=subprocess.PIPE)
    if p.returncode not in ok:
        raise Unknown("git %s: %s" % (args[0], p.stderr.decode(errors="replace").strip()))
    return p.stdout.decode(errors="surrogateescape")


def output(*cmd):
    try:
        p = subprocess.run(cmd, stdout=subprocess.PIPE, stderr=subprocess.DEVNULL)
    except OSError:
        return None
    return p.stdout.decode(errors="replace").strip() if p.returncode == 0 else None


def environment():
    """What condition 2 compares. Only the values of GATE_ and SXIR_ variables are kept: another may be a secret."""
    env = {}
    for k, v in sorted(os.environ.items()):
        if COMPARED.match(k):
            plain = k.startswith(("GATE_", "SXIR_"))
            env[k] = v if plain else "sha256:" + hashlib.sha256(v.encode(errors="surrogateescape")).hexdigest()
    settings = output("go", "env", "-changed", "-json")
    return {"go": output("go", "env", "GOVERSION"),
            "go settings": settings and hashlib.sha256(settings.encode()).hexdigest(),
            "node": output("node", "-p", "process.versions.node"),
            "tsc": output("tsc", "--version"),
            "system": " ".join((platform.system(), platform.release(), platform.machine())),
            "variables": env}


# The verdicts on the inputs of a step in an earlier run and in this one. A pass holds only when they are the same, and a
# failure is passed over only when they are known to differ.
SAME, DIFFERENT, UNDECIDED = "same", "different", "undecided"


def compare_environments(a, b):
    """The verdict of condition 2, and its reason."""
    skip = a["variables"].get("SKIP_NODE") == "sha256:" + hashlib.sha256(b"1").hexdigest()
    unknown = None
    for k in ("go", "go settings", "node", "tsc", "system"):
        if skip and k in ("node", "tsc") and a[k] == b[k]:
            continue
        if not a[k] or not b[k]:
            unknown = "the version of %s is not known" % k
        elif a[k] != b[k]:
            return DIFFERENT, k
    x, y = ({k: v for k, v in e["variables"].items() if not SCHEDULING.match(k)} for e in (a, b))
    for k in sorted(set(x) | set(y)):
        if x.get(k) != y.get(k):
            return DIFFERENT, k
    if unknown:
        return UNDECIDED, unknown
    return SAME, None


def read_plan(path):
    """The plan that gate.sh --plan writes: five NUL-terminated fields for each step."""
    with open(path, encoding="utf-8", errors="surrogateescape") as f:
        fields = f.read().split("\0")
    if fields.pop() != "" or len(fields) % 5:
        raise Unknown("the plan of the gate is not complete")
    steps = {}
    for i in range(0, len(fields), 5):
        name, skipped, env, packages, command = fields[i:i + 5]
        steps[name] = {"skipped": skipped, "env": env, "packages": packages.split(), "command": command}
    return steps


def write_json(path, value):
    fd, tmp = tempfile.mkstemp(dir=os.path.dirname(path))  # mode 0600
    with os.fdopen(fd, "w") as f:
        json.dump(value, f, indent=1, sort_keys=True)
        f.write("\n")
    os.rename(tmp, path)


def expect(ok, what):
    if not ok:
        raise ValueError(what)


def read_json(path):
    with open(path, encoding="utf-8") as f:
        value = json.load(f)
    expect(isinstance(value, dict), "%s holds no object" % os.path.basename(path))
    return value


def read_run(path):
    """The run.json of a run, with the fields that the decision reads; None for one of another version of this script."""
    run = read_json(path)
    expect(isinstance(run["version"], int), "run.json has no version")
    if run["version"] != VERSION:
        return None  # made by another hack/gate-carry.py, so on a commit that condition 3 does not compare with this one
    for k, kind in (("tip", str), ("base", str), ("levels", list), ("clean", bool), ("started", (int, float)), ("plan", dict), ("environment", dict)):
        expect(isinstance(run[k], kind), "run.json has no %s" % k)
    for step in run["plan"].values():
        expect(all(k in step for k in ("skipped", "env", "packages", "command")), "run.json has an incomplete plan")
    expect(all(k in run["environment"] for k in ("go", "go settings", "node", "tsc", "system")) and isinstance(run["environment"]["variables"], dict),
           "run.json has an incomplete environment")
    return run


def load_runs(passes):
    """Every run, with the records of the steps that it executed, and as damaged why it cannot be read in full, or None.

    start writes run.json before the first step and begin marks each step before it runs, each file appears whole, under
    its name, and nothing else is written there, except by the Finder of macOS. So a directory without run.json, a mark or a
    record is a run that was killed before its first step."""
    runs = []
    for name in sorted(os.listdir(passes)) if os.path.lexists(passes) else []:
        d = os.path.join(passes, name)
        if not os.path.isdir(d):
            continue
        run = {"plan": None}
        steps, begun, damaged = {}, {}, None
        try:
            files = sorted(f for f in os.listdir(d) if f != ".DS_Store")
            if not any(f == "run.json" or f.startswith(("started-", "step-")) for f in files):
                continue
            run = read_run(os.path.join(d, "run.json"))
            if run is None:
                continue
            for f in files:
                if f == "run.json":
                    continue
                kind, _, name_of = f.partition("-")
                expect(kind in ("started", "step") and f.endswith(".json"), "%s is no record" % f)
                r = read_json(os.path.join(d, f))
                expect(r["step"] == name_of[:-len(".json")], "%s is the record of another step" % f)
                if kind == "started":
                    expect(isinstance(r["started"], (int, float)), "%s is incomplete" % f)
                    begun[r["step"]] = r["started"]
                else:
                    expect(isinstance(r["exit"], int) and isinstance(r["finished"], (int, float)), "%s is incomplete" % f)
                    steps[r["step"]] = r
        except (OSError, ValueError, LookupError, TypeError) as e:
            damaged = "%s: %s" % (type(e).__name__, e)
        # The marks of the steps go under a key of their own: run.json's started is the time the run started, which
        # check orders the runs of a tip by.
        run.update(id=name, steps=steps, begun=begun, damaged=damaged)
        runs.append(run)
    return runs


def embedded(repo, rev):
    """The patterns of the go:embed directives of a commit, each from the root of the repository."""
    out = []
    found = git(repo, "grep", "-z", "-I", "--full-name", "--no-line-number", "--no-column", "--no-color", "-E",
                "^[[:space:]]*//go:embed[[:space:]]", rev, "--", "*.go", ok=(0, 1))
    for line in found.split("\n")[:-1]:
        name, _, text = line.partition("\0")
        d = os.path.dirname(name.split(":", 1)[1])
        for m in re.finditer(r'"((?:[^"\\]|\\.)*)"|`([^`]*)`|(\S+)', text.strip()[len("//go:embed"):]):
            pat = next(g for g in m.groups() if g is not None)
            pat = pat[4:] if pat.startswith("all:") else pat
            out.append(os.path.normpath(os.path.join(d, pat)))
    return out


def covers(pattern, path):
    """Whether a go:embed pattern may name a path or one of its directories.

    Go's classes and escapes are not Python's, so a pattern with one covers everything below the part before it."""
    want, have = pattern.split("/"), path.split("/")
    odd = next((i for i, w in enumerate(want) if "[" in w or "\\" in w), None)
    if odd is not None:
        want = want[:odd]
    return pattern == "." or len(want) <= len(have) and all(fnmatch.fnmatchcase(h, w) for w, h in zip(want, have))


def owner(repo, t1, t2, path):
    """The package directory that a changed path counts for (condition 3), or None when it is undecided."""
    parts = path.split("/")
    if any(p.startswith((".", "_")) for p in parts):
        return None
    if "testdata" in parts[:-1]:
        d = "/".join(parts[:parts.index("testdata")])
    elif path.endswith("_test.go"):
        d = "/".join(parts[:-1])
    else:
        return None
    if not d:
        return None
    above = ["/".join(parts[:i]) + "/go.mod" for i in range(1, len(parts))]
    for rev in (t1, t2):
        if git(repo, "ls-tree", "-z", "--name-only", rev, "--", *above):
            return None  # another module
    if not any(n.endswith(".go") for rev in (t1, t2) for n in git(repo, "ls-tree", "-z", "--name-only", rev, "--", d + "/").split("\0")):
        return None
    return d


class Comparison:
    """What differs between two commits, as conditions 3 and 4 ask it. all is the reason why no step can be decided."""

    def __init__(self, repo, base, t1, t2):
        self.owners, self.table, self.all = {}, {}, None
        for rev in (t1, t2):
            for entry in git(repo, "ls-tree", "-r", "-z", "--full-tree", rev).split("\0"):
                if entry.startswith("120000 "):
                    self.all = "%s is a symbolic link" % entry.split("\t", 1)[1]
                    return
        raw = git(repo, "diff", "--raw", "-z", "--no-renames", "--no-ext-diff", "--ignore-submodules=none", t1, t2).split("\0")
        for meta, path in zip(raw[0:-1:2], raw[1:-1:2]):
            modes = meta.lstrip(":").split()[:2]
            d = owner(repo, t1, t2, path) if set(modes) <= {"000000", "100644", "100755"} else None
            if d is None:
                self.all = "%s changed, which is no test file of a package" % path
                return
            self.owners[path] = d
        if not self.owners:
            # The same tree. The table still says which steps it can decide.
            self.table = self.read_table(repo, t2)
            return
        for pattern in embedded(repo, t1) + embedded(repo, t2):
            for path in self.owners:
                if covers(pattern, path):
                    self.all = "%s changed, which %s embeds" % (path, pattern)
                    return
        under = [self.directories(repo, base, t) for t in (t1, t2)]
        for path in self.owners:
            for d in self.above(path):
                if (d in under[0]) != (d in under[1]):
                    self.all = "%s changed, and %s differs from the base at only one of the commits" % (path, d)
                    return
        self.table = self.read_table(repo, t2)

    @staticmethod
    def above(path):
        """The directories above a path. A runner of mutants that names the file itself has its package in its row."""
        parts = path.split("/")
        return ["/".join(parts[:i]) for i in range(1, len(parts))]

    @classmethod
    def directories(cls, repo, base, tip):
        """Every directory with a path below it that differs from the base."""
        changed = git(repo, "diff", "--name-only", "-z", "--no-renames", "--no-ext-diff", base, tip).split("\0")[:-1]
        return {d for p in changed for d in cls.above(p)}

    @staticmethod
    def read_table(repo, rev):
        table = {}
        for line in git(repo, "show", rev + ":" + TABLE).splitlines():
            words = line.split("#", 1)[0].split()
            if words:
                table.setdefault(words[0], set()).update(words[1:])
        return table

    def verdict(self, packages):
        """Whether the inputs of the tests of the packages are the same, and why not."""
        if self.all:
            return UNDECIDED, self.all
        if not packages:
            return UNDECIDED, "its inputs are not known"
        for p in packages:
            p = p.removeprefix(MODULE)
            row = self.table.get(p, set())
            if p not in row:
                return UNDECIDED, "%s has no row for %s" % (TABLE, p)
            for path, d in self.owners.items():
                if d in row or any("*" in i and fnmatch.fnmatchcase(os.path.basename(path), i) for i in row):
                    return DIFFERENT, "%s changed, which the tests of %s read" % (path, p)
        return SAME, None


class Decider:
    """Decides, for a gate of the plan on the commit tip, which steps have a pass that holds for it."""

    def __init__(self, repo, runs, base, tip, levels, env, clean, plan):
        self.repo, self.runs, self.base, self.tip, self.env, self.plan = repo, runs, base, tip, env, plan
        self.compared = {}
        self.never = None
        if "all" in levels:
            self.never = "the level all carries nothing"
        elif not clean:
            self.never = "the tree is not clean"
        elif not any(ARCHTEST in s["packages"] and not s["skipped"] for s in plan.values()):
            self.never = "the plan does not check the table (internal/testing/archtest)"

    def verdict(self, name, run):
        """Whether the step had the same inputs in the run, and why not."""
        if run["plan"] is None:
            return UNDECIDED, "its plan cannot be read"
        step, old = self.plan[name], run["plan"].get(name)
        if run["base"] != self.base:
            return DIFFERENT, "another base"
        if old is None or any(old[k] != step[k] for k in ("command", "packages", "env")):
            return DIFFERENT, "another command"
        verdict, d = compare_environments(run["environment"], self.env)
        if verdict != SAME:
            return verdict, "another environment (%s)" % d
        if not run["clean"]:
            return UNDECIDED, "a tree that was not clean"
        if run["tip"] not in self.compared:
            try:
                self.compared[run["tip"]] = Comparison(self.repo, self.base, run["tip"], self.tip)
            except Unknown as e:
                c = Comparison.__new__(Comparison)
                c.all = str(e)
                self.compared[run["tip"]] = c
        return self.compared[run["tip"]].verdict(step["packages"])

    def decide(self, name):
        """(run, None) when the pass in run holds for the step, or (None, why it runs)."""
        if self.never:
            return None, self.never
        if ARCHTEST in self.plan[name]["packages"]:
            return None, "it checks the table"
        why, records = "no run of it is recorded", []
        for run in self.runs:
            if run["damaged"]:
                # When its records were made is not known, so it counts as the newest.
                if self.verdict(name, run)[0] != DIFFERENT:
                    return None, "the run %s is damaged and may hold a failure (%s)" % (run["id"], run["damaged"])
            elif name in run["steps"]:
                r = run["steps"][name]
                records.append((r["finished"], run, "passed" if r["exit"] == 0 else "failed"))
            elif name in run["begun"]:
                records.append((run["begun"][name], run, "started and has no result"))
        for i, (_, run, how) in enumerate(sorted(records, key=lambda r: r[0], reverse=True)):
            verdict, d = self.verdict(name, run)
            if how == "passed":
                if verdict == SAME:
                    return run, None
            elif verdict != DIFFERENT:
                return None, "it %s with %s in %s" % (how, "the same inputs" if verdict == SAME else "inputs that cannot be compared (%s)" % d, run["id"])
            if i == 0:
                why = "%s: %s" % (run["id"], d)
        return None, why


def clean(repo):
    return git(repo, "status", "--porcelain") == ""


def start(a):
    plan, tip, base = read_plan(a.plan), git(".", "rev-parse", "HEAD").strip(), git(".", "rev-parse", a.base + "^{commit}").strip()
    env, tidy, levels = environment(), clean("."), sorted(set(a.levels.split()))
    d = Decider(".", load_runs(a.passes), base, tip, levels, env, tidy, plan)
    carried = []
    for name, step in plan.items():
        if step["skipped"]:
            continue
        run, why = d.decide(name)
        if run:
            carried.append((name, run["id"], run["tip"]))
        else:
            print("gate: %s runs (%s)" % (name, why), file=sys.stderr)
    os.makedirs(a.passes, exist_ok=True)
    stamp = datetime.datetime.now(datetime.timezone.utc).strftime("%Y%m%dT%H%M%S.%fZ")
    run = os.path.join(os.path.abspath(a.passes), "%s-%s-%s" % (stamp, re.sub(r"[^A-Za-z0-9._-]", "_", a.name), tip[:9]))
    os.mkdir(run, 0o700)
    write_json(os.path.join(run, "run.json"), {
        "version": VERSION, "name": a.name, "tip": tip, "base": base, "levels": levels, "clean": tidy,
        "started": time.time(), "environment": env, "plan": plan})
    print(run)
    for c in carried:
        print("\t".join(c))


def planned(a):
    """The run of the arguments, whose plan has their step."""
    run = read_run(os.path.join(a.run, "run.json"))
    if run is None or a.step not in run["plan"]:
        raise Unknown("%s is no step of the plan" % a.step)
    return run


def begin(a):
    planned(a)
    write_json(os.path.join(a.run, "started-%s.json" % a.step), {"step": a.step, "started": time.time()})


def record(a):
    run = planned(a)
    if a.exit == 0:  # a failure is recorded whatever the tree is, so that it voids the older passes
        # A step beside this one may hold a file in the tree for a moment; a change that stays is none of the commit's.
        for left in range(30, -1, -1):
            if git(".", "rev-parse", "HEAD").strip() == run["tip"] and clean("."):
                break
            if not left:
                raise Unknown("%s is not recorded: the tree is not the clean commit %s" % (a.step, run["tip"]))
            time.sleep(1)
    write_json(os.path.join(a.run, "step-%s.json" % a.step),
               {"step": a.step, "exit": a.exit, "seconds": a.seconds, "finished": time.time()})


def check(a):
    levels = sorted(set(a.levels.split()))
    runs = load_runs(a.passes)
    for r in runs:
        if r["plan"] is None and r["id"].endswith("-" + a.tip[:9]):
            raise Unknown("the run %s of this tip is damaged (%s)" % (r["id"], r["damaged"]))
    own = [r for r in runs if r["plan"] is not None and (r["tip"], r["base"], r["levels"], r["clean"]) == (a.tip, a.base, levels, True)]
    if not own:
        raise Unknown("no gate of %s at the levels %s is recorded" % (a.tip, " ".join(levels)))
    run = max(own, key=lambda r: r["started"])
    if run["damaged"]:
        raise Unknown("the run %s of this tip is damaged (%s)" % (run["id"], run["damaged"]))
    env = {k: v for k, v in os.environ.items() if not k.startswith("GATE_")}
    env.update((k, v) for k, v in run["environment"]["variables"].items() if k.startswith("GATE_"))
    with tempfile.TemporaryDirectory() as tmp:
        path = os.path.join(tmp, "plan")
        p = subprocess.run(["bash", "hack/gate.sh", "--base", a.base, "--plan", path, "--dry-run", *levels], cwd=a.repo,
                           env=env, stdout=subprocess.PIPE, stderr=subprocess.STDOUT)
        if p.returncode:
            raise Unknown("the plan of the gate cannot be computed:\n" + p.stdout.decode(errors="replace"))
        plan = read_plan(path)
    d = Decider(a.repo, runs, a.base, a.tip, levels, run["environment"], run["clean"], plan)
    carried, bad = [], []
    for name, step in plan.items():
        if step["skipped"]:
            continue
        done = run["steps"].get(name)
        if done:
            if done["exit"]:
                bad.append("%s failed in %s" % (name, run["id"]))
            elif run["plan"].get(name) != step:
                bad.append("%s ran in %s from another plan" % (name, run["id"]))
            continue
        old, why = d.decide(name)
        if old:
            carried.append((name, old["id"], old["tip"]))
        else:
            bad.append("%s did not run, and no pass of it holds (%s)" % (name, why))
    if bad:
        raise Unknown("\n  ".join(["the gate of %s is not complete:" % a.tip] + bad))
    for c in carried:
        print("\t".join(c))


def main():
    p = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    sub = p.add_subparsers(dest="command", required=True)
    for fn, args in ((start, "passes plan name base levels"), (begin, "run step"), (record, "run step exit seconds"), (check, "passes repo tip base levels")):
        q = sub.add_parser(fn.__name__)
        q.set_defaults(fn=fn)
        for n in args.split():
            q.add_argument("--" + n, required=True, type=int if n in ("exit", "seconds") else str)
    a = p.parse_args()
    try:
        a.fn(a)
    except (Unknown, OSError, ValueError, LookupError, TypeError) as e:
        print("gate-carry: %s" % e, file=sys.stderr)
        return 1
    return 0


if __name__ == "__main__":
    sys.exit(main())

"""The state of the run queue, for queue-status.sh, release.sh and queue-watch.sh (which pass the arguments).

The records are those of hack/memguard-lib.sh: queue/pending/<seq> and queue/running/<seq> (key=value lines),
queue/release, queue/refused, queue/standing/light, queue/dispatcher, reserve/holders/<pid>, reserve/times/<pid> and
reserve/history/<sha1 of the command's key>.
A record names its job's pid and the start time of that process, which tells the job from a later process that took
its pid. Nothing is written here, except that --clean removes the records of the jobs that are gone.
"""

import argparse
import fcntl
import glob
import hashlib
import json
import os
import statistics
import subprocess
import sys
import time

# As mg_lstart of hack/memguard-lib.sh: ps prints a start time in the locale and time zone of its caller.
PS_ENV = {k: v for k, v in os.environ.items() if k != "TZ"} | {"LC_ALL": "C"}
ABSENT_AFTER = 300  # seconds without a sign of the dispatcher


def read(path):
    try:
        with open(path, encoding="utf-8", errors="replace") as f:
            return f.read()
    except OSError:
        return None


def number(text):
    try:
        return int(text)
    except (TypeError, ValueError):
        return 0


def records(directory):
    """The numbered records of a directory, as (name, fields); a record that goes away meanwhile is left out."""
    for path in sorted(glob.glob(os.path.join(glob.escape(directory), "[0-9]*"))):
        text = read(path)
        if text is not None:
            yield os.path.basename(path), dict(l.split("=", 1) for l in text.splitlines() if "=" in l)


def processes():
    """pid -> (state, start) of every process, or None when ps fails: then a pid that exists counts as the job."""
    out = subprocess.run(["ps", "-axo", "pid=,stat=,lstart="], capture_output=True, text=True, check=False, env=PS_ENV)
    procs = {}
    for line in out.stdout.splitlines():
        part = line.split(None, 2)
        if len(part) == 3:
            procs[number(part[0])] = (part[1], " ".join(part[2].split()))
    return procs if out.returncode == 0 and os.getpid() in procs else None


def alive(procs, pid, start):
    if procs is None:
        try:
            os.kill(pid, 0)
        except ProcessLookupError:
            return False
        except PermissionError:
            pass
        return True
    p = procs.get(pid)
    return p is not None and not p[0].startswith("Z") and (not start or p[1] == " ".join(start.split()))


def worktree_head(cwd, cache):
    if cwd not in cache:
        out = subprocess.run(["git", "-C", cwd, "rev-parse", "-q", "--verify", "HEAD"], capture_output=True, text=True, check=False)
        cache[cwd] = out.stdout.strip() if out.returncode == 0 else ""
    return cache[cwd]


def usual(reserve, key):
    """What the last runs of a command took: the median of their wall times and of the threads they kept busy, or None
    without a run on record (the cpu and wall lines of its history, mg_history_cpu and mg_history_wall)."""
    walls, busy = [], []
    for line in (read(os.path.join(reserve, "history", hashlib.sha1(key.encode()).hexdigest())) or "").splitlines()[1:]:
        field, *runs = line.split() or [""]
        if field == "wall":
            walls = [number(r) for r in runs]
        elif field == "cpu":
            busy = [number(r.partition("/")[0]) / 100 for r in runs]
    if not walls:
        return None
    return {"runs": len(walls), "wall_s": round(statistics.median(walls)), "threads": round(statistics.median(busy), 1) if busy else None}


def collect(a):
    now = int(time.time())
    queue, reserve = os.path.join(a.mem, "queue"), os.path.join(a.mem, "reserve")
    # The records are read before the processes: a job of a record is older than its record, so one that ps does not
    # show then is gone.
    pending = list(records(os.path.join(queue, "pending")))
    running = list(records(os.path.join(queue, "running")))
    holders = {}
    for path in glob.glob(os.path.join(glob.escape(reserve), "holders", "[0-9]*")):
        f = (read(path) or "").strip().split(None, 5)
        if len(f) >= 5:
            holders[number(f[0])] = {"bytes": number(f[1]), "cpu": number(f[2]), "tag": f[3], "class": f[4], "start": f[5] if len(f) > 5 else ""}
    procs = processes()
    stale, heads = [], {}

    def job(seq, r):
        pid = number(r.get("pid"))
        name = r.get("tag") or r.get("script", "")
        return {
            "seq": seq, "pid": pid, "script": r.get("script", ""), "tag": f"testslot.{pid}" if name == "testslot" else name,
            "class": r.get("class", ""), "gb": round(number(r.get("bytes")) / 2**30, 2),
            "cpu_min": number(r.get("cpu_min")), "cpu_max": number(r.get("cpu_max")), "time_limit_s": number(r.get("time_limit")),
            "cwd": r.get("cwd", ""), "branch": r.get("branch", ""), "head": r.get("head", ""),
            "train": r.get("train", ""), "gate": r.get("gate", ""), "rerun": r.get("rerun") == "1",
            "key": r.get("key", ""), "cmd": r.get("cmd", ""), "usual": usual(reserve, r["key"]) if r.get("key") else None,
            "stopped": bool(procs) and procs.get(pid, ("",))[0].startswith("T"),
        }

    waits = []
    for seq, r in pending:
        if not alive(procs, number(r.get("pid")), r.get("start")):
            # A job that was admitted meanwhile moved its record; only one that is still there is stale.
            if os.path.exists(os.path.join(queue, "pending", seq)):
                stale.append({"what": f"pending {seq}", "tag": r.get("tag", ""), "path": os.path.join(queue, "pending", seq)})
            continue
        j = job(seq, r)
        j["waited_s"] = max(0, now - number(r.get("queued")))
        release = read(os.path.join(queue, "release", seq))
        j["released"] = release is not None
        j["threads_given"] = number((release or "").strip()) or None
        at, _, why = (read(os.path.join(queue, "refused", seq)) or "").strip().partition(" ")
        j["refused"] = {"ago_s": max(0, now - number(at)), "why": why} if why else None
        j["moved"] = bool(j["head"]) and worktree_head(j["cwd"], heads) != j["head"]
        waits.append(j)

    def times(pid, start):
        t = (read(os.path.join(reserve, "times", str(pid))) or "").strip().split(None, 2)
        if len(t) < 3 or t[2] != start:
            return {"ran_s": None, "deadline_s": None}
        return {"ran_s": max(0, now - number(t[0])), "deadline_s": number(t[1]) - now if number(t[1]) else None}

    byseq = {}
    for seq, r in running:
        pid = number(r.get("pid"))
        if not alive(procs, pid, r.get("start")):
            if os.path.exists(os.path.join(queue, "running", seq)):
                stale.append({"what": f"running {seq}", "tag": r.get("tag", ""), "path": os.path.join(queue, "running", seq)})
            continue
        byseq[pid] = (seq, r)
    runs, used, cpus = [], 0, 0
    for pid, h in sorted(holders.items()):
        if not alive(procs, pid, h["start"]):
            path = os.path.join(reserve, "holders", str(pid))
            if os.path.exists(path):
                stale.append({"what": f"reservation of pid {pid}", "tag": h["tag"], "path": path})
            continue
        used, cpus = used + h["bytes"], cpus + h["cpu"]
        seq, r = byseq.get(pid, ("-", {"pid": pid, "tag": h["tag"], "script": ""}))
        j = job(seq, r)
        j.update({"class": h["class"], "gb": round(h["bytes"] / 2**30, 2), "cpu": h["cpu"], **times(pid, h["start"])})
        runs.append(j)

    try:
        seen = now - int(os.stat(os.path.join(queue, "dispatcher")).st_mtime)
    except OSError:
        seen = None
    total = a.ncpu
    if a.cpu_budget.isdigit() and int(a.cpu_budget) > 0:
        total = int(a.cpu_budget)
    total = min(max(total, 1), a.ncpu)
    events = (read(os.path.join(a.mem, "events.log")) or "").splitlines()[-5:]
    return {
        "now": now, "state": a.state,
        "dispatcher": {"present": seen is not None and seen <= ABSENT_AFTER, "seen_s": seen},
        "standing_light": os.path.exists(os.path.join(queue, "standing", "light")),
        "window": a.window or None,
        "power": a.power, "power_refusal": a.power_refusal or None,
        "disk_refusal": a.disk_refusal or None,
        "budget": {
            "memory_gb": a.mem_budget, "memory_held_gb": round(used / 2**30, 2), "memory_free_gb": round(max(0, a.mem_budget - used / 2**30), 2),
            "cpu": total, "cpu_held": cpus, "cpu_free": max(0, total - cpus),
        },
        "running": runs, "pending": waits, "stops": events, "stale": stale,
    }


def dur(s):
    if s is None:
        return "-"
    sign, s = ("-" if s < 0 else ""), abs(s)
    return sign + (f"{s // 3600}h{s % 3600 // 60:02d}m" if s >= 3600 else f"{s // 60}m{s % 60:02d}s" if s >= 60 else f"{s}s")


def where(j):
    out = []
    if j["train"]:
        out.append(f"train {j['train']}")
    if j["gate"]:
        out.append(f"gate {j['gate']}")
    if j["branch"]:
        out.append(f"{j['branch']}@{j['head'][:9]}")
    return ", ".join(out)


def usually(j):
    """How long a run of the job's command usually takes, and the threads it keeps busy."""
    u = j["usual"]
    if not u:
        return "no earlier run"
    return f"usually {dur(u['wall_s'])}" + (f" with {u['threads']:g} threads busy" if u["threads"] is not None else "")


def problems(q):
    out = []
    if q["pending"] and not q["dispatcher"]["present"]:
        out.append("DISPATCHER ABSENT: jobs wait and nobody releases them")
    out += [f"STALE: {s['what']} ({s['tag']}): its job is gone" for s in q["stale"]]
    if q["disk_refusal"]:
        out.append(f"DISK: no job starts: {q['disk_refusal']}")
    for j in q["pending"]:
        if j["class"] != "exclusive" or j["released"]:
            continue
        idle = q["window"] and not q["running"]
        if idle or not q["dispatcher"]["present"]:
            why = "the window is open and nothing runs" if idle else "the dispatcher is absent"
            out.append(f"TIMED JOB WAITS: {j['seq']} {j['tag']} has no release after {dur(j['waited_s'])}, and {why}: release.sh --why TEXT {j['seq']}")
    timed = [j for j in q["running"] + q["pending"] if j["class"] == "exclusive"]
    if timed and q["power_refusal"]:
        out.append(f"POWER: {len(timed)} timed job(s) queued or running while the machine is {q['power_refusal']}")
    return out


def text(q):
    d, b = q["dispatcher"], q["budget"]
    seen = "never seen" if d["seen_s"] is None else f"seen {dur(d['seen_s'])} ago"
    print(f"state: {q['state']}")
    print(f"dispatcher: {'present' if d['present'] else 'absent'} ({seen}); standing release of light jobs: {'on' if q['standing_light'] else 'off'}")
    print(f"window: open, {q['window']} (only a timed run starts)" if q["window"] else "window: none")
    print(f"budget: {b['memory_held_gb']} of {b['memory_gb']:g} GB and {b['cpu_held']} of {b['cpu']} CPU threads held; free {b['memory_free_gb']} GB, {b['cpu_free']} threads")
    print(f"running: {len(q['running'])}")
    for j in q["running"]:
        stop = "; STOPPED by a signal" if j["stopped"] else ""
        print(f"  {j['seq']} {j['tag']} pid {j['pid']}: {j['class']}, {j['gb']} GB, {j['cpu']} threads, runs {dur(j['ran_s'])}{' (' + usually(j) + ')' if j['key'] else ''}, deadline in {dur(j['deadline_s'])}; {where(j) or 'no queue record'}{stop}")
    print(f"pending: {len(q['pending'])}")
    for j in q["pending"]:
        notes = [n for n, on in (("moved", j["moved"]), (f"released with at most {j['threads_given']} threads" if j["threads_given"] else "released", j["released"]), ("a rerun", j["rerun"]), ("STOPPED by a signal", j["stopped"])) if on]
        if j["refused"]:
            notes.append(f"refused {dur(j['refused']['ago_s'])} ago: {j['refused']['why']}")
        print(f"  {j['seq']} {j['tag']} pid {j['pid']}: {j['class']}, {j['gb']} GB, {j['cpu_min']}-{j['cpu_max']} threads, {usually(j)}, waited {dur(j['waited_s'])}; {where(j)}{'; ' if notes else ''}{'; '.join(notes)}")
        print(f"    {j['cmd'][:160]}")
    if q["stops"]:
        print("stops (last 5 of events.log):")
        for l in q["stops"]:
            print(f"  {l[:300]}")
    print(f"power: {q['power']}" + (f" ({q['power_refusal']}: timed jobs do not start)" if q["power_refusal"] else ""))
    for p in problems(q):
        print(p)


def main():
    p = argparse.ArgumentParser()
    p.add_argument("--mem", required=True)
    p.add_argument("--state", required=True)
    p.add_argument("--window", default="")
    p.add_argument("--power", default="")
    p.add_argument("--power-refusal", default="")
    p.add_argument("--disk-refusal", default="")
    p.add_argument("--ncpu", type=int, required=True)
    p.add_argument("--cpu-budget", default="")
    p.add_argument("--mem-budget", type=float, default=44)
    p.add_argument("--json", action="store_true")
    p.add_argument("--clean", action="store_true", help="remove the stale records and print nothing")
    a = p.parse_args()
    q = collect(a)
    if a.clean:
        if not q["stale"]:
            return 0
        # Under the reservation lock, and judged again there: a new job may have taken the pid of a dead holder and
        # reserved since, and an admission writes its record under this lock.
        os.makedirs(os.path.join(a.mem, "reserve"), exist_ok=True)
        lock = open(os.path.join(a.mem, "reserve", ".lock"), "a", encoding="utf-8")
        fcntl.flock(lock, fcntl.LOCK_EX)
        q = collect(a)
        for s in q["stale"]:
            seq = os.path.basename(s["path"])
            paths = [s["path"]]
            if "/queue/" in s["path"]:
                paths += [os.path.join(a.mem, "queue", d, seq) for d in ("release", "refused")]
            for path in paths:
                try:
                    os.remove(path)
                except FileNotFoundError:
                    pass
        return 0
    if a.json:
        json.dump(q, sys.stdout, indent=1)
        print()
    else:
        text(q)
    return 1 if problems(q) else 0


if __name__ == "__main__":
    sys.exit(main())

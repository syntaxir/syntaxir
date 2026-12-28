#!/usr/bin/env python3
"""Usage: cache-trim.py --state DIR [--cache DIR] [--detach]

Keeps the entries of the Go build cache under a size cap. The go command removes only entries that no
build used for five days, which many worktrees overrun in disk space long before. The fuzz corpus of the
cache (fuzz/) is neither counted nor trimmed.

testslot.sh and the shared jobs of benchlock.sh start it detached before they queue, and again while the
safety checks refuse them for the free disk space, so it never holds a job back. It does nothing when it
ran within the last hour or another run holds its lock, and while a timed run or a measurement window
holds the machine, which it would disturb; one that begins while it runs stops it before its next shard
of the scan or its next removal.

It removes nothing from a directory that is not a Go build cache: the cache must hold the README that the
go command writes there. Only its entries are removed, files or executable directories named by 64
hexadecimal digits and -a or -d in the shard directory of their first two digits, and no symbolic link is
followed to one.

When the cache holds more than SXIR_CACHE_CAP_GB GiB (default 150; 0 turns it off), it removes entries
in the order of their last use, the oldest first, down to the cap. It never removes an entry that was
used in the last 6 hours, or since the oldest running job started: a job of the queue (queue/running of
the ledger, SXIR_MEM_DIR or STATE/mem) or another holder of a reservation (reserve/times). The go command records a use only once in an hour, so both
limits are kept with an hour to spare. A removed entry that a later build asks for is a cache miss, and
is built again.

The disk of the cache is short when it has less free than twice SXIR_DISK_FLOOR_GB GiB (default 60), the
space below which no job of the queue starts. The run then removes entries, under the cap too, until that
much is free, it keeps only what the running jobs may use (not the last 6 hours), and it may run again
after 10 minutes instead of an hour.

Each run that removes entries, or cannot reach the cap, writes a line to STATE/cache-trim.log. The
cache is that of `go env GOCACHE`, unless --cache names it.
"""

import argparse
import errno
import fcntl
import os
import re
import shutil
import stat
import subprocess
import sys
import time

HOUR = 3600
KEEP_USED = 6 * HOUR  # an entry used this recently stays
MTIME_STEP = HOUR  # the go command sets the mtime of a used entry only when it is this old (cmd/go/internal/cache)
EVERY = HOUR  # one run an hour
EVERY_SHORT = 600  # and one in 10 minutes while the disk is short
GIB = 1 << 30
LOCK = "sxir-trim.lock"
STAMP = "sxir-trim.stamp"
MARKER = "cached build artifacts from the Go build system"  # in the README of a cache (cmd/go/internal/cache)
ENTRY = re.compile(r"[0-9a-f]{64}-[ad]")


def alive(pid):
    try:
        os.kill(int(pid), 0)
    except (ValueError, ProcessLookupError, OverflowError):
        return False
    except PermissionError:
        pass
    return True


def read(path):
    try:
        with open(path, errors="replace") as f:
            return f.read()
    except OSError:
        return ""


def names(path):
    try:
        return os.listdir(path)
    except OSError:
        return []


def timed_run(state):
    """A timed run of benchlock.sh holds the machine, or a measurement window is open."""
    owner = read(os.path.join(state, "benchlock", "owner")).split()
    if len(owner) > 1 and alive(owner[1]):
        return True
    for word in read(os.path.join(state, "window")).split("\n")[0].split():
        if word.startswith("until="):
            return word[6:].isdigit() and time.time() < int(word[6:])
    return False


def oldest_job(state):
    """The admission of the oldest running job, or None. hack/memguard-lib.sh writes the records: a job of
    the queue has one in queue/running (mg_q_admitted), and every holder of a reservation, also a gate that
    a tree with older scripts runs outside the queue, has reserve/times/<pid>, "<admitted> <deadline> <start>"
    (mg_res_admit)."""
    mem = os.environ.get("SXIR_MEM_DIR") or os.path.join(state, "mem")
    running, holders = os.path.join(mem, "queue", "running"), os.path.join(mem, "reserve", "times")
    times = []
    for pid in names(holders):
        admitted = read(os.path.join(holders, pid)).split(" ")[0]
        if pid.isdigit() and admitted.isdigit() and alive(pid):
            times.append(int(admitted))
    for n in names(running):
        record = dict(line.split("=", 1) for line in read(os.path.join(running, n)).splitlines() if "=" in line)
        if n.isdigit() and record.get("admitted", "").isdigit() and alive(record.get("pid", "")):
            times.append(int(record["admitted"]))
    return min(times, default=None)


def disk_short(cache, floor):
    """The bytes missing on the disk of the cache to twice the floor of free space, 0 when it has them."""
    disk = os.statvfs(cache)
    return max(0, 2 * floor - disk.f_bavail * disk.f_frsize)


def entries(cache, state):
    """(mtime, bytes, path) of every entry, or None when a timed run began."""
    out = []
    for i in range(256):
        if timed_run(state):
            return None
        shard = "%02x" % i
        path = os.path.join(cache, shard)
        try:
            if not stat.S_ISDIR(os.lstat(path).st_mode):
                continue
            scan = os.scandir(path)
        except FileNotFoundError:
            continue
        with scan:
            for e in scan:
                if not (ENTRY.fullmatch(e.name) and e.name.startswith(shard)) or e.is_symlink():
                    continue
                try:
                    st = e.stat(follow_symlinks=False)
                    size = st.st_blocks * 512
                    if stat.S_ISDIR(st.st_mode):  # a cached executable is a directory
                        with os.scandir(e.path) as files:
                            size += sum(f.stat(follow_symlinks=False).st_blocks * 512 for f in files)
                except FileNotFoundError:
                    continue
                out.append((st.st_mtime, size, e.path))
    return out


def remove(path, seen):
    """Removes the entry unless a build used it since the scan, which set its mtime, so that a job that
    started meanwhile loses nothing it used; reports whether it removed it."""
    try:
        st = os.lstat(path)
        if st.st_mtime != seen:
            return False
        if stat.S_ISDIR(st.st_mode):
            shutil.rmtree(path)
        else:
            os.unlink(path)
    except FileNotFoundError:
        return False
    return True


def log(state, line):
    with open(os.path.join(state, "cache-trim.log"), "a") as f:
        f.write(time.strftime("%Y-%m-%dT%H:%M:%S ") + line + "\n")


def trim(cache, state, cap, floor=0):
    with open(os.path.join(cache, LOCK), "a") as lock:
        try:
            fcntl.flock(lock, fcntl.LOCK_EX | fcntl.LOCK_NB)
        except OSError as e:
            if e.errno in (errno.EAGAIN, errno.EACCES):
                return
            raise
        stamp = os.path.join(cache, STAMP)
        short = disk_short(cache, floor)
        try:
            if time.time() - os.stat(stamp).st_mtime < (EVERY_SHORT if short else EVERY):
                return
        except FileNotFoundError:
            pass
        found = entries(cache, state)
        if found is None:
            return
        found.sort()
        total = sum(size for _, size, _ in found)
        cap = max(0, min(cap, total - short))
        now = time.time()
        keep_from = now - (0 if short else KEEP_USED) - MTIME_STEP
        job = oldest_job(state)
        if job is not None:
            keep_from = min(keep_from, job - MTIME_STEP)
        left, count, freed, newest, failed, stopped = total, 0, 0, None, 0, ""
        for mtime, size, path in found:
            if left <= cap or mtime >= keep_from:
                break
            if timed_run(state):
                stopped = ", stopped for a timed run"
                break
            try:
                removed = remove(path, mtime)
            except OSError as e:  # a build writing into an executable entry, for one
                log(state, "cannot remove %s: %s" % (path, e))
                failed += 1
                continue
            if removed:
                count, freed, newest, left = count + 1, freed + size, mtime, left - size
        if count or failed or left > cap:
            line = "removed %d entries, %.1f of %.1f GiB (cap %.1f)" % (count, freed / GIB, total / GIB, cap / GIB)
            if short:
                line += ", the disk is %.1f GiB short" % (short / GIB)
            if newest is not None:
                line += ", last used up to %.1f h ago" % ((now - newest) / HOUR)
            if failed:
                line += "; %d entries could not be removed" % failed
            if left > cap and not stopped:
                line += "; over the cap"
                if not failed:
                    line += ", the rest was used in the last %.1f h" % ((now - keep_from) / HOUR)
            log(state, line + stopped)
        if not stopped:
            with open(stamp, "a"):
                os.utime(stamp)


def detach(state):
    """Forks into a session of its own, holding no descriptor of the caller's, and returns in the child."""
    if os.fork():
        os._exit(0)
    os.setsid()
    if os.fork():
        os._exit(0)
    null = os.open(os.devnull, os.O_RDWR)
    out = os.open(os.path.join(state, "cache-trim.log"), os.O_WRONLY | os.O_APPEND | os.O_CREAT, 0o600)
    os.dup2(null, 0)
    os.dup2(null, 1)
    os.dup2(out, 2)
    os.closerange(3, 1024)


def deprioritize():
    """Lowers the priority to 19, the lowest that every system has, unless it is that low already: the
    queue's jobs run niced, a job inside a job more so, and macOS refuses to lower the lowest further."""
    if os.getpriority(os.PRIO_PROCESS, 0) < 19:
        os.setpriority(os.PRIO_PROCESS, 0, 19)


def setting(name, default):
    value = os.environ.get(name) or default
    try:
        gib = float(value)
    except ValueError:
        gib = -1.0
    if not 0 <= gib < float("inf"):
        sys.exit("cache-trim.py: %s must be a number of GiB, not %r" % (name, value))
    return gib


def main():
    p = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    p.add_argument("--state", required=True, help="the queue's state directory (SXIR_AGENT_STATE)")
    p.add_argument("--cache", help="the build cache (default: go env GOCACHE)")
    p.add_argument("--detach", action="store_true", help="run in the background")
    args = p.parse_args()
    cap, floor = setting("SXIR_CACHE_CAP_GB", "150"), setting("SXIR_DISK_FLOOR_GB", "60")
    if cap == 0:
        return
    state = os.path.abspath(args.state)
    if args.detach:
        detach(state)
        deprioritize()
    cache = args.cache or subprocess.run(["go", "env", "GOCACHE"], check=True, capture_output=True, text=True).stdout.strip()
    if not (os.path.isabs(cache) and os.path.isdir(cache)):  # "off" has nothing to trim
        return
    if MARKER not in read(os.path.join(cache, "README")):
        line = "not a Go build cache, nothing removed: " + cache
        log(state, line)
        sys.exit("cache-trim.py: " + line if not args.detach else 1)
    trim(cache, state, cap * GIB, floor * GIB)


if __name__ == "__main__":
    main()

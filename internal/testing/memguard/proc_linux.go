//go:build linux

package main

import (
	"bufio"
	"bytes"
	"errors"
	"os"
	"strconv"
	"strings"
	"syscall"
)

// footprint is the resident and swapped memory of the process (VmRSS + VmSwap), the nearest
// figure Linux gives to the physical footprint of macOS.
func footprint(pid int) (uint64, error) {
	b, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/status")
	if err != nil {
		return 0, err
	}
	var total uint64
	sc := bufio.NewScanner(bytes.NewReader(b))
	for sc.Scan() {
		f := strings.Fields(sc.Text())
		if len(f) >= 2 && (f[0] == "VmRSS:" || f[0] == "VmSwap:") {
			kb, _ := strconv.ParseUint(f[1], 10, 64)
			total += kb << 10
		}
	}
	return total, nil
}

// peakFootprint is the peak resident memory of the process (VmHWM) and its swapped memory.
func peakFootprint(pid int) (uint64, error) {
	b, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/status")
	if err != nil {
		return 0, err
	}
	var total uint64
	sc := bufio.NewScanner(bytes.NewReader(b))
	for sc.Scan() {
		f := strings.Fields(sc.Text())
		if len(f) >= 2 && (f[0] == "VmHWM:" || f[0] == "VmSwap:") {
			kb, _ := strconv.ParseUint(f[1], 10, 64)
			total += kb << 10
		}
	}
	return total, nil
}

// stat reads the parent, group and start time (in clock ticks) of the process from /proc/PID/stat.
func stat(pid int) (proc, bool) {
	b, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/stat")
	if err != nil {
		return proc{}, false
	}
	i := bytes.LastIndexByte(b, ')')
	if i < 0 {
		return proc{}, false
	}
	f := strings.Fields(string(b[i+1:]))
	if len(f) < 20 {
		return proc{}, false
	}
	ppid, _ := strconv.Atoi(f[1])
	pgid, _ := strconv.Atoi(f[2])
	start, _ := strconv.ParseUint(f[19], 10, 64)
	return proc{pid: pid, ppid: ppid, pgid: pgid, start: start}, true
}

func processes() ([]proc, error) {
	ents, err := os.ReadDir("/proc")
	if err != nil {
		return nil, err
	}
	var out []proc
	for _, e := range ents {
		pid, err := strconv.Atoi(e.Name())
		if err != nil {
			continue
		}
		if p, ok := stat(pid); ok {
			out = append(out, p)
		}
	}
	return out, nil
}

func startTime(pid int) uint64 {
	p, ok := stat(pid)
	if !ok {
		return 0
	}
	return p.start
}

// machine reads the swap use and the available memory (MemAvailable over MemTotal) from
// /proc/meminfo. Linux has no pressure level of the kind macOS reports, so the level stays 0.
func machine() (m machineState, err error) {
	b, err := os.ReadFile("/proc/meminfo")
	if err != nil {
		return m, err
	}
	var free, total, avail uint64
	seenAvail := false
	sc := bufio.NewScanner(bytes.NewReader(b))
	for sc.Scan() {
		f := strings.Fields(sc.Text())
		if len(f) < 2 {
			continue
		}
		kb, _ := strconv.ParseUint(f[1], 10, 64)
		switch f[0] {
		case "SwapTotal:":
			m.swapTotal = kb << 10
		case "SwapFree:":
			free = kb << 10
		case "MemTotal:":
			total = kb << 10
		case "MemAvailable:":
			avail, seenAvail = kb<<10, true
		}
	}
	if total == 0 || !seenAvail {
		return m, errors.New("/proc/meminfo has no MemTotal or MemAvailable")
	}
	m.swapUsed = m.swapTotal - free
	m.availPct = int(avail * 100 / total)
	return m, nil
}

// awaitExit does not wait on Linux: an ended process has given up its memory before its parent reaps it, so
// its /proc status has no peak to read, and its peak is ru_maxrss (maxRSS), the resident high-water mark.
func awaitExit(int) error { return errors.ErrUnsupported }

// maxRSS is the peak resident size of an ended process (ru_maxrss, in KiB on linux).
func maxRSS(s *os.ProcessState) uint64 {
	if ru, ok := s.SysUsage().(*syscall.Rusage); ok && ru.Maxrss > 0 {
		return uint64(ru.Maxrss) << 10
	}
	return 0
}

// gone tells whether a failed read means that the process has ended.
func gone(err error) bool { return errors.Is(err, os.ErrNotExist) || errors.Is(err, syscall.ESRCH) }

// setID is false: /proc/PID/status, which footprint reads, is readable for the processes of every
// user, set-id programs included, so a failed read is a lost measurement or an ended process.
func setID(int, error) bool { return false }

//go:build darwin

package main

import (
	"encoding/binary"
	"errors"
	"os"
	"syscall"
	"unsafe"
)

// The process information calls of libproc, made through the proc_info system call, which needs no
// root for the processes of the caller's own user.
const (
	sysProcInfo = 336 // SYS_proc_info

	procInfoCallListPids  = 1 // PROC_INFO_CALL_LISTPIDS
	procInfoCallPidInfo   = 2 // PROC_INFO_CALL_PIDINFO
	procInfoCallPidRusage = 9 // PROC_INFO_CALL_PIDRUSAGE

	procAllPids     = 1   // PROC_ALL_PIDS
	procPidTBSDInfo = 3   // PROC_PIDTBSDINFO
	bsdInfoSize     = 136 // sizeof(struct proc_bsdinfo)
	rusageInfoV4    = 4   // RUSAGE_INFO_V4

	// Offsets in struct rusage_info_v4: ri_uuid[16], then uint64 fields; ri_phys_footprint is the
	// eighth and ri_lifetime_max_phys_footprint the twenty-ninth.
	riPhysFootprint        = 16 + 7*8
	riLifetimeMaxFootprint = 16 + 28*8
)

func procInfo(call, pid, flavor int, arg uint64, buf []byte) (int, error) {
	var p unsafe.Pointer
	if len(buf) > 0 {
		p = unsafe.Pointer(&buf[0])
	}
	n, _, e := syscall.Syscall6(sysProcInfo, uintptr(call), uintptr(pid), uintptr(flavor), uintptr(arg), uintptr(p), uintptr(len(buf)))
	if e != 0 {
		return 0, e
	}
	return int(n), nil
}

// footprint is the physical footprint of the process (ri_phys_footprint, the figure that Activity
// Monitor and footprint(1) report): its dirty memory, compressed memory included.
func footprint(pid int) (uint64, error) {
	var buf [512]byte
	if _, err := procInfo(procInfoCallPidRusage, pid, rusageInfoV4, 0, buf[:]); err != nil {
		return 0, err
	}
	return binary.LittleEndian.Uint64(buf[riPhysFootprint:]), nil
}

// peakFootprint is the largest physical footprint the process has had in its life
// (ri_lifetime_max_phys_footprint): its peak, whatever the poll interval.
func peakFootprint(pid int) (uint64, error) {
	var buf [512]byte
	if _, err := procInfo(procInfoCallPidRusage, pid, rusageInfoV4, 0, buf[:]); err != nil {
		return 0, err
	}
	return binary.LittleEndian.Uint64(buf[riLifetimeMaxFootprint:]), nil
}

// processes lists the processes of the machine with their parent and group. A process that ends
// or that belongs to another user while it is read is left out.
func processes() ([]proc, error) {
	for size := 4096; ; size *= 2 {
		buf := make([]byte, size*4)
		n, err := procInfo(procInfoCallListPids, procAllPids, 0, 0, buf)
		if err != nil {
			return nil, err
		}
		if n >= len(buf) {
			continue
		}
		var out []proc
		var info [bsdInfoSize]byte
		for i := 0; i+4 <= n; i += 4 {
			pid := int(binary.LittleEndian.Uint32(buf[i:]))
			if pid <= 0 {
				continue
			}
			if m, err := procInfo(procInfoCallPidInfo, pid, procPidTBSDInfo, 0, info[:]); err != nil || m < bsdInfoSize {
				continue
			}
			out = append(out, proc{
				pid:   pid,
				ppid:  int(binary.LittleEndian.Uint32(info[16:])),
				pgid:  int(binary.LittleEndian.Uint32(info[100:])),
				start: binary.LittleEndian.Uint64(info[120:])*1e6 + binary.LittleEndian.Uint64(info[128:]),
			})
		}
		return out, nil
	}
}

// startTime identifies a process together with its pid, which the system reuses. Zero when the
// process is gone.
func startTime(pid int) uint64 {
	var info [bsdInfoSize]byte
	if m, err := procInfo(procInfoCallPidInfo, pid, procPidTBSDInfo, 0, info[:]); err != nil || m < bsdInfoSize {
		return 0
	}
	return binary.LittleEndian.Uint64(info[120:])*1e6 + binary.LittleEndian.Uint64(info[128:])
}

// machine reads the swap use (vm.swapusage) and the kernel's memory pressure level
// (kern.memorystatus_vm_pressure_level: 1 normal, 2 warning, 4 critical).
func machine() (m machineState, err error) {
	s, err := syscall.Sysctl("vm.swapusage")
	if err != nil {
		return m, err
	}
	// struct xsw_usage { u_int64_t xsu_total, xsu_avail, xsu_used; ... }. Sysctl drops a trailing
	// zero byte, so the string can be short by one.
	b := []byte(s)
	for len(b) < 24 {
		b = append(b, 0)
	}
	m.swapTotal = binary.LittleEndian.Uint64(b[0:])
	m.swapUsed = binary.LittleEndian.Uint64(b[16:])
	lvl, err := syscall.SysctlUint32("kern.memorystatus_vm_pressure_level")
	if err != nil {
		return m, err
	}
	m.critical = lvl >= 4
	return m, nil
}

// maxRSS is the peak resident size of an ended process (ru_maxrss, in bytes on darwin).
func maxRSS(s *os.ProcessState) uint64 {
	if ru, ok := s.SysUsage().(*syscall.Rusage); ok && ru.Maxrss > 0 {
		return uint64(ru.Maxrss)
	}
	return 0
}

// gone tells whether a failed read means that the process has ended.
func gone(err error) bool { return errors.Is(err, syscall.ESRCH) }

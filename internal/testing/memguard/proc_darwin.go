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

	sysSysctl = 202 // SYS___sysctl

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

// machine reads the swap use (vm.swapusage), the kernel's memory pressure level
// (kern.memorystatus_vm_pressure_level: 1 normal, 2 warning, 4 critical) and the memory it counts
// available, in percent (kern.memorystatus_level, the free percentage that memory_pressure prints).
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
	m.level = lvl
	avail, err := syscall.SysctlUint32("kern.memorystatus_level")
	if err != nil {
		return m, err
	}
	m.availPct = int(avail)
	return m, nil
}

// awaitExit waits until the process, a child of this one, has ended, and leaves it a zombie, so that its
// information can still be read (waitid with WNOWAIT); the caller then reaps it.
func awaitExit(pid int) error {
	const (
		sysWaitid = 173 // SYS_waitid
		pPID      = 1   // P_PID
		wExited   = 0x4 // WEXITED
		wNoWait   = 0x20
	)
	var info [128]byte // siginfo_t (104 bytes)
	for {
		_, _, e := syscall.Syscall6(sysWaitid, pPID, uintptr(pid), uintptr(unsafe.Pointer(&info[0])), wExited|wNoWait, 0, 0)
		if e != syscall.EINTR {
			if e != 0 {
				return e
			}
			return nil
		}
	}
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

// The parts of struct kinfo_proc (sysctl kern.proc.pid) that setID reads: p_flag in kp_proc and
// cr_uid, the effective user, in kp_eproc.e_ucred.
const (
	kinfoProcSize = 648
	kinfoFlag     = 32
	kinfoUID      = 296 + 124
	pSUGID        = 0x100 // P_SUGID: the process has changed its user or group (a set-id program)
)

// setID tells whether a read of the process failed with err because the process runs a set-user-ID
// or set-group-ID program, such as ps or top, or belongs to another user: the system lets only root
// inspect those. The read failed with EPERM and the process has changed its credentials or has
// another effective user. The process list leaves such processes out already (their information is
// denied the same way); this covers the descendant that is listed between its fork and its exec of
// the program. sysctl kern.proc.pid, unlike proc_info, answers for every process. A process that has
// ended in between also counts (it holds no memory any more); any other EPERM is a lost measurement.
func setID(pid int, err error) bool {
	if !errors.Is(err, syscall.EPERM) {
		return false
	}
	info, err := kinfoProc(pid)
	if err != nil {
		return false
	}
	ended := func() bool { return errors.Is(syscall.Kill(pid, 0), syscall.ESRCH) }
	return setIDInfo(info, uint32(os.Geteuid()), ended)
}

// kinfoProc reads the struct kinfo_proc of the process (sysctl kern.proc.pid); it is empty when
// no process has the pid.
func kinfoProc(pid int) ([]byte, error) {
	mib := [4]int32{1, 14, 1, int32(pid)} // CTL_KERN, KERN_PROC, KERN_PROC_PID
	buf := make([]byte, kinfoProcSize)
	size := uintptr(len(buf))
	if _, _, e := syscall.Syscall6(sysSysctl, uintptr(unsafe.Pointer(&mib[0])), uintptr(len(mib)), uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&size)), 0, 0); e != 0 {
		return nil, e
	}
	return buf[:size], nil
}

// setIDInfo decides setID from the kinfo_proc that sysctl returned (info) and the caller's effective
// user. No information means an ended process only when ended confirms it; a short one is not
// understood. Both other cases are a lost measurement.
func setIDInfo(info []byte, euid uint32, ended func() bool) bool {
	switch {
	case len(info) == 0:
		return ended()
	case len(info) < kinfoProcSize:
		return false
	}
	return binary.LittleEndian.Uint32(info[kinfoFlag:])&pSUGID != 0 || binary.LittleEndian.Uint32(info[kinfoUID:]) != euid
}

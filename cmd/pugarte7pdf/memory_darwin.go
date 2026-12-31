package main

import (
	"os"
	"syscall"
	"unsafe"
)

// memoryInUse is what the system charges to this process, compressed pages included (ri_phys_footprint of proc_pid_rusage).
func memoryInUse() uint64 {
	const sysProcInfo, callPidRusage, flavorV0, footprint = 336, 9, 0, 9
	var info [12]uint64
	_, _, e := syscall.RawSyscall6(sysProcInfo, callPidRusage, uintptr(os.Getpid()), flavorV0, 0, uintptr(unsafe.Pointer(&info)), 0)
	if e != 0 {
		return 0
	}
	return info[footprint]
}

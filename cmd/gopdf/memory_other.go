//go:build !darwin

package main

import (
	"bytes"
	"os"
	"strconv"
)

// memoryInUse is the resident memory of this process, or 0 where the system does not say it like Linux.
func memoryInUse() uint64 {
	b, err := os.ReadFile("/proc/self/statm")
	if err != nil {
		return 0
	}
	f := bytes.Fields(b)
	if len(f) < 2 {
		return 0
	}
	n, _ := strconv.ParseUint(string(f[1]), 10, 64)
	return n * uint64(os.Getpagesize())
}

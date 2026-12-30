package main

import (
	"fmt"
	"os"
	"runtime/debug"
	"runtime/pprof"
	"strconv"
	"sync/atomic"
	"time"
)

// A small file can ask for hours of work or for more memory than the machine has. The guard ends the program with a clean
// error before that takes the machine down.
var (
	maxMemory = uint64(6 << 30)  // for a small file
	perByte   = uint64(4)        // and for each byte of the file
	topMemory = uint64(20 << 30) // and for any file
	maxTime   = 38 * time.Second // for one page, and for opening the file
	perSecond = int64(50 << 20)  // bytes of file that are worth one more second
	guardTick = 20 * time.Millisecond
)

// guard is what the program is doing now, and since when.
type guard struct {
	step  atomic.Pointer[map[string]any]
	since atomic.Int64
	time  time.Duration
}

// newGuard watches the program from now on, for a file of that size.
func newGuard(size int64) *guard {
	g := &guard{time: maxTime + time.Duration(size/perSecond)*time.Second}
	g.start(map[string]any{"paso": "abrir"})
	maxMemory = min(maxMemory+uint64(size)*perByte, topMemory)
	if mb, err := strconv.Atoi(os.Getenv("GOPDF_MAXMB")); err == nil { // to profile what the guard cuts
		maxMemory = uint64(mb) << 20
	}
	// The collector lets as much garbage pile up as there is in use. Near the limit it has to work more.
	debug.SetMemoryLimit(int64(maxMemory / 4 * 3))
	go g.watch()
	return g
}

// start says that a step begins, and how to report it if it does not end.
func (g *guard) start(step map[string]any) {
	g.since.Store(time.Now().UnixNano())
	g.step.Store(&step)
}

func (g *guard) watch() {
	for {
		time.Sleep(guardTick)
		why := ""
		if m := memoryInUse(); m > maxMemory {
			why = fmt.Sprintf("necesita más de %d MB de memoria", maxMemory>>20)
		} else if time.Since(time.Unix(0, g.since.Load())) > g.time {
			why = fmt.Sprintf("no acaba en %.0f s", g.time.Seconds())
		}
		if why != "" {
			step := map[string]any{"error": why}
			for k, v := range *g.step.Load() {
				step[k] = v
			}
			evento(step)
			pprof.StopCPUProfile()
			os.Exit(1)
		}
	}
}

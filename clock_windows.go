package main

import (
	"golang.org/x/sys/windows"
	"unsafe"
)

// Windows monotonic time can be coarser than a single indexed lookup.
// QPC gives comparable sub-millisecond intervals without wall clock jumps.
var kernel = windows.NewLazySystemDLL("kernel32.dll")
var counter = kernel.NewProc("QueryPerformanceCounter")
var frequency = queryCounter(kernel.NewProc("QueryPerformanceFrequency"))

func queryCounter(proc *windows.LazyProc) int64 {
	var ticks int64
	if ok, _, _ := proc.Call(uintptr(unsafe.Pointer(&ticks))); ok == 0 {
		panic("performance counter unavailable")
	}
	return ticks
}

func startClock() int64             { return queryCounter(counter) }
func elapsedMS(start int64) float64 { return float64(startClock()-start) * 1000 / float64(frequency) }

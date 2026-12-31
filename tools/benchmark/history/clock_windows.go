package main

import (
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// The ordinary Windows clock can round an entire cached read down to zero.
var (
	kernel    = windows.NewLazySystemDLL("kernel32.dll")
	counter   = kernel.NewProc("QueryPerformanceCounter")
	frequency = readCounter(kernel.NewProc("QueryPerformanceFrequency"))
)

const clockName = "QueryPerformanceCounter"

func readCounter(proc *windows.LazyProc) int64 {
	var value int64
	ok, _, err := proc.Call(uintptr(unsafe.Pointer(&value)))
	if ok == 0 || value <= 0 {
		panic("invalid performance counter: " + err.Error())
	}
	return value
}

func tick() int64 { return readCounter(counter) }

func elapsedNS(start int64) int64 {
	delta := tick() - start
	const second = int64(time.Second)
	return delta/frequency*second + delta%frequency*second/frequency
}

package stats

import (
	"golang.org/x/sys/windows"
	"time"
	"unsafe"
)

// The Windows wall clock can round short page reads to zero. Use the same
// high-resolution performance counter for both sides of the comparison.
func init() {
	kernel := windows.NewLazySystemDLL("kernel32.dll")
	counter := kernel.NewProc("QueryPerformanceCounter")
	var freq, base int64
	kernel.NewProc("QueryPerformanceFrequency").Call(uintptr(unsafe.Pointer(&freq)))
	counter.Call(uintptr(unsafe.Pointer(&base)))
	if freq > 0 {
		tick = func() time.Duration {
			var now int64
			counter.Call(uintptr(unsafe.Pointer(&now)))
			elapsed := now - base
			return time.Duration(elapsed/freq)*time.Second + time.Duration(elapsed%freq)*time.Second/time.Duration(freq)
		}
	}
}

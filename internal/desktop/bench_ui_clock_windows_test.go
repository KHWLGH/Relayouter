package desktop

import (
	"testing"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Use the same timer as tools/benchmark/history, including for short frames
// that can finish between two Windows interrupt clock updates.
func newBenchUIClock(t *testing.T) benchUIClock {
	kernel := windows.NewLazySystemDLL("kernel32.dll")
	read := func(proc *windows.LazyProc) int64 {
		var value int64
		ok, _, err := proc.Call(uintptr(unsafe.Pointer(&value)))
		if ok == 0 || value <= 0 {
			t.Fatalf("%s returned %d: %v", proc.Name, value, err)
		}
		return value
	}
	counter := kernel.NewProc("QueryPerformanceCounter")
	return benchUIClock{
		name: counter.Name,
		hz:   read(kernel.NewProc("QueryPerformanceFrequency")),
		tick: func() int64 { return read(counter) },
	}
}

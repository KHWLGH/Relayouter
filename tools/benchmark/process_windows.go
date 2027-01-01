package main

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode/utf16"
	"unsafe"

	"golang.org/x/sys/windows"
)

// A private job includes renderers and short-lived indexers. Assign the main
// process before it can spawn children, and never enumerate processes by name.
type desktop struct {
	job, process windows.Handle
	pid          uint32
	gpu          gpuSampler
}

func launch(exe string, env []string, args ...string) (*desktop, error) {
	job, err := windows.CreateJobObject(nil, nil)
	if err != nil {
		return nil, err
	}
	limits := windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION{}
	limits.BasicLimitInformation.LimitFlags = windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE
	_, err = windows.SetInformationJobObject(job, windows.JobObjectExtendedLimitInformation, uintptr(unsafe.Pointer(&limits)), uint32(unsafe.Sizeof(limits)))
	if err != nil {
		windows.CloseHandle(job)
		return nil, err
	}

	slices.Sort(env)
	block := utf16.Encode([]rune(strings.Join(env, "\x00") + "\x00\x00"))
	var pi windows.ProcessInformation
	// openInTray controls startup. SW_HIDE can swallow the first tray click.
	var si windows.StartupInfo
	si.Cb = uint32(unsafe.Sizeof(si))
	flags := uint32(windows.CREATE_SUSPENDED | windows.CREATE_UNICODE_ENVIRONMENT)
	err = windows.CreateProcess(windows.StringToUTF16Ptr(exe), windows.StringToUTF16Ptr(windows.ComposeCommandLine(append([]string{exe}, args...))),
		nil, nil, false, flags, &block[0], windows.StringToUTF16Ptr(filepath.Dir(exe)), &si, &pi)
	if err != nil {
		windows.CloseHandle(job)
		return nil, err
	}
	defer windows.CloseHandle(pi.Thread)
	if err = windows.AssignProcessToJobObject(job, pi.Process); err == nil {
		_, err = windows.ResumeThread(pi.Thread)
	}
	if err != nil {
		windows.TerminateProcess(pi.Process, 1)
		windows.CloseHandle(pi.Process)
		windows.CloseHandle(job)
		return nil, err
	}
	d := &desktop{job: job, process: pi.Process, pid: pi.ProcessId}
	d.gpu.start()
	return d, nil
}

func (d *desktop) close() {
	windows.CloseHandle(d.job)
	windows.WaitForSingleObject(d.process, 5000)
	windows.CloseHandle(d.process)
	close(d.gpu.requests)
}

func (d *desktop) alive() error {
	var code uint32
	if err := windows.GetExitCodeProcess(d.process, &code); err != nil {
		return err
	}
	if code != 259 {
		return fmt.Errorf("desktop exited early (code %d)", code)
	}
	return nil
}

// Portable WebView profiles may be released shortly after the main process.
func cleanup(path string) error {
	var err error
	for range 40 {
		if err = os.RemoveAll(path); err == nil {
			return nil
		}
		time.Sleep(100 * time.Millisecond)
	}
	return err
}

type sample struct {
	Seconds                             float64
	PrivateWS, PrivateBytes, WorkingSet uint64
	Processes                           uint32
	CPU100ns, ReadBytes, WriteBytes     uint64
	GPUDedicatedBytes                   *uint64 `json:",omitempty"`
	GPUSharedBytes                      *uint64 `json:",omitempty"`
}

// PROCESS_MEMORY_COUNTERS_EX2 on amd64 and arm64.
type memoryCounters struct {
	size, pageFaults                                              uint32
	peakWS, workingSet                                            uint64
	pool                                                          [4]uint64
	pagefile, peakPagefile, privateUsage, privateWS, sharedCommit uint64
}

var processMemory = windows.NewLazySystemDLL("kernel32.dll").NewProc("K32GetProcessMemoryInfo")

func (d *desktop) snapshot(start time.Time) (sample, error) {
	var s sample
	if err := d.alive(); err != nil {
		return s, err
	}
	var ids struct {
		assigned, listed uint32
		pids             [256]uintptr
	}
	if err := windows.QueryInformationJobObject(d.job, windows.JobObjectBasicProcessIdList, uintptr(unsafe.Pointer(&ids)), uint32(unsafe.Sizeof(ids)), nil); err != nil {
		return s, err
	}
	if ids.assigned != ids.listed || ids.listed == 0 {
		return s, fmt.Errorf("incomplete job process list")
	}
	pids := ids.pids[:ids.listed]
	for _, pid := range pids {
		h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, uint32(pid))
		if err != nil {
			return s, err
		}
		var m memoryCounters
		m.size = uint32(unsafe.Sizeof(m))
		ok, _, err := processMemory.Call(uintptr(h), uintptr(unsafe.Pointer(&m)), uintptr(m.size))
		windows.CloseHandle(h)
		if ok == 0 {
			return s, err
		}
		s.PrivateWS += m.privateWS
		s.PrivateBytes += m.privateUsage
		s.WorkingSet += m.workingSet
	}
	if s.PrivateWS == 0 {
		return s, fmt.Errorf("private working set unavailable, check Windows support for PROCESS_MEMORY_COUNTERS_EX2")
	}
	// JOBOBJECT_BASIC_AND_IO_ACCOUNTING_INFORMATION counts exited children too.
	var accounting struct {
		user, kernel, periodUser, periodKernel uint64
		faults, total, active, terminated      uint32
		io                                     windows.IO_COUNTERS
	}
	if err := windows.QueryInformationJobObject(d.job, windows.JobObjectBasicAndIoAccountingInformation, uintptr(unsafe.Pointer(&accounting)), uint32(unsafe.Sizeof(accounting)), nil); err != nil {
		return s, err
	}
	s.Processes = ids.listed
	s.CPU100ns = accounting.user + accounting.kernel
	s.ReadBytes = accounting.io.ReadTransferCount
	s.WriteBytes = accounting.io.WriteTransferCount
	s.Seconds = time.Since(start).Seconds()
	s.GPUDedicatedBytes, s.GPUSharedBytes = d.gpu.sample(pids)
	return s, nil
}

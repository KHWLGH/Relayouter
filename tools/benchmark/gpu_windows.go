package main

import (
	"slices"
	"strconv"
	"strings"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	pdh        = windows.NewLazySystemDLL("pdh.dll")
	pdhOpen    = pdh.NewProc("PdhOpenQueryW")
	pdhAdd     = pdh.NewProc("PdhAddEnglishCounterW")
	pdhCollect = pdh.NewProc("PdhCollectQueryData")
	pdhRead    = pdh.NewProc("PdhGetRawCounterArrayW")
	pdhClose   = pdh.NewProc("PdhCloseQuery")
)

type gpuSampler struct {
	requests chan gpuRequest
	buf      []byte
}

type gpuRequest struct {
	pids  []uintptr
	reply chan gpuUsage
}

type gpuUsage struct {
	dedicated, shared *uint64
}

// Registering the first PDH counter can take hundreds of milliseconds.
func (g *gpuSampler) start() {
	g.requests = make(chan gpuRequest)
	go g.run()
}

func (g *gpuSampler) sample(pids []uintptr) (*uint64, *uint64) {
	// Skip unavailable or busy providers. A late reply belongs only to this
	// snapshot and must never block the sampler or appear in the next one.
	reply := make(chan gpuUsage, 1)
	select {
	case g.requests <- gpuRequest{pids, reply}:
	default:
		return nil, nil
	}
	select {
	case usage := <-reply:
		return usage.dedicated, usage.shared
	case <-time.After(20 * time.Millisecond):
		return nil, nil
	}
}

// One query per desktop. Wildcards pick up new renderer processes.
func (g *gpuSampler) run() {
	for _, proc := range []*windows.LazyProc{pdhOpen, pdhAdd, pdhCollect, pdhRead, pdhClose} {
		if proc.Find() != nil {
			return
		}
	}
	var query uintptr
	if status, _, _ := pdhOpen.Call(0, 0, uintptr(unsafe.Pointer(&query))); status != 0 {
		return
	}
	defer pdhClose.Call(query)
	add := func(path string) uintptr {
		var counter uintptr
		name := windows.StringToUTF16Ptr(path)
		if status, _, _ := pdhAdd.Call(query, uintptr(unsafe.Pointer(name)), 0, uintptr(unsafe.Pointer(&counter))); status != 0 {
			return 0
		}
		return counter
	}
	dedicated := add(`\GPU Process Memory(*)\Dedicated Usage`)
	shared := add(`\GPU Process Memory(*)\Shared Usage`)
	if dedicated == 0 && shared == 0 {
		return
	}
	for req := range g.requests {
		var usage gpuUsage
		if status, _, _ := pdhCollect.Call(query); status == 0 {
			usage.dedicated = g.bytes(dedicated, req.pids)
			usage.shared = g.bytes(shared, req.pids)
		}
		req.reply <- usage
	}
}

// PDH_RAW_COUNTER_ITEM_W on amd64 and arm64. Both counters report bytes
// directly in FirstValue, including on the first collection.
type gpuItem struct {
	name          *uint16
	status        uint32
	timestamp     windows.Filetime
	first, second int64
	multiCount    uint32
}

func (g *gpuSampler) bytes(counter uintptr, pids []uintptr) *uint64 {
	if counter == 0 {
		return nil
	}
	const pdhMoreData = 0x800007D2
	const itemSize = uint32(unsafe.Sizeof(gpuItem{}))
	var size, count uint32
	read := func(buf *byte) uint32 {
		status, _, _ := pdhRead.Call(counter, uintptr(unsafe.Pointer(&size)), uintptr(unsafe.Pointer(&count)), uintptr(unsafe.Pointer(buf)))
		return uint32(status)
	}
	if read(nil) != pdhMoreData || size < itemSize || size > 16<<20 {
		return nil
	}
	if int(size) > len(g.buf) {
		g.buf = make([]byte, size)
	}
	if read(&g.buf[0]) != 0 || size > uint32(len(g.buf)) || count > size/itemSize {
		return nil
	}
	items := unsafe.Slice((*gpuItem)(unsafe.Pointer(&g.buf[0])), count)
	return gpuTotal(items, pids)
}

// Sum per-process usage across adapters. Resources mapped by multiple
// processes can be counted more than once. Keep both totals separate from RAM.
func gpuTotal(items []gpuItem, pids []uintptr) *uint64 {
	var total *uint64
	for _, item := range items {
		// pid_<decimal>_luid_<adapter>_phys_<index>
		name, ok := strings.CutPrefix(windows.UTF16PtrToString(item.name), "pid_")
		if !ok {
			continue
		}
		id, _, ok := strings.Cut(name, "_luid_")
		pid, err := strconv.ParseUint(id, 10, 32)
		if !ok || err != nil || !slices.Contains(pids, uintptr(pid)) {
			continue
		}
		// Only VALID_DATA (0) and NEW_DATA (1) can contribute to a total.
		if item.status > 1 || item.first < 0 {
			return nil
		}
		if total == nil {
			total = new(uint64)
		}
		*total += uint64(item.first)
	}
	return total
}

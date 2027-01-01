package main

import (
	"context"
	"fmt"
	"runtime"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// These trials are independent of the steady-state memory test. Both
// direct launches open Usage. EarlyTray uses each app's normal first page.
type startupRun struct {
	TrayEventMS  float64 `json:",omitempty"`
	ResponsiveMS float64
	Open         windowTiming
	Requests     *windowTiming `json:",omitempty"`
	Skipped      string        `json:",omitempty"`
}

func (r *report) startupMode() bool { return r.Mode == "Startup" || r.Mode == "EarlyTray" }

// Both Usage dashboards default to local today. The identical seed file can
// give different answers across midnight. Count the timestamps used by
// seedLedger before launching the first process. A zone transition may
// skip or repeat midnight, so constructing local midnight is unreliable.
func startupTodayRows(rows int, started, now time.Time) int {
	if !sameStartupDay(started, now) {
		return 0
	}
	count := 0
	for i := range rows {
		if sameStartupDay(started.Add(-time.Duration(i+1)*time.Second), now) {
			count++
		}
	}
	return count
}

func sameStartupDay(at, now time.Time) bool {
	y, m, d := at.In(now.Location()).Date()
	year, month, day := now.Date()
	return y == year && m == month && d == day
}

func (r *report) measureStartup(ctx context.Context, d *desktop, t *trial, class, base string, launch int64, scheme schemeState) error {
	run := new(startupRun)
	t.Startup = run
	// Do not wait for the gateway before watching direct launches. The
	// first useful window can precede the HTTP listener.
	ctx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	type ready struct {
		ms  float64
		err error
	}
	gateway := make(chan ready, 1)
	go func() {
		err := d.ready(ctx, base, t.App, r)
		ms := sinceEvent(launch)
		if err == nil {
			err = scheme.restore()
		}
		gateway <- ready{ms, err}
	}()
	waitReady := func() error {
		res := <-gateway
		t.ReadyMS = res.ms
		return res.err
	}
	start := launch
	if r.Mode == "EarlyTray" {
		if err := waitReady(); err != nil {
			return err
		}
		var err error
		for {
			start, err = d.trayEvent(class)
			if err != errNoTray || ctx.Err() != nil {
				break
			}
			time.Sleep(5 * time.Millisecond)
		}
		if err != nil {
			return err
		}
		run.TrayEventMS = 1000 * float64(start-launch) / float64(gatewayHz)
	}
	hwnd, err := d.waitVisible(ctx, class)
	if err != nil {
		cancel()
		if r.Mode == "Startup" {
			_ = waitReady()
		}
		return err
	}
	run.Open.VisibleMS = sinceEvent(start)
	var previous frame
	var area region
	if r.Mode == "Startup" {
		area = region{500, 93, 45, 18} // today's unpriced count
		if t.App == "relayouter" {
			area = region{68, 227, 95, 30} // today's calls
		}
	}
	end := run.Open.VisibleMS + float64(r.Seconds)*1000
	stop := d.observePhase(hwnd, start, &run.Open, end, area, &previous)
	for ctx.Err() == nil && sinceEvent(start) < end {
		if ok, _, _ := sendTimeout.Call(hwnd, 0, 0, 0, 2, 100, 0); ok != 0 {
			run.ResponsiveMS = sinceEvent(start)
			break
		}
		time.Sleep(2 * time.Millisecond)
	}
	if r.Mode == "Startup" {
		err = waitReady()
	}
	if err == nil {
		waitUntil(ctx, start, end)
	}
	stop()
	if err != nil {
		return err
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if run.ResponsiveMS == 0 {
		return fmt.Errorf("window did not respond")
	}
	fmt.Printf("gateway %.1f ms, visible %.1f, responsive %.1f, detail %.1f, reference %.1f, initial count %.1f, fixed count %.1f ms\n",
		t.ReadyMS, run.Open.VisibleMS, run.ResponsiveMS, run.Open.FirstDetailMS, run.Open.ContentMS, run.Open.FirstValueMS, run.Open.ValueMS)
	if r.Mode == "Startup" {
		// A fixed dwell keeps the next input outside the startup timings.
		// Validate both the display geometry and ownership before clicking.
		if at, reason := d.requestTab(hwnd, t.App, run.Open); reason != "" {
			run.Skipped = reason
			fmt.Printf("  Requests skipped (%s)\n", reason)
		} else {
			run.Requests = new(windowTiming)
			target := region{335, 224, 74, 28} // request count
			if t.App == "relayouter" {
				target = region{132, 197, 180, 25} // first row, model and provider
			}
			stop = d.observePhase(hwnd, at, run.Requests, 2500, target, &previous)
			waitUntil(ctx, at, 2500)
			stop()
			fmt.Printf("  Requests reference %.1f, data region %.1f ms\n", run.Requests.ContentMS, run.Requests.ValueMS)
		}
	}
	return d.hide(ctx, hwnd)
}

func waitUntil(ctx context.Context, start int64, ms float64) {
	select {
	case <-ctx.Done():
	case <-time.After(time.Duration((ms - sinceEvent(start)) * 1e6)):
	}
}

func (d *desktop) waitVisible(ctx context.Context, class string) (uintptr, error) {
	for {
		if err := ctx.Err(); err != nil {
			return 0, err
		}
		if err := d.alive(); err != nil {
			return 0, err
		}
		if window := d.find(0, class, true); window != 0 {
			return window, nil
		}
		time.Sleep(2 * time.Millisecond)
	}
}

func calibrated(v windowTiming) bool {
	if v.DPI < 96 {
		return false
	}
	w, h := v.Width*96/v.DPI, v.Height*96/v.DPI
	return w >= 640 && w <= 662 && h >= 584 && h <= 602
}

// WindowFromPoint includes WebView's input child. Only send messages to
// a verified descendant in this job. Never move the pointer or use global
// input. These tab centers are for the default Simplified Chinese layout.
func (d *desktop) requestTab(hwnd uintptr, app string, v windowTiming) (int64, string) {
	if !calibrated(v) || v.ValueMS == 0 {
		return 0, "missing count or uncalibrated window"
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	old, _, _ := threadDPI.Call(^uintptr(3))
	if old == 0 {
		return 0, "DPI unavailable"
	}
	defer threadDPI.Call(old)
	x, y := int32(91), int32(72)
	want := "Chrome_RenderWidgetHostHWND"
	if app == "relayouter" {
		x, y = 172, 57
		want = "MyGoSurface"
	}
	var rect windows.Rect
	if ok, _, _ := clientRect.Call(hwnd, uintptr(unsafe.Pointer(&rect))); ok == 0 || rect.Right != v.Width || rect.Bottom != v.Height {
		return 0, "window resized"
	}
	pt := struct{ X, Y int32 }{x * v.Width / 640, y * v.Height / 590}
	if ok, _, _ := clientToScreen.Call(hwnd, uintptr(unsafe.Pointer(&pt))); ok == 0 {
		return 0, "cannot locate tab"
	}
	child, _, _ := windowFromPoint.Call(uintptr(uint32(pt.X)) | uintptr(uint32(pt.Y))<<32)
	root, _, _ := ancestor.Call(child, 2)
	if root != hwnd || !d.owns(hwnd) {
		return 0, "obscured window"
	}
	var class [128]uint16
	user32.NewProc("GetClassNameW").Call(child, uintptr(unsafe.Pointer(&class[0])), uintptr(len(class)))
	if windows.UTF16ToString(class[:]) != want {
		return 0, "unexpected input surface"
	}
	var pid uint32
	windows.GetWindowThreadProcessId(windows.HWND(child), &pid)
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if err != nil {
		return 0, "input process unavailable"
	}
	defer windows.CloseHandle(h)
	var same uint32
	windows.NewLazySystemDLL("kernel32.dll").NewProc("IsProcessInJob").Call(uintptr(h), uintptr(d.job), uintptr(unsafe.Pointer(&same)))
	if same == 0 {
		return 0, "input surface outside benchmark job"
	}
	if ok, _, _ := user32.NewProc("ScreenToClient").Call(child, uintptr(unsafe.Pointer(&pt))); ok == 0 {
		return 0, "cannot locate input surface"
	}
	xy := uintptr(uint16(pt.X)) | uintptr(uint16(pt.Y))<<16
	at := readCounter(gatewayCounter)
	for _, ev := range [][2]uintptr{{0x200, 0}, {0x201, 1}, {0x202, 0}} {
		if ok, _, _ := postMessage.Call(child, ev[0], ev[1], xy); ok == 0 {
			return 0, "tab event failed"
		}
	}
	return at, ""
}

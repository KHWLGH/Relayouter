package main

import (
	"runtime"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// The external observer uses the same rule for native and WebView windows.
// It never asks either application to render (e.g. via PrintWindow).
type windowTiming struct {
	VisibleMS          float64
	FirstSampleMS      float64 `json:",omitempty"`
	ContentMS          float64 `json:",omitempty"`
	FirstDetailMS      float64 `json:",omitempty"`
	ValueMS            float64 `json:",omitempty"`
	FirstValueMS       float64 `json:",omitempty"`
	Width, Height, DPI int32
	ValidFrames        int
}

const (
	columns = 80
	lines   = 60
)

type frame struct {
	ms            float64
	width, height int32
	pixels        [columns * lines]uint32
}

func sinceEvent(start int64) float64 {
	return 1000 * float64(readCounter(gatewayCounter)-start) / float64(gatewayHz)
}

func distance(a, b uint32) int {
	d := 0
	for range 3 {
		v := int(a&255) - int(b&255)
		d = max(d, v, -v)
		a, b = a>>8, b>>8
	}
	return d
}

// Compare high-contrast pixels to the same client's end-of-phase frame.
// Ignore the outer 10% (title bars, shadows) and flat backgrounds. Blank
// or unavailable references and single-frame flashes give no timing.
func (ref *frame) matches(f *frame) bool {
	if f.ms == 0 || f.width != ref.width || f.height != ref.height {
		return false
	}
	count, matched := 0, 0
	for y := lines / 10; y < lines*9/10; y++ {
		for x := columns / 10; x < columns*9/10; x++ {
			i := y*columns + x
			for _, j := range [2]int{i + 1, i + columns} {
				if distance(ref.pixels[i], ref.pixels[j]) < 48 {
					continue
				}
				count++
				if distance(f.pixels[i], ref.pixels[i]) <= 20 && distance(f.pixels[j], ref.pixels[j]) <= 20 {
					matched++
				}
			}
		}
	}
	return count >= 32 && matched*5 >= count*4
}

func (ref *frame) firstMatch(frames []frame) float64 {
	var first float64
	for i := range frames {
		if !ref.matches(&frames[i]) {
			first = 0
		} else if first != 0 {
			return first
		} else {
			first = frames[i].ms
		}
	}
	return 0
}

var (
	gdi             = windows.NewLazySystemDLL("gdi32.dll")
	createDC        = gdi.NewProc("CreateCompatibleDC")
	deleteDC        = gdi.NewProc("DeleteDC")
	createDIB       = gdi.NewProc("CreateDIBSection")
	selectObject    = gdi.NewProc("SelectObject")
	deleteObject    = gdi.NewProc("DeleteObject")
	setStretchMode  = gdi.NewProc("SetStretchBltMode")
	stretchBlt      = gdi.NewProc("StretchBlt")
	flushGDI        = gdi.NewProc("GdiFlush")
	getDC           = user32.NewProc("GetDC")
	releaseDC       = user32.NewProc("ReleaseDC")
	clientRect      = user32.NewProc("GetClientRect")
	clientToScreen  = user32.NewProc("ClientToScreen")
	windowFromPoint = user32.NewProc("WindowFromPoint")
	ancestor        = user32.NewProc("GetAncestor")
	windowDPI       = user32.NewProc("GetDpiForWindow")
	threadDPI       = user32.NewProc("SetThreadDpiAwarenessContext")
	positionWindow  = user32.NewProc("SetWindowPos")
)

// A region is relative to the calibrated 640 x 590 client area. An
// empty region means the full window. No source pixels leave the sampler.
type region struct{ x, y, width, height int32 }

func (d *desktop) capture(hwnd, dest uintptr, pixels *[columns * lines]uint32, start int64, area region) frame {
	var rect windows.Rect
	if ok, _, _ := clientRect.Call(hwnd, uintptr(unsafe.Pointer(&rect))); ok == 0 || !d.owns(hwnd) ||
		rect.Right < columns || rect.Bottom < lines {
		return frame{}
	}
	var origin struct{ X, Y int32 }
	if ok, _, _ := clientToScreen.Call(hwnd, uintptr(unsafe.Pointer(&origin))); ok == 0 {
		return frame{}
	}
	// Discard obscured samples. WindowFromPoint takes a POINT by value
	// on both supported 64-bit architectures. WebView has child HWNDs.
	for _, x := range []int32{1, 5, 9} {
		for _, y := range []int32{1, 5, 9} {
			pt := uintptr(uint32(origin.X+x*rect.Right/10)) | uintptr(uint32(origin.Y+y*rect.Bottom/10))<<32
			child, _, _ := windowFromPoint.Call(pt)
			root, _, _ := ancestor.Call(child, 2) // GA_ROOT
			if root != hwnd {
				return frame{}
			}
		}
	}
	// A window DC can be empty for composited GPU surfaces. Read just
	// the test client rectangle from the composed desktop instead.
	src, _, _ := getDC.Call(0)
	if src == 0 {
		return frame{}
	}
	defer releaseDC.Call(0, src)
	w, h := rect.Right, rect.Bottom
	if area.width > 0 {
		origin.X += area.x * w / 640
		origin.Y += area.y * h / 590
		w, h = area.width*w/640, area.height*h/590
	}
	ok, _, _ := stretchBlt.Call(dest, 0, 0, columns, lines, src, uintptr(origin.X), uintptr(origin.Y),
		uintptr(w), uintptr(h), 0x40cc0020) // SRCCOPY | CAPTUREBLT
	flushed, _, _ := flushGDI.Call()
	if ok == 0 || flushed == 0 {
		return frame{}
	}
	return frame{sinceEvent(start), rect.Right, rect.Bottom, *pixels}
}

func (d *desktop) observe(hwnd uintptr, start int64, timing *windowTiming) func() {
	return d.observePhase(hwnd, start, timing, 2000, region{}, nil)
}

// A new observation begins at each input. A previous reference rules out
// a click that left the dashboard unchanged.
func (d *desktop) observePhase(hwnd uintptr, start int64, timing *windowTiming, untilMS float64, area region, previous *frame) func() {
	stop, done := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(done)
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		old, _, _ := threadDPI.Call(^uintptr(3)) // PER_MONITOR_AWARE_V2
		if old == 0 {
			return
		}
		defer threadDPI.Call(old)
		if !d.owns(hwnd) {
			return
		}
		// Opt-in only. Never activate, move, resize or force a window
		// visible. Do not block the observer on the UI message loop.
		const flags = 0x4000 | 0x10 | 0x02 | 0x01
		keepVisible := func() {
			if d.owns(hwnd) && windows.IsWindowVisible(windows.HWND(hwnd)) {
				positionWindow.Call(hwnd, ^uintptr(0), 0, 0, 0, 0, flags)
			}
		}
		keepVisible()
		dpi, _, _ := windowDPI.Call(hwnd)
		timing.DPI = int32(dpi)
		dest, _, _ := createDC.Call(0)
		if dest == 0 {
			return
		}
		defer deleteDC.Call(dest)
		// Top-down 32-bit BI_RGB. No bitmaps are written to disk.
		header := [10]int32{40, columns, -lines, 32<<16 | 1}
		var pixels *[columns * lines]uint32
		bitmap, _, _ := createDIB.Call(dest, uintptr(unsafe.Pointer(&header)), 0, uintptr(unsafe.Pointer(&pixels)), 0, 0)
		if bitmap == 0 {
			return
		}
		defer deleteObject.Call(bitmap)
		prev, _, _ := selectObject.Call(dest, bitmap)
		if prev == 0 || pixels == nil {
			return
		}
		defer selectObject.Call(dest, prev)
		setStretchMode.Call(dest, 3) // COLORONCOLOR
		tick := time.NewTicker(16 * time.Millisecond)
		defer tick.Stop()
		frames := make([]frame, 0, 128)
		var values, lower []frame
		// While building the first index a progress row pushes the dashboard
		// down by 42 logical pixels. Sample both positions for every client.
		// Keep each series separate so flashes cannot form a stable pair.
		overview := area.width > 0 && previous != nil && previous.ms == 0
		preview := area
		preview.y += 42
	sampling:
		for sinceEvent(start) < untilMS {
			f := d.capture(hwnd, dest, pixels, start, region{})
			frames = append(frames, f)
			if area.width > 0 {
				values = append(values, d.capture(hwnd, dest, pixels, start, area))
				if overview {
					lower = append(lower, d.capture(hwnd, dest, pixels, start, preview))
				}
			}
			if f.ms != 0 {
				if timing.ValidFrames == 0 {
					timing.FirstSampleMS = f.ms
				}
				timing.ValidFrames++
			} else if len(frames) == 3 && timing.ValidFrames == 0 {
				// A client can reset its z-order during the show event.
				// Retry once, never chase subsequent occlusion.
				keepVisible()
			}
			select {
			case <-stop:
				break sampling
			case <-tick.C:
			}
		}
		tick.Stop()
		<-stop
		ref := d.capture(hwnd, dest, pixels, start, region{})
		if !timing.measure(&ref, frames, previous) {
			return
		}
		if len(values) > 0 && calibrated(*timing) {
			value := d.capture(hwnd, dest, pixels, start, area)
			if value.width == ref.width && value.height == ref.height {
				timing.measureValue(&value, values, lower)
			}
		}
	}()
	return func() { close(stop); <-done }
}

// measure returns false for an unavailable reference or an unchanged tab.
// Detail is a startup diagnostic only, since a previous tab already has detail.
func (t *windowTiming) measure(ref *frame, samples []frame, previous *frame) bool {
	t.Width, t.Height = ref.width, ref.height
	if previous != nil {
		old := *previous
		*previous = *ref
		if old.ms > 0 {
			if old.matches(ref) || old.width != ref.width || old.height != ref.height {
				return false
			}
		} else {
			for i := 1; i < len(samples); i++ {
				a, b := &samples[i-1], &samples[i]
				if a.width == b.width && a.height == b.height && a.matches(a) && b.matches(b) {
					t.FirstDetailMS = a.ms
					break
				}
			}
		}
	}
	if !ref.matches(ref) {
		return false
	}
	t.ContentMS = ref.firstMatch(samples)
	return true
}

// Both positions must match the exact same reference in the settled view.
// Report the fixed location separately, even when a preview appeared first.
func (t *windowTiming) measureValue(ref *frame, values, lower []frame) {
	t.ValueMS = ref.firstMatch(values)
	t.FirstValueMS = t.ValueMS
	if earlier := ref.firstMatch(lower); earlier != 0 && (t.ValueMS == 0 || earlier < t.ValueMS) {
		t.FirstValueMS = earlier
	}
}

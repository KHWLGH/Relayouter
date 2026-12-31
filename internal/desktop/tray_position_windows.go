package desktop

import (
	"math"
	"unsafe"

	"github.com/egoist/mygo"
	"golang.org/x/sys/windows"
)

var (
	trayControls = windows.NewLazySystemDLL("comctl32.dll")
	subclassTray = trayControls.NewProc("SetWindowSubclass")
	removeTray   = trayControls.NewProc("RemoveWindowSubclass")
	nextTrayProc = trayControls.NewProc("DefSubclassProc")
	trayMonitor  = windows.NewLazySystemDLL("user32.dll").NewProc("GetMonitorInfoW")

	// Both registration and callbacks run on the window's UI thread.
	trayCallback uintptr
	trayPins     = make(map[uintptr]func(*trayWindowPos))
)

// WINDOWPOS passed by Windows for the duration of WM_WINDOWPOSCHANGING.
type trayWindowPos struct {
	window, after uintptr
	x, y, cx, cy  int32
	flags         uint32
}

// FitContent moves the flyout to the center of the screen when Explorer
// hides an overflow icon. OnResize runs after the surface has already drawn
// there. Change the destination as part of the same native resize instead.
func pinTrayPanel(panel *mygo.Window, display mygo.Display, anchor mygo.Point) bool {
	hwnd := panel.NativeHandle()
	var monitor struct {
		size         uint32
		screen, work windows.Rect
		flags        uint32
	}
	monitor.size = uint32(unsafe.Sizeof(monitor))
	// MyGo uses HMONITOR as the Windows display ID. Scale distances from
	// its origin, since adjacent monitors can have different DPI.
	if ok, _, _ := trayMonitor.Call(uintptr(display.ID), uintptr(unsafe.Pointer(&monitor))); ok == 0 {
		return false
	}
	pixels := func(n int) int { return int(math.Round(float64(n) * display.ScaleFactor)) }
	rect := func(r windows.Rect) mygo.Rectangle {
		return mygo.Rectangle{X: int(r.Left), Y: int(r.Top), Width: int(r.Right - r.Left), Height: int(r.Bottom - r.Top)}
	}
	screen := mygo.Display{Bounds: rect(monitor.screen), WorkArea: rect(monitor.work)}
	point := mygo.Point{
		X: screen.Bounds.X + pixels(anchor.X-display.Bounds.X),
		Y: screen.Bounds.Y + pixels(anchor.Y-display.Bounds.Y),
	}
	if trayCallback == 0 {
		trayCallback = windows.NewCallback(trayPositionProc)
	}
	if ok, _, _ := subclassTray.Call(hwnd, trayCallback, 1, 0); ok == 0 {
		return false
	}
	gap := pixels(trayGap)
	trayPins[hwnd] = func(pos *trayWindowPos) {
		size := mygo.Rectangle{Width: int(pos.cx), Height: int(pos.cy)}
		target := trayPanelBounds(screen, point, size, gap)
		pos.x, pos.y = int32(target.X), int32(target.Y)
	}
	return true
}

func trayPositionProc(hwnd, message, wp, lp, id, data uintptr) uintptr {
	const (
		wmWindowPosChanging = 0x0046
		wmNCDestroy         = 0x0082
		swpNoSize           = 0x0001
		swpNoMove           = 0x0002
	)
	switch message {
	case wmWindowPosChanging:
		if pin := trayPins[hwnd]; pin != nil && lp != 0 {
			pos := *(**trayWindowPos)(unsafe.Pointer(&lp))
			if pos.flags&swpNoSize == 0 && pos.cx > 0 && pos.cy > 0 {
				pin(pos)
				pos.flags &^= swpNoMove
			}
		}
	case wmNCDestroy:
		delete(trayPins, hwnd)
		removeTray.Call(hwnd, trayCallback, id)
	}
	result, _, _ := nextTrayProc.Call(hwnd, message, wp, lp)
	return result
}

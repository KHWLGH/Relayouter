package main

import (
	"context"
	"errors"
	"fmt"
	"hash/fnv"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

type windowRun struct {
	OpenMS, RestoreMS      float64
	First, Reopen          windowTiming
	Open, Hidden, Restored []sample
}

var (
	errNoTray   = errors.New("tray host missing")
	user32      = windows.NewLazySystemDLL("user32.dll")
	findWindow  = user32.NewProc("FindWindowExW")
	isIconic    = user32.NewProc("IsIconic")
	postMessage = user32.NewProc("PostMessageW")
	sendTimeout = user32.NewProc("SendMessageTimeoutW")
)

// Only interact with windows belonging to the launched process. Each app
// has a separate tray host, which survives disposal of its main window.
func (d *desktop) owns(window uintptr) bool {
	var pid uint32
	windows.GetWindowThreadProcessId(windows.HWND(window), &pid)
	return d.pid == pid
}

func (d *desktop) find(parent uintptr, class string, visible bool) uintptr {
	name := windows.StringToUTF16Ptr(class)
	var window uintptr
	for {
		window, _, _ = findWindow.Call(parent, window, uintptr(unsafe.Pointer(name)), 0)
		if window == 0 {
			return 0
		}
		if !d.owns(window) || windows.IsWindowVisible(windows.HWND(window)) != visible {
			continue
		}
		minimized, _, _ := isIconic.Call(window)
		if minimized == 0 {
			return window
		}
	}
}

func (d *desktop) post(window, message, id, event uintptr) error {
	if !d.owns(window) {
		return fmt.Errorf("window does not belong to benchmark PID %d", d.pid)
	}
	if ok, _, err := postMessage.Call(window, message, id, event); ok == 0 {
		return fmt.Errorf("send window event: %w", err)
	}
	return nil
}

// Post the notification-area callback instead of forcing visibility with
// ShowWindow. This runs each application's normal renderer setup and teardown.
func (d *desktop) trayEvent(class string) (int64, error) {
	const hwndMessage = ^uintptr(2)
	var host, id, message uintptr
	if class == "MyGoWindow" {
		host = d.find(0, "MyGoApp", false)
		hash := fnv.New32a()
		hash.Write([]byte("Relayouter"))
		id, message = uintptr(hash.Sum32()|1<<31), 0x8003
	} else {
		host = d.find(hwndMessage, class, false)
		message = 0x401 // Wails wmUserSystray
	}
	if host == 0 {
		return 0, errNoTray
	}
	start := readCounter(gatewayCounter)
	if err := d.post(host, message, id, 0x202); err != nil { // WM_LBUTTONUP
		return 0, err
	}
	return start, nil
}

func (d *desktop) show(ctx context.Context, class string, duration int, observe bool, timing *windowTiming, response *float64) (uintptr, []sample, error) {
	start, err := d.trayEvent(class)
	if err != nil {
		return 0, nil, err
	}
	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) {
		if err := ctx.Err(); err != nil {
			return 0, nil, err
		}
		if err := d.alive(); err != nil {
			return 0, nil, err
		}
		if window := d.find(0, class, true); window != 0 {
			if timing.VisibleMS == 0 {
				timing.VisibleMS = sinceEvent(start)
				// Observe in parallel so a busy message loop cannot hold up
				// screen sampling. Stop before sending the close event.
				if observe {
					defer d.observe(window, start, timing)()
				}
			}
			// WM_NULL confirms the window thread is answering messages.
			// It cannot tell us when WebView or MyGo has finished painting.
			if ok, _, _ := sendTimeout.Call(window, 0, 0, 0, 2, 100, 0); ok != 0 {
				*response = sinceEvent(start)
				fmt.Printf("  visible %.1f ms, responsive %.1f ms\n", timing.VisibleMS, *response)
				samples, err := d.samplePhase(ctx, class, true, time.Now(), duration)
				return window, samples, err
			}
		}
		time.Sleep(2 * time.Millisecond)
	}
	return 0, nil, fmt.Errorf("%s did not become visible and responsive", class)
}

func (d *desktop) hide(ctx context.Context, window uintptr) error {
	if err := d.post(window, 0x10, 0, 0); err != nil { // WM_CLOSE
		return err
	}
	deadline := time.Now().Add(5 * time.Second)
	for d.owns(window) && windows.IsWindowVisible(windows.HWND(window)) {
		if err := ctx.Err(); err != nil {
			return err
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("close did not return the window to the tray")
		}
		time.Sleep(10 * time.Millisecond)
	}
	return d.alive()
}

func (d *desktop) windowCycle(ctx context.Context, class, mode string, observe bool, w *windowRun) error {
	openSeconds, hiddenSeconds := 10, 70
	if mode == "Quick" {
		openSeconds, hiddenSeconds = 5, 5
	}
	window, samples, err := d.show(ctx, class, openSeconds, observe, &w.First, &w.OpenMS)
	w.Open = samples
	if err != nil {
		return err
	}
	if err := d.hide(ctx, window); err != nil {
		return err
	}
	w.Hidden, err = d.samplePhase(ctx, class, false, time.Now(), hiddenSeconds)
	if err != nil {
		return err
	}
	window, w.Restored, err = d.show(ctx, class, 5, observe, &w.Reopen, &w.RestoreMS)
	if err != nil {
		return err
	}
	return d.hide(ctx, window)
}

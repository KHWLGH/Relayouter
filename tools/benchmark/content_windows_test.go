package main

import "testing"

func TestContentTimingRequiresTwoMatchingSamples(t *testing.T) {
	ref := frame{ms: 5000, width: 1200, height: 1000}
	for i := range ref.pixels {
		if i%2 == 0 {
			ref.pixels[i] = 0xffffff
		}
	}
	blank := frame{ms: 1, width: ref.width, height: ref.height}
	flash, moved, first, second := ref, ref, ref, ref
	flash.ms, moved.ms, first.ms, second.ms = 10, 25, 40, 55
	moved.width++
	// A blinking cursor and tiny color differences should not force a miss.
	first.pixels[len(first.pixels)/2+columns/2] = 0
	for i := range second.pixels {
		second.pixels[i] ^= 0x0a0a0a
	}
	if got := ref.firstMatch([]frame{blank, flash, {}, flash, moved, first, second}); got != first.ms {
		t.Fatalf("first stable sample = %v, want %v", got, first.ms)
	}
	if blank.firstMatch([]frame{blank, blank}) != 0 || ref.firstMatch([]frame{blank, flash}) != 0 {
		t.Fatal("reported content for an empty reference or isolated flash")
	}
}

func TestContentTimingIgnoresWindowChrome(t *testing.T) {
	ref := frame{ms: 100, width: 900, height: 600}
	for i := range columns * 4 {
		if i%2 == 0 {
			ref.pixels[i] = 0xff0000
		}
	}
	if ref.matches(&ref) {
		t.Fatal("title bar alone qualified as content")
	}
}

func TestStartupDetailAndChangedTab(t *testing.T) {
	view := frame{ms: 120, width: 1294, height: 1186}
	for i := range view.pixels {
		if i%2 == 0 {
			view.pixels[i] = 0xffffff
		}
	}
	flash, early, next, first, second := view, view, view, view, view
	for i := range early.pixels {
		early.pixels[i] ^= 0xffffff
		next.pixels[i] ^= 0xffffff
	}
	flash.ms, early.ms, next.ms, first.ms, second.ms = 1, 22, 40, 56, 71
	var previous frame
	open := windowTiming{DPI: 192}
	if !open.measure(&view, []frame{flash, {}, early, next, first, second}, &previous) ||
		!calibrated(open) || open.FirstDetailMS != early.ms || open.ContentMS != first.ms {
		t.Fatalf("startup = %+v", open)
	}
	for _, ref := range []frame{view, {}, {width: view.width + 1, height: view.height, ms: 250, pixels: early.pixels}} {
		prev := previous
		var tab windowTiming
		if tab.measure(&ref, []frame{ref, ref}, &prev) || tab.ContentMS != 0 {
			t.Fatal("reported a tab switch for unchanged, covered or resized content")
		}
	}
	var tab windowTiming
	if !tab.measure(&early, []frame{first, second, early, next}, &previous) || tab.ContentMS != early.ms || tab.FirstDetailMS != 0 {
		t.Fatalf("changed tab = %+v", tab)
	}
}

func TestRequestInputRequiresCalibratedLayoutAndValue(t *testing.T) {
	for _, v := range []windowTiming{
		{DPI: 192, Width: 1294, Height: 1186},
		{DPI: 0, Width: 647, Height: 593, ValueMS: 80},
		{DPI: 96, Width: 800, Height: 590, ValueMS: 80},
		{DPI: 192, Width: 1294, Height: 960, ValueMS: 80},
	} {
		if _, reason := (*desktop)(nil).requestTab(0, "relayouter", v); reason != "missing count or uncalibrated window" {
			t.Fatalf("accepted invalid view %+v", v)
		}
	}
}

func TestPreviewAndFinalCountLocations(t *testing.T) {
	ref := frame{ms: 5000, width: 1294, height: 1186}
	for i := 0; i < len(ref.pixels); i += 2 {
		ref.pixels[i] = 0xffffff
	}
	v1, v2, p1, p2 := ref, ref, ref, ref
	v1.ms, v2.ms, p1.ms, p2.ms = 2400, 2416, 900, 916
	for _, tc := range []struct {
		normal, lower []frame
		first, final  float64
	}{
		{[]frame{v1, v2}, []frame{p1, p2}, 900, 2400},
		{[]frame{p1, p2}, []frame{v1, v2}, 900, 900},
		{[]frame{v1, v2}, []frame{p1, {}, p2}, 2400, 2400},
		{[]frame{v1}, []frame{p1}, 0, 0},
		{nil, []frame{p1, p2}, 900, 0},
	} {
		var timing windowTiming
		timing.measureValue(&ref, tc.normal, tc.lower)
		if timing.FirstValueMS != tc.first || timing.ValueMS != tc.final {
			t.Fatalf("first/final %v/%v, want %v/%v", timing.FirstValueMS, timing.ValueMS, tc.first, tc.final)
		}
	}
}

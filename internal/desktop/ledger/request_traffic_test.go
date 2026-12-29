package ledger

import (
	"testing"
	"time"

	"github.com/yetone/magpie/internal/gateway"
)

func TestLiveTrafficWindow(t *testing.T) {
	var meter trafficMeter
	start := time.Now()
	sample := func(second, up, down, busy, wantUp, wantDown int, active bool) {
		t.Helper()
		meter.record(start.Add(time.Duration(second)*time.Second), gateway.Traffic{Up: int64(up), Down: int64(down)}, busy)
		if meter.active != active || active && (meter.rate.Up != int64(wantUp) || meter.rate.Down != int64(wantDown)) {
			t.Fatalf("second %d active=%v rate=%+v", second, meter.active, meter.rate)
		}
	}
	sample(0, 2000, 500, 1, 0, 0, false)
	sample(1, 2300, 500, 1, 300, 0, true)
	sample(2, 2300, 800, 1, 150, 150, true)
	sample(3, 2300, 800, 0, 100, 100, true)
	sample(4, 2300, 800, 0, 0, 100, true)
	sample(5, 2300, 800, 0, 0, 0, false)
	sample(6, 2300, 800, 1, 0, 0, true)
	sample(7, 4, 6, 1, 0, 0, false)
	sample(13, 4200, 7000, 0, 0, 0, false)
}

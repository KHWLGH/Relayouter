//go:build !windows

package desktop

import (
	"testing"
	"time"
)

func newBenchUIClock(_ *testing.T) benchUIClock {
	base := time.Now()
	return benchUIClock{
		name: "time.Since",
		hz:   int64(time.Second),
		tick: func() int64 { return time.Since(base).Nanoseconds() },
	}
}

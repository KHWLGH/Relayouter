package mygoview

import (
	"os"

	"github.com/egoist/mygo/internal/gpu/d3d11/device"
)

func hardwareDevice() acquireDevice {
	if os.Getenv("MYGO_GPU") == "0" {
		return nil
	}
	return func() func() {
		lease, err := device.AcquireOnGPU()
		if err != nil {
			return nil
		}
		return lease.Release
	}
}

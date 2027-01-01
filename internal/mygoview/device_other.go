//go:build !windows

package mygoview

func hardwareDevice() acquireDevice { return nil }

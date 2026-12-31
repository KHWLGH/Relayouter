//go:build !windows

package main

import "time"

const clockName = "time.Since"

func tick() time.Time                 { return time.Now() }
func elapsedNS(start time.Time) int64 { return time.Since(start).Nanoseconds() }

//go:build !windows

package main

import "time"

func startClock() time.Time             { return time.Now() }
func elapsedMS(start time.Time) float64 { return float64(time.Since(start)) / 1e6 }

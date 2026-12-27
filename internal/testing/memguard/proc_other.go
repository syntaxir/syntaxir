//go:build !darwin && !linux

package main

import "errors"

var errUnsupported = errors.New("memguard measures memory on macOS and Linux only")

func footprint(int) (uint64, error)        { return 0, errUnsupported }
func processes() ([]proc, error)           { return nil, errUnsupported }
func gone(error) bool                      { return false }
func setID(int, error) bool                { return false }
func startTime(int) uint64                 { return 0 }
func machine() (m machineState, err error) { return m, errUnsupported }

func runExec(string, []string) int  { fatalf("%v", errUnsupported); return 125 }
func runWatch(int, string, int) int { fatalf("%v", errUnsupported); return 125 }
func runQuit(string, string) int    { fatalf("%v", errUnsupported); return 125 }

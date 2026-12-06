//go:build !windows

package main

import (
	"os"
	"path/filepath"
	"strconv"
	"syscall"
	"time"
)

func processAlive(pid int) bool {
	if pid <= 0 {
		return false
	}
	proc, err := os.FindProcess(pid)
	if err != nil {
		return false
	}
	return proc.Signal(syscall.Signal(0)) == nil
}

func processExe(pid int) string {
	if pid <= 0 {
		return ""
	}
	link, err := os.Readlink("/proc/" + strconv.Itoa(pid) + "/exe")
	if err != nil {
		return ""
	}
	return link
}

func isOwnProcess(pid int, exePath string) bool {
	got := processExe(pid)
	if got == "" || exePath == "" {
		return false
	}
	return got == exePath || filepath.Base(got) == filepath.Base(exePath)
}

func processName(pid int) string {
	if pid <= 0 {
		return ""
	}
	return filepath.Base(processExe(pid))
}

func terminate(pid int) bool {
	proc, err := os.FindProcess(pid)
	if err != nil {
		return false
	}
	if err := proc.Signal(syscall.SIGTERM); err != nil {
		return false
	}
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if !processAlive(pid) {
			return true
		}
		time.Sleep(100 * time.Millisecond)
	}
	_ = proc.Signal(syscall.SIGKILL)
	time.Sleep(200 * time.Millisecond)
	return !processAlive(pid)
}

// isSystemProcess: true untuk PID sistem yang tidak boleh di-kill.
func isSystemProcess(pid int) bool { return pid <= 4 }

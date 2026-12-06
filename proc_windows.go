//go:build windows

package main

import (
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"golang.org/x/sys/windows"
)

func processAlive(pid int) bool {
	if pid <= 0 {
		return false
	}
	out, err := exec.Command("tasklist", "/FI", "PID eq "+strconv.Itoa(pid), "/FO", "CSV", "/NH").Output()
	if err != nil {
		return false
	}
	return strings.Contains(string(out), strconv.Itoa(pid))
}

func processExe(pid int) string {
	out, err := exec.Command("wmic", "process", "where", "ProcessId="+strconv.Itoa(pid), "get", "ExecutablePath", "/value").Output()
	if err != nil {
		return ""
	}
	for _, line := range strings.Split(string(out), "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "ExecutablePath=") {
			return strings.TrimPrefix(line, "ExecutablePath=")
		}
	}
	return ""
}

func processName(pid int) string {
	out, err := exec.Command("tasklist", "/FI", "PID eq "+strconv.Itoa(pid), "/FO", "CSV", "/NH").Output()
	if err != nil {
		return ""
	}
	fields := strings.Split(strings.TrimSpace(string(out)), ",")
	if len(fields) == 0 {
		return ""
	}
	return strings.Trim(fields[0], `"`)
}

func isOwnProcess(pid int, exePath string) bool {
	got := processExe(pid)
	if got != "" && exePath != "" {
		if strings.EqualFold(got, exePath) ||
			strings.EqualFold(filepath.Base(got), filepath.Base(exePath)) {
			return true
		}
	}
	name := strings.ToLower(processName(pid))
	return strings.Contains(name, "zigma")
}

func terminate(pid int) bool {
	if err := exec.Command("taskkill", "/PID", strconv.Itoa(pid), "/T", "/F").Run(); err != nil {
		return false
	}
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if !processAlive(pid) {
			return true
		}
		time.Sleep(150 * time.Millisecond)
	}
	return !processAlive(pid)
}

// isSystemProcess: true untuk PID sistem (session 0 / SYSTEM) yang tidak boleh di-kill.
func isSystemProcess(pid int) bool {
	if pid <= 4 {
		return true
	}
	// Token user session 0 = layanan/sistem.
	var token windows.Token
	if err := windows.OpenProcessToken(windows.Handle(uintptr(pid)), windows.TOKEN_QUERY, &token); err != nil {
		// Tidak bisa buka token: kemungkinan proses sistem/protected.
		return true
	}
	defer token.Close()
	session, err := token.GetTokenUser()
	if err != nil {
		return true
	}
	sid := session.User.Sid
	if sid == nil {
		return true
	}
	// S-1-5-18 (LocalSystem), S-1-5-19 (LocalService), S-1-5-20 (NetworkService)
	account, _, _, err := sid.LookupAccount("")
	if err != nil {
		return true
	}
	switch account {
	case "SYSTEM", "LOCAL SERVICE", "NETWORK SERVICE":
		return true
	}
	return false
}

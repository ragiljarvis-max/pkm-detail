package main

import (
	"fmt"
	"os"
	"path/filepath"
)

var (
	dataDir  string
	portPath string
	logPath  string
)

func resolvePaths(flagData string) error {
	if flagData != "" {
		dataDir = flagData
	} else if dir := portableDir(); dir != "" {
		dataDir = dir
	} else if dir, err := os.UserConfigDir(); err == nil {
		dataDir = filepath.Join(dir, AppName)
	} else {
		return fmt.Errorf("tidak bisa menentukan folder data")
	}
	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		return fmt.Errorf("gagal membuat folder data: %w", err)
	}
	portPath = filepath.Join(dataDir, AppName+".port")
	logPath = filepath.Join(dataDir, AppName+".log")
	return nil
}

func portableDir() string {
	exe, err := os.Executable()
	if err != nil {
		return ""
	}
	if resolved, err := filepath.EvalSymlinks(exe); err == nil {
		exe = resolved
	}
	dir := filepath.Dir(exe)
	probe := filepath.Join(dir, "."+AppName+"-write-test")
	if err := os.WriteFile(probe, nil, 0o644); err != nil {
		return ""
	}
	_ = os.Remove(probe)
	return filepath.Join(dir, "data")
}

//go:build !windows

package main

import (
	"os"
	"os/exec"
	"path/filepath"
)

var wmClass = AppName

func openWindow(url string) bool {
	profile := filepath.Join(dataDir, "browser-profile")
	_ = os.MkdirAll(profile, 0o755)
	if _, err := os.Stat(filepath.Join(profile, "First Run")); err != nil {
		_ = os.WriteFile(filepath.Join(profile, "First Run"), nil, 0o644)
	}

	candidates := []string{
		"google-chrome", "google-chrome-stable", "chromium", "chromium-browser",
		"microsoft-edge", "microsoft-edge-stable", "brave-browser", "vivaldi",
	}
	for _, name := range candidates {
		path, err := exec.LookPath(name)
		if err != nil {
			continue
		}
		cmd := exec.Command(path,
			"--app="+url,
			"--window-size=1280,860",
			"--class="+wmClass,
			"--user-data-dir="+profile,
			"--disable-component-update",
			"--disable-background-networking",
			"--no-first-run",
			"--no-default-browser-check",
		)
		if err := cmd.Start(); err == nil {
			return true
		}
	}
	if path, err := exec.LookPath("xdg-open"); err == nil {
		if err := exec.Command(path, url).Start(); err == nil {
			return true
		}
	}
	return false
}

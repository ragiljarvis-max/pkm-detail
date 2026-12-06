//go:build windows

// window_windows.go — jendela aplikasi memakai Chrome/Edge mode --app
// (BUKAN WebView2). Binary dibangun -H=windowsgui sehingga tak ada jendela
// konsol; window --app ini satu-satunya yang tampil.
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
		"chrome.exe", "google-chrome", "google-chrome-stable",
		"msedge.exe", "microsoft-edge", "microsoft-edge-stable",
		"chromium.exe", "chromium", "chromium-browser",
		"brave.exe", "brave-browser", "vivaldi.exe", "vivaldi",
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
	if err := exec.Command("rundll32", "url.dll,FileProtocolHandler", url).Start(); err == nil {
		return true
	}
	return false
}

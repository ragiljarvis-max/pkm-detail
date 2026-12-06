package main

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"time"
)

type portInfo struct {
	Port      int    `json:"port"`
	PID       int    `json:"pid"`
	Token     string `json:"token"`
	Exe       string `json:"exe"`
	StartedAt string `json:"started_at"`
	Version   string `json:"version"`
}

type healthInfo struct {
	App     string `json:"app"`
	Version string `json:"version"`
	PID     int    `json:"pid"`
	Token   string `json:"token"`
}

func newToken() string {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return fmt.Sprintf("%d", time.Now().UnixNano())
	}
	return hex.EncodeToString(b)
}

func writePortInfo(info portInfo) error {
	b, err := json.MarshalIndent(info, "", "  ")
	if err != nil {
		return err
	}
	tmp := portPath + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, portPath)
}

func readPortInfo() (portInfo, bool) {
	var info portInfo
	b, err := os.ReadFile(portPath)
	if err != nil {
		return info, false
	}
	if err := json.Unmarshal(b, &info); err != nil {
		return info, false
	}
	return info, true
}

func removePortInfo() {
	_ = os.Remove(portPath)
}

func probeHealth(port int) (healthInfo, bool) {
	client := &http.Client{Timeout: 800 * time.Millisecond}
	resp, err := client.Get(fmt.Sprintf("http://127.0.0.1:%d/healthz", port))
	if err != nil {
		return healthInfo{}, false
	}
	defer resp.Body.Close()
	var h healthInfo
	if err := json.NewDecoder(resp.Body).Decode(&h); err != nil {
		return healthInfo{}, false
	}
	if h.App != AppName {
		return healthInfo{}, false
	}
	return h, true
}

func pid() int { return os.Getpid() }

func exePath() string {
	exe, err := os.Executable()
	if err != nil {
		return ""
	}
	if resolved, err := filepath.EvalSymlinks(exe); err == nil {
		return resolved
	}
	return exe
}

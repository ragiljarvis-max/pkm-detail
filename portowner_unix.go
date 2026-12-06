//go:build !windows

// portowner_unix.go — cari PID pemilik port LISTEN via /proc/net/tcp{,6}.
package main

import (
	"bufio"
	"fmt"
	"os"
	"strconv"
	"strings"
)

// portOwnerPID: PID proses dengan socket TCP LISTEN di port (hex 4 digit), 0 bila tidak ada.
func portOwnerPID(port int) int {
	want := fmt.Sprintf("%04X", port)
	for _, path := range []string{"/proc/net/tcp", "/proc/net/tcp6"} {
		pid := scanTCPTable(path, want)
		if pid > 0 {
			return pid
		}
	}
	return 0
}

func scanTCPTable(path, wantHex string) int {
	f, err := os.Open(path)
	if err != nil {
		return 0
	}
	defer f.Close()

	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "sl") {
			continue
		}
		// Format: sl local_address remote_address st ... inode
		fields := strings.Fields(line)
		if len(fields) < 10 {
			continue
		}
		local := fields[1] // "HEXIP:HEXPORT"
		st := fields[3]    // 0A = LISTEN
		if st != "0A" {
			continue
		}
		if !strings.HasSuffix(strings.ToUpper(local), ":"+wantHex) {
			continue
		}
		inode, err := strconv.ParseUint(fields[9], 10, 64)
		if err != nil {
			continue
		}
		if pid := pidOfInode(inode); pid > 0 {
			return pid
		}
	}
	return 0
}

// pidOfInode: cari PID yang punya fd socket dengan inode ini.
func pidOfInode(inode uint64) int {
	target := fmt.Sprintf("socket:[%d]", inode)
	entries, err := os.ReadDir("/proc")
	if err != nil {
		return 0
	}
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		pid, err := strconv.Atoi(e.Name())
		if err != nil {
			continue
		}
		fdDir := fmt.Sprintf("/proc/%d/fd", pid)
		fds, err := os.ReadDir(fdDir)
		if err != nil {
			continue
		}
		for _, fd := range fds {
			link, err := os.Readlink(fdDir + "/" + fd.Name())
			if err != nil {
				continue
			}
			if link == target {
				return pid
			}
		}
	}
	return 0
}

// portOwnerName: nama exe proses pemilik port, "" bila tidak diketahui.
func portOwnerName(pid int) string {
	if pid <= 0 {
		return ""
	}
	if b, err := os.Readlink(fmt.Sprintf("/proc/%d/exe", pid)); err == nil && b != "" {
		return b
	}
	if b, err := os.ReadFile(fmt.Sprintf("/proc/%d/comm", pid)); err == nil {
		return strings.TrimSpace(string(b))
	}
	return ""
}

// portOwnerDeskripsi: teks siap-tampil "app (PID n)".
func portOwnerDeskripsi(port int) string {
	pid := portOwnerPID(port)
	if pid == 0 {
		return ""
	}
	name := portOwnerName(pid)
	if name == "" {
		name = fmt.Sprintf("PID %d", pid)
	}
	return fmt.Sprintf("%s (PID %d)", shortName(name), pid)
}

func shortName(p string) string {
	if i := strings.LastIndexByte(p, '/'); i >= 0 {
		return p[i+1:]
	}
	return p
}

//go:build windows

// portowner_windows.go — cari PID pemilik koneksi TCP LISTEN pada sebuah port
// via GetExtendedTcpTable (iphlpapi), lalu namanya via QueryFullProcessImageName.
package main

import (
	"fmt"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	udpTableErr = iota // placeholder agar konstanta tcp yang relevan jelas
)

const (
	tcpTableOwnerPIDListener = 3 // TCP_TABLE_OWNER_PID_LISTENER
	afINET                   = 2
)

type mibTcpRowOwnerPid struct {
	State      uint32
	LocalAddr  uint32
	LocalPort  uint32
	RemoteAddr uint32
	RemotePort uint32
	OwningPid  uint32
}

var (
	iphlpapi           = windows.NewLazySystemDLL("iphlpapi.dll")
	procGetExtTcpTable = iphlpapi.NewProc("GetExtendedTcpTable")
	kernel32           = windows.NewLazySystemDLL("kernel32.dll")
	procOpenProcess    = kernel32.NewProc("OpenProcess")
	procCloseHandle    = kernel32.NewProc("CloseHandle")
)

// portOwnerPID mengembalikan PID proses yang LISTEN di port (IPv4), 0 bila tidak ada.
func portOwnerPID(port int) int {
	// Ukuran buffer: coba 32KB, tumbuh bila tidak cukup.
	size := uint32(32 * 1024)
	buf := make([]byte, size)
	for {
		ret, _, err := procGetExtTcpTable.Call(
			uintptr(unsafe.Pointer(&buf[0])),
			unsafe.Sizeof(size),
			0, // bOrder=false
			afINET,
			tcpTableOwnerPIDListener,
			0, // reserved
		)
		if ret == 0 { // NO_ERROR
			break
		}
		if ret == 122 { // ERROR_INSUFFICIENT_BUFFER
			nsz := *(*uint32)(unsafe.Pointer(&buf[0]))
			if nsz <= size {
				nsz = size * 2
			}
			size = nsz
			buf = make([]byte, size)
			continue
		}
		_ = err
		return 0
	}

	if len(buf) < 4 {
		return 0
	}
	n := *(*uint32)(unsafe.Pointer(&buf[0]))
	rowSz := uint32(unsafe.Sizeof(mibTcpRowOwnerPid{}))
	want := uint32(htons(uint16(port)))
	for i := uint32(0); i < n && 4+i*rowSz+rowSz <= uint32(len(buf)); i++ {
		row := (*mibTcpRowOwnerPid)(unsafe.Pointer(&buf[4+i*rowSz]))
		if row.LocalPort == want && row.OwningPid != 0 {
			return int(row.OwningPid)
		}
	}
	return 0
}

func htons(p uint16) uint16 {
	return p<<8 | p>>8
}

// portOwnerName: nama exe proses pemilik port, "" bila tidak diketahui.
func portOwnerName(pid int) string {
	if pid <= 0 {
		return ""
	}
	h, _, err := procOpenProcess.Call(
		0x1000, // PROCESS_QUERY_LIMITED_INFORMATION
		0,
		uintptr(pid),
	)
	if h == 0 {
		_ = err
		return ""
	}
	defer procCloseHandle.Call(h)
	buf := make([]uint16, 512)
	n := uint32(len(buf))
	if err := windows.QueryFullProcessImageName(windows.Handle(h), 0, &buf[0], &n); err != nil || n == 0 {
		return ""
	}
	return windows.UTF16ToString(buf[:n])
}

// portOwnerDeskripsi: teks siap-tampil "app.exe (PID n)".
func portOwnerDeskripsi(port int) string {
	pid := portOwnerPID(port)
	if pid == 0 {
		return ""
	}
	name := portOwnerName(pid)
	if name == "" {
		name = processName(pid)
	}
	if name == "" {
		name = fmt.Sprintf("PID %d", pid)
	}
	return fmt.Sprintf("%s (PID %d)", shortName(name), pid)
}

func shortName(p string) string {
	for i := len(p) - 1; i >= 0; i-- {
		if p[i] == '\\' || p[i] == '/' {
			return p[i+1:]
		}
	}
	return p
}

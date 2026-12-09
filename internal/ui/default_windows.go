//go:build windows

package ui

import (
	"os"
	"path/filepath"
	"syscall"
	"unsafe"
)

var (
	defaultParentShell32 = syscall.NewLazyDLL("shell32.dll")
	defaultParentOle32   = syscall.NewLazyDLL("ole32.dll")
	procSHGetKnownFolderPath = defaultParentShell32.NewProc("SHGetKnownFolderPath")
	procCoTaskMemFree        = defaultParentOle32.NewProc("CoTaskMemFree")
)

type knownFolderGUID struct {
	Data1 uint32
	Data2 uint16
	Data3 uint16
	Data4 [8]byte
}

// FOLDERID_Documents {FDD39AD0-238F-46AF-ADB4-6C85480369C7}
var documentsFolderID = knownFolderGUID{
	Data1: 0xFDD39AD0,
	Data2: 0x238F,
	Data3: 0x46AF,
	Data4: [8]byte{0xAD, 0xB4, 0x6C, 0x85, 0x48, 0x03, 0x69, 0xC7},
}

// defaultParent 返回用户「文档」库的真实路径（可能被 OneDrive 重定向），
// 取不到时退回 ~/Documents。它是引导页的默认上级目录，不是程序自身目录。
func defaultParent() string {
	var p uintptr
	r, _, _ := procSHGetKnownFolderPath.Call(
		uintptr(unsafe.Pointer(&documentsFolderID)), 0, 0, uintptr(unsafe.Pointer(&p)))
	if r == 0 && p != 0 {
		defer procCoTaskMemFree.Call(p)
		buf := (*[1 << 16]uint16)(unsafe.Pointer(p))[:]
		n := 0
		for n < len(buf) && buf[n] != 0 {
			n++
		}
		if s := syscall.UTF16ToString(buf[:n]); s != "" {
			return s
		}
	}
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return ""
	}
	return filepath.Join(home, "Documents")
}

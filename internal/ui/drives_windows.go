//go:build windows

package ui

import "syscall"

var procGetLogicalDrives = syscall.NewLazyDLL("kernel32.dll").NewProc("GetLogicalDrives")

func listDrives() []string {
	mask, _, _ := procGetLogicalDrives.Call()
	var out []string
	for i := uint(0); i < 26; i++ {
		if mask&(uintptr(1)<<i) != 0 {
			out = append(out, string(rune('A'+i))+":\\")
		}
	}
	return out
}

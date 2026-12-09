//go:build !windows

package main

// 非 Windows 平台没有托盘；起完服务后阻塞即可。
func runTray(url, dir string, onExit func()) {
	select {}
}

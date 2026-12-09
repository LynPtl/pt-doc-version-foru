//go:build windows

// Package wincon 处理 Windows 控制台的编码小事。
//
// 默认中文窗口是 936（GBK），而 Go 永远输出 UTF-8；不切码页的话
// 「已启动：…」「请先填名字」这些提示在 cmd 窗口里就是乱码。
package wincon

import (
	"os"

	"golang.org/x/sys/windows"
)

// UseUTF8 把控制台输出码页切到 65001。
//
// 只在标准输出确实是控制台时动手：重定向到文件/管道时保持原样，
// 免得改掉调用方对编码的假设。
func UseUTF8() {
	if !isConsole(os.Stdout) {
		return
	}
	_ = windows.SetConsoleOutputCP(65001)
}

func isConsole(f *os.File) bool {
	if f == nil {
		return false
	}
	var mode uint32
	return windows.GetConsoleMode(windows.Handle(f.Fd()), &mode) == nil
}

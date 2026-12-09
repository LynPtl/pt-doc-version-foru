//go:build windows

package main

import "golang.org/x/sys/windows"

// alert 弹一个系统错误对话框：GUI 子系统没有控制台，用户只能从这里看到原因。
func alert(msg string) {
	caption, err := windows.UTF16PtrFromString("我的文档 · 存档")
	if err != nil {
		return
	}
	text, err := windows.UTF16PtrFromString(msg)
	if err != nil {
		return
	}
	_, _ = windows.MessageBox(0, text, caption, windows.MB_ICONERROR|windows.MB_OK)
}



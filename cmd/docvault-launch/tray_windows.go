//go:build windows

package main

import (
	"fmt"
	"runtime"
	"syscall"
	"time"
	"unsafe"

	"pt-doc-version-foru/internal/ui"
)

// 托盘图标：地址对话框关掉后，服务继续在后台跑；用户从托盘菜单退出。
// 没有托盘的话，GUI 程序没有窗口，只能去任务管理器结束，对文员不友好。

const (
	wmTray          = 0x8001
	wmRButtonUp     = 0x0205
	wmLButtonDblClk = 0x0203
	wmContextMenu   = 0x007B
	wmNull          = 0x0000

	nifMessage = 0x1
	nifIcon    = 0x2
	nifTip     = 0x4
	nimAdd     = 0
	nimDelete  = 2
	trayID     = 1

	idTrayOpen   = 2001
	idTrayFolder = 2004
	idTrayCopy   = 2002
	idTrayExit   = 2003

	mfString       = 0x0
	mfSeparator    = 0x800
	tpmRightButton = 0x0002
	tpmReturnCmd   = 0x0100
)

var (
	shell32 = syscall.NewLazyDLL("shell32.dll")

	procShellNotifyIconW   = shell32.NewProc("Shell_NotifyIconW")
	procLoadIconW          = user32.NewProc("LoadIconW")
	procCreatePopupMenu    = user32.NewProc("CreatePopupMenu")
	procAppendMenuW        = user32.NewProc("AppendMenuW")
	procTrackPopupMenu     = user32.NewProc("TrackPopupMenu")
	procDestroyMenu        = user32.NewProc("DestroyMenu")
	procGetCursorPos       = user32.NewProc("GetCursorPos")
	procPostMessageW       = user32.NewProc("PostMessageW")
	procRegisterWindowMsgW = user32.NewProc("RegisterWindowMessageW")

	trayProcCB = syscall.NewCallback(trayProc)

	trayURL           string
	trayDir           string
	trayExit          func()
	trayNID           notifyIconData
	taskbarCreatedMsg uint32
)

type notifyIconData struct {
	cbSize           uint32
	hWnd             uintptr
	uID              uint32
	uFlags           uint32
	uCallbackMessage uint32
	hIcon            uintptr
	szTip            [128]uint16
	dwState          uint32
	dwStateMask      uint32
	szInfo           [256]uint16
	uVersion         uint32
	szInfoTitle      [64]uint16
	dwInfoFlags      uint32
	guidItem         [16]byte
	hBalloonIcon     uintptr
}

// runTray 显示托盘图标并跑消息循环，直到用户选「退出」。退出后调 onExit 停服务。
func runTray(url, dir string, onExit func()) {
	// 窗口、Shell_NotifyIcon 和消息循环必须落在同一个 OS 线程上，否则托盘回调
	// 收不到，图标也可能添加失败。
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	trayURL = url
	trayDir = dir
	trayExit = onExit

	hInst, _, _ := procGetModuleHandleW.Call(0)
	className, _ := syscall.UTF16PtrFromString("DocvaultTrayWindow")
	title, _ := syscall.UTF16PtrFromString("我的文档 · 存档")
	cursor, _, _ := procLoadCursorW.Call(0, 32512)
	wc := wndClassEx{
		cbSize:        uint32(unsafe.Sizeof(wndClassEx{})),
		lpfnWndProc:   trayProcCB,
		hInstance:     hInst,
		hCursor:       cursor,
		lpszClassName: className,
	}
	procRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc)))
	hwnd, _, _ := procCreateWindowExW.Call(
		0,
		uintptr(unsafe.Pointer(className)),
		uintptr(unsafe.Pointer(title)),
		0, 0, 0, 0, 0, 0, 0, hInst, 0,
	)
	if hwnd == 0 {
		alert("托盘图标创建失败；服务仍在运行，可用任务管理器结束「启动.exe」。")
		select {}
	}

	created, _ := syscall.UTF16PtrFromString("TaskbarCreated")
	taskbarCreatedMsg = uint32(mustCall(procRegisterWindowMsgW, uintptr(unsafe.Pointer(created))))
	addTrayIcon(hwnd)
	note("托盘已启动")

	var m windowMsg
	for {
		r, _, _ := procGetMessageW.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0)
		if int32(r) <= 0 {
			break
		}
		procTranslateMessage.Call(uintptr(unsafe.Pointer(&m)))
		procDispatchMessageW.Call(uintptr(unsafe.Pointer(&m)))
	}
	removeTrayIcon()
	if trayExit != nil {
		trayExit()
	}
}

func mustCall(proc *syscall.LazyProc, args ...uintptr) uintptr {
	r, _, _ := proc.Call(args...)
	return r
}

func addTrayIcon(hwnd uintptr) {
	icon := loadAppIcon()
	nid := notifyIconData{
		cbSize:           uint32(unsafe.Sizeof(notifyIconData{})),
		hWnd:             hwnd,
		uID:              trayID,
		uFlags:           nifMessage | nifIcon | nifTip,
		uCallbackMessage: wmTray,
		hIcon:            icon,
	}
	setTip(nid.szTip[:], "我的文档 · 存档（运行中）")
	trayNID = nid
	for i := range 3 {
		r, _, e := procShellNotifyIconW.Call(nimAdd, uintptr(unsafe.Pointer(&trayNID)))
		if r != 0 {
			note("托盘图标已创建")
			return
		}
		note(fmt.Sprintf("托盘图标创建失败（第 %d 次）：hwnd=%x icon=%x err=%v", i+1, hwnd, icon, e))
		time.Sleep(500 * time.Millisecond)
	}
}

// loadAppIcon loads the icon resource embedded by rsrc (ID 1). If the resource
// is missing, fall back to the generic application icon.
func loadAppIcon() uintptr {
	hInst, _, _ := procGetModuleHandleW.Call(0)
	icon, _, _ := procLoadIconW.Call(hInst, 1)
	if icon == 0 {
		icon, _, _ = procLoadIconW.Call(0, 32512) // IDI_APPLICATION
	}
	return icon
}

func removeTrayIcon() {
	procShellNotifyIconW.Call(nimDelete, uintptr(unsafe.Pointer(&trayNID)))
}

// setTip 把字符串写进固定长度的 UTF-16 缓冲。
func setTip(dst []uint16, s string) {
	u, _ := syscall.UTF16FromString(s)
	n := copy(dst, u)
	if n < len(dst) {
		dst[n] = 0
	}
}

func trayProc(hwnd, msg, wparam, lparam uintptr) uintptr {
	if taskbarCreatedMsg != 0 && msg == uintptr(taskbarCreatedMsg) {
		addTrayIcon(hwnd)
		return 0
	}
	switch msg {
	case wmTray:
		switch lparam & 0xffff {
		case wmRButtonUp, wmContextMenu:
			showTrayMenu(hwnd)
		case wmLButtonDblClk:
			ui.OpenURL(trayURL)
		}
		return 0
	case wmCommand:
		switch wparam & 0xffff {
		case idTrayOpen:
			ui.OpenURL(trayURL)
		case idTrayFolder:
			ui.OpenFolder(trayDir)
		case idTrayCopy:
			copyText(trayURL)
		case idTrayExit:
			procDestroyWindow.Call(hwnd)
		}
		return 0
	case wmDestroy:
		procPostQuitMessage.Call(0)
		return 0
	}
	r, _, _ := procDefWindowProcW.Call(hwnd, msg, wparam, lparam)
	return r
}

func showTrayMenu(hwnd uintptr) {
	menu, _, _ := procCreatePopupMenu.Call()
	if menu == 0 {
		return
	}
	defer procDestroyMenu.Call(menu)

	open, _ := syscall.UTF16PtrFromString("打开页面")
	folder, _ := syscall.UTF16PtrFromString("打开文档目录")
	copyAddr, _ := syscall.UTF16PtrFromString("复制地址")
	exit, _ := syscall.UTF16PtrFromString("退出")
	procAppendMenuW.Call(menu, mfString, idTrayOpen, uintptr(unsafe.Pointer(open)))
	procAppendMenuW.Call(menu, mfString, idTrayFolder, uintptr(unsafe.Pointer(folder)))
	procAppendMenuW.Call(menu, mfString, idTrayCopy, uintptr(unsafe.Pointer(copyAddr)))
	procAppendMenuW.Call(menu, mfSeparator, 0, 0)
	procAppendMenuW.Call(menu, mfString, idTrayExit, uintptr(unsafe.Pointer(exit)))

	procSetForegroundWin.Call(hwnd)
	var pt struct{ X, Y int32 }
	procGetCursorPos.Call(uintptr(unsafe.Pointer(&pt)))
	cmd, _, _ := procTrackPopupMenu.Call(menu, tpmRightButton|tpmReturnCmd,
		uintptr(pt.X), uintptr(pt.Y), 0, hwnd, 0)
	procPostMessageW.Call(hwnd, wmNull, 0, 0)

	switch cmd {
	case idTrayOpen:
		ui.OpenURL(trayURL)
	case idTrayFolder:
		ui.OpenFolder(trayDir)
	case idTrayCopy:
		copyText(trayURL)
	case idTrayExit:
		procDestroyWindow.Call(hwnd)
	}
}

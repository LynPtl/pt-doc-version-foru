//go:build windows

package main

import (
	"syscall"
	"unsafe"
)

// 只干一件事的小窗口：地址放在只读编辑框里，另给一个「复制地址」按钮。
//
// 不用 MessageBox：Windows 的消息框按 Ctrl+C 会把标题、按钮和分隔线一起复制，
// 粘到浏览器里不能用。编辑框里只有地址，Ctrl+C 或按钮复制出来就是干净的 URL。

const (
	wmSetFont   = 0x0030
	wmCommand   = 0x0111
	wmClose     = 0x0010
	wmDestroy   = 0x0002
	emSetSel    = 0x00B1
	wsChild     = 0x40000000
	wsVisible   = 0x10000000
	wsTabStop   = 0x00010000
	wsCaption   = 0x00C00000
	wsSysMenu   = 0x00080000
	wsMinimize  = 0x00020000
	wsExEdge    = 0x00000200
	esReadOnly  = 0x00000800
	esAutoHScroll = 0x00000080
	cwUseDefault = 0x80000000
	swShow       = 5
	cfUnicode    = 13
	gmemMoveable = 0x0002
	gmemZeroInit = 0x0040

	idCopy  = 1001
	idClose = 1002
)

var (
	user32   = syscall.NewLazyDLL("user32.dll")
	kernel32 = syscall.NewLazyDLL("kernel32.dll")
	gdi32    = syscall.NewLazyDLL("gdi32.dll")

	procRegisterClassExW  = user32.NewProc("RegisterClassExW")
	procCreateWindowExW   = user32.NewProc("CreateWindowExW")
	procDefWindowProcW    = user32.NewProc("DefWindowProcW")
	procDestroyWindow     = user32.NewProc("DestroyWindow")
	procPostQuitMessage   = user32.NewProc("PostQuitMessage")
	procGetMessageW       = user32.NewProc("GetMessageW")
	procTranslateMessage  = user32.NewProc("TranslateMessage")
	procDispatchMessageW  = user32.NewProc("DispatchMessageW")
	procShowWindow        = user32.NewProc("ShowWindow")
	procUpdateWindow      = user32.NewProc("UpdateWindow")
	procSetForegroundWin  = user32.NewProc("SetForegroundWindow")
	procSetFocus          = user32.NewProc("SetFocus")
	procSendMessageW      = user32.NewProc("SendMessageW")
	procSetWindowTextW    = user32.NewProc("SetWindowTextW")
	procLoadCursorW       = user32.NewProc("LoadCursorW")
	procOpenClipboard     = user32.NewProc("OpenClipboard")
	procCloseClipboard    = user32.NewProc("CloseClipboard")
	procEmptyClipboard    = user32.NewProc("EmptyClipboard")
	procSetClipboardData  = user32.NewProc("SetClipboardData")

	procGetModuleHandleW = kernel32.NewProc("GetModuleHandleW")
	procGlobalAlloc      = kernel32.NewProc("GlobalAlloc")
	procGlobalLock       = kernel32.NewProc("GlobalLock")
	procGlobalUnlock     = kernel32.NewProc("GlobalUnlock")
	procGlobalFree       = kernel32.NewProc("GlobalFree")
	procRtlMoveMemory    = kernel32.NewProc("RtlMoveMemory")

	procGetStockObject = gdi32.NewProc("GetStockObject")

	addressProcCB = syscall.NewCallback(addressProc)

	addressURL    string
	addressStatus uintptr
)

type wndClassEx struct {
	cbSize        uint32
	style         uint32
	lpfnWndProc   uintptr
	cbClsExtra    int32
	cbWndExtra    int32
	hInstance     uintptr
	hIcon         uintptr
	hCursor       uintptr
	hbrBackground uintptr
	lpszMenuName  *uint16
	lpszClassName *uint16
	hIconSm       uintptr
}

type windowMsg struct {
	hwnd     uintptr
	message  uint32
	wParam   uintptr
	lParam   uintptr
	time     uint32
	pt       struct{ X, Y int32 }
	lPrivate uint32
}

func showAddress(url string) {
	addressURL = url
	hInst, _, _ := procGetModuleHandleW.Call(0)
	className, _ := syscall.UTF16PtrFromString("DocvaultAddressWindow")
	title, _ := syscall.UTF16PtrFromString("我的文档 · 页面地址")
	cursor, _, _ := procLoadCursorW.Call(0, 32512) // IDC_ARROW
	icon := loadAppIcon()
	wc := wndClassEx{
		cbSize:        uint32(unsafe.Sizeof(wndClassEx{})),
		lpfnWndProc:   addressProcCB,
		hInstance:     hInst,
		hIcon:         icon,
		hCursor:       cursor,
		hbrBackground: 6, // COLOR_WINDOW + 1
		lpszClassName: className,
		hIconSm:       icon,
	}
	procRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc)))

	hwnd, _, _ := procCreateWindowExW.Call(
		0,
		uintptr(unsafe.Pointer(className)),
		uintptr(unsafe.Pointer(title)),
		uintptr(wsCaption|wsSysMenu|wsMinimize),
		cwUseDefault, cwUseDefault, 660, 220,
		0, 0, hInst, 0,
	)
	if hwnd == 0 {
		alert("打不开地址对话框")
		return
	}

	label := control(hInst, "STATIC", "在浏览器里打开下面的地址：", wsChild|wsVisible, 0, 16, 14, 620, 20, hwnd, 0)
	edit := control(hInst, "EDIT", url, wsChild|wsVisible|wsTabStop|esReadOnly|esAutoHScroll, wsExEdge, 16, 38, 620, 26, hwnd, 1003)
	hint := control(hInst, "STATIC", "按 Ctrl+C 复制，或点「复制地址」", wsChild|wsVisible, 0, 16, 70, 620, 20, hwnd, 0)
	copyBtn := control(hInst, "BUTTON", "复制地址", wsChild|wsVisible|wsTabStop, 0, 16, 100, 120, 32, hwnd, idCopy)
	closeBtn := control(hInst, "BUTTON", "关闭", wsChild|wsVisible|wsTabStop, 0, 146, 100, 100, 32, hwnd, idClose)
	addressStatus = hint

	font, _, _ := procGetStockObject.Call(17) // DEFAULT_GUI_FONT
	for _, h := range []uintptr{label, edit, hint, copyBtn, closeBtn} {
		procSendMessageW.Call(h, wmSetFont, font, 1)
	}

	procShowWindow.Call(hwnd, swShow)
	procUpdateWindow.Call(hwnd)
	procSetForegroundWin.Call(hwnd)
	procSetFocus.Call(edit)
	procSendMessageW.Call(edit, emSetSel, 0, ^uintptr(0))

	var m windowMsg
	for {
		r, _, _ := procGetMessageW.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0)
		if int32(r) <= 0 {
			break
		}
		procTranslateMessage.Call(uintptr(unsafe.Pointer(&m)))
		procDispatchMessageW.Call(uintptr(unsafe.Pointer(&m)))
	}
	addressStatus = 0
	addressURL = ""
}

func control(hInst uintptr, class, text string, style, exStyle uint32, x, y, w, h, parent, id uintptr) uintptr {
	c, _ := syscall.UTF16PtrFromString(class)
	t, _ := syscall.UTF16PtrFromString(text)
	hwnd, _, _ := procCreateWindowExW.Call(
		uintptr(exStyle),
		uintptr(unsafe.Pointer(c)),
		uintptr(unsafe.Pointer(t)),
		uintptr(style),
		x, y, w, h,
		parent, id, hInst, 0,
	)
	return hwnd
}

func addressProc(hwnd, msg, wparam, lparam uintptr) uintptr {
	switch msg {
	case wmCommand:
		switch int(wparam & 0xffff) {
		case idCopy:
			if copyText(addressURL) {
				setWindowText(addressStatus, "已复制，去浏览器地址栏按 Ctrl+V。")
			} else {
				setWindowText(addressStatus, "复制失败：请在上面的地址框里按 Ctrl+C。")
			}
			return 0
		case idClose:
			procDestroyWindow.Call(hwnd)
			return 0
		}
	case wmClose:
		procDestroyWindow.Call(hwnd)
		return 0
	case wmDestroy:
		procPostQuitMessage.Call(0)
		return 0
	}
	r, _, _ := procDefWindowProcW.Call(hwnd, msg, wparam, lparam)
	return r
}

func setWindowText(hwnd uintptr, text string) {
	if hwnd == 0 {
		return
	}
	p, _ := syscall.UTF16PtrFromString(text)
	procSetWindowTextW.Call(hwnd, uintptr(unsafe.Pointer(p)))
}

func copyText(text string) bool {
	u, err := syscall.UTF16FromString(text)
	if err != nil {
		return false
	}
	if r, _, _ := procOpenClipboard.Call(0); r == 0 {
		return false
	}
	defer procCloseClipboard.Call()
	procEmptyClipboard.Call()
	h, _, _ := procGlobalAlloc.Call(gmemMoveable|gmemZeroInit, uintptr(len(u)*2))
	if h == 0 {
		return false
	}
	p, _, _ := procGlobalLock.Call(h)
	if p == 0 {
		procGlobalFree.Call(h)
		return false
	}
	// 目标内存是 GlobalLock 返回的，用 RtlMoveMemory 写，避免 uintptr → unsafe.Pointer
	// 这种会被 go vet 标成可能误用的转换。
	procRtlMoveMemory.Call(p, uintptr(unsafe.Pointer(&u[0])), uintptr(len(u)*2))
	procGlobalUnlock.Call(h)
	if r, _, _ := procSetClipboardData.Call(cfUnicode, h); r == 0 {
		procGlobalFree.Call(h)
		return false
	}
	return true
}

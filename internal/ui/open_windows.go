//go:build windows

package ui

// Windows 上用 explorer 打开目录，并把目标窗口提到前台。
// 之前用 rundll32/explorer 启动，窗口经常落在浏览器后面，用户以为没反应。

import (
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"
	"unsafe"
)

var (
	user32 = syscall.NewLazyDLL("user32.dll")

	procAllowSetForegroundWindow = user32.NewProc("AllowSetForegroundWindow")
	procEnumWindows              = user32.NewProc("EnumWindows")
	procGetClassNameW            = user32.NewProc("GetClassNameW")
	procBringWindowToTop         = user32.NewProc("BringWindowToTop")
	procSetFocus                 = user32.NewProc("SetFocus")
	procGetWindowTextW           = user32.NewProc("GetWindowTextW")
	procIsWindowVisible          = user32.NewProc("IsWindowVisible")
	procShowWindow               = user32.NewProc("ShowWindow")
	procSetForegroundWindow      = user32.NewProc("SetForegroundWindow")
	procGetForegroundWindow      = user32.NewProc("GetForegroundWindow")
	procGetWindowThreadProcessID = user32.NewProc("GetWindowThreadProcessId")
	procAttachThreadInput        = user32.NewProc("AttachThreadInput")
	procSwitchToThisWindow       = user32.NewProc("SwitchToThisWindow")
	procSetWindowPos             = user32.NewProc("SetWindowPos")
	procKeybdEvent               = user32.NewProc("keybd_event")
)

func openFolderImpl(dir string) error {
	// 允许新窗口抢前台；否则 explorer 经常落在浏览器后面。
	procAllowSetForegroundWindow.Call(uintptr(0xFFFFFFFF))
	if err := exec.Command("explorer.exe", dir).Start(); err != nil {
		return err
	}
	go bringToFrontSoon(dir, "CabinetWClass")
	return nil
}

// bringToFrontSoon 等窗口出来后按标题找到它，再还原并切到前台。
func bringToFrontSoon(path, class string) {
	keys := windowKeys(path)
	for range 30 {
		for _, k := range keys {
			if bringToFront(k, class) {
				return
			}
		}
		time.Sleep(80 * time.Millisecond)
	}
}

func windowKeys(path string) []string {
	base := filepath.Base(path)
	keys := []string{base}
	if ext := filepath.Ext(base); ext != "" {
		keys = append(keys, strings.TrimSuffix(base, ext))
	}
	return keys
}

type findWindow struct {
	keys  []string
	class string
	hwnd  uintptr
}

func enumWindowsProc(hwnd, lparam uintptr) uintptr {
	ctx := (*findWindow)(unsafe.Pointer(lparam))
	if v, _, _ := procIsWindowVisible.Call(hwnd); v == 0 {
		return 1
	}
	if ctx.class != "" {
		var cbuf [256]uint16
		n, _, _ := procGetClassNameW.Call(hwnd, uintptr(unsafe.Pointer(&cbuf[0])), uintptr(len(cbuf)))
		if n == 0 || !strings.EqualFold(syscall.UTF16ToString(cbuf[:n]), ctx.class) {
			return 1
		}
	}
	var buf [512]uint16
	n, _, _ := procGetWindowTextW.Call(hwnd, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
	if n == 0 {
		return 1
	}
	title := strings.ToLower(syscall.UTF16ToString(buf[:n]))
	for _, k := range ctx.keys {
		if strings.Contains(title, strings.ToLower(k)) {
			ctx.hwnd = hwnd
			return 0
		}
	}
	return 1
}

var enumCallback = syscall.NewCallback(enumWindowsProc)

func bringToFront(keyword, class string) bool {
	ctx := &findWindow{keys: []string{keyword}, class: class}
	procEnumWindows.Call(enumCallback, uintptr(unsafe.Pointer(ctx)))
	if ctx.hwnd == 0 {
		return false
	}
	procShowWindow.Call(ctx.hwnd, 9) // SW_RESTORE
	procBringWindowToTop.Call(ctx.hwnd)
	// 先压到最上面，过一会儿再取消，避免抢不到焦点时又沉下去。
	const swp = 0x0001 | 0x0002 | 0x0040                          // NOSIZE | NOMOVE | SHOWWINDOW
	procSetWindowPos.Call(ctx.hwnd, ^uintptr(0), 0, 0, 0, 0, swp) // HWND_TOPMOST
	go func() {
		time.Sleep(1500 * time.Millisecond)
		procSetWindowPos.Call(ctx.hwnd, ^uintptr(1), 0, 0, 0, 0, swp) // HWND_NOTOPMOST
	}()

	// 直接 SetForegroundWindow 会被前台锁拦住；先挂到当前前台线程上。
	fg, _, _ := procGetForegroundWindow.Call()
	fgThread, _, _ := procGetWindowThreadProcessID.Call(fg, 0)
	targetThread, _, _ := procGetWindowThreadProcessID.Call(ctx.hwnd, 0)
	if fgThread != 0 && targetThread != 0 && fgThread != targetThread {
		procAttachThreadInput.Call(fgThread, targetThread, 1)
		procSetFocus.Call(ctx.hwnd)
		procKeybdEvent.Call(0x12, 0, 0, 0) // ALT down：绕过前台锁
		procKeybdEvent.Call(0x12, 0, 2, 0) // ALT up
		procSetForegroundWindow.Call(ctx.hwnd)
		procAttachThreadInput.Call(fgThread, targetThread, 0)
	} else {
		procKeybdEvent.Call(0x12, 0, 0, 0)
		procKeybdEvent.Call(0x12, 0, 2, 0)
		procSetForegroundWindow.Call(ctx.hwnd)
	}
	procSwitchToThisWindow.Call(ctx.hwnd, 1)
	return true
}

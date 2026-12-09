//go:build windows

package ui

// Windows 上用 explorer 打开目录，并把目标窗口提到前台。
// 之前用 rundll32/explorer 启动，窗口经常落在浏览器后面，用户以为没反应。

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"time"
	"unsafe"
)

const (
	assocStrExecutable = 2      // ASSOCSTR_EXECUTABLE
	assocfIsProtocol   = 0x1000 // ASSOCF_IS_PROTOCOL
)

var (
	user32   = syscall.NewLazyDLL("user32.dll")
	kernel32 = syscall.NewLazyDLL("kernel32.dll")

	shlwapi              = syscall.NewLazyDLL("shlwapi.dll")
	procAssocQueryString = shlwapi.NewProc("AssocQueryStringW")

	procAllowSetForegroundWindow = user32.NewProc("AllowSetForegroundWindow")
	procEnumWindows              = user32.NewProc("EnumWindows")
	procGetClassNameW            = user32.NewProc("GetClassNameW")
	procBringWindowToTop         = user32.NewProc("BringWindowToTop")
	procSetFocus                 = user32.NewProc("SetFocus")
	procGetWindowTextW           = user32.NewProc("GetWindowTextW")
	procIsWindowVisible          = user32.NewProc("IsWindowVisible")
	procShowWindow               = user32.NewProc("ShowWindow")
	procSetForegroundWindow      = user32.NewProc("SetForegroundWindow")
	procSetActiveWindow          = user32.NewProc("SetActiveWindow")
	procGetForegroundWindow      = user32.NewProc("GetForegroundWindow")
	procGetCurrentThreadId       = kernel32.NewProc("GetCurrentThreadId")
	procPeekMessageW             = user32.NewProc("PeekMessageW")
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

// openURLImpl 打开地址（启动器和「打开页面」共用）。
//
// 先问系统关联拿到默认浏览器的 exe，再直接启动它：这台机器的 http 关联指向
// 已卸载的 Edge（AssocQueryString 返回 ERROR_NO_ASSOCIATION），交给 rundll32
// 只会弹「打开方式」之类的框。关联不可用时按 Firefox → Chrome → Edge 兜底。
func openURLImpl(u string) error {
	procAllowSetForegroundWindow.Call(uintptr(0xFFFFFFFF))
	if exe := browserForURL(u); exe != "" {
		cmd := exec.Command(exe, u)
		cmd.Dir = neutralDir()
		return cmd.Start()
	}
	cmd := exec.Command("rundll32", "url.dll,FileProtocolHandler", u)
	cmd.Dir = neutralDir()
	return cmd.Start()
}

func browserForURL(u string) string {
	proto := "http"
	if strings.HasPrefix(strings.ToLower(u), "https://") {
		proto = "https"
	}
	if exe := defaultBrowserExe(proto); exe != "" {
		return exe
	}
	return installedBrowserExe()
}

// defaultBrowserExe 用 AssocQueryString 查协议的实际处理程序；没有关联时返回空。
func defaultBrowserExe(proto string) string {
	p, err := syscall.UTF16PtrFromString(proto)
	if err != nil {
		return ""
	}
	buf := make([]uint16, 1024)
	n := uint32(len(buf))
	hr := assocQueryString(p, buf, &n)
	if hr == 1 && n > uint32(len(buf)) { // S_FALSE：缓冲区不够，按返回长度重试
		buf = make([]uint16, n)
		n = uint32(len(buf))
		hr = assocQueryString(p, buf, &n)
	}
	if hr != 0 {
		return ""
	}
	path := strings.Trim(syscall.UTF16ToString(buf), "\"")
	if st, err := os.Stat(path); err != nil || st.IsDir() {
		return ""
	}
	return path
}

func assocQueryString(proto *uint16, buf []uint16, n *uint32) uintptr {
	hr, _, _ := procAssocQueryString.Call(
		uintptr(assocfIsProtocol),
		uintptr(assocStrExecutable),
		uintptr(unsafe.Pointer(proto)),
		0,
		uintptr(unsafe.Pointer(&buf[0])),
		uintptr(unsafe.Pointer(n)),
	)
	return hr
}

// installedBrowserExe 在关联坏掉时找一台装着的浏览器；Firefox 优先。
func installedBrowserExe() string {
	var roots []string
	for _, k := range []string{"ProgramFiles", "ProgramFiles(x86)", "LOCALAPPDATA"} {
		if v := os.Getenv(k); v != "" {
			roots = append(roots, v)
		}
	}
	for _, rel := range []string{
		`Mozilla Firefox\firefox.exe`,
		`Google\Chrome\Application\chrome.exe`,
		`Microsoft\Edge\Application\msedge.exe`,
	} {
		for _, root := range roots {
			p := filepath.Join(root, rel)
			if st, err := os.Stat(p); err == nil && !st.IsDir() {
				return p
			}
		}
	}
	return ""
}

// neutralDir 给子进程一个不会锁住工作区的当前目录。
func neutralDir() string {
	if d := os.Getenv("SystemRoot"); d != "" {
		return d
	}
	return os.TempDir()
}

// bringToFrontSoon 等窗口出来后按标题找到它，再还原并切到前台。
func bringToFrontSoon(path, class string) {
	keys := windowKeys(path)
	// Explorer 可能过一会儿才把窗口建出来；多等几秒，别早早放弃。
	for range 80 {
		for _, k := range keys {
			if bringToFront(k, class) {
				return
			}
		}
		time.Sleep(80 * time.Millisecond)
	}
}

func windowKeys(path string) []string {
	// 完整路径优先：同名文件夹（比如用户自己的「我的文档」）不会抢错窗口。
	keys := []string{path}
	base := filepath.Base(path)
	if base != path {
		keys = append(keys, base)
	}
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

	// 前台锁：必须把「执行这里的线程」挂到当前前台线程上，而不是把前台挂到
	// 目标线程上；否则 SetForegroundWindow 仍然会被忽略，窗口只到最上层但没焦点。
	// 线程不能在调用之间漂移，所以锁住当前 OS 线程。
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	// AttachThreadInput 要求调用线程有消息队列；HTTP handler 的线程不一定有。
	var pm [64]byte
	procPeekMessageW.Call(uintptr(unsafe.Pointer(&pm)), 0, 0, 0, 0) // PM_NOREMOVE

	fg, _, _ := procGetForegroundWindow.Call()
	curThread, _, _ := procGetCurrentThreadId.Call()
	fgThread, _, _ := procGetWindowThreadProcessID.Call(fg, 0)
	targetThread, _, _ := procGetWindowThreadProcessID.Call(ctx.hwnd, 0)
	attachedCaller := false
	attachedTarget := false
	if fgThread != 0 && fgThread != curThread {
		if r, _, _ := procAttachThreadInput.Call(curThread, fgThread, 1); r != 0 {
			attachedCaller = true
		}
	}
	// 同时把前台线程挂到目标线程上：只挂一边在部分机器上仍会被前台锁忽略。
	if fgThread != 0 && targetThread != 0 && fgThread != targetThread {
		if r, _, _ := procAttachThreadInput.Call(fgThread, targetThread, 1); r != 0 {
			attachedTarget = true
		}
	}
	procKeybdEvent.Call(0x12, 0, 0, 0) // ALT down：绕过前台锁
	procKeybdEvent.Call(0x12, 0, 2, 0) // ALT up
	procSetForegroundWindow.Call(ctx.hwnd)
	procSetActiveWindow.Call(ctx.hwnd)
	procSetFocus.Call(ctx.hwnd)
	if attachedTarget {
		procAttachThreadInput.Call(fgThread, targetThread, 0)
	}
	if attachedCaller {
		procAttachThreadInput.Call(curThread, fgThread, 0)
	}
	procSwitchToThisWindow.Call(ctx.hwnd, 1)
	return true
}

package ui

import (
	"errors"
	"os"
	"path/filepath"
	"strings"

	"pt-doc-version-foru/internal/app"
)

// Open 打开工作目录；如果还没初始化，返回的是引导模式的服务器
// （页面上填名字和邮箱就地建库，不需要命令行）。
//
// 命令行 `docvault ui` 和双击用的「启动.exe」都走这里，保证两条入口行为一致。
func Open(root string) (*Server, error) {
	abs, err := filepath.Abs(root)
	if err != nil {
		return nil, err
	}
	a, err := app.Open(abs)
	if err == nil {
		return New(a), nil
	}
	if !uninitialized(abs) {
		// 状态文件在、但读不出来：多半是坏了。不要去覆盖它，如实报错。
		return nil, err
	}
	// 这里只是「上级文件夹」，真正的存档可能是它下面新建的「我的文档」；
	// 上次在页面里选过位置的话，直接打开那个子目录。
	if pinned := PinnedRoot(abs); pinned != "" {
		if a, err := app.Open(pinned); err == nil {
			return New(a), nil
		}
	}
	return NewSetup(abs), nil
}

// uninitialized 判断工作目录里还没有 .docvault/state.json。
func uninitialized(root string) bool {
	_, err := os.Stat(filepath.Join(root, stateDirName, stateFileName))
	return errors.Is(err, os.ErrNotExist)
}

// pinFile 记住「用户在页面上把存档放到哪儿了」，下次双击 启动.exe 直接用它。
func pinFile(base string) string {
	return filepath.Join(base, stateDirName, "target")
}

// PinnedRoot 返回上次在页面上选定的存档目录；没有就返回空串。
func PinnedRoot(base string) string {
	raw, err := os.ReadFile(pinFile(base))
	if err != nil {
		return ""
	}
	dir := strings.TrimSpace(string(raw))
	if dir == "" || !filepath.IsAbs(dir) {
		return ""
	}
	if !uninitialized(dir) { // 还认得出来是个已初始化的存档才认
		return dir
	}
	return ""
}

// PinRoot 记住这个存档目录（只写在启动器所在目录，不进存档本身）。
func PinRoot(base, dir string) error {
	if err := os.MkdirAll(filepath.Join(base, stateDirName), 0o755); err != nil {
		return err
	}
	return os.WriteFile(pinFile(base), []byte(dir), 0o600)
}

// OpenURL 用系统默认浏览器打开地址；失败就当没发生（打不开也不该拦住启动）。
func OpenURL(u string) {
	_ = openURLImpl(u)
}

// OpenFolder 在资源管理器里打开并尽量前置目录（启动器托盘菜单用）。
func OpenFolder(dir string) {
	_ = openFolderImpl(dir)
}

// Hits 返回页面被打开过多少次。
//
// 启动器开完浏览器会盯一会儿这个数：一直是 0 就说明浏览器没把页面打开
// （进程卡住、被安全软件拦、默认浏览器坏了），这时它会把地址用对话框给用户。
func (s *Server) Hits() int64 { return s.hits.Load() }

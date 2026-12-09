// 启动.exe：给文员双击用的入口，编译成 GUI 子系统（没有控制台窗口）。
//
// 它只做两件事：起本机服务；用对话框把页面地址交给用户（只放地址，不自动打开
// 浏览器）。浏览器、默认关联、profile 锁在用户机器上什么都可能出问题，自动
// 打开只会添乱——由用户在任意浏览器里粘地址，兼容性最好。
//
// 为什么不再用 启动.bat：cmd 的默认代码页是 936，而 Go 永远输出 UTF-8，
// 中文必然乱码；bat 里再写多行 if(...) 还可能被多字节编码搞到解析失败。
// 这里没有控制台，出错就用系统对话框说中文，编码问题从根上不存在。
// 再双击一次不会「端口被占用」，而是把已开着页面的地址再给一次。
package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"pt-doc-version-foru/internal/ui"
)

// port 是本机页面端口；改了要同步 README 和 docs。
const port = 8787

// session 记下这次运行的端口和访问密钥，供下次双击复用。
type session struct {
	Port int    `json:"port"`
	Key  string `json:"key"`
}

func main() {
	// --no-open：只起服务，不弹地址提示。给自动化和排查用。
	noOpen := false
	for _, a := range os.Args[1:] {
		if a == "--no-open" {
			noOpen = true
		}
	}
	defer func() {
		if r := recover(); r != nil {
			note("崩溃：" + fmt.Sprint(r))
			alert("启动失败：" + fmt.Sprint(r))
		}
	}()
	if err := run(noOpen); err != nil {
		note("出错：" + err.Error())
		alert(err.Error())
	}
}

func run(noOpen bool) error {
	root, err := workdir()
	if err != nil {
		note("取工作目录失败：" + err.Error())
		return err
	}
	note("启动，工作目录 " + root)

	// 会话文件放在「上级目录」里：存档可能是它下面的「我的文档」子目录，
	// 这样服务重启/换页后，下一次双击仍能找到正在运行的页面和旧密钥。
	base := sessionBase()
	if base == "" {
		base = root
	}

	// 上一次的页面还开着：把地址再给一次，不再抢端口，也不碰浏览器。
	if url := liveURL(base); url != "" {
		note("发现已有页面：" + url)
		if noOpen {
			note("按 --no-open 启动：不弹地址提示")
			return nil
		}
		showAddress(url)
		return nil
	}

	// 复用上次的页面密钥：同一存档的地址跨重启不变，旧标签页不会变 403。
	prevKey := previousKey(base)
	s, err := ui.Open(root)
	if err != nil {
		return fmt.Errorf("打不开「%s」：\n%v", root, err)
	}
	if prevKey != "" {
		s.SetKey(prevKey)
	}
	url, stop, err := s.Listen(port)
	if err != nil {
		return fmt.Errorf("打不开本机页面（多半是上一次的窗口还没关）：\n%v\n\n"+
			"可以到任务管理器结束「启动.exe」再双击一次。", err)
	}
	defer stop()

	note("页面已就绪：" + url)
	_ = rememberSession(base, port, s.Key())
	if noOpen {
		note("按 --no-open 启动：不弹地址提示")
		select {}
	}
	// 引导页不校验密钥：给一个短地址，用户手输也行；正式页必须带密钥。
	hint := url
	if s.NeedsSetup() {
		hint = fmt.Sprintf("http://127.0.0.1:%d/", port)
	}
	showAddress(hint)
	runTray(url, root, func() {
		note("托盘退出，服务停止")
		stop()
	})
	return nil
}

// note 把启动过程记一行到 .docvault/launch.log：GUI 程序没有控制台，
// 出问题时 IT 至少还有一份能看的东西。写不进去就算了，不打扰用户。
func note(msg string) {
	root, err := workdir()
	if err != nil {
		return
	}
	dir := filepath.Join(root, ".docvault")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return
	}
	f, err := os.OpenFile(filepath.Join(dir, "launch.log"), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return
	}
	defer f.Close()
	fmt.Fprintf(f, "%s  %s\r\n", time.Now().Format("2006-01-02 15:04:05"), msg)
}

// workdir 取「我的文档」目录，优先级：
//
//  1. 环境变量 DOCVAULT_ROOT（IT 统一指定）
//  2. 上次在页面上选定的位置（写在 .docvault/target，见 ui.PinRoot）
//  3. 启动.exe 自己所在的目录（默认值）
func workdir() (string, error) {
	if r := strings.TrimSpace(os.Getenv("DOCVAULT_ROOT")); r != "" {
		if pinned := ui.PinnedRoot(r); pinned != "" {
			return pinned, nil
		}
		return r, nil
	}
	exe, err := os.Executable()
	if err != nil {
		return "", fmt.Errorf("找不到自己的位置：%w", err)
	}
	dir := filepath.Dir(exe)
	if err := os.Chdir(dir); err != nil {
		return "", fmt.Errorf("进不去「%s」：%w", dir, err)
	}
	if pinned := ui.PinnedRoot(dir); pinned != "" {
		return pinned, nil
	}
	return dir, nil
}

// sessionBase 是放 session.json 的「上级目录」：环境变量优先，否则是 exe 所在目录。
func sessionBase() string {
	if r := strings.TrimSpace(os.Getenv("DOCVAULT_ROOT")); r != "" {
		return r
	}
	exe, err := os.Executable()
	if err != nil {
		return ""
	}
	return filepath.Dir(exe)
}

func sessionPath(root string) string {
	return filepath.Join(root, ".docvault", "session.json")
}

// previousKey 返回上次的页面密钥；没有就返回空串。
func previousKey(root string) string {
	raw, err := os.ReadFile(sessionPath(root))
	if err != nil {
		return ""
	}
	var s session
	if err := json.Unmarshal(raw, &s); err != nil {
		return ""
	}
	return s.Key
}

// liveURL 返回仍在运行的那个页面地址；没有就返回空串。
func liveURL(root string) string {
	raw, err := os.ReadFile(sessionPath(root))
	if err != nil {
		return ""
	}
	var s session
	if err := json.Unmarshal(raw, &s); err != nil || s.Port == 0 || s.Key == "" {
		return ""
	}
	url := fmt.Sprintf("http://127.0.0.1:%d/?k=%s", s.Port, s.Key)
	client := &http.Client{Timeout: 2 * time.Second}
	resp, err := client.Get(url)
	if err != nil {
		return ""
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
	// 别把别人的 200 当自己：认一下页面里一定有的话。
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), "我的文档") {
		return ""
	}
	return url
}

func rememberSession(root string, port int, key string) error {
	if err := os.MkdirAll(filepath.Join(root, ".docvault"), 0o755); err != nil {
		return err
	}
	raw, err := json.Marshal(session{Port: port, Key: key})
	if err != nil {
		return err
	}
	return os.WriteFile(sessionPath(root), raw, 0o600)
}

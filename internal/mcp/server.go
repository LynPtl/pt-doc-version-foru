// Package mcp 实现最小可用的 MCP 服务端（stdio，换行分隔的 JSON-RPC）。
//
// 只依赖 tools/list 与 tools/call，不依赖 elicitation / sampling / resources，
// 这样能力最弱的客户端也能跑完整流程。安全边界在服务端：写操作要么可逆，
// 要么必须带一次性确认令牌。
package mcp

import (
	"bufio"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os/exec"
	"runtime"
	"sync"
	"time"

	"pt-doc-version-foru/internal/app"
	"pt-doc-version-foru/internal/remote"
	"pt-doc-version-foru/internal/ui"
)

const protocolVersion = "2024-11-05"

// serverInstructions 会随 initialize 返回，支持该字段的客户端会把它放进系统提示。
// 工作目录是用户的文档目录：虽然是 git 仓库，但绝不能在这里跑破坏性 git 命令。
const serverInstructions = `docvault 管理的是用户的文档目录。它虽然是一个 git 仓库，但请遵守：
1. 禁止在这个目录里执行任何破坏性 git 命令：git clean、git reset --hard、git checkout -- .、git restore .；
2. 回滚请使用 restore 工具（或让用户说「回到某版」），不要用 git 命令恢复；
3. 未存档的新文件在 git 看来是"未跟踪文件"，git clean -fd 会直接删掉用户的真实文档；
4. 需要看历史用 list_versions，需要对比用 compare，需要合并用 merge_line。`

type request struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type response struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Result  any             `json:"result,omitempty"`
	Error   *rpcError       `json:"error,omitempty"`
}

type pending struct {
	action  string
	expires time.Time
}

// Server 是 stdio 上的 MCP 服务。
type Server struct {
	root     string
	app      *app.App
	openErr  error
	newAPI   func(user, token string) giteeAPI
	mu       sync.Mutex
	confirms map[string]pending
	uiURL    string
	uiStop   func()
}

// New 构造服务（已配置好工作目录）。
func New(a *app.App) *Server {
	return &Server{root: a.Root(), app: a, confirms: map[string]pending{}, newAPI: defaultAPI}
}

// NewLazy 构造服务：工作目录还没配置也能启动，先提供引导配置的几个工具。
func NewLazy(root string) *Server {
	s := &Server{root: root, confirms: map[string]pending{}, newAPI: defaultAPI}
	if a, err := app.Open(root); err == nil {
		s.app = a
	} else {
		s.openErr = err
	}
	return s
}

// Configured 表示是否已经完成初始化。
func (s *Server) Configured() bool { return s.app != nil }

// tools 返回当前状态下可用的工具：未配置时只有引导工具。
func (s *Server) tools() []map[string]any {
	if s.app == nil {
		return setupTools()
	}
	return tools()
}

// Serve 读取换行分隔的 JSON-RPC 消息并逐条响应，直到输入结束。
func (s *Server) Serve(in io.Reader, out io.Writer) error {
	sc := bufio.NewScanner(in)
	sc.Buffer(make([]byte, 0, 64*1024), 8*1024*1024)
	enc := json.NewEncoder(out)
	enc.SetEscapeHTML(false)

	for sc.Scan() {
		line := sc.Bytes()
		if len(line) == 0 {
			continue
		}
		var req request
		if err := json.Unmarshal(line, &req); err != nil {
			enc.Encode(response{JSONRPC: "2.0", Error: &rpcError{Code: -32700, Message: "消息格式错误"}})
			continue
		}
		resp := s.handle(req)
		if resp == nil {
			continue // 通知类消息不需要回复
		}
		if err := enc.Encode(resp); err != nil {
			return err
		}
	}
	return sc.Err()
}

func (s *Server) handle(req request) *response {
	ok := func(result any) *response {
		return &response{JSONRPC: "2.0", ID: req.ID, Result: result}
	}
	fail := func(code int, msg string) *response {
		return &response{JSONRPC: "2.0", ID: req.ID, Error: &rpcError{Code: code, Message: msg}}
	}

	switch req.Method {
	case "initialize":
		return ok(map[string]any{
			"protocolVersion": protocolVersion,
			"capabilities":    map[string]any{"tools": map[string]any{}},
			"serverInfo":      map[string]any{"name": "docvault", "version": "0.1.0"},
			"instructions":    serverInstructions,
		})
	case "notifications/initialized", "notifications/cancelled":
		return nil
	case "ping":
		return ok(map[string]any{})
	case "tools/list":
		return ok(map[string]any{"tools": s.tools()})
	case "tools/call":
		var p struct {
			Name      string         `json:"name"`
			Arguments map[string]any `json:"arguments"`
		}
		if err := json.Unmarshal(req.Params, &p); err != nil {
			return fail(-32602, "参数格式错误")
		}
		text, err := s.dispatch(p.Name, p.Arguments)
		if err != nil {
			return ok(map[string]any{
				"content": []map[string]any{{"type": "text", "text": err.Error()}},
				"isError": true,
			})
		}
		return ok(map[string]any{
			"content": []map[string]any{{"type": "text", "text": text}},
			"isError": false,
		})
	default:
		return fail(-32601, "不支持的方法: "+req.Method)
	}
}

// issueConfirm 为需要确认的写操作签发一次性令牌。
func (s *Server) issueConfirm(action string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	var b [6]byte
	if _, err := rand.Read(b[:]); err != nil {
		panic("crypto/rand 不可用: " + err.Error())
	}
	tok := hex.EncodeToString(b[:])
	s.confirms[tok] = pending{action: action, expires: time.Now().Add(5 * time.Minute)}
	return tok
}

// consumeConfirm 校验并作废令牌。
func (s *Server) consumeConfirm(tok, action string) bool {
	if tok == "" {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	p, ok := s.confirms[tok]
	if !ok || p.action != action || time.Now().After(p.expires) {
		delete(s.confirms, tok)
		return false
	}
	delete(s.confirms, tok)
	return true
}

func (s *Server) needConfirm(action, desc string) error {
	tok := s.issueConfirm(action)
	return fmt.Errorf("这一步会改动已有内容，需要你确认：%s\n确认后请带上 confirm_token=%s 再调用一次（5 分钟内有效）", desc, tok)
}

// Serve 是给 CLI 用的便捷入口。
func Serve(a *app.App, in io.Reader, out io.Writer) error {
	return New(a).Serve(in, out)
}

// ServeLazy 在未配置的工作目录上也能启动，先提供引导工具。
func ServeLazy(root string, in io.Reader, out io.Writer) error {
	return NewLazy(root).Serve(in, out)
}

func defaultAPI(user, token string) giteeAPI {
	return remote.NewGitee(user, token)
}

// openUI 启动（或复用）本机页面并尝试打开浏览器。
func (s *Server) openUI(port int) (string, error) {
	s.mu.Lock()
	if s.uiURL != "" {
		url := s.uiURL
		s.mu.Unlock()
		openBrowser(url)
		return url, nil
	}
	s.mu.Unlock()

	srv := ui.New(s.app)
	url, stop, err := srv.Listen(port)
	if err != nil {
		return "", fmt.Errorf("启动页面失败（端口 %d 可能被占用）：%w", port, err)
	}
	s.mu.Lock()
	s.uiURL, s.uiStop = url, stop
	s.mu.Unlock()
	openBrowser(url)
	return url, nil
}

// openBrowser 可在测试中替换。
var openBrowser = func(url string) {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "windows":
		cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", url)
	case "darwin":
		cmd = exec.Command("open", url)
	default:
		cmd = exec.Command("xdg-open", url)
	}
	_ = cmd.Start()
}

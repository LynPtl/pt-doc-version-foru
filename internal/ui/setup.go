// 首次使用引导：工作目录还没初始化时，页面自己就是一个初始化表单。
//
// 这条路径存在的理由：文员双击「启动.bat」时不会开命令行敲
// `docvault init --name ... --email ...`；页面必须先于命令可用，
// 否则第一次使用只能看到一段英文报错。
package ui

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"

	"pt-doc-version-foru/internal/app"
	"pt-doc-version-foru/internal/remote"
)

// 状态文件的位置：有它才算这个目录已经初始化过。
const (
	stateDirName   = ".docvault"
	stateFileName  = "state.json"
	archiveDirName = "我的文档"
)

// newKey 生成本机页面的一次性访问密钥。
func newKey() string {
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		panic("crypto/rand 不可用: " + err.Error())
	}
	return hex.EncodeToString(b[:])
}

// NewSetup 构造引导模式的服务器：先只提供初始化页，填完就地建库，
// 同一端口、同一密钥随即切换到正式页面。
func NewSetup(root string) *Server {
	abs, err := filepath.Abs(root)
	if err != nil {
		abs = root
	}
	return &Server{key: newKey(), root: abs, needsInit: true}
}

// NeedsSetup 报告是否还停在引导阶段（工作目录还没初始化）。
func (s *Server) NeedsSetup() bool {
	s.setupMu.Lock()
	defer s.setupMu.Unlock()
	return s.needsInit
}

// setupMux 是引导阶段的处理链：页面不校验密钥（还没有任何数据可看），
// 只有一个动作——把姓名和邮箱变成工作目录。
func (s *Server) setupMux() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" {
			http.NotFound(w, r)
			return
		}
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			http.Error(w, "只支持 GET", http.StatusMethodNotAllowed)
			return
		}
		s.hits.Add(1)
		page, err := fs.ReadFile(assets, "setup.html")
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		user, mail := winIdentity()
		page = bytes.ReplaceAll(page, []byte("{{ROOT}}"), []byte(html.EscapeString(s.setupRoot())))
		page = bytes.ReplaceAll(page, []byte("{{USER}}"), []byte(html.EscapeString(user)))
		page = bytes.ReplaceAll(page, []byte("{{MAIL}}"), []byte(html.EscapeString(mail)))
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		_, _ = w.Write(page)
	})
	mux.HandleFunc("/api/setup", s.handleSetup)
	mux.HandleFunc("/api/dirs", s.handleDirs)
	mux.HandleFunc("/api/newdir", s.handleNewDir)
	mux.HandleFunc("/api/rename", s.handleRenameDir)
	return mux
}

func (s *Server) setupRoot() string {
	s.setupMu.Lock()
	defer s.setupMu.Unlock()
	return s.root
}

func (s *Server) setRoot(dir string) {
	s.setupMu.Lock()
	s.root = dir
	s.setupMu.Unlock()
}

// resolveTarget 决定这次初始化落在哪个目录。
//
// 用户选的是「上级文件夹」，真正的存档是它下面新建的「我的文档」子目录：
// 上级文件夹里可以已经有别的文件，不会混进存档。子目录必须是空的、或还不存在；
// 已经是一个存档、或者上级文件夹本身在另一个存档里面，都拒绝。
func (s *Server) resolveTarget(raw string) (string, error) {
	parent := s.setupRoot()
	if raw != "" {
		raw = strings.Trim(raw, " \"'")
		if !filepath.IsAbs(raw) {
			return "", errors.New(`请填完整路径，例如 D:\`)
		}
		parent = filepath.Clean(raw)
	}
	if st, err := os.Stat(parent); err == nil {
		if !st.IsDir() {
			return "", fmt.Errorf("「%s」是个文件，不是文件夹", parent)
		}
		if _, err := os.Stat(filepath.Join(parent, stateDirName, stateFileName)); err == nil {
			return "", fmt.Errorf("「%s」已经是文档存档了；请选它的上一级文件夹", parent)
		}
	}
	// 别把新库存进旧存档里面。
	for dir := filepath.Dir(parent); ; dir = filepath.Dir(dir) {
		if _, err := os.Stat(filepath.Join(dir, stateDirName, stateFileName)); err == nil {
			return "", fmt.Errorf("「%s」在另一个文档存档里面，换个位置", parent)
		}
		next := filepath.Dir(dir)
		if next == dir {
			break
		}
	}
	if err := os.MkdirAll(parent, 0o755); err != nil {
		return "", fmt.Errorf("建不了这个文件夹：%w", err)
	}

	target := filepath.Join(parent, archiveDirName)
	if st, err := os.Stat(target); err == nil {
		if !st.IsDir() {
			return "", fmt.Errorf("「%s」已经是个文件了，不能当存档", target)
		}
		if _, err := os.Stat(filepath.Join(target, stateDirName, stateFileName)); err == nil {
			return "", fmt.Errorf("「%s」已经是文档存档了，直接打开它就行", target)
		}
		entries, err := os.ReadDir(target)
		if err != nil {
			return "", fmt.Errorf("看不了「%s」：%w", target, err)
		}
		if len(entries) > 0 {
			return "", fmt.Errorf("「%s」里已经有东西了；请换一个上级文件夹", target)
		}
	}
	if err := os.MkdirAll(target, 0o755); err != nil {
		return "", fmt.Errorf("建不了存档文件夹：%w", err)
	}
	return target, nil
}

// winIdentity 用 Windows 账号给「只在这台电脑上存档」预填名字和邮箱，
// 让文员连打字都省了；填得不对可以自己改。
func winIdentity() (name, mail string) {
	name = strings.TrimSpace(os.Getenv("USERNAME"))
	if host, err := os.Hostname(); err == nil {
		host = strings.TrimSpace(host)
		if host != "" {
			mail = strings.ToLower(name) + "@" + host
		}
	}
	if mail == "" {
		mail = name + "@localhost"
	}
	return name, mail
}

// handleSetup 校验表单并初始化工作目录；成功后 switchTo 让下一次请求落到正式页面。
//
// 两种模式：
//   - local：只在这台电脑上存档，作者来自表单（页面已用 Windows 账号预填）。
//   - gitee：给一个私人令牌，作者信息直接问 Gitee 要，用户不用填名字邮箱。
func (s *Server) handleSetup(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "需要 POST", http.StatusMethodNotAllowed)
		return
	}
	if !s.NeedsSetup() {
		fail(w, errors.New("这个文件夹已经初始化过了，刷新页面即可"))
		return
	}

	var in struct {
		Mode       string `json:"mode"`
		Name       string `json:"name"`
		Email      string `json:"email"`
		GiteeToken string `json:"giteeToken"`
		Dir        string `json:"dir"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 16<<10)).Decode(&in); err != nil {
		fail(w, errors.New("表单内容读不懂，刷新页面再试一次"))
		return
	}
	in.Mode = strings.TrimSpace(in.Mode)
	in.Name, in.Email = strings.TrimSpace(in.Name), strings.TrimSpace(in.Email)
	in.GiteeToken = strings.TrimSpace(in.GiteeToken)

	// 存档目录：默认是 exe 所在目录，但允许用户自己改。
	target, err := s.resolveTarget(strings.TrimSpace(in.Dir))
	if err != nil {
		fail(w, err)
		return
	}

	opts := app.Options{}
	switch in.Mode {
	case "gitee":
		if in.GiteeToken == "" {
			fail(w, errors.New("请填 Gitee 私人令牌；不想接就选「只在这台电脑上存档」"))
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 25*time.Second)
		user, err := remote.NewGitee("", in.GiteeToken).CurrentUser(ctx)
		cancel()
		if err != nil {
			fail(w, fmt.Errorf("读不出 Gitee 账号：%w（检查令牌是否有效、有没有 projects 权限）", err))
			return
		}
		// 名字和邮箱从账号里取；Gitee 不公开邮箱时用私有仓提交地址兜底。
		name := user.Name
		if name == "" {
			name = user.Login
		}
		email := user.Email
		if email == "" {
			email = user.Login + "@users.noreply.gitee.com"
		}
		opts = app.Options{
			Author:   app.Author{Name: name, Email: email},
			API:      remote.NewGitee(user.Login, in.GiteeToken),
			Username: user.Login,
			Token:    in.GiteeToken,
		}
	case "local", "":
		switch {
		case in.Name == "":
			fail(w, errors.New("请先填名字：历史里要记「谁存的」"))
			return
		case utf8.RuneCountInString(in.Name) > 40:
			fail(w, errors.New("名字太长了，40 个字以内就够"))
			return
		case in.Email == "":
			fail(w, errors.New("请填一个邮箱：只用来标记这一版是谁存的"))
			return
		case !strings.Contains(in.Email, "@") || strings.ContainsAny(in.Email, " \t"):
			fail(w, errors.New("邮箱看起来不对，例如 wxm@example.com"))
			return
		}
		opts = app.Options{Author: app.Author{Name: in.Name, Email: in.Email}}
	default:
		fail(w, errors.New("不认识的模式，刷新页面再试一次"))
		return
	}

	base := s.setupRoot()
	a, err := app.Init(target, opts)
	if err != nil {
		fail(w, fmt.Errorf("初始化失败：%w", err))
		return
	}
	if target != base {
		// 记住用户选的位置：下次双击「启动.exe」直接进这个存档，不再走引导。
		_ = PinRoot(base, target)
	}
	s.setRoot(target)
	s.switchTo(a)
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":          true,
		"url":         "/?k=" + s.key,
		"root":        target,
		"gitee":       opts.API != nil,
		"authorName":  opts.Author.Name,
		"authorEmail": opts.Author.Email,
	})
}

// switchTo 把服务器从引导页切到正式页面。
func (s *Server) switchTo(a *app.App) {
	s.setupMu.Lock()
	s.app = a
	s.needsInit = false
	s.setupMu.Unlock()

	// 丢掉引导阶段的处理链，下一次请求重新组装成正式页面。
	s.swapMu.Lock()
	s.cur = nil
	s.swapMu.Unlock()
}

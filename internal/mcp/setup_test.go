package mcp

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"pt-doc-version-foru/internal/app"
	"pt-doc-version-foru/internal/remote"
)

// 未配置时也要能连上，并且只暴露引导工具。
// newSetup 在干净环境里启动引导模式：绝不能因为开发机的环境变量去连真实账号。
func newSetup(t *testing.T) *Server {
	t.Helper()
	t.Setenv("DOCVAULT_TOKEN", "")
	return NewLazy(t.TempDir())
}

func TestUnconfiguredServerExposesSetupTools(t *testing.T) {
	s := newSetup(t)
	res := run(t, s,
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{}}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/list"}`,
	)
	if len(res[1].Result.Tools) != 2 {
		t.Fatalf("want 2 setup tools, got %d", len(res[1].Result.Tools))
	}
	names := []string{res[1].Result.Tools[0].Name, res[1].Result.Tools[1].Name}
	if names[0] != "get_started" && names[1] != "get_started" {
		t.Fatalf("get_started missing: %v", names)
	}
}

func TestGetStartedExplainsNextQuestions(t *testing.T) {
	s := newSetup(t)
	res := run(t, s, call("get_started", map[string]any{}))
	text := res[0].Result.Content[0].Text
	for _, want := range []string{"还没配置", "文件夹", "名字", "Gitee"} {
		if !strings.Contains(text, want) {
			t.Fatalf("missing %q in %q", want, text)
		}
	}
}

func TestConfigureRequiresNameAndEmail(t *testing.T) {
	s := newSetup(t)
	res := run(t, s, call("configure", map[string]any{"workspace": filepath.Join(t.TempDir(), "docs")}))
	if !res[0].Result.IsError {
		t.Fatal("configure without name/email must fail")
	}
	if !strings.Contains(res[0].Result.Content[0].Text, "名字") {
		t.Fatalf("unhelpful error: %s", res[0].Result.Content[0].Text)
	}
}

func TestConfigureUnlocksFullTools(t *testing.T) {
	root := t.TempDir()
	ws := filepath.Join(root, "我的文档")
	s := newSetup(t)

	res := run(t, s, call("configure", map[string]any{
		"workspace": ws,
		"name":      "王小明",
		"email":     "wxm@example.com",
	}))
	if res[0].Result.IsError {
		t.Fatalf("configure failed: %s", res[0].Result.Content[0].Text)
	}
	if !strings.Contains(res[0].Result.Content[0].Text, "配置完成") {
		t.Fatalf("unexpected: %s", res[0].Result.Content[0].Text)
	}

	// 解锁后应看到全部业务工具（引导工具 2 个不再出现）
	res = run(t, s, `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`)
	if len(res[0].Result.Tools) != 13 {
		t.Fatalf("want 13 tools after configure, got %d", len(res[0].Result.Tools))
	}

	// 真正能存一版
	if err := os.WriteFile(filepath.Join(ws, "a.txt"), []byte("内容"), 0o644); err != nil {
		t.Fatal(err)
	}
	res = run(t, s, call("checkin", map[string]any{"paths": []string{"a.txt"}}))
	if !strings.Contains(res[0].Result.Content[0].Text, "已存档") {
		t.Fatalf("checkin after configure failed: %s", res[0].Result.Content[0].Text)
	}
}

func TestConfigureTwiceIsIdempotent(t *testing.T) {
	root := t.TempDir()
	ws := filepath.Join(root, "docs")
	s := newSetup(t)
	args := map[string]any{"workspace": ws, "name": "王小明", "email": "a@b.c"}
	run(t, s, call("configure", args))
	res := run(t, s, call("configure", args))
	if res[0].Result.IsError {
		t.Fatalf("second configure should not fail: %s", res[0].Result.Content[0].Text)
	}
	if !strings.Contains(res[0].Result.Content[0].Text, "已经配置好") {
		t.Fatalf("unexpected: %s", res[0].Result.Content[0].Text)
	}
}

func TestConfigureRejectsMissingTokenForGitee(t *testing.T) {
	os.Unsetenv("DOCVAULT_TOKEN")
	s := newSetup(t)
	res := run(t, s, call("configure", map[string]any{
		"workspace":  filepath.Join(t.TempDir(), "docs"),
		"name":       "王小明",
		"email":      "a@b.c",
		"gitee_user": "someone",
	}))
	if !res[0].Result.IsError || !strings.Contains(res[0].Result.Content[0].Text, "令牌") {
		t.Fatalf("expected token error, got %s", res[0].Result.Content[0].Text)
	}
}

func TestBusinessToolsBlockedBeforeConfigure(t *testing.T) {
	s := newSetup(t)
	res := run(t, s, call("checkin", map[string]any{"paths": []string{"a.txt"}}))
	if !res[0].Result.IsError || !strings.Contains(res[0].Result.Content[0].Text, "还没完成初始化") {
		t.Fatalf("expected setup hint, got %s", res[0].Result.Content[0].Text)
	}
	_ = app.MainLine
}

type fakeGitee struct {
	user    remote.User
	created []string
	err     error
}

func (f *fakeGitee) ListRepos(context.Context) (map[string]bool, error) {
	return map[string]bool{}, nil
}
func (f *fakeGitee) CreateRepo(_ context.Context, name string, private bool) error {
	f.created = append(f.created, name)
	return nil
}
func (f *fakeGitee) RepoURL(name string) string { return "https://gitee.com/x/" + name + ".git" }

func (f *fakeGitee) Usage(context.Context) ([]remote.RepoUsage, error) {
	return nil, nil
}
func (f *fakeGitee) CurrentUser(context.Context) (remote.User, error) {
	if f.err != nil {
		return remote.User{}, f.err
	}
	return f.user, nil
}

// 给了令牌就不该再问名字邮箱：直接采用账号身份。
func TestConfigureUsesGiteeIdentity(t *testing.T) {
	api := &fakeGitee{user: remote.User{Login: "acme", Name: "王小明", Email: "wxm@example.com"}}
	s := newSetup(t)
	s.newAPI = func(u, tok string) giteeAPI { return api }

	res := run(t, s, call("configure", map[string]any{
		"workspace": filepath.Join(t.TempDir(), "我的文档"),
		"token":     "T",
	}))
	if res[0].Result.IsError {
		t.Fatalf("configure with token failed: %s", res[0].Result.Content[0].Text)
	}
	text := res[0].Result.Content[0].Text
	if !strings.Contains(text, "提交者：王小明 <wxm@example.com>") {
		t.Fatalf("identity not taken from account: %s", text)
	}
	if !strings.Contains(text, "Gitee / acme") {
		t.Fatalf("login not resolved from token: %s", text)
	}
}

func TestConfigureFallsBackToLoginWhenNameMissing(t *testing.T) {
	api := &fakeGitee{user: remote.User{Login: "acme"}}
	s := newSetup(t)
	s.newAPI = func(u, tok string) giteeAPI { return api }

	res := run(t, s, call("configure", map[string]any{
		"workspace": filepath.Join(t.TempDir(), "docs"),
		"token":     "T",
	}))
	if res[0].Result.IsError {
		t.Fatalf("configure failed: %s", res[0].Result.Content[0].Text)
	}
	if !strings.Contains(res[0].Result.Content[0].Text, "acme <acme@users.noreply.gitee.com>") {
		t.Fatalf("fallback identity wrong: %s", res[0].Result.Content[0].Text)
	}
}

func TestConfigureRejectsBadToken(t *testing.T) {
	api := &fakeGitee{err: errors.New("401")}
	s := newSetup(t)
	s.newAPI = func(u, tok string) giteeAPI { return api }

	res := run(t, s, call("configure", map[string]any{
		"workspace": filepath.Join(t.TempDir(), "docs"),
		"token":     "bad",
	}))
	if !res[0].Result.IsError || !strings.Contains(res[0].Result.Content[0].Text, "令牌") {
		t.Fatalf("expected token error, got %s", res[0].Result.Content[0].Text)
	}
}

// 文案必须与实际行为一致：令牌是加密落盘的，不是"只在内存"。
func TestConfigureMessageDescribesTokenStorage(t *testing.T) {
	api := &fakeGitee{user: remote.User{Login: "acme", Name: "王小明", Email: "wxm@example.com"}}
	s := newSetup(t)
	s.newAPI = func(u, tok string) giteeAPI { return api }

	ws := filepath.Join(t.TempDir(), "我的文档")
	res := run(t, s, call("configure", map[string]any{"workspace": ws, "token": "SECRET-XYZ"}))
	if res[0].Result.IsError {
		t.Fatalf("configure failed: %s", res[0].Result.Content[0].Text)
	}
	text := res[0].Result.Content[0].Text

	for _, want := range []string{"DPAPI", "cred", "state.json"} {
		if !strings.Contains(text, want) {
			t.Fatalf("message must mention %q:\n%s", want, text)
		}
	}
	for _, bad := range []string{"只存在程序内存", "没有写进任何文件"} {
		if strings.Contains(text, bad) {
			t.Fatalf("stale claim %q still present:\n%s", bad, text)
		}
	}

	// 真的落盘了，而且不是明文
	raw, err := os.ReadFile(filepath.Join(ws, ".docvault", "cred"))
	if err != nil {
		t.Fatalf("cred file missing: %v", err)
	}
	if strings.Contains(string(raw), "SECRET-XYZ") {
		t.Fatal("token stored in plaintext")
	}
}

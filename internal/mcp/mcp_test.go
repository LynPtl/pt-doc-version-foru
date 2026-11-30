package mcp

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"pt-doc-version-foru/internal/app"
)

func newServer(t *testing.T) (*Server, string) {
	t.Helper()
	root := t.TempDir()
	a, err := app.Init(root, app.Options{Author: app.Author{Name: "文员", Email: "c@example.com"}})
	if err != nil {
		t.Fatalf("Init: %v", err)
	}
	return New(a), root
}

type rpcResult struct {
	Result struct {
		ProtocolVersion string `json:"protocolVersion"`
		Tools           []struct {
			Name string `json:"name"`
		} `json:"tools"`
		Content []struct {
			Type string `json:"type"`
			Text string `json:"text"`
		} `json:"content"`
		IsError bool `json:"isError"`
	} `json:"result"`
	Error *struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
	} `json:"error"`
}

func run(t *testing.T, s *Server, msgs ...string) []rpcResult {
	t.Helper()
	in := strings.NewReader(strings.Join(msgs, "\n") + "\n")
	var out bytes.Buffer
	if err := s.Serve(in, &out); err != nil {
		t.Fatalf("Serve: %v", err)
	}
	var res []rpcResult
	for _, line := range strings.Split(strings.TrimSpace(out.String()), "\n") {
		if line == "" {
			continue
		}
		var r rpcResult
		if err := json.Unmarshal([]byte(line), &r); err != nil {
			t.Fatalf("bad response %q: %v", line, err)
		}
		res = append(res, r)
	}
	return res
}

func call(name string, args map[string]any) string {
	b, _ := json.Marshal(map[string]any{"name": name, "arguments": args})
	return `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":` + string(b) + `}`
}

func TestInitializeAndListTools(t *testing.T) {
	s, _ := newServer(t)
	res := run(t, s,
		`{"jsonrpc":"2.0","id":0,"method":"initialize","params":{}}`,
		`{"jsonrpc":"2.0","method":"notifications/initialized"}`,
		`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`,
	)
	if len(res) != 2 {
		t.Fatalf("expected 2 responses (notification must not reply), got %d", len(res))
	}
	if res[0].Result.ProtocolVersion == "" {
		t.Fatal("missing protocolVersion")
	}
	if len(res[1].Result.Tools) != 11 {
		t.Fatalf("want 10 tools, got %d", len(res[1].Result.Tools))
	}
}

func TestCheckinThroughMCP(t *testing.T) {
	s, root := newServer(t)
	if err := os.WriteFile(filepath.Join(root, "a.txt"), []byte("内容"), 0o644); err != nil {
		t.Fatal(err)
	}
	res := run(t, s, call("checkin", map[string]any{"paths": []string{"a.txt"}}))
	text := res[0].Result.Content[0].Text
	if !strings.Contains(text, "已存档") || !strings.Contains(text, "首次存档") {
		t.Fatalf("unexpected text: %q", text)
	}
}

func TestRestoreRequiresConfirmToken(t *testing.T) {
	s, root := newServer(t)
	p := filepath.Join(root, "a.txt")
	os.WriteFile(p, []byte("v1"), 0o644)
	run(t, s, call("checkin", map[string]any{"paths": []string{"a.txt"}}))

	// 找到 v1 的版本号（取第一个形如 7 位 hex 的字段）
	res := run(t, s, call("list_versions", map[string]any{"path": "a.txt"}))
	hashRe := regexp.MustCompile(`\b[0-9a-f]{7,40}\b`)
	version := hashRe.FindString(res[0].Result.Content[0].Text)
	if version == "" {
		t.Fatalf("bad versions text: %q", res[0].Result.Content[0].Text)
	}

	os.WriteFile(p, []byte("v2"), 0o644)
	run(t, s, call("checkin", map[string]any{"paths": []string{"a.txt"}, "note": "第二版"}))

	first := run(t, s, call("restore", map[string]any{"path": "a.txt", "version": version}))
	if !first[0].Result.IsError {
		t.Fatal("restore without token must be refused")
	}
	text := first[0].Result.Content[0].Text
	if !strings.Contains(text, "需要你确认") {
		t.Fatalf("unexpected refusal: %q", text)
	}
	m := regexp.MustCompile(`confirm_token=([0-9a-f]+)`).FindStringSubmatch(text)
	if m == nil {
		t.Fatalf("no token in %q", text)
	}

	second := run(t, s, call("restore", map[string]any{"path": "a.txt", "version": version, "confirm_token": m[1]}))
	if second[0].Result.IsError {
		t.Fatalf("restore with token failed: %s", second[0].Result.Content[0].Text)
	}
	b, _ := os.ReadFile(p)
	if string(b) != "v1" {
		t.Fatalf("content not restored: %q", b)
	}

	// 令牌一次性
	third := run(t, s, call("restore", map[string]any{"path": "a.txt", "version": version, "confirm_token": m[1]}))
	if !third[0].Result.IsError {
		t.Fatal("token must be single-use")
	}
}

func TestUnknownMethodReturnsError(t *testing.T) {
	s, _ := newServer(t)
	res := run(t, s, `{"jsonrpc":"2.0","id":1,"method":"nope"}`)
	if res[0].Error == nil || res[0].Error.Code != -32601 {
		t.Fatalf("expected method-not-found, got %+v", res[0])
	}
}

func TestStorageStatusText(t *testing.T) {
	s, _ := newServer(t)
	res := run(t, s, call("storage_status", map[string]any{}))
	text := res[0].Result.Content[0].Text
	if !strings.Contains(text, "全账号已用") || !strings.Contains(text, "状态") {
		t.Fatalf("unexpected status: %q", text)
	}
}

func TestOpenUIReturnsLocalURL(t *testing.T) {
	s, root := newServer(t)
	os.WriteFile(filepath.Join(root, "a.txt"), []byte("x"), 0o644)

	old := openBrowser
	openBrowser = func(string) {}
	defer func() { openBrowser = old }()

	res := run(t, s, call("open_ui", map[string]any{"port": 0}))
	if res[0].Result.IsError {
		t.Fatalf("open_ui failed: %s", res[0].Result.Content[0].Text)
	}
	text := res[0].Result.Content[0].Text
	if !strings.Contains(text, "http://127.0.0.1:") || !strings.Contains(text, "?k=") {
		t.Fatalf("unexpected url: %q", text)
	}

	s.mu.Lock()
	stop := s.uiStop
	s.mu.Unlock()
	if stop != nil {
		stop()
	}
}

// 必须在握手阶段就告诉客户端：这个目录里不许跑破坏性 git 命令。
func TestInitializeCarriesGitSafetyInstructions(t *testing.T) {
	s, _ := newServer(t)
	out := runRaw(t, s, `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{}}`)
	for _, want := range []string{"git clean", "git reset --hard", "restore"} {
		if !strings.Contains(out, want) {
			t.Fatalf("instructions missing %q:\n%s", want, out)
		}
	}
}

// get_started 也要带上同样的警告（未配置和已配置两种状态）。
func TestGetStartedWarnsAboutGit(t *testing.T) {
	s := newSetup(t)
	res := run(t, s, call("get_started", map[string]any{}))
	if !strings.Contains(res[0].Result.Content[0].Text, "git clean") {
		t.Fatalf("unconfigured get_started lacks warning:\n%s", res[0].Result.Content[0].Text)
	}
}

func runRaw(t *testing.T, s *Server, msgs ...string) string {
	t.Helper()
	in := strings.NewReader(strings.Join(msgs, "\n") + "\n")
	var out strings.Builder
	if err := s.Serve(in, &out); err != nil {
		t.Fatalf("Serve: %v", err)
	}
	return out.String()
}

func TestPreviewVersionTool(t *testing.T) {
	s, root := newServer(t)
	p := filepath.Join(root, "a.txt")
	os.WriteFile(p, []byte("金额为35万元"), 0o644)
	run(t, s, call("checkin", map[string]any{"paths": []string{"a.txt"}}))
	os.WriteFile(p, []byte("金额为38万元"), 0o644)
	run(t, s, call("checkin", map[string]any{"paths": []string{"a.txt"}}))

	// 取旧版 hash：list_versions 最新在前，最后一行是旧版
	res := run(t, s, call("list_versions", map[string]any{"path": "a.txt"}))
	lines := strings.Split(strings.TrimSpace(res[0].Result.Content[0].Text), "\n")
	old := regexp.MustCompile(`\b[0-9a-f]{7,40}\b`).FindString(lines[len(lines)-1])

	out := run(t, s, call("preview_version", map[string]any{"path": "a.txt", "version": old}))
	text := out[0].Result.Content[0].Text
	if !strings.Contains(text, "35") || !strings.Contains(text, "没有被改动") {
		t.Fatalf("preview text = %q", text)
	}

	// 预览不产生新版本
	res = run(t, s, call("list_versions", map[string]any{"path": "a.txt"}))
	if n := len(strings.Split(strings.TrimSpace(res[0].Result.Content[0].Text), "\n")); n != 2 {
		t.Fatalf("preview must not add versions, got %d lines", n)
	}
}

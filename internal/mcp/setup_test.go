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
func TestUnconfiguredServerExposesSetupTools(t *testing.T) {
	s := NewLazy(root)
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
	s := NewLazy(t.TempDir())
	res := run(t, s, call("get_started", map[string]any{}))
	text := res[0].Result.Content[0].Text
	for _, want := range []string{"还没配置", "文件夹", "名字", "Gitee"} {
		if !strings.Contains(text, want) {
			t.Fatalf("missing %q in %q", want, text)
		}
	}
}

func TestConfigureRequiresNameAndEmail(t *testing.T) {
	s := NewLazy(t.TempDir())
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
	s := NewLazy(root)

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

	// 解锁后应看到全部 10 个业务工具
	res = run(t, s, `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`)
	if len(res[0].Result.Tools) != 10 {
		t.Fatalf("want 10 tools after configure, got %d", len(res[0].Result.Tools))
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
	s := NewLazy(root)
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
	s := NewLazy(t.TempDir())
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
	s := NewLazy(t.TempDir())
	res := run(t, s, call("checkin", map[string]any{"paths": []string{"a.txt"}}))
	if !res[0].Result.IsError || !strings.Contains(res[0].Result.Content[0].Text, "还没完成初始化") {
		t.Fatalf("expected setup hint, got %s", res[0].Result.Content[0].Text)
	}
	_ = app.MainLine
}

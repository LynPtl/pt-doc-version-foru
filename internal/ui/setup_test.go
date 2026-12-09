package ui

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// 首次使用的完整路径：页面 → 填表 → 就地初始化 → 同一端口变成正式页面。
func TestSetupFlow(t *testing.T) {
	dir := t.TempDir()
	s := NewSetup(dir)
	ts := httptest.NewServer(s.Handler())
	defer ts.Close()

	if !s.NeedsSetup() {
		t.Fatal("新建的服务器应该处在引导阶段")
	}

	// 引导页不需要密钥，默认目录是用户「文档」，不是启动目录。
	body, code := getBody(t, ts.URL+"/")
	if code != http.StatusOK {
		t.Fatalf("引导页状态码 = %d", code)
	}
	if !strings.Contains(body, "第一次用") {
		t.Fatalf("引导页内容不对：%q", firstRunes(body, 200))
	}
	if def := defaultParent(); def == "" || !strings.Contains(body, def) {
		t.Fatalf("引导页没显示默认文档目录 %q", def)
	}

	// 空名字要被挡住，而且不能留下半成品。
	if code, msg := postSetup(t, ts.URL, `{"name":"   ","email":"wxm@example.com"}`); code != http.StatusBadRequest || !strings.Contains(msg, "名字") {
		t.Fatalf("空名字应被拒绝：%d %s", code, msg)
	}
	if _, err := os.Stat(filepath.Join(dir, archiveDirName, ".docvault", "state.json")); err == nil {
		t.Fatal("校验没通过却写了状态文件")
	}

	// 正常初始化。
	code, msg := postSetup(t, ts.URL, `{"name":"王小明","email":"wxm@example.com"}`)
	if code != http.StatusOK {
		t.Fatalf("初始化状态码 = %d %s", code, msg)
	}
	var out struct {
		OK  bool   `json:"ok"`
		URL string `json:"url"`
	}
	if err := json.Unmarshal([]byte(msg), &out); err != nil {
		t.Fatalf("初始化返回不是 JSON：%s", msg)
	}
	if !out.OK || !strings.Contains(out.URL, "k=") {
		t.Fatalf("初始化返回不对：%s", msg)
	}

	if _, err := os.Stat(filepath.Join(dir, archiveDirName, ".docvault", "state.json")); err != nil {
		t.Fatalf("没有落盘状态文件: %v", err)
	}
	if s.NeedsSetup() {
		t.Fatal("初始化后不该还停在引导阶段")
	}

	// 同一端口切到正式页面：不带头绪就进不去，带上密钥能读到状态。
	if _, code := getBody(t, ts.URL+"/"); code != http.StatusForbidden {
		t.Fatalf("正式页面应校验密钥，实际 = %d", code)
	}
	body, code = getBody(t, ts.URL+"/?k="+s.Key())
	if code != http.StatusOK {
		t.Fatalf("正式页面状态码 = %d", code)
	}
	if strings.Contains(body, "第一次用") {
		t.Fatal("初始化完成后还在给引导页")
	}
	body, code = getBody(t, ts.URL+"/api/status?k="+s.Key())
	if code != http.StatusOK || !strings.Contains(body, `"ok":true`) {
		t.Fatalf("状态接口 = %d %s", code, body)
	}
}

// 已经在用的目录不该被第二次初始化覆盖掉历史。
func TestSetupRejectsSecondRun(t *testing.T) {
	dir := t.TempDir()
	s := NewSetup(dir)
	ts := httptest.NewServer(s.Handler())
	defer ts.Close()

	if code, msg := postSetup(t, ts.URL, `{"name":"甲","email":"jia@example.com"}`); code != http.StatusOK {
		t.Fatalf("第一次初始化失败：%d %s", code, msg)
	}
	// 初始化完成后表单入口就撤掉了，再提交一次不该成功。
	if code, _ := postSetup(t, ts.URL, `{"name":"乙","email":"yi@example.com"}`); code == http.StatusOK {
		t.Fatal("第二次初始化不该成功")
	}

	raw, err := os.ReadFile(filepath.Join(dir, archiveDirName, ".docvault", "state.json"))
	if err != nil {
		t.Fatalf("读状态文件失败: %v", err)
	}
	if !strings.Contains(string(raw), "jia@example.com") || strings.Contains(string(raw), "yi@example.com") {
		t.Fatalf("已有状态被第二次初始化改写：%s", raw)
	}
}

func getBody(t *testing.T, url string) (string, int) {
	t.Helper()
	resp, err := http.Get(url)
	if err != nil {
		t.Fatalf("GET %s 失败: %v", url, err)
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("读响应失败: %v", err)
	}
	return string(b), resp.StatusCode
}

func postSetup(t *testing.T, base, payload string) (int, string) {
	t.Helper()
	resp, err := http.Post(base+"/api/setup", "application/json", strings.NewReader(payload))
	if err != nil {
		t.Fatalf("POST /api/setup 失败: %v", err)
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("读响应失败: %v", err)
	}
	return resp.StatusCode, string(b)
}

func firstRunes(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n])
}

// 上级文件夹里有别的文件时，存档应落在新建的「我的文档」子目录里，父目录不受影响。
func TestSetupLeavesParentAlone(t *testing.T) {
	parent := t.TempDir()
	if err := os.WriteFile(filepath.Join(parent, "干扰.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	s := NewSetup(parent)
	ts := httptest.NewServer(s.Handler())
	defer ts.Close()

	code, msg := postSetup(t, ts.URL, `{"name":"王小明","email":"wxm@example.com"}`)
	if code != http.StatusOK {
		t.Fatalf("初始化失败：%d %s", code, msg)
	}
	archive := filepath.Join(parent, archiveDirName)
	if _, err := os.Stat(filepath.Join(archive, ".docvault", "state.json")); err != nil {
		t.Fatalf("存档没建在子目录：%v", err)
	}
	if _, err := os.Stat(filepath.Join(parent, "干扰.txt")); err != nil {
		t.Fatal("上级文件夹里的文件被动了")
	}
	if _, err := os.Stat(filepath.Join(parent, ".docvault", "state.json")); err == nil {
		t.Fatal("上级文件夹本身不该变成存档")
	}
	raw, err := os.ReadFile(filepath.Join(parent, ".docvault", "target"))
	if err != nil {
		t.Fatalf("没有记住存档位置：%v", err)
	}
	if strings.TrimSpace(string(raw)) != archive {
		t.Fatalf("target = %q，想要 %q", strings.TrimSpace(string(raw)), archive)
	}
	body, code := getBody(t, ts.URL+"/api/docs?k="+s.Key())
	if code != http.StatusOK || !strings.Contains(body, `"docs":[]`) {
		t.Fatalf("父目录的文件混进存档了：%d %s", code, body)
	}
	if opened, err := Open(parent); err != nil || opened.NeedsSetup() {
		t.Fatalf("再次打开上级目录应进存档：err=%v needsSetup=%v", err, opened != nil && opened.NeedsSetup())
	}
}

// 子目录已经存在且非空：拒绝，避免混入别人的文件。
func TestSetupRejectsNonEmptyTarget(t *testing.T) {
	parent := t.TempDir()
	target := filepath.Join(parent, archiveDirName)
	if err := os.MkdirAll(target, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(target, "x.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	s := NewSetup(parent)
	ts := httptest.NewServer(s.Handler())
	defer ts.Close()
	code, msg := postSetup(t, ts.URL, `{"name":"王小明","email":"wxm@example.com"}`)
	if code != http.StatusBadRequest || !strings.Contains(msg, "已经有东西") {
		t.Fatalf("非空子目录应被拒绝：%d %s", code, msg)
	}
	if _, err := os.Stat(filepath.Join(target, ".docvault", "state.json")); err == nil {
		t.Fatal("被拒绝却写了状态文件")
	}
}

// 子目录已经是存档：拒绝，不能覆盖历史。
func TestSetupRejectsExistingArchiveTarget(t *testing.T) {
	parent := t.TempDir()
	first := NewSetup(parent)
	ts1 := httptest.NewServer(first.Handler())
	if code, msg := postSetup(t, ts1.URL, `{"name":"甲","email":"jia@example.com"}`); code != http.StatusOK {
		t.Fatalf("第一次初始化失败：%d %s", code, msg)
	}
	ts1.Close()

	second := NewSetup(parent)
	ts2 := httptest.NewServer(second.Handler())
	defer ts2.Close()
	code, msg := postSetup(t, ts2.URL, `{"name":"乙","email":"yi@example.com"}`)
	if code != http.StatusBadRequest || !strings.Contains(msg, "已经是文档存档") {
		t.Fatalf("已有存档应被拒绝：%d %s", code, msg)
	}
	raw, err := os.ReadFile(filepath.Join(parent, archiveDirName, ".docvault", "state.json"))
	if err != nil || !strings.Contains(string(raw), "jia@example.com") {
		t.Fatalf("已有存档被改坏了：%v %s", err, raw)
	}
}

// 上级文件夹本身在旧存档里：拒绝，免得建出嵌套库。
func TestSetupRejectsParentInsideArchive(t *testing.T) {
	outer := t.TempDir()
	if err := os.MkdirAll(filepath.Join(outer, ".docvault"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(outer, ".docvault", "state.json"), []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	parent := filepath.Join(outer, "sub", "parent")
	if err := os.MkdirAll(parent, 0o755); err != nil {
		t.Fatal(err)
	}
	s := NewSetup(parent)
	ts := httptest.NewServer(s.Handler())
	defer ts.Close()
	code, msg := postSetup(t, ts.URL, `{"name":"王小明","email":"wxm@example.com"}`)
	if code != http.StatusBadRequest || !strings.Contains(msg, "在另一个文档存档里面") {
		t.Fatalf("嵌套存档应被拒绝：%d %s", code, msg)
	}
}

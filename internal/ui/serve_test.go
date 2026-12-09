package ui

import (
	"encoding/json"
	"io/fs"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"pt-doc-version-foru/internal/app"
)

func newTestServer(t *testing.T, s *Server) *httptest.Server {
	t.Helper()
	ts := httptest.NewServer(s.Handler())
	t.Cleanup(ts.Close)
	return ts
}

// postJSON 发一个 JSON 表单，返回状态码和响应体。
func postJSON(t *testing.T, url string, payload any) (int, string) {
	t.Helper()
	raw, err := json.Marshal(payload)
	if err != nil {
		t.Fatalf("序列化请求失败：%v", err)
	}
	return postSetup(t, url, string(raw))
}

// 引导页要能区分两种模式，默认目录是用户「文档」，身份不预填。
func TestSetupPageModesAndDefaults(t *testing.T) {
	dir := t.TempDir()
	ts := newTestServer(t, NewSetup(dir))

	body, code := getBody(t, ts.URL+"/")
	if code != 200 {
		t.Fatalf("引导页状态码 = %d", code)
	}
	for _, want := range []string{`name="mode"`, `value="local"`, `value="gitee"`, `id="gitee-token"`, `id="name"`, `id="email"`, `id="dir"`} {
		if !strings.Contains(body, want) {
			t.Fatalf("引导页缺少 %s", want)
		}
	}
	if strings.Contains(body, "{{USER}}") || strings.Contains(body, "{{MAIL}}") || strings.Contains(body, "{{ROOT}}") {
		t.Fatal("占位符没被替换掉")
	}
	if def := defaultParent(); def == "" || !strings.Contains(body, def) {
		t.Fatalf("默认目录不是用户文档目录 %q", def)
	}
}

// 选 Gitee 模式却没给令牌，要说清楚，不能闷着建一个本地库。
func TestSetupGiteeRequiresToken(t *testing.T) {
	dir := t.TempDir()
	ts := newTestServer(t, NewSetup(dir))

	code, msg := postSetup(t, ts.URL, `{"mode":"gitee","giteeToken":"  "}`)
	if code != 400 || !strings.Contains(msg, "令牌") {
		t.Fatalf("缺令牌应被拒绝：%d %s", code, msg)
	}
	if _, err := os.Stat(filepath.Join(dir, archiveDirName, ".docvault", "state.json")); err == nil {
		t.Fatal("缺令牌却初始化了工作目录")
	}
}

// local 模式不传 mode 也要能用（老页面 / 手工调用）。
func TestSetupDefaultsToLocal(t *testing.T) {
	dir := t.TempDir()
	ts := newTestServer(t, NewSetup(dir))

	if code, msg := postSetup(t, ts.URL, `{"name":"张三","email":"z@example.com"}`); code != 200 {
		t.Fatalf("默认 local 模式应成功：%d %s", code, msg)
	}
	raw, err := os.ReadFile(filepath.Join(dir, archiveDirName, ".docvault", "state.json"))
	if err != nil {
		t.Fatalf("读状态文件失败：%v", err)
	}
	if !strings.Contains(string(raw), "张三") {
		t.Fatalf("状态文件里没有作者：%s", raw)
	}
}

// 页面打开次数要能被启动器读到：它靠这个判断浏览器到底开没开。
func TestHitsCountsPageViews(t *testing.T) {
	dir := t.TempDir()
	s := NewSetup(dir)
	ts := newTestServer(t, s)

	before := s.Hits()
	if _, code := getBody(t, ts.URL+"/"); code != 200 {
		t.Fatalf("引导页状态码 = %d", code)
	}
	if s.Hits() <= before {
		t.Fatalf("打开引导页后 Hits 没增加：%d -> %d", before, s.Hits())
	}

	// 初始化之后，正式页面同样计数。
	if code, msg := postSetup(t, ts.URL, `{"mode":"local","name":"王小明","email":"wxm@example.com"}`); code != 200 {
		t.Fatalf("初始化失败：%d %s", code, msg)
	}
	before = s.Hits()
	if _, code := getBody(t, ts.URL+"/?k="+s.Key()); code != 200 {
		t.Fatalf("正式页面状态码 = %d", code)
	}
	if s.Hits() <= before {
		t.Fatalf("打开正式页面后 Hits 没增加：%d -> %d", before, s.Hits())
	}
}

// 存档目录可以让用户自己填：填的是上级文件夹，存档建在它下面的「我的文档」里。
func TestSetupCustomDir(t *testing.T) {
	base := t.TempDir()
	parent := filepath.Join(t.TempDir(), "上级") // 事先不存在，应该自动新建
	archive := filepath.Join(parent, archiveDirName)
	ts := newTestServer(t, NewSetup(base))

	code, body := postJSON(t, ts.URL, map[string]any{
		"mode": "local", "name": "甲", "email": "a@example.com", "dir": parent,
	})
	if code != 200 {
		t.Fatalf("自定义目录应成功：%d %s", code, body)
	}
	if _, err := os.Stat(filepath.Join(archive, ".docvault", "state.json")); err != nil {
		t.Fatalf("状态文件没写进自定义目录的子目录：%v", err)
	}
	if _, err := os.Stat(filepath.Join(base, archiveDirName, ".docvault", "state.json")); err == nil {
		t.Fatal("默认目录不该被初始化")
	}
	if got := PinnedRoot(base); got != archive {
		t.Fatalf("没记住用户选的目录：%q", got)
	}
}

// 填错的目录要说清楚，不能闷头建。
func TestSetupRejectsBadDir(t *testing.T) {
	base := t.TempDir()
	ts := newTestServer(t, NewSetup(base))

	cases := []struct {
		name, dir, want string
	}{
		{"相对路径", `我的文档`, "完整路径"},
		{"是文件", filepath.Join(base, "启动.exe"), "文件"},
	}
	os.WriteFile(filepath.Join(base, "启动.exe"), []byte("x"), 0o644)
	for _, c := range cases {
		code, body := postJSON(t, ts.URL, map[string]any{
			"mode": "local", "name": "甲", "email": "a@example.com", "dir": c.dir,
		})
		if code != 400 || !strings.Contains(body, c.want) {
			t.Fatalf("%s 应被拒绝：%d %s", c.name, code, body)
		}
	}

	// 已经是存档的目录，不给再初始化一次。
	other := t.TempDir()
	if _, err := app.Init(other, app.Options{Author: app.Author{Name: "乙", Email: "b@example.com"}}); err != nil {
		t.Fatalf("准备一个已初始化的目录失败：%v", err)
	}
	code, body := postJSON(t, ts.URL, map[string]any{
		"mode": "local", "name": "甲", "email": "a@example.com", "dir": other,
	})
	if code != 400 || !strings.Contains(body, "已经是文档存档") {
		t.Fatalf("已有存档的目录应被拒绝：%d %s", code, body)
	}
}

// ui.Open：没初始化给引导页，初始化过给正式页面。
func TestOpenPicksSetupOrApp(t *testing.T) {
	dir := t.TempDir()
	s, err := Open(dir)
	if err != nil {
		t.Fatalf("空目录应进入引导模式：%v", err)
	}
	if !s.NeedsSetup() {
		t.Fatal("空目录应该还停在引导阶段")
	}

	if _, err := app.Init(dir, app.Options{Author: app.Author{Name: "甲", Email: "a@b.c"}}); err != nil {
		t.Fatalf("初始化失败：%v", err)
	}
	s, err = Open(dir)
	if err != nil {
		t.Fatalf("已初始化目录应正常打开：%v", err)
	}
	if s.NeedsSetup() {
		t.Fatal("已初始化的目录不该再给引导页")
	}
}

// 曾经的 bug：选项卡片里的单选框继承了 input{width:100%}，占满整行，
// 把「只在这台电脑上存档」那行字挤成一列竖排。这条测试守住那个坑。
func TestSetupPageOptionLayout(t *testing.T) {
	page, err := fs.ReadFile(assets, "setup.html")
	if err != nil {
		t.Fatalf("读不到引导页：%v", err)
	}
	html := string(page)

	if !strings.Contains(html, `.mode input[type="radio"] { width: auto;`) {
		t.Fatal("单选框必须显式 width:auto，否则会继承 input{width:100%}，把文字挤成一列")
	}
	if strings.Contains(html, ":has(") {
		t.Fatal("选中态别用 :has()：改用 JS 加 .on 类，免得老浏览器不支持")
	}
	if !strings.Contains(html, `class="mode on"`) {
		t.Fatal("默认选中的卡片要带 .on 类")
	}
	if !strings.Contains(html, `id="dir"`) {
		t.Fatal("引导页要让用户能改存档目录")
	}
}

func TestSetKey(t *testing.T) {
	s := NewSetup(t.TempDir())
	s.SetKey("0123456789abcdef")
	if s.Key() != "0123456789abcdef" {
		t.Fatalf("SetKey 没生效：%q", s.Key())
	}
	s.SetKey("")
	if s.Key() != "0123456789abcdef" {
		t.Fatal("空 key 不应覆盖已有 key")
	}
}

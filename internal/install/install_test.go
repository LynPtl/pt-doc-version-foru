package install

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func setupHome(t *testing.T) (string, string) {
	t.Helper()
	home := t.TempDir()
	appData := t.TempDir()
	localAppData := t.TempDir()
	t.Setenv("USERPROFILE", home)
	t.Setenv("HOME", home)
	t.Setenv("APPDATA", appData)
	// 不隔离 LOCALAPPDATA 的话，测试机真实安装的 omp 会被检测到
	t.Setenv("LOCALAPPDATA", localAppData)
	return home, appData
}

func writePiConfig(t *testing.T, home, body string) string {
	t.Helper()
	p := filepath.Join(home, ".pi", "agent")
	if err := os.MkdirAll(p, 0o755); err != nil {
		t.Fatal(err)
	}
	f := filepath.Join(p, "mcp.json")
	if err := os.WriteFile(f, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	return f
}

func TestInstallPreservesOtherServers(t *testing.T) {
	home, _ := setupHome(t)
	f := writePiConfig(t, home, `{"mcpServers":{"other":{"command":"x","args":[]}}}`)

	res, err := Install(`D:\tools\docvault.exe`, `D:\我的文档`, false)
	if err != nil {
		t.Fatalf("Install: %v", err)
	}
	if len(res) == 0 || !res[0].Changed {
		t.Fatalf("pi not installed: %+v", res)
	}

	raw, _ := os.ReadFile(f)
	var cfg map[string]any
	if err := json.Unmarshal(raw, &cfg); err != nil {
		t.Fatalf("broken json: %v", err)
	}
	servers := cfg["mcpServers"].(map[string]any)
	if _, ok := servers["other"]; !ok {
		t.Fatal("existing server disappeared")
	}
	doc, ok := servers["docvault"].(map[string]any)
	if !ok {
		t.Fatal("docvault entry missing")
	}
	if doc["command"] != `D:\tools\docvault.exe` {
		t.Fatalf("command = %v", doc["command"])
	}
	env := doc["env"].(map[string]any)
	if env["DOCVAULT_ROOT"] != `D:\我的文档` {
		t.Fatalf("root = %v", env["DOCVAULT_ROOT"])
	}
}

func TestInstallIsIdempotent(t *testing.T) {
	home, _ := setupHome(t)
	writePiConfig(t, home, `{"mcpServers":{}}`)

	if _, err := Install(`D:\dv\docvault.exe`, `D:\docs`, false); err != nil {
		t.Fatal(err)
	}
	res, err := Install(`D:\dv\docvault.exe`, `D:\docs`, false)
	if err != nil {
		t.Fatal(err)
	}
	if res[0].Changed {
		t.Fatalf("second install should be a no-op: %+v", res[0])
	}
}

func TestInstallMakesBackup(t *testing.T) {
	home, _ := setupHome(t)
	writePiConfig(t, home, `{"mcpServers":{}}`)
	if _, err := Install(`D:\dv\docvault.exe`, `D:\docs`, false); err != nil {
		t.Fatal(err)
	}
	matches, _ := filepath.Glob(filepath.Join(home, ".pi", "agent", "mcp.json.bak-*"))
	if len(matches) != 1 {
		t.Fatalf("want exactly one backup, got %v", matches)
	}
}

func TestInstallRefusesBrokenJSON(t *testing.T) {
	home, _ := setupHome(t)
	writePiConfig(t, home, `{not json`)
	if _, err := Install(`D:\dv\docvault.exe`, `D:\docs`, false); err == nil {
		t.Fatal("must refuse to rewrite broken config")
	}
	raw, _ := os.ReadFile(filepath.Join(home, ".pi", "agent", "mcp.json"))
	if !strings.Contains(string(raw), "not json") {
		t.Fatal("broken config was modified")
	}
}

func TestDryRunWritesNothing(t *testing.T) {
	home, _ := setupHome(t)
	f := writePiConfig(t, home, `{"mcpServers":{}}`)
	before, _ := os.ReadFile(f)
	if _, err := Install(`D:\dv\docvault.exe`, `D:\docs`, true); err != nil {
		t.Fatal(err)
	}
	after, _ := os.ReadFile(f)
	if string(before) != string(after) {
		t.Fatal("dry-run modified the file")
	}
}

func TestDetectedListsExistingConfigs(t *testing.T) {
	home, _ := setupHome(t)
	if len(Detected()) != 0 {
		t.Fatalf("expected nothing detected, got %v", Detected())
	}
	writePiConfig(t, home, `{"mcpServers":{}}`)
	got := Detected()
	if len(got) != 1 || !strings.HasPrefix(got[0], "pi") {
		t.Fatalf("detected = %v", got)
	}
}

func TestWriteHandoff(t *testing.T) {
	dir := t.TempDir()
	exe := filepath.Join(dir, "docvault.exe")
	p, err := WriteHandoff(exe, `D:\docs`)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(p)
	if !strings.Contains(string(raw), "docvault") || !strings.Contains(string(raw), `D:\\docs`) {
		t.Fatalf("handoff = %s", raw)
	}
}

// omp 装好了但从未配过 MCP：目录在、mcp.json 不在，也必须识别并新建。
func TestDetectsOmpWithoutMCPFile(t *testing.T) {
	home, _ := setupHome(t)
	dir := filepath.Join(home, ".omp", "agent")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "config.yml"), []byte("theme: dark\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	got := Detected()
	if len(got) != 1 || !strings.HasPrefix(got[0], "omp") {
		t.Fatalf("omp not detected: %v", got)
	}
	if !strings.Contains(got[0], "将新建") {
		t.Fatalf("should warn the config file is new: %v", got)
	}

	res, err := Install(`D:\dv\docvault.exe`, `D:\docs`, false)
	if err != nil {
		t.Fatalf("Install: %v", err)
	}
	var omp *Result
	for i := range res {
		if res[i].Client == "omp" {
			omp = &res[i]
		}
	}
	if omp == nil || !omp.Changed {
		t.Fatalf("install result = %+v", res)
	}
	p := filepath.Join(dir, "mcp.json")
	raw, err := os.ReadFile(p)
	if err != nil {
		t.Fatalf("mcp.json not created: %v", err)
	}
	if !strings.Contains(string(raw), "docvault") {
		t.Fatalf("content = %s", raw)
	}
	// 新建的文件不该产生备份（没有旧内容可备份）
	backups, _ := filepath.Glob(p + ".bak-*")
	if len(backups) != 0 {
		t.Fatalf("unexpected backup for new file: %v", backups)
	}
}

// Claude 只装了桌面端、没配过 MCP 时同样要识别。
func TestDetectsClaudeByDirectory(t *testing.T) {
	_, appData := setupHome(t)
	if err := os.MkdirAll(filepath.Join(appData, "Claude"), 0o755); err != nil {
		t.Fatal(err)
	}
	got := Detected()
	if len(got) != 1 || !strings.HasPrefix(got[0], "claude") {
		t.Fatalf("claude not detected: %v", got)
	}
	if _, err := Install(`D:\dv\docvault.exe`, `D:\docs`, false); err != nil {
		t.Fatalf("Install: %v", err)
	}
	p := filepath.Join(appData, "Claude", "claude_desktop_config.json")
	raw, err := os.ReadFile(p)
	if err != nil {
		t.Fatalf("config not created: %v", err)
	}
	if !strings.Contains(string(raw), "docvault") {
		t.Fatalf("content = %s", raw)
	}
}

func TestRemoveDeletesOnlyOurEntry(t *testing.T) {
	home, _ := setupHome(t)
	f := writePiConfig(t, home, `{"mcpServers":{"other":{"command":"x"},"docvault":{"command":"y","args":["mcp"]}}}`)

	res, err := Remove(false)
	if err != nil {
		t.Fatalf("Remove: %v", err)
	}
	if len(res) != 1 || !res[0].Changed {
		t.Fatalf("result = %+v", res)
	}

	raw, _ := os.ReadFile(f)
	var cfg map[string]any
	json.Unmarshal(raw, &cfg)
	servers := cfg["mcpServers"].(map[string]any)
	if _, ok := servers["docvault"]; ok {
		t.Fatal("docvault still present")
	}
	if _, ok := servers["other"]; !ok {
		t.Fatal("other server was removed too")
	}
}

func TestRemoveIsNoOpWhenAbsent(t *testing.T) {
	home, _ := setupHome(t)
	writePiConfig(t, home, `{"mcpServers":{"other":{"command":"x"}}}`)
	res, err := Remove(false)
	if err != nil {
		t.Fatal(err)
	}
	if res[0].Changed {
		t.Fatalf("should be no-op: %+v", res)
	}
}

func TestRemoveDryRunWritesNothing(t *testing.T) {
	home, _ := setupHome(t)
	f := writePiConfig(t, home, `{"mcpServers":{"docvault":{"command":"y"}}}`)
	before, _ := os.ReadFile(f)
	if _, err := Remove(true); err != nil {
		t.Fatal(err)
	}
	after, _ := os.ReadFile(f)
	if string(before) != string(after) {
		t.Fatal("dry-run modified config")
	}
}

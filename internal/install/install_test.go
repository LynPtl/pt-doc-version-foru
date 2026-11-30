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
	t.Setenv("USERPROFILE", home)
	t.Setenv("HOME", home)
	t.Setenv("APPDATA", appData)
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

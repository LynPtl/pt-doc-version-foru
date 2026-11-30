// Package install 把 MCP 配置自动写进桌面 agent 的配置文件。
//
// 目标：文员不用打开 JSON、不用找路径。能自动写的就自动写（先备份、只增不改），
// 不认识的客户端就把一份现成配置放到 exe 旁边，交给 IT 贴一次。
package install

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// Entry 是写进 mcpServers 的那一条。
func Entry(exe, workspace string) map[string]any {
	return map[string]any{
		"type":    "stdio",
		"command": exe,
		"args":    []string{"mcp"},
		"env":     map[string]string{"DOCVAULT_ROOT": workspace},
	}
}

type target struct {
	Name string
	Path func() string
	// Installed 判断客户端是否装在机器上。不能拿配置文件是否存在当判据——
	// 装好了但从未配过 MCP 的客户端（比如 omp）根本没有那个文件。
	Installed func() bool
}

func targets() []target {
	home, _ := os.UserHomeDir()
	appData := os.Getenv("APPDATA")
	localAppData := os.Getenv("LOCALAPPDATA")

	dirExists := func(p string) bool {
		if p == "" {
			return false
		}
		st, err := os.Stat(p)
		return err == nil && st.IsDir()
	}

	return []target{
		{
			Name: "pi",
			Path: func() string {
				if home == "" {
					return ""
				}
				return filepath.Join(home, ".pi", "agent", "mcp.json")
			},
			Installed: func() bool {
				if home == "" {
					return false
				}
				return dirExists(filepath.Join(home, ".pi", "agent"))
			},
		},
		{
			Name: "claude",
			Path: func() string {
				if appData == "" {
					return ""
				}
				return filepath.Join(appData, "Claude", "claude_desktop_config.json")
			},
			Installed: func() bool {
				return dirExists(filepath.Join(appData, "Claude"))
			},
		},
		{
			Name: "omp",
			Path: func() string {
				if home == "" {
					return ""
				}
				return filepath.Join(home, ".omp", "agent", "mcp.json")
			},
			Installed: func() bool {
				// 认 agent 目录或安装目录，任一存在就算装了
				if home != "" && dirExists(filepath.Join(home, ".omp", "agent")) {
					return true
				}
				return localAppData != "" && fileExists(filepath.Join(localAppData, "omp", "omp.exe"))
			},
		},
	}
}

func fileExists(p string) bool {
	if p == "" {
		return false
	}
	st, err := os.Stat(p)
	return err == nil && !st.IsDir()
}

// Detected 返回机器上装有客户端的条目（不管它有没有配过 MCP）。
func Detected() []string {
	var out []string
	for _, t := range targets() {
		p := t.Path()
		if p == "" || t.Installed == nil || !t.Installed() {
			continue
		}
		note := ""
		if !fileExists(p) {
			note = "，尚未配置过 MCP（将新建）"
		}
		out = append(out, t.Name+" ("+p+")"+note)
	}
	sort.Strings(out)
	return out
}

// Result 是一个客户端的安装结果。
type Result struct {
	Client  string
	Path    string
	Changed bool
	Note    string
}

// Install 把 docvault 写进每个已检测客户端的 mcpServers，先备份原文件。
// dryRun 只报告将要做什么，不落盘。
func Install(exe, workspace string, dryRun bool) ([]Result, error) {
	var results []Result
	for _, t := range targets() {
		p := t.Path()
		if p == "" {
			continue
		}
		if t.Installed == nil || !t.Installed() {
			results = append(results, Result{Client: t.Name, Path: p, Note: "未安装，跳过"})
			continue
		}
		changed, err := mergeInto(p, exe, workspace, dryRun)
		if err != nil {
			return results, fmt.Errorf("%s: %w", t.Name, err)
		}
		note := "已写入"
		if !changed {
			note = "已经配置过，无需改动"
		}
		if dryRun {
			note = "将写入（预演）"
		}
		results = append(results, Result{Client: t.Name, Path: p, Changed: changed, Note: note})
	}
	return results, nil
}

// mergeInto 只增不改：保留用户已有配置，只覆盖同名条目；文件不存在就新建。
func mergeInto(path, exe, workspace string, dryRun bool) (bool, error) {
	raw, err := os.ReadFile(path)
	created := false
	if os.IsNotExist(err) {
		created = true
		raw = []byte{}
		err = nil
	}
	if err != nil {
		return false, err
	}
	cfg := map[string]any{}
	if len(strings.TrimSpace(string(raw))) > 0 {
		if err := json.Unmarshal(raw, &cfg); err != nil {
			return false, fmt.Errorf("现有配置不是合法 JSON，已跳过以免破坏: %w", err)
		}
	}

	servers, _ := cfg["mcpServers"].(map[string]any)
	if servers == nil {
		servers = map[string]any{}
	}
	if existing, ok := servers["docvault"].(map[string]any); ok {
		if sameEntry(existing, exe, workspace) {
			return false, nil
		}
	}
	servers["docvault"] = Entry(exe, workspace)
	cfg["mcpServers"] = servers

	out, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return false, err
	}
	if dryRun {
		return true, nil
	}

	if !created {
		backup := path + ".bak-" + time.Now().Format("20060102-150405")
		if err := os.WriteFile(backup, raw, 0o644); err != nil {
			return false, fmt.Errorf("备份失败: %w", err)
		}
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return false, err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, append(out, '\n'), 0o644); err != nil {
		return false, err
	}
	return true, os.Rename(tmp, path)
}

func sameEntry(e map[string]any, exe, workspace string) bool {
	cmd, _ := e["command"].(string)
	if filepath.Clean(cmd) != filepath.Clean(exe) {
		return false
	}
	env, _ := e["env"].(map[string]any)
	if env == nil {
		if em, ok := e["env"].(map[string]string); ok {
			return em["DOCVAULT_ROOT"] == workspace
		}
		return false
	}
	root, _ := env["DOCVAULT_ROOT"].(string)
	return root == workspace
}

// WriteHandoff 把配置写到 exe 旁边，供不认识的客户端手工接入。
func WriteHandoff(exe, workspace string) (string, error) {
	p := filepath.Join(filepath.Dir(exe), "mcp-config.json")
	cfg := map[string]any{"mcpServers": map[string]any{"docvault": Entry(exe, workspace)}}
	b, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return "", err
	}
	if err := os.WriteFile(p, append(b, '\n'), 0o644); err != nil {
		return "", err
	}
	return p, nil
}

// Remove 从各客户端配置里删掉 docvault 条目，保留其它 server 与文件本身。
func Remove(dryRun bool) ([]Result, error) {
	var results []Result
	for _, t := range targets() {
		p := t.Path()
		if p == "" {
			continue
		}
		if t.Installed == nil || !t.Installed() {
			continue
		}
		if !fileExists(p) {
			results = append(results, Result{Client: t.Name, Path: p, Note: "没有配置文件，跳过"})
			continue
		}
		changed, err := removeFrom(p, dryRun)
		if err != nil {
			return results, fmt.Errorf("%s: %w", t.Name, err)
		}
		note := "已移除"
		if !changed {
			note = "本来就没有，跳过"
		} else if dryRun {
			note = "将移除（预演）"
		}
		results = append(results, Result{Client: t.Name, Path: p, Changed: changed, Note: note})
	}
	return results, nil
}

func removeFrom(path string, dryRun bool) (bool, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return false, err
	}
	cfg := map[string]any{}
	if len(strings.TrimSpace(string(raw))) > 0 {
		if err := json.Unmarshal(raw, &cfg); err != nil {
			return false, fmt.Errorf("现有配置不是合法 JSON，已跳过以免破坏: %w", err)
		}
	}
	servers, _ := cfg["mcpServers"].(map[string]any)
	if servers == nil {
		return false, nil
	}
	if _, ok := servers["docvault"]; !ok {
		return false, nil
	}
	delete(servers, "docvault")
	out, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return false, err
	}
	if dryRun {
		return true, nil
	}
	backup := path + ".bak-" + time.Now().Format("20060102-150405")
	if err := os.WriteFile(backup, raw, 0o644); err != nil {
		return false, fmt.Errorf("备份失败: %w", err)
	}
	return true, os.WriteFile(path, append(out, '\n'), 0o644)
}

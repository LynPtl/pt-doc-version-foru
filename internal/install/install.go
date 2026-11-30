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
		"command": exe,
		"args":    []string{"mcp"},
		"env":     map[string]string{"DOCVAULT_ROOT": workspace},
	}
}

type target struct {
	Name string
	Path func() string
}

func targets() []target {
	return []target{
		{
			Name: "pi",
			Path: func() string {
				home, err := os.UserHomeDir()
				if err != nil {
					return ""
				}
				return filepath.Join(home, ".pi", "agent", "mcp.json")
			},
		},
		{
			Name: "claude",
			Path: func() string {
				appData := os.Getenv("APPDATA")
				if appData == "" {
					return ""
				}
				return filepath.Join(appData, "Claude", "claude_desktop_config.json")
			},
		},
		{
			Name: "omp",
			Path: func() string {
				home, err := os.UserHomeDir()
				if err != nil {
					return ""
				}
				return filepath.Join(home, ".omp", "agent", "mcp.json")
			},
		},
	}
}

// Detected 返回检测到的客户端（配置文件已存在）。
func Detected() []string {
	var out []string
	for _, t := range targets() {
		p := t.Path()
		if p == "" {
			continue
		}
		if _, err := os.Stat(p); err == nil {
			out = append(out, t.Name+" ("+p+")")
		}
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
		if _, err := os.Stat(p); err != nil {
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

// mergeInto 只增不改：保留用户已有配置，只覆盖同名条目。
func mergeInto(path, exe, workspace string, dryRun bool) (bool, error) {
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

	backup := path + ".bak-" + time.Now().Format("20060102-150405")
	if err := os.WriteFile(backup, raw, 0o644); err != nil {
		return false, fmt.Errorf("备份失败: %w", err)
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

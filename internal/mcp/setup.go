package mcp

// 引导配置：工作目录还没初始化时，服务也能启动，先用几个工具把配置问清楚。
// 这样用户装好之后只需要对 agent 说一句「帮我配置」，剩下的由 agent 一步步问。

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"pt-doc-version-foru/internal/app"
	"pt-doc-version-foru/internal/remote"
)

func setupTools() []map[string]any {
	str := func(desc string) map[string]any { return map[string]any{"type": "string", "description": desc} }
	return []map[string]any{
		{
			"name":        "get_started",
			"description": "当前还没配置。调用这个拿到配置清单和当前状态，然后按顺序问用户。",
			"inputSchema": map[string]any{"type": "object", "properties": map[string]any{}},
		},
		{
			"name": "configure",
			"description": "按用户回答完成配置：选工作目录、填名字邮箱、决定要不要接 Gitee。" +
				"令牌优先让用户放进环境变量 DOCVAULT_TOKEN；用户坚持贴给你时再作为参数传入，程序不会把它写进磁盘。",
			"inputSchema": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"workspace":   str("把文档放在哪个文件夹（建议 文档\\我的文档）"),
					"name":        str("用户的名字，会出现在每条历史记录里"),
					"email":       str("用户邮箱"),
					"gitee_user":  str("Gitee 账号名；不接 Gitee 就留空，只做本机存档"),
					"token":       str("Gitee 私人令牌（可选，优先用环境变量）"),
					"prefix":      str("仓库名前缀，默认 docs"),
					"used_mb":     str("账号里已经占用的容量（MB），不知道就填 0"),
					"reset":       str("填 yes 表示重新配置"),
				},
				"required": []string{"name", "email"},
			},
		},
	}
}

func (s *Server) dispatch(name string, args map[string]any) (string, error) {
	switch name {
	case "get_started":
		return s.handleGetStarted(), nil
	case "configure":
		return s.handleConfigure(args)
	}
	if s.app == nil {
		return "", fmt.Errorf("还没完成初始化。先调用 get_started 看要准备什么，再调用 configure")
	}
	return s.call(name, args)
}

func (s *Server) handleGetStarted() string {
	var b strings.Builder
	if s.Configured() {
		fmt.Fprintf(&b, "已经配置好了，工作目录：%s\n", s.app.Root())
		b.WriteString("可以直接开始：让用户说「把某个文件存一下」，或问「这份文件改过哪些」。\n")
		return b.String()
	}

	b.WriteString("还没配置。按下面顺序问用户，每个问题等回答后再问下一个：\n\n")
	b.WriteString("1. 文档放在哪个文件夹？（默认：文档\\我的文档）\n")
	b.WriteString("2. 你的名字和邮箱？（名字会出现在每条历史记录里）\n")
	b.WriteString("3. 要不要把历史备份到 Gitee？（要的话需要账号名和私人令牌；不要就只在本机存档）\n\n")
	fmt.Fprintf(&b, "当前工作目录：%s\n", s.root)
	if s.openErr != nil {
		fmt.Fprintf(&b, "状态：%s\n", s.openErr)
	}
	b.WriteString("问清楚后调用 configure，参数用用户的原话，不要替用户编名字或邮箱。")
	return b.String()
}

func (s *Server) handleConfigure(args map[string]any) (string, error) {
	reset := strings.EqualFold(argStr(args, "reset"), "yes")

	if s.Configured() && !reset {
		return fmt.Sprintf("已经配置好了（工作目录 %s）。如果要重新配置，调用 configure 并带上 reset=yes。", s.app.Root()), nil
	}

	name := strings.TrimSpace(argStr(args, "name"))
	email := strings.TrimSpace(argStr(args, "email"))
	if name == "" || email == "" {
		return "", fmt.Errorf("还差用户的名字和邮箱：请先问用户，再调用 configure")
	}

	ws := strings.TrimSpace(argStr(args, "workspace"))
	if ws == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", fmt.Errorf("无法确定默认目录，请让用户指定一个文件夹")
		}
		ws = filepath.Join(home, "Documents", "我的文档")
	}
	ws = filepath.Clean(ws)

	giteeUser := strings.TrimSpace(argStr(args, "gitee_user"))
	token := strings.TrimSpace(argStr(args, "token"))
	if token == "" {
		token = os.Getenv("DOCVAULT_TOKEN")
	}
	if giteeUser != "" && token == "" {
		return "", fmt.Errorf("接了 Gitee 但没有令牌：请让用户提供私人令牌，或先在环境变量里设置 DOCVAULT_TOKEN")
	}

	prefix := argStr(args, "prefix")
	if prefix == "" {
		prefix = app.DefaultPrefix
	}
	var usedMB int64
	if v := argStr(args, "used_mb"); v != "" {
		fmt.Sscanf(v, "%d", &usedMB)
	}

	var api app.RepoAPI
	if giteeUser != "" {
		api = remote.NewGitee(giteeUser, token)
	}

	a, err := app.Init(ws, app.Options{
		Author:        app.Author{Name: name, Email: email},
		API:           api,
		Username:      giteeUser,
		Token:         token,
		Prefix:        prefix,
		BaselineBytes: usedMB << 20,
	})
	if err != nil {
		return "", err
	}

	s.mu.Lock()
	s.app = a
	s.root = ws
	s.openErr = nil
	s.mu.Unlock()

	var b strings.Builder
	fmt.Fprintf(&b, "配置完成：%s\n", a.Root())
	if giteeUser != "" {
		fmt.Fprintf(&b, "远端：Gitee / %s，已在账号下建好私有仓库 %s-001\n", giteeUser, prefix)
		b.WriteString("令牌只存在程序内存里，没有写进任何文件。\n")
	} else {
		b.WriteString("远端：仅本机（之后想接 Gitee 可以重新配置）\n")
	}
	b.WriteString("现在可以这样开始：把文档放进这个文件夹，然后说「把 XX 存一下」。")
	return b.String(), nil
}

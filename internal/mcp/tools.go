package mcp

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"pt-doc-version-foru/internal/app"
	"pt-doc-version-foru/internal/store"
)

func tools() []map[string]any {
	str := func(desc string) map[string]any { return map[string]any{"type": "string", "description": desc} }
	strs := func(desc string) map[string]any {
		return map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": desc}
	}
	boolean := func(desc string) map[string]any { return map[string]any{"type": "boolean", "description": desc} }
	schema := func(props map[string]any, required ...string) map[string]any {
		s := map[string]any{"type": "object", "properties": props}
		if len(required) > 0 {
			s["required"] = required
		}
		return s
	}

	return []map[string]any{
		{
			"name":        "list_docs",
			"description": "列出「我的文档」里的文件；changed_only=true 只看改了还没存档的。",
			"inputSchema": schema(map[string]any{"changed_only": boolean("只看未存档的")}),
		},
		{
			"name":        "checkin",
			"description": "把一个或多个文件存成一个版本。不给 note 时按内容变化自动写说明。",
			"inputSchema": schema(map[string]any{
				"paths": strs("要存档的文件（相对「我的文档」的路径）"),
				"note":  str("这一版改了什么，一句话"),
			}, "paths"),
		},
		{
			"name": "set_note",
			"description": "把某一版的说明改成更好的一句。历史本身不改，只改显示的文字。" +
				"用户说「这版说明改一下」「写成我领导能看懂的话」时用。",
			"inputSchema": schema(map[string]any{
				"path":    str("文件路径"),
				"version": str("哪一版，可只用前 7 位"),
				"note":    str("新的说明，一句话、业务语言"),
			}, "path", "version", "note"),
		},
		{
			"name":        "list_versions",
			"description": "看某个文件的历史版本，最新的在前。",
			"inputSchema": schema(map[string]any{
				"path":  str("文件路径"),
				"since": str("只看最近多久，例如 7d / 30d"),
			}, "path"),
		},
		{
			"name":        "restore",
			"description": "把文件恢复到某个历史版本；历史不会被改写，这次恢复本身记为新版本。",
			"inputSchema": schema(map[string]any{
				"path":          str("文件路径"),
				"version":       str("版本号，可只用前 7 位"),
				"confirm_token": str("确认令牌：先不带调用一次，按提示带上再调用"),
			}, "path", "version"),
		},
		{
			"name":        "list_lines",
			"description": "列出版本线（同事发来的并行稿）。",
			"inputSchema": schema(map[string]any{}),
		},
		{
			"name":        "import_parallel",
			"description": "把同事发来的稿子导入成一条并行稿，和主线并行保存。",
			"inputSchema": schema(map[string]any{
				"path":          str("这份稿子对应哪个文件"),
				"source_file":   str("外部稿在本机的位置"),
				"base_version":  str("基于哪个版本改的（可省略，默认最新）"),
				"confirm_token": str("确认令牌"),
			}, "path", "source_file"),
		},
		{
			"name":        "compare",
			"description": "对比两条线，告诉用户哪些段落只有一边改了、哪些两边都改了。",
			"inputSchema": schema(map[string]any{
				"path":   str("文件路径"),
				"line_a": str("A 线，默认 main"),
				"line_b": str("B 线"),
			}, "path", "line_b"),
		},
		{
			"name":        "merge_line",
			"description": "用户已经手工合好最终稿后，把并行稿合回主线。",
			"inputSchema": schema(map[string]any{
				"path":          str("文件路径"),
				"line":          str("要合回的版本线"),
				"final_file":    str("最终稿在本机的位置"),
				"note":          str("这次汇合的说明"),
				"confirm_token": str("确认令牌"),
			}, "path", "line", "final_file"),
		},
		{
			"name":        "preview_version",
			"description": "只读查看某个历史版本的内容：不改文件、不产生新版本。用户说「看看上周那版」时用。",
			"inputSchema": schema(map[string]any{
				"path":           str("文件路径"),
				"version":        str("版本号，可只写前 7 位"),
				"max_paragraphs": map[string]any{"type": "number", "description": "最多返回多少段，默认 50"},
			}, "path", "version"),
		},
		{
			"name":        "open_ui",
			"description": "打开本机页面：文件列表、版本时间线、回滚、并行稿对比。用户说「打开存档页面」时用。",
			"inputSchema": schema(map[string]any{"port": map[string]any{"type": "number", "description": "端口，默认 8787"}}),
		},
		{
			"name":        "storage_status",
			"description": "看容量：当前仓库用了多少、全账号用了多少、还剩多少。",
			"inputSchema": schema(map[string]any{}),
		},
		{
			"name":        "export_archive",
			"description": "把全部历史导出成一个自包含的归档目录，用于换账号或长期留存。",
			"inputSchema": schema(map[string]any{
				"dest_dir":      str("导出到哪里（不能放在「我的文档」里面）"),
				"confirm_token": str("确认令牌"),
			}, "dest_dir"),
		},
	}
}

func (s *Server) call(name string, args map[string]any) (string, error) {
	a := s.app
	switch name {
	case "list_docs":
		docs, err := a.ListDocs(argBool(args, "changed_only"))
		if err != nil {
			return "", err
		}
		if len(docs) == 0 {
			return "没有符合条件的文件。", nil
		}
		var b strings.Builder
		for _, d := range docs {
			state := "已存档"
			if d.Changed {
				state = "有改动，未存档"
			}
			fmt.Fprintf(&b, "%s  %.1f KB  %s\n", d.Path, float64(d.Size)/1024, state)
		}
		return b.String(), nil

	case "checkin":
		paths := argStrs(args, "paths")
		if len(paths) == 0 {
			return "", fmt.Errorf("请告诉我先存哪个文件")
		}
		vs, err := a.Checkin(paths, argStr(args, "note"))
		if err != nil {
			return "", err
		}
		var b strings.Builder
		for _, v := range vs {
			for _, d := range v.Docs {
				fmt.Fprintf(&b, "已存档 %s → 第 %s 版：%s\n", d.Path, short(v.Hash), v.Note)
			}
		}
		st := a.Status()
		fmt.Fprintf(&b, "当前仓库 %s：%.1f MB / %.1f MB，全账号 %.1f MB\n",
			st.Active, mb(st.ShardBytes), mb(st.LimitBytes), mb(st.UsedBytes))
		return b.String(), nil

	case "set_note":
		if err := a.SetNote(argStr(args, "path"), argStr(args, "version"), argStr(args, "note")); err != nil {
			return "", err
		}
		return "说明已改。历史本身没有变。", nil

	case "list_versions":
		vs, err := a.Log(argStr(args, "path"))
		if err != nil {
			return "", err
		}
		vs = filterSince(vs, argStr(args, "since"))
		if len(vs) == 0 {
			return "这个文件还没有版本记录。", nil
		}
		var b strings.Builder
		for _, v := range vs {
			fmt.Fprintf(&b, "%s  %s  %s\n", v.Time.Format("2006-01-02 15:04"), short(v.Hash), v.Note)
		}
		return b.String(), nil

	case "restore":
		path, version := argStr(args, "path"), argStr(args, "version")
		action := "restore:" + path + ":" + version
		if !s.consumeConfirm(argStr(args, "confirm_token"), action) {
			return "", s.needConfirm(action, fmt.Sprintf("把 %s 恢复到 %s", path, short(version)))
		}
		v, err := a.Restore(path, version)
		if err != nil {
			return "", err
		}
		return fmt.Sprintf("已恢复 %s（新版本 %s），历史没有被改写。", v.Docs[0].Path, short(v.Hash)), nil

	case "list_lines":
		lines, err := a.ListLines()
		if err != nil {
			return "", err
		}
		if len(lines) == 0 {
			return "没有并行稿。", nil
		}
		var b strings.Builder
		for _, l := range lines {
			state := "待合并"
			if l.Merged {
				state = "已合并"
			}
			fmt.Fprintf(&b, "%s  %s  %s\n", l.Name, l.Updated.Format("2006-01-02 15:04"), state)
		}
		return b.String(), nil

	case "import_parallel":
		path, src := argStr(args, "path"), argStr(args, "source_file")
		action := "import:" + path + ":" + src
		if !s.consumeConfirm(argStr(args, "confirm_token"), action) {
			return "", s.needConfirm(action, fmt.Sprintf("把外部稿 %s 作为 %s 的并行稿导入", src, path))
		}
		v, err := a.ImportParallel(path, src, argStr(args, "base_version"))
		if err != nil {
			return "", err
		}
		lines, _ := a.ListLines()
		name := ""
		for _, l := range lines {
			if !l.Merged {
				name = l.Name
			}
		}
		return fmt.Sprintf("已导入为并行稿 %s（%s）。", name, short(v.Hash)), nil

	case "compare":
		la := argStr(args, "line_a")
		if la == "" {
			la = app.MainLine
		}
		got, err := a.Compare(argStr(args, "path"), la, argStr(args, "line_b"))
		if err != nil {
			return "", err
		}
		label := map[string]string{"only_a": "只有 A 改", "only_b": "只有 B 改", "both": "两边都改"}
		var b strings.Builder
		for _, c := range got {
			fmt.Fprintf(&b, "[%s] %s\n", label[c.Kind], c.Text)
		}
		b.WriteString("合并这一步由用户来做：改好最终稿后再调用 merge_line。")
		return b.String(), nil

	case "merge_line":
		path, line, final := argStr(args, "path"), argStr(args, "line"), argStr(args, "final_file")
		action := "merge:" + path + ":" + line
		if !s.consumeConfirm(argStr(args, "confirm_token"), action) {
			return "", s.needConfirm(action, fmt.Sprintf("把 %s 合回主线", line))
		}
		v, err := a.MergeLine(path, line, final, argStr(args, "note"))
		if err != nil {
			return "", err
		}
		return fmt.Sprintf("已汇合：%s → 第 %s 版，分叉历史保留了。", v.Docs[0].Path, short(v.Hash)), nil

	case "preview_version":
		pv, err := a.Preview(argStr(args, "path"), argStr(args, "version"))
		if err != nil {
			return "", err
		}
		if pv.Unsupported {
			return fmt.Sprintf("%s（%s，%.1f KB）\n这类文件页面无法显示内容，只能下载后用 Word 打开。",
				pv.Path, pv.Time.Format("2006-01-02 15:04"), float64(pv.Size)/1024), nil
		}
		limit := 50
		if v, ok := args["max_paragraphs"].(float64); ok && v > 0 {
			limit = int(v)
		}
		var b strings.Builder
		fmt.Fprintf(&b, "%s · 第 %s 版（%s）\n说明：%s\n\n", pv.Path, short(pv.Version), pv.Time.Format("2006-01-02 15:04"), pv.Note)
		for i, p := range pv.Paragraphs {
			if i >= limit {
				fmt.Fprintf(&b, "……（还有 %d 段，需要的话提高 max_paragraphs）\n", len(pv.Paragraphs)-limit)
				break
			}
			fmt.Fprintf(&b, "%d. %s\n", i+1, p)
		}
		b.WriteString("\n这只是预览，文件没有被改动；要恢复请用 restore。")
		return b.String(), nil

	case "open_ui":
		port := 8787
		if v, ok := args["port"]; ok {
			// 0 表示让系统随机分配（测试与端口冲突时都用得上）
			if n, ok := v.(float64); ok && n >= 0 && n < 65536 {
				port = int(n)
			}
		}
		url, err := s.openUI(port)
		if err != nil {
			return "", err
		}
		return "已打开：" + url + "\n如果浏览器没弹出，把上面的地址复制到浏览器。", nil

	case "storage_status":
		if a.HasRemote() && a.MeasureStale(30*time.Minute) {
			ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
			_, _ = a.MeasureAccount(ctx)
			cancel()
		}
		st := a.Status()
		state := "宽裕"
		if st.QuotaBytes > 0 {
			ratio := float64(st.UsedBytes) / float64(st.QuotaBytes)
			switch {
			case ratio >= 0.95:
				state = "已满，必须导出归档并另开新号"
			case ratio >= 0.90:
				state = "快满了，建议准备归档"
			}
		}
		var b strings.Builder
		fmt.Fprintf(&b, "账号已用 %.1f MB / %.1f MB（%.0f%%），共 %d 个仓库（已封存 %d 个）\n",
			mb(st.UsedBytes), mb(st.QuotaBytes), ratioPercent(st.UsedBytes, st.QuotaBytes), st.Shards, st.Sealed)
		switch {
		case st.Measured:
			fmt.Fprintf(&b, "其中本工具 %.1f MB，账号里其它文件 %.1f MB（测量于 %s）\n",
				mb(st.UsedBytes-st.OthersBytes), mb(st.OthersBytes), st.OthersAt.Format("01-02 15:04"))
		case st.Baseline > 0:
			fmt.Fprintf(&b, "其中本工具 %.1f MB，账号里其它文件 %.1f MB（手工登记）\n",
				mb(st.UsedBytes-st.Baseline), mb(st.Baseline))
		default:
			b.WriteString("账号里其它文件未测量（未接远端账号）\n")
		}
		fmt.Fprintf(&b, "当前写入仓 %s：%.1f MB / %.1f MB（写满自动封存并开下一个）\n",
			st.Active, mb(st.ShardBytes), mb(st.LimitBytes))
		fmt.Fprintf(&b, "状态：%s\n", state)
		if st.Pending {
			b.WriteString("有未推送的提交，稍后会自动重试。\n")
		}
		return b.String(), nil

	case "export_archive":
		dest := argStr(args, "dest_dir")
		action := "export:" + dest
		if !s.consumeConfirm(argStr(args, "confirm_token"), action) {
			return "", s.needConfirm(action, "导出全部历史到 "+dest)
		}
		res, err := a.ExportArchive(dest)
		if err != nil {
			return "", err
		}
		return fmt.Sprintf("已导出到 %s：%d 个仓库、%d 个文件、%.1f MB。", res.Path, len(res.Shards), res.Docs, float64(res.SizeBytes)/(1<<20)), nil

	default:
		return "", fmt.Errorf("没有这个功能：%s", name)
	}
}

func argStr(m map[string]any, k string) string {
	if v, ok := m[k]; ok {
		if s, ok := v.(string); ok {
			return s
		}
	}
	return ""
}

func argStrs(m map[string]any, k string) []string {
	raw, ok := m[k]
	if !ok {
		return nil
	}
	arr, ok := raw.([]any)
	if !ok {
		if s, ok := raw.(string); ok {
			return []string{s}
		}
		return nil
	}
	out := make([]string, 0, len(arr))
	for _, v := range arr {
		if s, ok := v.(string); ok {
			out = append(out, s)
		}
	}
	return out
}

func argBool(m map[string]any, k string) bool {
	if v, ok := m[k]; ok {
		if b, ok := v.(bool); ok {
			return b
		}
	}
	return false
}

func short(h string) string {
	if len(h) > 7 {
		return h[:7]
	}
	return h
}

func mb(b int64) float64 { return float64(b) / (1 << 20) }

func ratioPercent(used, total int64) float64 {
	if total <= 0 {
		return 0
	}
	return float64(used) * 100 / float64(total)
}

func filterSince(vs []store.Version, since string) []store.Version {
	if since == "" {
		return vs
	}
	d, err := parseSince(since)
	if err != nil {
		return vs
	}
	cut := time.Now().Add(-d)
	var out []store.Version
	for _, v := range vs {
		if !v.Time.Before(cut) {
			out = append(out, v)
		}
	}
	return out
}

func parseSince(s string) (time.Duration, error) {
	if strings.HasSuffix(s, "d") {
		n, err := strconv.Atoi(strings.TrimSuffix(s, "d"))
		if err != nil {
			return 0, err
		}
		return time.Duration(n) * 24 * time.Hour, nil
	}
	return time.ParseDuration(s)
}

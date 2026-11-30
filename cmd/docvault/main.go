// docvault：文员的文档存档工具。
//
// M1 命令：init / checkin / log / restore / status / sync。
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"text/tabwriter"
	"time"

	"path/filepath"

	"pt-doc-version-foru/internal/install"
	"pt-doc-version-foru/internal/mcp"
	"pt-doc-version-foru/internal/sandbox"
	"pt-doc-version-foru/internal/ui"

	"pt-doc-version-foru/internal/app"
	"pt-doc-version-foru/internal/remote"
	"pt-doc-version-foru/internal/render"
	"pt-doc-version-foru/internal/store"
)

func main() {
	if len(os.Args) < 2 {
		usage()
		os.Exit(2)
	}
	var err error
	switch os.Args[1] {
	case "init":
		err = cmdInit(os.Args[2:])
	case "checkin":
		err = cmdCheckin(os.Args[2:])
	case "prepare":
		err = cmdPrepare(os.Args[2:])
	case "log":
		err = cmdLog(os.Args[2:])
	case "restore":
		err = cmdRestore(os.Args[2:])
	case "lines":
		err = cmdLines(os.Args[2:])
	case "import":
		err = cmdImport(os.Args[2:])
	case "compare":
		err = cmdCompare(os.Args[2:])
	case "merge":
		err = cmdMerge(os.Args[2:])
	case "status":
		err = cmdStatus(os.Args[2:])
	case "usage":
		err = cmdUsage(os.Args[2:])
	case "pull":
		err = cmdPull(os.Args[2:])
	case "sync":
		err = cmdSync(os.Args[2:])
	case "mcp":
		err = cmdMCP(os.Args[2:])
	case "config":
		err = cmdConfig(os.Args[2:])
	case "office":
		err = cmdOffice(os.Args[2:])
	case "ui":
		err = cmdUI(os.Args[2:])
	case "sandbox":
		err = cmdSandbox(os.Args[2:])
	case "uninstall":
		err = cmdUninstall(os.Args[2:])
	case "install":
		err = cmdInstall(os.Args[2:])
	case "doctor":
		err = cmdDoctor(os.Args[2:])
	case "archive":
		err = cmdArchive(os.Args[2:])
	default:
		usage()
		os.Exit(2)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "出错："+err.Error())
		os.Exit(1)
	}
}

func usage() {
	fmt.Fprint(os.Stderr, strings.TrimSpace(`
用法：
  docvault init    [--root 工作目录] [--name 张三] [--email z@example.com]
                   [--remote 远端基地址] [--limit-mb 450]
  docvault checkin [--note "改了什么"] <文件...>
  docvault prepare <文件...>
  docvault log     <文件>
  docvault restore <文件> <版本号>
  docvault lines
  docvault import  <文件> <外部稿路径> [--base 版本号]
  docvault compare <文件> [--a main] [--b 线名]
  docvault merge   <文件> <线名> <最终稿路径> [--note "说明"]
  docvault status
  docvault usage [--set-used-mb 数字]   （看容量；登记账号里其它仓库的占用）
  docvault pull          （从远端取回新提交；只在能快进时前进）
  docvault pull --keep-local  （冲突时以远端为准，本地这版存成并行稿）
  docvault sync
  docvault mcp          （给 agent 调用的 stdio 服务）
  docvault ui [--port 8787] [--no-open]   （本机页面：文件、时间线、回滚；默认自动打开浏览器）
  docvault archive <导出目录>          （导出全部历史，自包含）
  docvault install [--workspace 目录] [--dry-run] [--list]   （自动写 MCP 配置）
  docvault sandbox [--dir 目录]        （建一个可丢弃的演练环境）
  docvault uninstall [--dry-run]       （从各助手配置里移除 docvault）
  docvault doctor                       （自检：是否配置好、容量、令牌）
  docvault config       （打印 MCP 客户端配置片段）

工作目录默认取环境变量 DOCVAULT_ROOT，未设置则用当前目录。
远端基地址为空时只做本地版本库；每个分片仓推送到 <基地址>/<仓名>.git。
`)+"\n")
}

func root() string {
	if r := os.Getenv("DOCVAULT_ROOT"); r != "" {
		return r
	}
	return "."
}

func cmdInit(args []string) error {
	fs := flag.NewFlagSet("init", flag.ExitOnError)
	r := fs.String("root", root(), "工作目录")
	name := fs.String("name", "", "提交者姓名")
	email := fs.String("email", "", "提交者邮箱")
	remoteDir := fs.String("remote", "", "本地裸仓库基地址（离线模拟）")
	giteeUser := fs.String("gitee-user", "", "Gitee 账号名（启用 Gitee 模式，自动建私有仓）")
	tokenFlag := fs.String("token", "", "私人令牌（优先用环境变量 DOCVAULT_TOKEN）")
	prefix := fs.String("prefix", app.DefaultPrefix, "分片仓前缀")
	usedMB := fs.Int64("used-mb", 0, "账号接入前已被占用的容量（MB）")
	limitMB := fs.Int64("limit-mb", 450, "单仓封存阈值（MB）")
	quotaGB := fs.Int64("quota-gb", 5, "账号总容量（GB）")
	fs.Parse(args)

	if *name == "" || *email == "" {
		return errors.New("必须提供 --name 和 --email（审计里要记录谁改的）")
	}
	if *giteeUser != "" && *remoteDir != "" {
		return errors.New("--gitee-user 与 --remote 只能选一个")
	}

	token := *tokenFlag
	if token == "" {
		token = os.Getenv("DOCVAULT_TOKEN")
	}

	var api app.RepoAPI
	if *giteeUser != "" {
		if token == "" {
			return errors.New("缺少私人令牌：设置环境变量 DOCVAULT_TOKEN 或传 --token")
		}
		api = remote.NewGitee(*giteeUser, token)
	}

	a, err := app.Init(*r, app.Options{
		Author:        app.Author{Name: *name, Email: *email},
		Remote:        *remoteDir,
		API:           api,
		Username:      *giteeUser,
		Token:         token,
		Prefix:        *prefix,
		BaselineBytes: *usedMB << 20,
		LimitBytes:    *limitMB << 20,
		QuotaBytes:    *quotaGB << 30,
	})
	if err != nil {
		return err
	}
	fmt.Printf("已初始化：%s\n当前仓库：%s（封存阈值 %d MB，账号容量 %d GB）\n", a.Root(), a.Active(), *limitMB, *quotaGB)
	switch {
	case *giteeUser != "":
		fmt.Printf("远端：Gitee / %s，分片仓自动创建为私有仓库 %s-001…\n", *giteeUser, *prefix)
	case *remoteDir != "":
		fmt.Printf("远端：%s/<仓名>.git\n", strings.TrimRight(*remoteDir, "/"))
	default:
		fmt.Println("远端：仅本地（未配置远端）")
	}
	if *usedMB > 0 {
		fmt.Printf("已计入账号原有占用：%d MB\n", *usedMB)
	}
	fmt.Println("下一步：把文档放进这个目录，然后 docvault checkin --note \"首次存档\" 文件名")
	return nil
}

func cmdCheckin(args []string) error {
	fs := flag.NewFlagSet("checkin", flag.ExitOnError)
	note := fs.String("note", "", "这一版改了什么（省略则按段落差异自动生成）")
	fs.Parse(args)
	if fs.NArg() == 0 {
		return errors.New("请指定要存档的文件")
	}

	a, err := app.Open(root())
	if err != nil {
		return err
	}
	vs, cerr := a.Checkin(fs.Args(), *note)
	if errors.Is(cerr, store.ErrNoChange) {
		fmt.Println("没有需要存档的改动（内容与上一版相同）")
		return nil
	}
	if cerr != nil {
		return cerr
	}

	for _, v := range vs {
		for _, d := range v.Docs {
			fmt.Printf("已存档 %s → 第 %s 版\n", d.Path, short(v.Hash))
		}
		if v.CarriedFrom != "" {
			fmt.Printf("  （承接自 %s，历史仍可查到）\n", v.CarriedFrom)
		}
	}
	printCapacity(a)
	return nil
}

func cmdPrepare(args []string) error {
	if len(args) == 0 {
		return errors.New("用法：docvault prepare <文件...>")
	}
	a, err := app.Open(root())
	if err != nil {
		return err
	}
	props, err := a.Prepare(args)
	if err != nil {
		return err
	}

	w := tabwriter.NewWriter(os.Stdout, 0, 4, 2, ' ', 0)
	fmt.Fprintln(w, "文件\t预填说明\t差异")
	for _, p := range props {
		note := p.Note
		switch {
		case p.Unsupported:
			note = "（无法比对内容，请手填）"
		case note == "":
			note = "（无变化）"
		}
		fmt.Fprintf(w, "%s\t%s\t+%d −%d ~%d\n", p.Path, note, p.Added, p.Removed, p.Modified)
	}
	if err := w.Flush(); err != nil {
		return err
	}
	fmt.Println("确认无误后执行：docvault checkin <文件...>（不加 --note 即采用上面的说明）")
	return nil
}

func cmdLog(args []string) error {
	if len(args) != 1 {
		return errors.New("用法：docvault log <文件>")
	}
	a, err := app.Open(root())
	if err != nil {
		return err
	}
	vs, err := a.Log(args[0])
	if err != nil {
		return err
	}
	if len(vs) == 0 {
		fmt.Println("这个文件还没有版本记录")
		return nil
	}

	w := tabwriter.NewWriter(os.Stdout, 0, 4, 2, ' ', 0)
	fmt.Fprintln(w, "时间\t版本\t说明\t仓库")
	for _, v := range vs {
		note := v.Note
		switch v.Source {
		case "carry":
			note += "（承接）"
		case "merge":
			note += "（汇合）"
		case "import":
			note += "（外部稿）"
		}
		fmt.Fprintf(w, "%s\t%s\t%s\t%s\n", v.Time.Format("2006-01-02 15:04"), short(v.Hash), note, v.Repo)
	}
	return w.Flush()
}

func cmdRestore(args []string) error {
	if len(args) != 2 {
		return errors.New("用法：docvault restore <文件> <版本号>")
	}
	a, err := app.Open(root())
	if err != nil {
		return err
	}
	v, err := a.Restore(args[0], args[1])
	if err != nil {
		return err
	}
	fmt.Printf("已恢复 %s（新版本 %s，在 %s）\n", v.Docs[0].Path, short(v.Hash), v.Repo)
	fmt.Println("历史没有被改写，这次恢复本身也是一条新记录。")
	return nil
}

func cmdUsage(args []string) error {
	_, opts := splitArgs(args)
	a, err := app.Open(root())
	if err != nil {
		return err
	}
	if v, ok := opts["set-used-mb"]; ok {
		var mb int64
		if _, err := fmt.Sscanf(v, "%d", &mb); err != nil || mb < 0 {
			return errors.New("--set-used-mb 需要一个非负整数（MB）")
		}
		if err := a.SetBaseline(mb); err != nil {
			return err
		}
		fmt.Printf("已手工登记其它仓库占用：%d MB（下次自动测量会覆盖它）\n", mb)
	}
	if _, cached := opts["cached"]; !cached && a.HasRemote() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		st, err := a.MeasureAccount(ctx)
		cancel()
		if err != nil {
			fmt.Printf("（自动测量失败：%v；显示上次结果）\n", err)
		} else {
			_ = st
		}
	}
	printCapacity(a)
	if a.HasRemote() {
		fmt.Println("说明：账号占用由程序遍历账号内所有仓库自动统计（Gitee 没有容量接口）；")
		fmt.Println("      加 --cached 可只看上次结果，不联网。")
	}
	return nil
}

func cmdStatus(args []string) error {
	a, err := app.Open(root())
	if err != nil {
		return err
	}
	printCapacity(a)
	st := a.Status()
	fmt.Printf("仓库数：%d（已封存 %d）\n", st.Shards, st.Sealed)
	if st.Pending {
		if st.PullError != "" {
			fmt.Println(st.PullError)
		} else {
			fmt.Println("有未推送的提交，运行 docvault sync 重试")
		}
	}
	return nil
}

func cmdMCP(args []string) error {
	// 未配置也要能启动：先由 agent 引导完成配置，再解锁全部工具。
	return mcp.ServeLazy(root(), os.Stdin, os.Stdout)
}

func cmdArchive(args []string) error {
	pos, _ := splitArgs(args)
	if len(pos) != 1 {
		return errors.New("用法：docvault archive <导出目录>（不能放在「我的文档」里面）")
	}
	a, err := app.Open(root())
	if err != nil {
		return err
	}
	res, err := a.ExportArchive(pos[0])
	if err != nil {
		return err
	}
	fmt.Printf("已导出到 %s\n", res.Path)
	fmt.Printf("仓库 %d 个：%s\n", len(res.Shards), strings.Join(res.Shards, "、"))
	fmt.Printf("文件 %d 个，共 %.1f MB\n", res.Docs, float64(res.SizeBytes)/(1<<20))
	fmt.Println("这个目录是自包含的：每个 shards/<仓名> 都是一个完整 git 仓库，可用 git 直接读取。")
	return nil
}

func cmdUI(args []string) error {
	_, opts := splitArgs(args)
	port := 8787
	if v, ok := opts["port"]; ok {
		port = ui.ParsePort(v)
	}
	a, err := app.Open(root())
	if err != nil {
		return err
	}
	s := ui.New(a)
	url, stop, err := s.Listen(port)
	if err != nil {
		return err
	}
	defer stop()
	fmt.Println("已启动：" + url)
	fmt.Println("按 Ctrl+C 退出")
	if _, ok := opts["no-open"]; !ok {
		openBrowser(url)
	}
	select {}
}

func openBrowser(url string) {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "windows":
		cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", url)
	case "darwin":
		cmd = exec.Command("open", url)
	default:
		cmd = exec.Command("xdg-open", url)
	}
	_ = cmd.Start()
}

func cmdConfig(args []string) error {
	abs, err := filepath.Abs(root())
	if err != nil {
		return err
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	cfg := map[string]any{
		"mcpServers": map[string]any{
			"docvault": map[string]any{
				"command": exe,
				"args":    []string{"mcp"},
				"env":     map[string]string{"DOCVAULT_ROOT": abs},
			},
		},
	}
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	enc.SetEscapeHTML(false)
	return enc.Encode(cfg)
}

func cmdPull(args []string) error {
	_, opts := splitArgs(args)
	a, err := app.Open(root())
	if err != nil {
		return err
	}
	if _, keep := opts["keep-local"]; keep {
		names, err := a.KeepRemoteFromPull()
		if err != nil {
			return err
		}
		if len(names) == 0 {
			fmt.Println("没有需要处理的冲突。")
			return nil
		}
		fmt.Println("已按远端对齐，本地这版存成了并行稿（不会删）：")
		for _, n := range names {
			fmt.Println("  " + n)
		}
		return nil
	}
	n, err := a.Pull()
	if err != nil {
		if n > 0 {
			fmt.Printf("已快进 %d 个分片仓，但有冲突：%v\n", n, err)
			return err
		}
		return err
	}
	if n == 0 {
		fmt.Println("已经是最新的。")
		return nil
	}
	fmt.Printf("已快进 %d 个分片仓。\n", n)
	return nil
}

func cmdSync(args []string) error {
	a, err := app.Open(root())
	if err != nil {
		return err
	}
	if err := a.Sync(); err != nil {
		return err
	}
	fmt.Println("已推送全部分片仓")
	return nil
}

func printCapacity(a *app.App) {
	st := a.Status()
	fmt.Printf("容量：账号已用 %.1f MB / %.1f MB（%.0f%%）· 当前仓库 %s %.1f MB / %.1f MB\n",
		toMB(st.UsedBytes), toMB(st.QuotaBytes), percent(st.UsedBytes, st.QuotaBytes),
		st.Active, toMB(st.ShardBytes), toMB(st.LimitBytes))
	switch {
	case st.Measured:
		fmt.Printf("      其中本工具 %.1f MB，账号里其它文件 %.1f MB（测量于 %s）\n",
			toMB(st.UsedBytes-st.OthersBytes), toMB(st.OthersBytes), st.OthersAt.Format("01-02 15:04"))
	case st.Baseline > 0:
		fmt.Printf("      其中本工具 %.1f MB，账号里其它文件 %.1f MB（手工登记）\n",
			toMB(st.UsedBytes-st.Baseline), toMB(st.Baseline))
	default:
		fmt.Println("      账号里其它文件未测量（未接远端账号）")
	}
	if st.Pending {
		if st.PullError != "" {
			fmt.Println("提示：" + st.PullError)
		} else {
			fmt.Println("提示：有未推送的提交，运行 docvault sync 重试")
		}
	}
}

func toMB(b int64) float64 { return float64(b) / (1 << 20) }

func percent(used, total int64) float64 {
	if total <= 0 {
		return 0
	}
	return float64(used) * 100 / float64(total)
}

// short 取版本号前 7 位，便于口头传达。
func short(hash string) string {
	if len(hash) > 7 {
		return hash[:7]
	}
	return hash
}

// splitArgs 允许选项出现在位置参数之后（flag 包默认不支持）。
func splitArgs(args []string) (pos []string, opts map[string]string) {
	opts = map[string]string{}
	for i := 0; i < len(args); i++ {
		a := args[i]
		if len(a) > 2 && a[:2] == "--" {
			key := a[2:]
			if k, v, ok := cut(key, "="); ok {
				opts[k] = v
				continue
			}
			if i+1 < len(args) {
				opts[key] = args[i+1]
				i++
				continue
			}
			opts[key] = ""
			continue
		}
		pos = append(pos, a)
	}
	return pos, opts
}

func cut(s, sep string) (before, after string, found bool) {
	for i := 0; i+len(sep) <= len(s); i++ {
		if s[i:i+len(sep)] == sep {
			return s[:i], s[i+len(sep):], true
		}
	}
	return s, "", false
}

func cmdLines(args []string) error {
	a, err := app.Open(root())
	if err != nil {
		return err
	}
	lines, err := a.ListLines()
	if err != nil {
		return err
	}
	if len(lines) == 0 {
		fmt.Println("没有并行稿")
		return nil
	}
	w := tabwriter.NewWriter(os.Stdout, 0, 4, 2, ' ', 0)
	fmt.Fprintln(w, "版本线\t更新时间\t状态")
	for _, l := range lines {
		state := "待合并"
		if l.Merged {
			state = "已合并"
		}
		fmt.Fprintf(w, "%s\t%s\t%s\n", l.Name, l.Updated.Format("2006-01-02 15:04"), state)
	}
	return w.Flush()
}

func cmdImport(args []string) error {
	fs := flag.NewFlagSet("import", flag.ExitOnError)
	base := fs.String("base", "", "以哪个版本为基底（默认主线最新）")
	fs.Parse(args)
	if fs.NArg() != 2 {
		return errors.New("用法：docvault import <文件> <外部稿路径>")
	}
	a, err := app.Open(root())
	if err != nil {
		return err
	}
	v, err := a.ImportParallel(fs.Arg(0), fs.Arg(1), *base)
	if err != nil {
		return err
	}
	fmt.Printf("已导入为版本线：%s（%s）\n", v.Repo, short(v.Hash))
	fmt.Println("下一步：docvault compare <文件> --b <线名>，或直接在 Word 里合好后 docvault merge")
	return nil
}

func cmdCompare(args []string) error {
	pos, opts := splitArgs(args)
	la := opts["a"]
	if la == "" {
		la = "main"
	}
	lb := opts["b"]
	if len(pos) != 1 || lb == "" {
		return errors.New("用法：docvault compare <文件> --b <线名>")
	}
	a, err := app.Open(root())
	if err != nil {
		return err
	}
	got, err := a.Compare(pos[0], la, lb)
	if err != nil {
		return err
	}
	label := map[string]string{"only_a": "只有 A 改", "only_b": "只有 B 改", "both": "两边都改"}
	for _, c := range got {
		fmt.Printf("[%s] %s\n", label[c.Kind], c.Text)
	}
	fmt.Println("合并这一步由你来做：改好最终稿后执行 docvault merge")
	return nil
}

func cmdMerge(args []string) error {
	pos, opts := splitArgs(args)
	if len(pos) != 3 {
		return errors.New("用法：docvault merge <文件> <线名> <最终稿路径> [--note 说明]")
	}
	a, err := app.Open(root())
	if err != nil {
		return err
	}
	v, err := a.MergeLine(pos[0], pos[1], pos[2], opts["note"])
	if err != nil {
		return err
	}
	fmt.Printf("已汇合：%s → 第 %s 版（历史保留分叉）\n", v.Docs[0].Path, short(v.Hash))
	return nil
}

func cmdUninstall(args []string) error {
	_, opts := splitArgs(args)
	_, dry := opts["dry-run"]
	results, err := install.Remove(dry)
	if err != nil {
		return err
	}
	n := 0
	for _, r := range results {
		if r.Changed {
			fmt.Printf("✓ %s：%s\n  %s\n", r.Client, r.Note, r.Path)
			n++
		} else {
			fmt.Printf("· %s：%s\n", r.Client, r.Note)
		}
	}
	if n == 0 && !dry {
		fmt.Println("没有找到需要移除的 docvault 配置。")
	}
	fmt.Println("\n文档和本地历史没有被删除；要删除工作目录请手动删除对应文件夹。")
	return nil
}

func cmdDoctor(args []string) error {
	r := root()
	a, err := app.Open(r)
	if err != nil {
		fmt.Println("状态：还没配置")
		fmt.Printf("工作目录：%s\n", r)
		fmt.Printf("原因：%s\n", err)
		fmt.Println("下一步：对 agent 说「帮我配置」，或手动执行 docvault init --name ... --email ...")
		return nil
	}
	st := a.Status()
	fmt.Printf("工作目录：%s\n", a.Root())
	fmt.Printf("仓库：%d 个（已封存 %d），当前写入 %s\n", st.Shards, st.Sealed, st.Active)
	printCapacity(a)
	switch a.TokenSource() {
	case "env":
		fmt.Println("令牌：来自环境变量 DOCVAULT_TOKEN")
	case "saved":
		fmt.Println("令牌：已加密保存（DPAPI，仅当前 Windows 用户可解密）")
	default:
		fmt.Println("令牌：未设置（本机存档可用；接 Gitee 需要）")
	}
	if exe, ok := render.FindSoffice(); ok {
		fmt.Printf("预览引擎：LibreOffice（%s）\n", exe)
	} else {
		fmt.Println("预览引擎：内置 HTML（未检测到 LibreOffice；装它会得到更接近原稿的排版）")
	}
	fmt.Printf("已登记文件：%d 个\n", a.Files())
	fmt.Println("状态：可以正常使用")
	return nil
}

func cmdInstall(args []string) error {
	_, opts := splitArgs(args)
	if _, ok := opts["list"]; ok {
		d := install.Detected()
		if len(d) == 0 {
			fmt.Println("没有检测到已安装的助手配置。")
			return nil
		}
		fmt.Println("检测到：")
		for _, s := range d {
			fmt.Println("  " + s)
		}
		return nil
	}

	ws := opts["workspace"]
	if ws == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return errors.New("请用 --workspace 指定文档文件夹")
		}
		ws = filepath.Join(home, "Documents", "我的文档")
	}
	if err := os.MkdirAll(ws, 0o755); err != nil {
		return err
	}

	exe, err := os.Executable()
	if err != nil {
		return err
	}
	_, dry := opts["dry-run"]

	results, err := install.Install(exe, ws, dry)
	if err != nil {
		return err
	}
	installed := 0
	for _, r := range results {
		if r.Changed {
			fmt.Printf("✓ %s：%s\n  %s\n", r.Client, r.Note, r.Path)
			installed++
		} else if r.Note == "未安装，跳过" {
			fmt.Printf("· %s：%s\n", r.Client, r.Note)
		} else {
			fmt.Printf("✓ %s：%s\n", r.Client, r.Note)
		}
	}

	if installed == 0 && len(results) == 0 {
		p, err := install.WriteHandoff(exe, ws)
		if err != nil {
			return err
		}
		fmt.Println("没有检测到可直接写入的助手。已生成配置文件：")
		fmt.Println("  " + p)
		fmt.Println("请把它交给 IT 贴进助手的 MCP 设置（只需一次）。")
		return nil
	}

	fmt.Printf("\n文档文件夹：%s\n", ws)
	fmt.Println("接下来：打开（或重启）助手，说「帮我配置文档存档」。")
	return nil
}

func cmdSandbox(args []string) error {
	_, opts := splitArgs(args)
	dir := opts["dir"]
	if dir == "" {
		dir = filepath.Join(os.TempDir(), "docvault-sandbox")
	}
	res, err := sandbox.Create(dir)
	if err != nil {
		return err
	}
	fmt.Println("沙箱已就绪（可随时删除，不影响任何真实数据）：")
	fmt.Printf("  工作区：%s\n", res.Workspace)
	fmt.Printf("  远端：  %s（本地裸仓库，模拟 Gitee）\n", res.Remote)
	fmt.Printf("  文件：  %d 个，已存 2 个版本\n\n", res.Files)
	fmt.Println("接着可以这样试：")
	fmt.Printf("  set DOCVAULT_ROOT=%s\n", res.Workspace)
	fmt.Println("  docvault log 合同/华东框架协议.docx")
	fmt.Println("  docvault ui")
	fmt.Println("  docvault status")
	fmt.Println()
	fmt.Printf("重置：docvault sandbox --dir %s\n", dir)
	fmt.Printf("删除：rmdir /s /q %s\n", dir)
	return nil
}

const libreOfficeURL = "https://www.libreoffice.org/download/download-libreoffice/"

// installOfficeFromMirror 从国内镜像下载 msi 并安装（比 winget 用的官方站快一个数量级）。
func installOfficeFromMirror() error {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Minute)
	defer cancel()

	fmt.Println("查询镜像上的最新版本…")
	ver, err := render.LatestMirrorVersion(ctx, nil)
	if err != nil {
		return fmt.Errorf("查不到版本：%w", err)
	}
	fmt.Printf("最新稳定版：%s\n", ver)

	dest := filepath.Join(os.TempDir(), "LibreOffice_"+ver+"_Win_x86-64.msi")
	var lastErr error
	for _, u := range render.MirrorCandidates(ver) {
		fmt.Printf("下载：%s\n", u)
		start := time.Now()
		n, derr := render.Download(ctx, nil, u, dest, func(done, total int64) {
			if total > 0 {
				fmt.Printf("\r  %3.0f%%  %.1f / %.1f MB",
					float64(done)*100/float64(total), float64(done)/(1<<20), float64(total)/(1<<20))
			}
		})
		if derr == nil {
			fmt.Printf("\r  完成：%.1f MB，用时 %s\n", float64(n)/(1<<20), time.Since(start).Round(time.Second))
			lastErr = nil
			break
		}
		lastErr = derr
		fmt.Println("\n  这个镜像失败，换下一个")
	}
	if lastErr != nil {
		return lastErr
	}

	fmt.Println("开始安装（会弹管理员确认；装完这个窗口才有结果）…")
	cmd := exec.Command("msiexec", "/i", dest, "/passive", "/norestart")
	if err := cmd.Run(); err != nil {
		fmt.Println("安装没完成：" + err.Error())
		fmt.Println("安装包已经下载好了，可以手动双击：")
		fmt.Println("  " + dest)
		return fmt.Errorf("msiexec: %w", err)
	}
	if p, found := render.FindSoffice(); found {
		fmt.Println("安装完成：" + p)
		fmt.Println("重开助手（或 /mcp reload），预览就会切换到 PDF 模式。")
	} else {
		fmt.Println("安装命令执行完了，但暂未检测到 soffice；重启终端后再运行 docvault office --check。")
	}
	return nil
}

func cmdOffice(args []string) error {
	_, opts := splitArgs(args)

	if _, ok := opts["check"]; ok {
		p, found := render.FindSoffice()
		if !found {
			return errors.New("未安装 LibreOffice（预览将使用内置排版）")
		}
		// 只看文件在不在不够：引擎装了也可能打不开文档，这里真转一次。
		if err := render.CheckSoffice(p); err != nil {
			fmt.Println("已安装：" + p)
			fmt.Println("但转换不通：" + err.Error())
			fmt.Println("预览会自动退回内置排版；可以重装一次：docvault office --install")
			return errors.New("预览引擎装了但用不了")
		}
		fmt.Println("已安装且可用：" + p)
		return nil
	}

	if _, ok := opts["open"]; ok {
		openBrowser(libreOfficeURL)
		fmt.Println("已在浏览器打开下载页：" + libreOfficeURL)
		return nil
	}

	if _, ok := opts["plan"]; ok {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		ver, err := render.LatestMirrorVersion(ctx, nil)
		if err != nil {
			return err
		}
		fmt.Println("镜像上的最新稳定版：" + ver)
		for _, u := range render.MirrorCandidates(ver) {
			fmt.Println("  " + u)
		}
		return nil
	}

	if _, ok := opts["install"]; ok {
		if p, found := render.FindSoffice(); found {
			fmt.Println("已经装了：" + p)
			return nil
		}
		_, forceWinget := opts["winget"]
		_, forceMirror := opts["mirror"]
		if !forceWinget {
			if err := installOfficeFromMirror(); err == nil {
				return nil
			} else {
				fmt.Println("镜像下载/安装失败：" + err.Error())
				if forceMirror {
					return nil
				}
				fmt.Println("改用 winget 再试一次…")
			}
		}
		winget, err := exec.LookPath("winget")
		if err != nil {
			fmt.Println("这台机器没有 winget，改用下载安装：")
			fmt.Println("  " + libreOfficeURL)
			openBrowser(libreOfficeURL)
			return nil
		}
		fmt.Println("正在通过 winget 安装 LibreOffice（约 350 MB，可能需要几分钟并弹出管理员确认）…")
		cmd := exec.Command(winget, "install", "--id", "TheDocumentFoundation.LibreOffice",
			"-e", "--silent", "--accept-package-agreements", "--accept-source-agreements")
		cmd.Stdout = os.Stdout
		cmd.Stderr = os.Stderr
		if err := cmd.Run(); err != nil {
			fmt.Println("winget 安装失败：" + err.Error())
			fmt.Println("可以手动下载：" + libreOfficeURL)
			return nil
		}
		if p, found := render.FindSoffice(); found {
			fmt.Println("安装完成：" + p)
			fmt.Println("重开一次助手（或 /mcp reload），预览就会切换到 PDF 模式。")
		} else {
			fmt.Println("安装命令执行完了，但还没检测到 soffice；可能刚装完需要重开终端，或安装到了非默认位置。")
			fmt.Println("可以用 DOCVAULT_SOFFICE 指定路径。")
		}
		return nil
	}

	// 状态 + 说明
	if p, found := render.FindSoffice(); found {
		fmt.Println("预览引擎：LibreOffice（" + p + "）")
		fmt.Println("Excel/PPT/Word 的预览会渲染成 PDF，分页、页眉页脚、图表都能还原。")
		return nil
	}
	fmt.Println("预览引擎：内置 HTML（未检测到 LibreOffice）")
	fmt.Println("内置引擎能显示标题、加粗、表格、图片，但没有分页/页眉页脚/图表等精确排版。")
	fmt.Println()
	fmt.Println("装 LibreOffice（约 350 MB，一次性）：")
	fmt.Println("  docvault office --install   自动装（默认走国内镜像，比 winget 快约 10 倍）")
	fmt.Println("  docvault office --open      打开官方下载页手动装")
	fmt.Println("  docvault office --plan      只看镜像版本与下载地址")
	fmt.Println("装完用 docvault office --check 验证。")
	return nil
}

// docvault：文员的文档存档工具。
//
// M0 只提供四个命令：init / checkin / log / restore。
package main

import (
	"errors"
	"flag"
	"fmt"
	"os"
	"strings"
	"text/tabwriter"

	"pt-doc-version-foru/internal/app"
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
	case "log":
		err = cmdLog(os.Args[2:])
	case "restore":
		err = cmdRestore(os.Args[2:])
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
  docvault init    --root <工作目录> [--repo docs-001] [--name 张三] [--email z@example.com]
  docvault checkin --note "改了什么" <文件...>
  docvault log     <文件>
  docvault restore <文件> <版本号>

工作目录默认取环境变量 DOCVAULT_ROOT，未设置则用当前目录。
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
	repo := fs.String("repo", "docs-001", "分片仓名")
	name := fs.String("name", "", "提交者姓名")
	email := fs.String("email", "", "提交者邮箱")
	fs.Parse(args)

	if *name == "" || *email == "" {
		return errors.New("必须提供 --name 和 --email（审计里要记录谁改的）")
	}
	a, err := app.Init(*r, *repo, app.Author{Name: *name, Email: *email})
	if err != nil {
		return err
	}
	fmt.Printf("已初始化：%s（仓库 %s）\n", a.Root(), a.RepoName())
	fmt.Println("下一步：把文档放进这个目录，然后 docvault checkin --note \"首次存档\" 文件名")
	return nil
}

func cmdCheckin(args []string) error {
	fs := flag.NewFlagSet("checkin", flag.ExitOnError)
	note := fs.String("note", "", "这一版改了什么")
	fs.Parse(args)
	if *note == "" {
		return errors.New("必须用 --note 说明这一版改了什么")
	}
	if fs.NArg() == 0 {
		return errors.New("请指定要存档的文件")
	}

	a, err := app.Open(root())
	if err != nil {
		return err
	}
	v, cerr := a.Checkin(fs.Args(), *note)
	if errors.Is(cerr, store.ErrNoChange) {
		fmt.Println("没有需要存档的改动（内容与上一版相同）")
		return nil
	}
	if cerr != nil {
		return cerr
	}
	for _, d := range v.Docs {
		fmt.Printf("已存档 %s → 第 %s 版\n", d.Path, short(v.Hash))
	}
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
	fmt.Fprintln(w, "时间\t版本\t说明")
	for _, v := range vs {
		fmt.Fprintf(w, "%s\t%s\t%s\n", v.Time.Format("2006-01-02 15:04"), short(v.Hash), v.Note)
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
	fmt.Printf("已恢复 %s（新版本 %s）\n", v.Docs[0].Path, short(v.Hash))
	fmt.Println("历史没有被改写，这次恢复本身也是一条新记录。")
	return nil
}

// short 取版本号前 7 位，便于口头传达。
func short(hash string) string {
	if len(hash) > 7 {
		return hash[:7]
	}
	return hash
}

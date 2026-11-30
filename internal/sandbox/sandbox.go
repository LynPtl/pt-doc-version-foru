// Package sandbox 生成一个可丢弃的演练环境：临时工作目录 + 本地裸仓库远端，
// 不出网、不碰真实账号，用来验证存档、回滚、切仓、归档这些主流程。
package sandbox

import (
	"archive/zip"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/go-git/go-git/v5"

	"pt-doc-version-foru/internal/app"
)

// Result 是创建结果。
type Result struct {
	Root      string
	Workspace string
	Remote    string
	Files     int
}

// Create 在 root 下建立沙箱；已存在则先清空。
func Create(root string) (Result, error) {
	root, err := filepath.Abs(root)
	if err != nil {
		return Result{}, err
	}
	ws := filepath.Join(root, "工作区")
	remote := filepath.Join(root, "远端")
	if err := os.RemoveAll(root); err != nil {
		return Result{}, err
	}
	for _, d := range []string{ws, remote} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			return Result{}, err
		}
	}

	a, err := app.Init(ws, app.Options{
		Author: app.Author{Name: "沙箱测试员", Email: "sandbox@example.com"},
		Remote: remote,
		Prefix: "sandbox",
	})
	if err != nil {
		return Result{}, err
	}

	// 远端先建好裸仓库（模拟托管平台）
	if err := initBare(filepath.Join(remote, "sandbox-001.git")); err != nil {
		return Result{}, err
	}

	files, err := seed(ws)
	if err != nil {
		return Result{}, err
	}

	// 第一次存档：全部文件
	if _, err := a.Checkin(files, "沙箱初始版本"); err != nil {
		return Result{}, fmt.Errorf("初始存档失败: %w", err)
	}

	// 第二次：改一个 docx，验证段落 diff 与自动说明
	if err := writeDocx(filepath.Join(ws, "合同", "华东框架协议.docx"), []string{
		"框架协议",
		"金额为38万元",
		"付款方式为电汇",
		"违约金按日万分之五",
	}); err != nil {
		return Result{}, err
	}
	if _, err := a.Checkin([]string{"合同/华东框架协议.docx"}, ""); err != nil {
		return Result{}, fmt.Errorf("第二版存档失败: %w", err)
	}

	return Result{Root: root, Workspace: ws, Remote: remote, Files: len(files) + 1}, nil
}

func initBare(dir string) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	_, err := git.PlainInit(dir, true)
	return err
}

func seed(ws string) ([]string, error) {
	if err := os.MkdirAll(filepath.Join(ws, "合同"), 0o755); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(filepath.Join(ws, "汇报"), 0o755); err != nil {
		return nil, err
	}
	docx := filepath.Join(ws, "合同", "华东框架协议.docx")
	if err := writeDocx(docx, []string{"框架协议", "金额为35万元", "付款方式为电汇"}); err != nil {
		return nil, err
	}
	txt := filepath.Join(ws, "汇报", "Q4经营分析.txt")
	if err := os.WriteFile(txt, []byte("2026 Q4 经营分析\n第一页：收入\n"), 0o644); err != nil {
		return nil, err
	}
	return []string{"合同/华东框架协议.docx", "汇报/Q4经营分析.txt"}, nil
}

// writeDocx 生成一个最小可解析的 docx（zip + word/document.xml）。
func writeDocx(path string, paragraphs []string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer f.Close()

	zw := zip.NewWriter(f)
	w, err := zw.Create("word/document.xml")
	if err != nil {
		return err
	}
	var b strings.Builder
	b.WriteString(`<w:document xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main"><w:body>`)
	for _, p := range paragraphs {
		b.WriteString(`<w:p><w:r><w:t>` + escape(p) + `</w:t></w:r></w:p>`)
	}
	b.WriteString(`</w:body></w:document>`)
	if _, err := w.Write([]byte(b.String())); err != nil {
		return err
	}
	return zw.Close()
}

func escape(s string) string {
	return strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;").Replace(s)
}

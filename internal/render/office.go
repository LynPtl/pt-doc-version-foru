package render

// 可选的高保真渲染：装了 LibreOffice 就调它转 PDF。
//
// 为什么可选而不是必需：LibreOffice 约 700 MB，装它会把"单 exe、离线"的
// 交付前提打掉。所以默认用内置 HTML 渲染；检测到 LibreOffice 时才升级为
// 真排版（分页、页眉页脚、图表、SmartArt、精确间距）。

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

// FindSoffice 返回 LibreOffice 的可执行文件路径。
// 优先环境变量 DOCVAULT_SOFFICE，其次 PATH，最后常见安装位置。
func FindSoffice() (string, bool) {
	if p := strings.TrimSpace(os.Getenv("DOCVAULT_SOFFICE")); p != "" {
		if _, err := os.Stat(p); err == nil {
			return p, true
		}
	}
	if p, err := exec.LookPath("soffice"); err == nil {
		return p, true
	}
	if runtime.GOOS == "windows" {
		for _, p := range []string{
			`C:\Program Files\LibreOffice\program\soffice.com`,
			`C:\Program Files\LibreOffice\program\soffice.exe`,
			`C:\Program Files (x86)\LibreOffice\program\soffice.com`,
			`C:\Program Files (x86)\LibreOffice\program\soffice.exe`,
		} {
			if _, err := os.Stat(p); err == nil {
				return p, true
			}
		}
	}
	return "", false
}

// ConvertToPDF 用 LibreOffice 把文档转成 PDF。
// 每次调用使用独立的用户配置目录，避免和用户正在运行的 LibreOffice 抢实例。
func ConvertToPDF(soffice, name string, content []byte) ([]byte, error) {
	dir, err := os.MkdirTemp("", "docvault-conv-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)

	ext := strings.ToLower(filepath.Ext(name))
	if ext == "" {
		ext = ".bin"
	}
	input := filepath.Join(dir, "input"+ext)
	if err := os.WriteFile(input, content, 0o644); err != nil {
		return nil, err
	}

	profile := filepath.Join(dir, "profile")
	profileURL := "file:///" + strings.TrimPrefix(filepath.ToSlash(profile), "/")

	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()

	cmd := exec.CommandContext(ctx, soffice,
		"--headless", "--norestore", "--nolockcheck", "--nodefault",
		"-env:UserInstallation="+profileURL,
		"--convert-to", "pdf",
		"--outdir", dir,
		input,
	)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		if ctx.Err() == context.DeadlineExceeded {
			return nil, fmt.Errorf("转换超时（120 秒）")
		}
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = err.Error()
		}
		return nil, fmt.Errorf("LibreOffice 转换失败: %s", msg)
	}

	out := filepath.Join(dir, "input.pdf")
	b, err := os.ReadFile(out)
	if err != nil {
		return nil, fmt.Errorf("转换没有产出 PDF: %w", err)
	}
	if len(b) < 5 || string(b[:5]) != "%PDF-" {
		return nil, fmt.Errorf("转换结果不是有效的 PDF")
	}
	return b, nil
}

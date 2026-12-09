package app

// 可选的高保真预览：检测到 LibreOffice 时把 Word/Excel/PPT 转成 PDF。
// 没装就返回 unavailable，页面继续用内置 HTML，不影响主流程。

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

func officeBinary() string {
	if p := strings.TrimSpace(os.Getenv("DOCVAULT_SOFFICE")); p != "" {
		if st, err := os.Stat(p); err == nil && !st.IsDir() {
			return p
		}
		return "" // 显式指定了但不存在，不再回退，便于排错
	}
	if p, err := exec.LookPath("soffice"); err == nil {
		return p
	}
	if p, err := exec.LookPath("libreoffice"); err == nil {
		return p
	}
	if runtime.GOOS == "windows" {
		for _, p := range []string{
			`C:\Program Files\LibreOffice\program\soffice.exe`,
			`C:\Program Files (x86)\LibreOffice\program\soffice.exe`,
		} {
			if st, err := os.Stat(p); err == nil && !st.IsDir() {
				return p
			}
		}
	}
	return ""
}

// OfficeStatus 给页面判断是否显示「高保真预览」。
func (a *App) OfficeStatus() map[string]any {
	p := officeBinary()
	return map[string]any{"available": p != "", "path": p}
}

func officeExt(name string) bool {
	switch strings.ToLower(filepath.Ext(name)) {
	case ".doc", ".docx", ".odt", ".rtf",
		".xls", ".xlsx", ".ods", ".csv",
		".ppt", ".pptx", ".odp":
		return true
	}
	return false
}

// PDFPreview 返回某个历史版本的 PDF。
// available=false 表示没装 LibreOffice 或该类型不需要转换；err 只表示转换失败。
func (a *App) PDFPreview(path, version string) (data []byte, available bool, err error) {
	content, err := a.VersionBytes(path, version)
	if err != nil {
		return nil, false, err
	}
	ext := strings.ToLower(filepath.Ext(path))
	if ext == ".pdf" {
		return content, true, nil
	}
	if !officeExt(path) {
		return nil, false, nil
	}
	bin := officeBinary()
	if bin == "" {
		return nil, false, nil
	}

	cacheDir := filepath.Join(a.root, stateDir, "preview-cache")
	sum := sha256.Sum256(append([]byte(ext+"\x00"), content...))
	cache := filepath.Join(cacheDir, hex.EncodeToString(sum[:])+".pdf")
	if b, err := os.ReadFile(cache); err == nil && len(b) > 4 && string(b[:4]) == "%PDF" {
		return b, true, nil
	}

	pdf, err := convertOffice(a.root, bin, path, content)
	if err != nil {
		return nil, true, err
	}
	if err := os.MkdirAll(cacheDir, 0o755); err == nil {
		tmp := cache + ".tmp"
		if os.WriteFile(tmp, pdf, 0o600) == nil {
			_ = os.Rename(tmp, cache)
		}
	}
	return pdf, true, nil
}

func convertOffice(root, bin, name string, content []byte) ([]byte, error) {
	tmp, err := os.MkdirTemp(filepath.Join(root, stateDir), "office-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(tmp)

	ext := strings.ToLower(filepath.Ext(name))
	input := filepath.Join(tmp, "input"+ext)
	if err := os.WriteFile(input, content, 0o600); err != nil {
		return nil, err
	}
	outDir := filepath.Join(tmp, "out")
	profile := filepath.Join(tmp, "profile")
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		return nil, err
	}
	profileURL := "file:///" + strings.TrimPrefix(filepath.ToSlash(profile), "/")

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin,
		"--headless", "--norestore", "--nolockcheck", "--nodefault",
		"-env:UserInstallation="+profileURL,
		"--convert-to", "pdf", "--outdir", outDir, input)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	cmd.Stdout = &stderr
	cmd.WaitDelay = 3 * time.Second
	err = cmd.Run()
	if ctx.Err() == context.DeadlineExceeded {
		return nil, errors.New("LibreOffice 转换超时，已退回网页预览")
	}
	if err != nil {
		msg := strings.TrimSpace(stderr.String())
		if len(msg) > 300 {
			msg = msg[:300] + "…"
		}
		if msg != "" {
			return nil, fmt.Errorf("LibreOffice 转换失败：%s", msg)
		}
		return nil, fmt.Errorf("LibreOffice 转换失败：%w", err)
	}

	pdf, err := os.ReadFile(filepath.Join(outDir, "input.pdf"))
	if err != nil {
		return nil, fmt.Errorf("LibreOffice 没有生成 PDF：%w", err)
	}
	if len(pdf) < 4 || string(pdf[:4]) != "%PDF" {
		return nil, errors.New("LibreOffice 输出的不是 PDF")
	}
	return pdf, nil
}

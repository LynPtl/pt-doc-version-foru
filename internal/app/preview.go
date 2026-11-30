package app

// 只读预览：看某个历史版本的内容，不改工作区、不产生新提交。

import (
	"fmt"
	"os"
	"path/filepath"
	"time"

	"pt-doc-version-foru/internal/diff"
	"pt-doc-version-foru/internal/doc"
	"pt-doc-version-foru/internal/render"
	"pt-doc-version-foru/internal/store"
)

// Preview 是一个历史版本的只读视图。
type Preview struct {
	Path        string    `json:"path"`
	Version     string    `json:"version"`
	Time        time.Time `json:"time"`
	Note        string    `json:"note"`
	Size        int       `json:"size"`
	Paragraphs  []string  `json:"paragraphs,omitempty"`
	Unsupported bool      `json:"unsupported,omitempty"`
	Truncated   bool      `json:"truncated,omitempty"`
}

const previewParagraphLimit = 300

// VersionBytes 返回某个版本的文件内容（完整字节）。
func (a *App) VersionBytes(path, version string) ([]byte, error) {
	rp, err := a.relAll([]string{path})
	if err != nil {
		return nil, err
	}
	p := rp[0]
	src, full, ok := a.repoWith(p, version)
	if !ok {
		return nil, store.ErrNotFound
	}
	return src.FileAt(full, p)
}

// Preview 返回文本预览：支持的类型给段落，其它类型只给大小。
func (a *App) Preview(path, version string) (Preview, error) {
	rp, err := a.relAll([]string{path})
	if err != nil {
		return Preview{}, err
	}
	p := rp[0]
	src, full, ok := a.repoWith(p, version)
	if !ok {
		return Preview{}, store.ErrNotFound
	}
	content, err := src.FileAt(full, p)
	if err != nil {
		return Preview{}, err
	}

	out := Preview{Path: p, Version: full, Size: len(content)}
	if vs, err := a.Log(p); err == nil {
		for _, v := range vs {
			if v.Hash == full {
				out.Time = v.Time
				out.Note = v.Note
				break
			}
		}
	}

	if !doc.Supported(p) {
		out.Unsupported = true
		return out, nil
	}
	ps, err := doc.ParagraphsBytes(p, content)
	if err != nil {
		out.Unsupported = true
		return out, nil
	}
	if len(ps) > previewParagraphLimit {
		ps = ps[:previewParagraphLimit]
		out.Truncated = true
	}
	out.Paragraphs = ps
	return out, nil
}

// SaveVersion 把某个历史版本另存为文件，便于用 Word 打开。
// 目标文件不能位于工作目录内，避免被当成新文档。
func (a *App) SaveVersion(path, version, dest string) (string, error) {
	rp, err := a.relAll([]string{path})
	if err != nil {
		return "", err
	}
	p := rp[0]

	content, err := a.VersionBytes(p, version)
	if err != nil {
		return "", err
	}

	abs, err := filepath.Abs(dest)
	if err != nil {
		return "", err
	}
	if rel, rerr := filepath.Rel(a.root, abs); rerr == nil && rel != ".." && !isOutside(rel) {
		return "", fmt.Errorf("另存位置不能放在「%s」里面（会被当成新文档）", a.root)
	}
	if err := os.MkdirAll(filepath.Dir(abs), 0o755); err != nil {
		return "", err
	}
	if err := os.WriteFile(abs, content, 0o644); err != nil {
		return "", err
	}
	return abs, nil
}

// DiffVersions 比较两个版本，返回段落级差异。
func (a *App) DiffVersions(path, va, vb string) ([]diff.Change, error) {
	rp, err := a.relAll([]string{path})
	if err != nil {
		return nil, err
	}
	p := rp[0]
	if !doc.Supported(p) {
		return nil, fmt.Errorf("这类文件无法比对内容（只存版本）")
	}

	ab, err := a.VersionBytes(p, va)
	if err != nil {
		return nil, fmt.Errorf("读取 %s: %w", short(va), err)
	}
	bb, err := a.VersionBytes(p, vb)
	if err != nil {
		return nil, fmt.Errorf("读取 %s: %w", short(vb), err)
	}
	ap, err := doc.ParagraphsBytes(p, ab)
	if err != nil {
		return nil, err
	}
	bp, err := doc.ParagraphsBytes(p, bb)
	if err != nil {
		return nil, err
	}
	return diff.Paragraphs(ap, bp), nil
}

func isOutside(rel string) bool {
	return rel == ".." || len(rel) > 3 && rel[:3] == ".."+string(filepath.Separator)
}

// RenderVersion 把某个历史版本渲染成 HTML 片段（保留标题、加粗、表格、图片等）。
func (a *App) RenderVersion(path, version string) (string, error) {
	content, err := a.VersionBytes(path, version)
	if err != nil {
		return "", err
	}
	rp, err := a.relAll([]string{path})
	if err != nil {
		return "", err
	}
	return render.Render(rp[0], content)
}

package app

// 只读预览：看某个历史版本的内容，不改工作区、不产生新提交。

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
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
//
// 版本哈希不可变，所以结果可以按 (路径, 旧版, 新版) 落盘缓存；
// 页面每次打开都重新解压两份文档太浪费，第二次起直接读缓存。
func (a *App) DiffVersions(path, va, vb string) ([]diff.Change, error) {
	rp, err := a.relAll([]string{path})
	if err != nil {
		return nil, err
	}
	p := rp[0]
	if !doc.Supported(p) {
		return nil, fmt.Errorf("这类文件无法比对内容（只存版本）")
	}

	cachePath := a.diffCachePath(p, va, vb)
	if b, err := os.ReadFile(cachePath); err == nil {
		var cached []diff.Change
		if json.Unmarshal(b, &cached) == nil {
			if cached == nil {
				cached = []diff.Change{}
			}
			return cached, nil
		}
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
	changes := diff.Paragraphs(ap, bp)
	if changes == nil {
		changes = []diff.Change{}
	}
	if b, err := json.Marshal(changes); err == nil {
		dir := filepath.Dir(cachePath)
		if err := os.MkdirAll(dir, 0o755); err == nil {
			if os.WriteFile(cachePath, b, 0o644) == nil {
				pruneCache(dir, 64<<20)
			}
		}
	}
	return changes, nil
}

// diffCachePath 用 路径+两个版本号 算文件名；版本号只要前缀唯一即可，但这里用全量。
func (a *App) diffCachePath(p, va, vb string) string {
	sum := sha256.Sum256([]byte(p + "\x00" + va + "\x00" + vb))
	return filepath.Join(a.root, stateDir, "cache", "diff", hex.EncodeToString(sum[:])[:32]+".json")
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

// PDFVersion 用 LibreOffice 把某版渲染成 PDF（高保真）。
// 未安装时返回 ok=false，由调用方回落到内置 HTML 渲染。
// 结果按内容哈希缓存，同一版本只转换一次。
func (a *App) PDFVersion(path, version string) (pdf []byte, available bool, err error) {
	soffice, ok := render.FindSoffice()
	if !ok {
		return nil, false, nil
	}
	content, err := a.VersionBytes(path, version)
	if err != nil {
		return nil, true, err
	}

	if until := a.pdfBlockedUntil(); time.Now().Before(until) {
		mins := int(time.Until(until).Minutes()) + 1
		return nil, true, fmt.Errorf("预览引擎上次转换卡住了，%d 分钟内不再重试（先用内置排版）", mins)
	}

	sum := sha256.Sum256(content)
	cacheDir := filepath.Join(a.root, stateDir, "cache", "pdf")
	cachePath := filepath.Join(cacheDir, hex.EncodeToString(sum[:])+".pdf")
	if b, rerr := os.ReadFile(cachePath); rerr == nil && len(b) > 5 {
		return b, true, nil
	}

	rp, err := a.relAll([]string{path})
	if err != nil {
		return nil, true, err
	}
	out, err := convertToPDF(soffice, rp[0], content)
	if err != nil {
		if errors.Is(err, render.ErrTimeout) {
			a.blockPDF()
		}
		return nil, true, err
	}
	a.unblockPDF()
	if err := os.MkdirAll(cacheDir, 0o755); err == nil {
		_ = os.WriteFile(cachePath, out, 0o644)
		pruneCache(cacheDir, 512<<20)
	}
	return out, true, nil
}

// convertToPDF 可在测试里替换。
var convertToPDF = render.ConvertToPDF

// pdfCooldown：引擎卡死之后，这段时间内不再尝试，免得用户每次预览都白等。
const pdfCooldown = 10 * time.Minute

func (a *App) pdfBlockFile() string {
	return filepath.Join(a.root, stateDir, "cache", "pdf-unavailable")
}

func (a *App) pdfBlockedUntil() time.Time {
	b, err := os.ReadFile(a.pdfBlockFile())
	if err != nil {
		return time.Time{}
	}
	n, err := strconv.ParseInt(strings.TrimSpace(string(b)), 10, 64)
	if err != nil {
		return time.Time{}
	}
	return time.Unix(n, 0)
}

// PDFBlocked 供页面判断要不要显示「引擎暂时不可用」。
func (a *App) PDFBlocked() bool {
	return time.Now().Before(a.pdfBlockedUntil())
}

func (a *App) blockPDF() {
	if err := os.MkdirAll(filepath.Dir(a.pdfBlockFile()), 0o755); err != nil {
		return
	}
	until := strconv.FormatInt(time.Now().Add(pdfCooldown).Unix(), 10)
	_ = os.WriteFile(a.pdfBlockFile(), []byte(until), 0o644)
}

func (a *App) unblockPDF() {
	_ = os.Remove(a.pdfBlockFile())
}

// pruneCache 把缓存控制在给定大小内（按修改时间淘汰最旧的）。
func pruneCache(dir string, limit int64) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	type item struct {
		path string
		size int64
		mod  int64
	}
	var items []item
	var total int64
	for _, e := range entries {
		info, err := e.Info()
		if err != nil || info.IsDir() {
			continue
		}
		items = append(items, item{filepath.Join(dir, e.Name()), info.Size(), info.ModTime().UnixNano()})
		total += info.Size()
	}
	if total <= limit {
		return
	}
	sort.Slice(items, func(i, j int) bool { return items[i].mod < items[j].mod })
	for _, it := range items {
		if total <= limit {
			break
		}
		if os.Remove(it.path) == nil {
			total -= it.size
		}
	}
}

// SetBaseline 登记账号里不由本程序管理的容量（其它仓库已用 MB）。
// Gitee 没有容量查询接口，只能由交付时人工盘点后填一次。
func (a *App) SetBaseline(usedMB int64) error {
	a.st.BaselineBytes = usedMB << 20
	return a.saveState()
}

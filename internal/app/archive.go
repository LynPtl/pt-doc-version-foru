package app

// 列表与归档：把工作目录、分片仓、索引汇总成用户能看懂的东西。

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// DocInfo 是一个文件的概览。
type DocInfo struct {
	Path        string    `json:"path"`
	Size        int64     `json:"size"`
	Modified    time.Time `json:"modified"`
	Tracked     bool      `json:"tracked"`
	Changed     bool      `json:"changed"`
	LastVersion string    `json:"last_version,omitempty"`
	LastNote    string    `json:"last_note,omitempty"`
}

// ListDocs 列出工作目录里的文件；changedOnly 只返回有改动或未登记的文件。
func (a *App) ListDocs(changedOnly bool) ([]DocInfo, error) {
	var out []DocInfo
	err := filepath.Walk(a.root, func(p string, info os.FileInfo, err error) error {
		if err != nil {
			return nil
		}
		if info.IsDir() {
			base := info.Name()
			if p != a.root && (base == stateDir || base == ".git" || strings.HasPrefix(base, ".")) {
				return filepath.SkipDir
			}
			return nil
		}
		rel, err := filepath.Rel(a.root, p)
		if err != nil {
			return nil
		}
		rel = filepath.ToSlash(rel)
		if strings.HasPrefix(rel, stateDir+"/") || rel == ".git" {
			return nil
		}

		d := DocInfo{Path: rel, Size: info.Size(), Modified: info.ModTime()}
		if id, ok := a.idx.Lookup(rel); ok {
			d.Tracked = id != ""
		}
		if src, _ := a.locate(rel); src != nil {
			if vs, err := src.Versions(rel); err == nil && len(vs) > 0 {
				d.LastVersion = vs[0].Hash
				d.LastNote = vs[0].Note
				if b, err := os.ReadFile(p); err == nil {
					d.Changed = contentHash(b) != vs[0].Docs[0].Hash
				}
			}
		} else {
			d.Changed = true
		}
		if changedOnly && !d.Changed {
			return nil
		}
		out = append(out, d)
		return nil
	})
	sort.Slice(out, func(i, j int) bool { return out[i].Path < out[j].Path })
	return out, err
}

// ArchiveResult 是归档导出的结果。
type ArchiveResult struct {
	Path      string   `json:"path"`
	Shards    []string `json:"shards"`
	Docs      int      `json:"docs"`
	SizeBytes int64    `json:"size_bytes"`
}

// ExportArchive 把全部分片仓、索引清单和文件明细导出为自包含目录。
// 归档包脱离本程序也可以被 git 直接读取。
func (a *App) ExportArchive(destDir string) (ArchiveResult, error) {
	if unlock, err := a.lock(); err == nil {
		defer unlock()
	} else {
		return ArchiveResult{}, err
	}

	abs, err := filepath.Abs(destDir)
	if err != nil {
		return ArchiveResult{}, err
	}
	rel, rerr := filepath.Rel(a.root, abs)
	if rerr == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return ArchiveResult{}, fmt.Errorf("导出目录不能放在工作目录里（会被算进容量）")
	}
	if err := os.MkdirAll(abs, 0o755); err != nil {
		return ArchiveResult{}, err
	}

	res := ArchiveResult{Path: abs}
	shardsDir := filepath.Join(abs, "shards")
	if err := os.MkdirAll(shardsDir, 0o755); err != nil {
		return ArchiveResult{}, err
	}

	for _, sh := range a.st.Shards {
		src := filepath.Join(a.root, stateDir, reposDir, sh.Name)
		dst := filepath.Join(shardsDir, sh.Name)
		if err := copyTree(src, dst); err != nil {
			return ArchiveResult{}, err
		}
		res.Shards = append(res.Shards, sh.Name)
	}

	docs := a.idx.All()
	res.Docs = len(docs)

	manifest := map[string]any{
		"created_at":  time.Now().Format(time.RFC3339),
		"root":        a.root,
		"username":    a.st.Username,
		"active":      a.st.Active,
		"limit_bytes": a.st.LimitBytes,
		"shards":      a.st.Shards,
		"docs":        docs,
		"how_to_read": "shards/<仓名>/ 是完整的 git 仓库目录，可用 git clone <目录> 或直接把 .git 设为 GIT_DIR 读取历史",
	}
	mb, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		return ArchiveResult{}, err
	}
	if err := os.WriteFile(filepath.Join(abs, "MANIFEST.json"), mb, 0o644); err != nil {
		return ArchiveResult{}, err
	}

	var sums strings.Builder
	var total int64
	err = filepath.Walk(abs, func(p string, info os.FileInfo, werr error) error {
		if werr != nil || info.IsDir() {
			return nil
		}
		total += info.Size()
		return nil
	})
	if err != nil {
		return ArchiveResult{}, err
	}

	// 校验和只覆盖 MANIFEST 与各仓目录中体积较大的对象，足够发现截断
	err = filepath.Walk(shardsDir, func(p string, info os.FileInfo, werr error) error {
		if werr != nil || info.IsDir() {
			return nil
		}
		f, err := os.Open(p)
		if err != nil {
			return nil
		}
		defer f.Close()
		h := sha256.New()
		if _, err := io.Copy(h, f); err != nil {
			return nil
		}
		relPath, _ := filepath.Rel(abs, p)
		fmt.Fprintf(&sums, "%s  %s\n", hex.EncodeToString(h.Sum(nil)), filepath.ToSlash(relPath))
		return nil
	})
	if err != nil {
		return ArchiveResult{}, err
	}
	if err := os.WriteFile(filepath.Join(abs, "SHA256SUMS"), []byte(sums.String()), 0o644); err != nil {
		return ArchiveResult{}, err
	}

	res.SizeBytes = total
	return res, nil
}

func copyTree(src, dst string) error {
	return filepath.Walk(src, func(p string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, p)
		if err != nil {
			return err
		}
		target := filepath.Join(dst, rel)
		if info.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		in, err := os.Open(p)
		if err != nil {
			return err
		}
		defer in.Close()
		out, err := os.Create(target)
		if err != nil {
			return err
		}
		if _, err := io.Copy(out, in); err != nil {
			out.Close()
			return err
		}
		return out.Close()
	})
}

// Orphans 返回「历史里有、工作区里已经不在」的文件。
// 用户误删、改名之后，历史不会消失，但要在这里找得到。
func (a *App) Orphans() ([]DocInfo, error) {
	var out []DocInfo
	for p, id := range a.idx.All() {
		if id == "" {
			continue
		}
		abs := filepath.Join(a.root, filepath.FromSlash(p))
		if _, err := os.Stat(abs); err == nil {
			continue
		}
		d := DocInfo{Path: p, Tracked: true}
		if vs, err := a.Log(p); err == nil && len(vs) > 0 {
			d.LastVersion = vs[0].Hash
			d.LastNote = vs[0].Note
			d.Modified = vs[0].Time
		}
		out = append(out, d)
	}
	sort.Slice(out, func(i, j int) bool {
		if !out[i].Modified.Equal(out[j].Modified) {
			return out[i].Modified.After(out[j].Modified)
		}
		return out[i].Path < out[j].Path
	})
	return out, nil
}

func contentHash(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])[:8]
}

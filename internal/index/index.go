// Package index 维护 path → doc_id 的映射。
//
// doc_id 是跨分片仓拼接历史、以及 index 丢失后重建的唯一依据，因此它既
// 写在这里，也必须写进每条提交信息里。
package index

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"

	"pt-doc-version-foru/internal/msg"
)

// Index 是内存中的映射表，保存到磁盘后可重新加载。
type Index struct {
	mu sync.Mutex
	m  map[string]string
}

// foldCase 表示文件系统不分大小写（Windows / macOS）。
// 索引是精确匹配的，这两个系统上必须额外按大小写不敏感兜底，
// 否则 合同.txt 和 合同.TXT 会拿到两个 doc_id、历史分叉。
var foldCase = runtime.GOOS == "windows" || runtime.GOOS == "darwin"

// New 返回空索引。
func New() *Index { return &Index{m: map[string]string{}} }

// Open 读取索引文件；文件不存在时返回空索引（不是错误）。
func Open(file string) (*Index, error) {
	ix := New()
	b, err := os.ReadFile(file)
	if errors.Is(err, os.ErrNotExist) {
		return ix, nil
	}
	if err != nil {
		return nil, fmt.Errorf("读取索引: %w", err)
	}
	if err := json.Unmarshal(b, &ix.m); err != nil {
		return nil, fmt.Errorf("索引损坏: %w", err)
	}
	return ix, nil
}

// Resolve 取 path 的 doc_id，不存在则生成并记住。
func (ix *Index) Resolve(path string) string {
	ix.mu.Lock()
	defer ix.mu.Unlock()
	if id, ok := ix.m[path]; ok {
		return id
	}
	if foldCase {
		found := ""
		for k, id := range ix.m {
			if strings.EqualFold(k, path) {
				found = id
				break
			}
		}
		if found != "" {
			ix.m[path] = found // 顺手把这次的大小写也记住
			return found
		}
	}
	id := newID()
	ix.m[path] = id
	return id
}

// Merge 用历史里已有的 doc_id 补全缺失项，先到先得。
// 传入的历史必须是时间正序，这样保留的是文件最初的 doc_id。
func (ix *Index) Merge(docs []msg.Doc) error {
	ix.mu.Lock()
	defer ix.mu.Unlock()
	for _, d := range docs {
		if d.Path == "" || d.ID == "" {
			continue
		}
		if _, ok := ix.m[d.Path]; ok {
			continue
		}
		ix.m[d.Path] = d.ID
	}
	return nil
}

// Save 原子写入索引文件。
func (ix *Index) Save(file string) error {
	ix.mu.Lock()
	defer ix.mu.Unlock()

	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		return err
	}
	b, err := json.MarshalIndent(ix.m, "", "  ")
	if err != nil {
		return err
	}
	tmp := file + ".tmp"
	if err := os.WriteFile(tmp, b, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, file)
}

// Len 返回已登记的文件数，用于巡检与自检输出。
func (ix *Index) Len() int {
	ix.mu.Lock()
	defer ix.mu.Unlock()
	return len(ix.m)
}

func newID() string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		panic("crypto/rand 不可用: " + err.Error())
	}
	b[6] = (b[6] & 0x0f) | 0x40 // version 4
	b[8] = (b[8] & 0x3f) | 0x80 // variant
	s := hex.EncodeToString(b[:])
	return s[0:8] + "-" + s[8:12] + "-" + s[12:16] + "-" + s[16:20] + "-" + s[20:32]
}

// Lookup 只查询不生成，用于列目录时判断文件是否已被登记。
func (ix *Index) Lookup(path string) (string, bool) {
	ix.mu.Lock()
	defer ix.mu.Unlock()
	if id, ok := ix.m[path]; ok {
		return id, true
	}
	if foldCase {
		for k, id := range ix.m {
			if strings.EqualFold(k, path) {
				return id, true
			}
		}
	}
	return "", false
}

// All 返回映射的副本，用于导出清单。
func (ix *Index) All() map[string]string {
	ix.mu.Lock()
	defer ix.mu.Unlock()
	out := make(map[string]string, len(ix.m))
	for k, v := range ix.m {
		out[k] = v
	}
	return out
}

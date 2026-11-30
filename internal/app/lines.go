package app

// 版本线：把"同事发来一份基于旧版改的稿子"变成一条并行分支，最后人工合并。

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/go-git/go-git/v5/plumbing"

	"pt-doc-version-foru/internal/diff"
	"pt-doc-version-foru/internal/doc"
	"pt-doc-version-foru/internal/msg"
	"pt-doc-version-foru/internal/store"
)

// MainLine 是主线在 UI 与对话里的名字。
const MainLine = "main"

// Line 是一条并行稿。
type Line struct {
	Name    string
	Updated time.Time
	Merged  bool
}

// Classified 是三方对比里的一段。
type Classified struct {
	Kind string `json:"kind"` // only_a / only_b / both
	Text string `json:"text"`
}

// ImportParallel 把外部稿导入为一条版本线。
// baseVersion 为空时以主线最新提交为基底。
func (a *App) ImportParallel(path, sourceFile, baseVersion string) (store.Version, error) {
	content, err := os.ReadFile(sourceFile)
	if err != nil {
		return store.Version{}, fmt.Errorf("读取外部稿: %w", err)
	}
	return a.ImportParallelBytes(path, content, filepath.Base(sourceFile), baseVersion)
}

// ImportParallelBytes 接收外部稿内容。
// 页面用文件上传：浏览器拿不到本地路径，只能把字节送过来。
func (a *App) ImportParallelBytes(path string, content []byte, sourceName, baseVersion string) (store.Version, error) {
	if unlock, err := a.lock(); err == nil {
		defer unlock()
	} else {
		return store.Version{}, err
	}

	rel, err := a.relAll([]string{path})
	if err != nil {
		return store.Version{}, err
	}
	p := rel[0]
	if sourceName == "" {
		sourceName = "外部稿"
	}
	if err := checkSameExt(p, sourceName); err != nil {
		return store.Version{}, err
	}

	active := a.repos[a.st.Active]
	var base plumbing.Hash
	if baseVersion != "" {
		base = plumbing.NewHash(baseVersion)
	} else {
		h, ok := active.HeadHash()
		if !ok {
			return store.Version{}, fmt.Errorf("主线还没有提交，先存一版再导入外部稿")
		}
		base = h
	}

	name := lineName(sourceName)
	if err := active.CreateBranch(name, base); err != nil {
		return store.Version{}, err
	}

	m := msg.Commit{
		Note:   "导入外部稿：" + sourceName,
		Source: "import",
		Repo:   active.Name(),
		Docs:   []msg.Doc{{Path: p, ID: a.idx.Resolve(p), Hash: contentHash(content)}},
	}
	h, err := active.CommitFiles([]store.FileInput{{Path: p, Content: content}}, m, []plumbing.Hash{base}, name)
	if err != nil {
		return store.Version{}, err
	}
	if err := a.idx.Save(a.indexPath()); err != nil {
		return store.Version{}, err
	}
	// 导入/汇合同样要推送：否则提交只存在本地，界面上看不出异常。
	if err := a.afterWrite(); err != nil {
		return store.Version{}, err
	}
	v, err := active.VersionByHash(h)
	return v, err
}

// ListLines 列出版本线，并标注是否已合回主线。
func (a *App) ListLines() ([]Line, error) {
	active := a.repos[a.st.Active]
	mainBranch := active.CurrentBranch()
	mainHash, hasMain := active.HeadHash()

	names, err := active.ListBranches()
	if err != nil {
		return nil, err
	}

	var out []Line
	for _, n := range names {
		if n == mainBranch {
			continue
		}
		h, ok := active.BranchHash(n)
		if !ok {
			continue
		}
		c, err := active.CommitByHash(h.String())
		if err != nil {
			continue
		}
		merged := false
		if hasMain {
			if anc, err := active.IsAncestor(h, mainHash); err == nil {
				merged = anc
			}
		}
		out = append(out, Line{Name: n, Updated: c.Committer.When, Merged: merged})
	}
	return out, nil
}

// Compare 做三方段落对比：基线 / A 线 / B 线。
// lineA、lineB 传 MainLine 表示主线。
func (a *App) Compare(path, lineA, lineB string) ([]Classified, error) {
	rel, err := a.relAll([]string{path})
	if err != nil {
		return nil, err
	}
	p := rel[0]

	active := a.repos[a.st.Active]
	mainBranch := active.CurrentBranch()

	ha, err := active.HashOfLine(lineA, mainBranch)
	if err != nil {
		return nil, err
	}
	hb, err := active.HashOfLine(lineB, mainBranch)
	if err != nil {
		return nil, err
	}

	baseHash, ok := active.MergeBase(ha, hb)
	if !ok {
		return nil, fmt.Errorf("两条线没有共同历史，无法对比")
	}

	base := a.parasAt(active, baseHash.String(), p)
	pa := a.parasAt(active, ha.String(), p)
	pb := a.parasAt(active, hb.String(), p)

	ca := diff.Paragraphs(base, pa)
	cb := diff.Paragraphs(base, pb)

	changedInB := map[string]bool{}
	for _, c := range cb {
		changedInB[strings.TrimSpace(c.Old)] = true
	}
	changedInA := map[string]bool{}
	for _, c := range ca {
		changedInA[strings.TrimSpace(c.Old)] = true
	}

	var out []Classified
	seen := map[string]bool{}
	for _, c := range ca {
		k := strings.TrimSpace(c.Old)
		kind := "only_a"
		if changedInB[k] {
			kind = "both"
		}
		text := c.New
		if text == "" {
			text = c.Old
		}
		if seen[k+"|"+kind] {
			continue
		}
		seen[k+"|"+kind] = true
		out = append(out, Classified{Kind: kind, Text: text})
	}
	for _, c := range cb {
		k := strings.TrimSpace(c.Old)
		if changedInA[k] {
			continue
		}
		text := c.New
		if text == "" {
			text = c.Old
		}
		if seen[k+"|only_b"] {
			continue
		}
		seen[k+"|only_b"] = true
		out = append(out, Classified{Kind: "only_b", Text: text})
	}
	return out, nil
}

// MergeLine 用最终稿内容做汇合提交（双父），历史保留分叉。
func (a *App) MergeLine(path, line, finalFile, note string) (store.Version, error) {
	content, err := os.ReadFile(finalFile)
	if err != nil {
		return store.Version{}, fmt.Errorf("读取最终稿: %w", err)
	}
	return a.MergeLineBytes(path, line, content, filepath.Base(finalFile), note)
}

// MergeLineBytes 接收最终稿内容，供页面直接上传。
func (a *App) MergeLineBytes(path, line string, content []byte, sourceName, note string) (store.Version, error) {
	if unlock, err := a.lock(); err == nil {
		defer unlock()
	} else {
		return store.Version{}, err
	}

	rel, err := a.relAll([]string{path})
	if err != nil {
		return store.Version{}, err
	}
	p := rel[0]
	if err := checkSameExt(p, sourceName); err != nil {
		return store.Version{}, err
	}

	active := a.repos[a.st.Active]
	mainBranch := active.CurrentBranch()
	mainHash, ok := active.HeadHash()
	if !ok {
		return store.Version{}, fmt.Errorf("主线还是空的，无法汇合")
	}
	lineHash, ok := active.BranchHash(line)
	if !ok {
		return store.Version{}, fmt.Errorf("找不到版本线 %s", line)
	}

	if note == "" {
		note = "合并 " + line + " 的版本"
	}
	m := msg.Commit{
		Note:        note,
		Source:      "merge",
		Repo:        active.Name(),
		CarriedFrom: line,
		Docs:        []msg.Doc{{Path: p, ID: a.idx.Resolve(p), Hash: contentHash(content)}},
	}
	h, err := active.CommitFiles([]store.FileInput{{Path: p, Content: content}}, m,
		[]plumbing.Hash{mainHash, lineHash}, mainBranch)
	if err != nil {
		return store.Version{}, err
	}
	if err := a.idx.Save(a.indexPath()); err != nil {
		return store.Version{}, err
	}
	// 汇合后把最终稿写回工作目录，保持"文件和主线一致"
	if err := os.WriteFile(filepath.Join(a.root, filepath.FromSlash(p)), content, 0o644); err != nil {
		return store.Version{}, err
	}
	if err := a.afterWrite(); err != nil {
		return store.Version{}, err
	}
	return active.VersionByHash(h)
}

func (a *App) parasAt(r *store.Repo, version, path string) []string {
	b, err := r.FileAt(version, path)
	if err != nil {
		return nil
	}
	ps, err := doc.ParagraphsBytes(path, b)
	if err != nil {
		return nil
	}
	return ps
}

// checkSameExt 扩展名不同就是不同文件，不允许互相覆盖。
func checkSameExt(target, source string) error {
	te := strings.ToLower(filepath.Ext(target))
	se := strings.ToLower(filepath.Ext(source))
	if te == se {
		return nil
	}
	show := func(e string) string {
		if e == "" {
			return "（无扩展名）"
		}
		return e
	}
	return fmt.Errorf("扩展名不一致：目标文件是 %s，你给的是 %s。不同扩展名是不同文件，不能互相覆盖",
		show(te), show(se))
}

func lineName(sourceFile string) string {
	base := strings.TrimSuffix(filepath.Base(sourceFile), filepath.Ext(sourceFile))
	base = strings.Map(func(r rune) rune {
		if r == '/' || r == '\\' || r == ' ' {
			return '-'
		}
		return r
	}, base)
	if len([]rune(base)) > 16 {
		base = string([]rune(base)[:16])
	}
	return "ext/" + base + "-" + time.Now().Format("0102-1504")
}

func contentHash(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])[:8]
}

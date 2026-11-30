package store

// 本文件实现"不依赖工作区索引"的提交：直接写 blob / tree / commit 对象。
//
// 为什么不用 Worktree：分片仓共用同一个工作区，而 go-git 的索引是按仓库
// 存放的；切换分片、创建版本线、做汇合时若走 checkout/index，会互相污染，
// 甚至改写用户的文件。直接构造对象则完全无副作用，也让"两条线并存"和
// "汇合提交（双父）"变得简单。

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/filemode"
	"github.com/go-git/go-git/v5/plumbing/format/index"
	"github.com/go-git/go-git/v5/plumbing/object"

	"pt-doc-version-foru/internal/msg"
)

// FileInput 是一个要写入提交的文件。
type FileInput struct {
	Path    string
	Content []byte
}

// CommitFiles 直接构造一个提交并更新指定分支，返回提交 hash。
// parents 为空表示根提交；多于一个父提交即汇合提交。
func (r *Repo) CommitFiles(files []FileInput, m msg.Commit, parents []plumbing.Hash, branch string) (string, error) {
	c := &object.Commit{
		Author:       object.Signature{Name: r.author.Name, Email: r.author.Email, When: nowFn()},
		Committer:    object.Signature{Name: r.author.Name, Email: r.author.Email, When: nowFn()},
		Message:      msg.Format(m),
		ParentHashes: parents,
	}

	var tree plumbing.Hash
	if len(parents) > 0 {
		pc, err := r.git.CommitObject(parents[0])
		if err != nil {
			return "", fmt.Errorf("读取父提交: %w", err)
		}
		tree = pc.TreeHash
	}
	for _, f := range files {
		blob, err := r.writeBlob(f.Content)
		if err != nil {
			return "", err
		}
		tree, err = r.putPath(tree, f.Path, blob)
		if err != nil {
			return "", err
		}
	}
	c.TreeHash = tree

	obj := r.storer.NewEncodedObject()
	obj.SetType(plumbing.CommitObject)
	if err := c.Encode(obj); err != nil {
		return "", err
	}
	h, err := r.storer.SetEncodedObject(obj)
	if err != nil {
		return "", err
	}
	if err := r.SetBranch(branch, h); err != nil {
		return "", err
	}
	// 索引必须跟着提交走，否则外部 `git status` 会看到全量删除的假象。
	if err := r.syncIndex(tree); err != nil {
		return "", fmt.Errorf("同步索引: %w", err)
	}
	return h.String(), nil
}

func (r *Repo) writeBlob(b []byte) (plumbing.Hash, error) {
	obj := r.storer.NewEncodedObject()
	obj.SetType(plumbing.BlobObject)
	obj.SetSize(int64(len(b)))
	w, err := obj.Writer()
	if err != nil {
		return plumbing.ZeroHash, err
	}
	if _, err := w.Write(b); err != nil {
		w.Close()
		return plumbing.ZeroHash, err
	}
	if err := w.Close(); err != nil {
		return plumbing.ZeroHash, err
	}
	return r.storer.SetEncodedObject(obj)
}

// putPath 在树中放入（或替换）一个文件，返回新的树 hash。
func (r *Repo) putPath(tree plumbing.Hash, path string, blob plumbing.Hash) (plumbing.Hash, error) {
	path = strings.Trim(strings.ReplaceAll(path, "\\", "/"), "/")
	if path == "" {
		return plumbing.ZeroHash, fmt.Errorf("空路径")
	}
	return r.putIn(tree, strings.Split(path, "/"), blob)
}

func (r *Repo) putIn(treeHash plumbing.Hash, parts []string, blob plumbing.Hash) (plumbing.Hash, error) {
	var entries []object.TreeEntry
	if treeHash != plumbing.ZeroHash {
		t, err := object.GetTree(r.storer, treeHash)
		if err != nil {
			return plumbing.ZeroHash, err
		}
		entries = append(entries, t.Entries...)
	}

	name := parts[0]
	if len(parts) == 1 {
		found := false
		for i := range entries {
			if entries[i].Name == name {
				entries[i].Mode = 0o100644
				entries[i].Hash = blob
				found = true
			}
		}
		if !found {
			entries = append(entries, object.TreeEntry{Name: name, Mode: 0o100644, Hash: blob})
		}
	} else {
		var sub plumbing.Hash
		for _, e := range entries {
			if e.Name == name {
				sub = e.Hash
				break
			}
		}
		newSub, err := r.putIn(sub, parts[1:], blob)
		if err != nil {
			return plumbing.ZeroHash, err
		}
		found := false
		for i := range entries {
			if entries[i].Name == name {
				entries[i].Mode = 0o040000
				entries[i].Hash = newSub
				found = true
			}
		}
		if !found {
			entries = append(entries, object.TreeEntry{Name: name, Mode: 0o040000, Hash: newSub})
		}
	}

	sort.Slice(entries, func(i, j int) bool {
		return sortKey(entries[i]) < sortKey(entries[j])
	})
	return r.writeTree(entries)
}

func sortKey(e object.TreeEntry) string {
	if e.Mode == 0o040000 {
		return e.Name + "/"
	}
	return e.Name
}

func (r *Repo) writeTree(entries []object.TreeEntry) (plumbing.Hash, error) {
	t := &object.Tree{Entries: entries}
	obj := r.storer.NewEncodedObject()
	obj.SetType(plumbing.TreeObject)
	if err := t.Encode(obj); err != nil {
		return plumbing.ZeroHash, err
	}
	return r.storer.SetEncodedObject(obj)
}

// HeadHash 返回当前分支最新的提交；空仓库返回 ok=false。
func (r *Repo) HeadHash() (plumbing.Hash, bool) {
	h, err := r.git.Head()
	if err != nil {
		return plumbing.ZeroHash, false
	}
	return h.Hash(), true
}

// BranchHash 返回指定分支的最新提交。
func (r *Repo) BranchHash(name string) (plumbing.Hash, bool) {
	ref, err := r.storer.Reference(plumbing.NewBranchReferenceName(name))
	if err != nil {
		return plumbing.ZeroHash, false
	}
	return ref.Hash(), true
}

// SetBranch 把分支指向某个提交。
func (r *Repo) SetBranch(name string, h plumbing.Hash) error {
	return r.storer.SetReference(plumbing.NewHashReference(plumbing.NewBranchReferenceName(name), h))
}

// ListBranches 返回本地分支名（不含 refs/heads 前缀）。
func (r *Repo) ListBranches() ([]string, error) {
	it, err := r.storer.IterReferences()
	if err != nil {
		return nil, err
	}
	var out []string
	err = it.ForEach(func(ref *plumbing.Reference) error {
		if ref.Type() == plumbing.HashReference && ref.Name().IsBranch() {
			out = append(out, ref.Name().Short())
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	sort.Strings(out)
	return out, nil
}

// CurrentBranch 返回 HEAD 指向的分支名，未初始化时返回 main。
func (r *Repo) CurrentBranch() string {
	ref, err := r.storer.Reference(plumbing.HEAD)
	if err == nil && ref.Target().IsBranch() {
		return ref.Target().Short()
	}
	return "master"
}

// CommitByHash 读取提交对象，供对比与汇合使用。
func (r *Repo) CommitByHash(hash string) (*object.Commit, error) {
	return r.git.CommitObject(plumbing.NewHash(hash))
}

// CreateBranch 在 base 处创建分支；已存在则报错。
func (r *Repo) CreateBranch(name string, base plumbing.Hash) error {
	if _, ok := r.BranchHash(name); ok {
		return fmt.Errorf("分支 %s 已存在", name)
	}
	return r.SetBranch(name, base)
}

// IsAncestor 判断 a 是否是 b 的祖先（含相等）。
func (r *Repo) IsAncestor(a, b plumbing.Hash) (bool, error) {
	ca, err := r.CommitByHash(a.String())
	if err != nil {
		return false, err
	}
	cb, err := r.CommitByHash(b.String())
	if err != nil {
		return false, err
	}
	return ca.IsAncestor(cb)
}

// MergeBase 返回两个提交的最近公共祖先。
func (r *Repo) MergeBase(a, b plumbing.Hash) (plumbing.Hash, bool) {
	seen := map[plumbing.Hash]bool{}
	queue := []plumbing.Hash{a}
	for len(queue) > 0 {
		h := queue[0]
		queue = queue[1:]
		if seen[h] {
			continue
		}
		seen[h] = true
		c, err := r.CommitByHash(h.String())
		if err != nil {
			continue
		}
		queue = append(queue, c.ParentHashes...)
	}

	queue = []plumbing.Hash{b}
	visited := map[plumbing.Hash]bool{}
	for len(queue) > 0 {
		h := queue[0]
		queue = queue[1:]
		if visited[h] {
			continue
		}
		visited[h] = true
		if seen[h] {
			return h, true
		}
		c, err := r.CommitByHash(h.String())
		if err != nil {
			continue
		}
		queue = append(queue, c.ParentHashes...)
	}
	return plumbing.ZeroHash, false
}

// VersionByHash 把提交 hash 读成一条历史记录。
func (r *Repo) VersionByHash(hash string) (Version, error) {
	return r.versionOf(hash)
}

// HashOfLine 返回主线的当前提交或指定版本线的提交。
func (r *Repo) HashOfLine(line, mainBranch string) (plumbing.Hash, error) {
	if line == "" || line == "main" || line == "主线" {
		if h, ok := r.HeadHash(); ok {
			return h, nil
		}
		return plumbing.ZeroHash, fmt.Errorf("主线还没有提交")
	}
	if h, ok := r.BranchHash(line); ok {
		return h, nil
	}
	return plumbing.ZeroHash, fmt.Errorf("找不到版本线 %s", line)
}

// syncIndex 把索引重建为当前提交的树。
//
// 我们直接用 tree/commit 对象落地（不经过工作区 index），如果不同步索引，
// `git status` 会显示"所有文档被删除、又全是未跟踪文件"——agent 很容易据此
// 误判，甚至跑 `git clean -fd` 把真实文档删掉。
func (r *Repo) syncIndex(tree plumbing.Hash) error {
	idx := &index.Index{Version: 2}
	now := time.Now()
	err := r.walkTree(tree, "", func(path string, mode filemode.FileMode, h plumbing.Hash) {
		idx.Entries = append(idx.Entries, &index.Entry{
			Name:       path,
			Hash:       h,
			Mode:       mode,
			CreatedAt:  now,
			ModifiedAt: now,
		})
	})
	if err != nil {
		return err
	}
	return r.storer.SetIndex(idx)
}

func (r *Repo) walkTree(h plumbing.Hash, prefix string, fn func(string, filemode.FileMode, plumbing.Hash)) error {
	t, err := object.GetTree(r.storer, h)
	if err != nil {
		return err
	}
	for _, e := range t.Entries {
		path := e.Name
		if prefix != "" {
			path = prefix + "/" + e.Name
		}
		if e.Mode == filemode.Dir {
			if err := r.walkTree(e.Hash, path, fn); err != nil {
				return err
			}
			continue
		}
		fn(path, e.Mode, e.Hash)
	}
	return nil
}

// ensureExclude 让 .docvault 不出现在 git status 里。
func (r *Repo) ensureExclude() {
	dir := filepath.Join(r.gitDir, "info")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return
	}
	p := filepath.Join(dir, "exclude")
	raw, _ := os.ReadFile(p)
	if bytes.Contains(raw, []byte(".docvault/")) {
		return
	}
	line := ""
	if len(raw) > 0 && raw[len(raw)-1] != '\n' {
		line = "\n"
	}
	_ = os.WriteFile(p, append(raw, []byte(line+".docvault/\n")...), 0o644)
}
